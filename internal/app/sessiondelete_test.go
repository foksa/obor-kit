package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/agents/plugin"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
)

// The session delete's kinds: delkind answers delete-session (each call counted by id, an id in delFail fails),
// keepkind answers none. Linked as the kit's kinds are, so every config the test binary loads holds them.
const (
	delKind  = "delkind"
	keepKind = "keepkind"
)

var delCalls = struct {
	sync.Mutex
	n    map[string]int
	fail map[string]bool
}{n: map[string]int{}, fail: map[string]bool{}}

func init() {
	testkit.LinkKind(delKind, kindHandle(delKind, true))
	testkit.LinkKind(keepKind, kindHandle(keepKind, false))
}

// kindHandle answers the kind protocol as name: a manifest of hooks status (session_delete as given) and, for a kind
// that deletes, delete-session: counted, failing for an id in delCalls.fail.
func kindHandle(name string, deletes bool) plugin.Handler {
	return func(call string, req []byte) ([]byte, error) {
		switch call {
		case "describe":
			return json.Marshal(plugin.Manifest{Version: plugin.Version, Name: name, Status: string(agents.StatusHooks),
				Caps: plugin.Caps{Hooks: "plugin"}, SessionDelete: deletes})
		case "delete-session":
			var in struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(req, &in)
			delCalls.Lock()
			delCalls.n[in.ID]++
			fail := delCalls.fail[in.ID]
			delCalls.Unlock()
			if fail {
				return []byte(`{"version":1,"error":"database is locked"}`), nil
			}
			return []byte(`{"version":1,"said":"removed ` + in.ID + `"}`), nil
		}
		return nil, fmt.Errorf("no call %q", call)
	}
}

// deleteCalls is how many times delkind was asked to delete id.
func deleteCalls(id string) int {
	delCalls.Lock()
	defer delCalls.Unlock()
	return delCalls.n[id]
}

// deleteRig is a rule harness (merging project pj: lead pj-lead, integrator pj-int, advisor and reviewer roles, lane
// L-01's worker pj-l-01 in pane w1:p1) whose serve has an Env, so its session delete rule runs.
func deleteRig(t *testing.T) *harness {
	t.Helper()
	h, _ := newIdentHarness(t)
	h.write(filepath.Join(h.root, ".obor", "config.json"), `{"version":2,"project":{"name":"pj","agent_prefix":"pj"},`+
		`"lanes":{"count":1},"agents":{"roles":{"integrator":"","lead":"","advisor":"","reviewer":""}}}`)
	h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{}), nil }
	h.a.opt.Env = func(string) string { return "" }
	h.connect()
	t.Cleanup(func() { h.proj().log.Close(); h.a.closeLog() })
	if p := h.proj(); !p.merging || p.out.Lead() != "pj-lead" {
		t.Fatalf("precondition: merging %v, lead %q", p.merging, p.out.Lead())
	}
	return h
}

// recordSession records s (its kind delkind unless named) in pj's log, as serve's session request does.
func (h *harness) recordSession(s store.Session) {
	h.t.Helper()
	if s.Kind == "" {
		s.Kind = delKind
	}
	if !h.a.record(h.proj(), event.Record{Task: store.SessionTask, Step: store.StepSession, Kind: event.KindFact}, s) {
		h.t.Fatalf("session %s of %s refused", s.ID, s.Agent)
	}
}

// panesNow sets the snapshot to the lead's pane and ps (the worker's w1:p1 among them only when given) and connects.
func (h *harness) panesNow(ps ...port.Pane) {
	h.t.Helper()
	h.snap.Panes = append([]port.Pane{{ID: "w1:lead", Group: "pj", Cwd: h.root, Agent: "claude", Label: "pj-lead",
		Status: "idle"}}, ps...)
	h.connect()
}

// runDelete runs the session delete rule once, its action to the end: the sessions deleted by it (each its agent
// and id), sorted.
func (h *harness) runDelete() []string {
	h.t.Helper()
	p := h.proj()
	was := map[string]bool{}
	h.a.mu.Lock()
	for _, s := range p.folded.sessions.All() {
		was[s.Agent+" "+s.ID] = p.folded.sessions.Deleted(s.Agent, s.ID)
	}
	h.a.mu.Unlock()
	_, act, ok := sessionDeleteRule(context.Background(), h.a, p, withCfg(h.root, &Loop{}), h.clock.now())
	if ok {
		if err := act.call(context.Background()); err != nil {
			h.t.Fatalf("the rule's action: %v", err)
		}
	}
	var out []string
	h.a.mu.Lock()
	for _, s := range p.folded.sessions.All() {
		if p.folded.sessions.Deleted(s.Agent, s.ID) && !was[s.Agent+" "+s.ID] {
			out = append(out, s.Agent+" "+s.ID)
		}
	}
	h.a.mu.Unlock()
	sort.Strings(out)
	return out
}

// shellPane is agent's labelled pane id at its shell (launch.Stop's result) in pj's root.
func shellPane(id, agent, cwd string) port.Pane {
	return port.Pane{ID: id, Group: "pj", Cwd: cwd, Label: agent}
}

// runningPane is agent's labelled pane id running an idle Claude in cwd.
func runningPane(id, agent, cwd string) port.Pane {
	return port.Pane{ID: id, Group: "pj", Cwd: cwd, Agent: "claude", Label: agent, Status: "idle"}
}

// The rule's case table: each row records sessions and the state that decides them, runs the rule once and names
// the sessions it deleted. A deleted session is one the fold skips (its delete's intent) and delkind was asked to
// delete.
func TestSessionDeleteRule(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, h *harness)
		want  []string
	}{
		{"merged: the task's worker sessions go, both attempts'", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-l-01", ID: "mw-1", Lane: "L-01", Task: "T-1", Started: 10})
			h.recordSession(store.Session{Agent: "pj-l-01", ID: "mw-2", Lane: "L-01", Task: "T-1", Started: 20})
			h.fact("T-1", event.StepMerged, event.MergedData{Head: "abc"})
			h.panesNow(shellPane("w1:p1", "pj-l-01", h.lane("L-01")))
		}, []string{"pj-l-01 mw-1", "pj-l-01 mw-2"}},
		{"dropped: the task's worker sessions go", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-l-01", ID: "dw-1", Lane: "L-01", Task: "T-1", Started: 10})
			h.fact("T-1", event.StepDropped, event.FactData{Lane: "L-01", Reason: "no longer needed"})
			h.panesNow(shellPane("w1:p1", "pj-l-01", h.lane("L-01")))
		}, []string{"pj-l-01 dw-1"}},
		{"a sendback (the task open): the worker's session stays", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-l-01", ID: "sw-1", Lane: "L-01", Task: "T-1", Started: 10})
			h.fact("T-1", event.StepSubmitted, event.Submit{Lane: "L-01", Agent: "pj-l-01", Report: "Summary: x"})
			h.panesNow(shellPane("w1:p1", "pj-l-01", h.lane("L-01")))
		}, nil},
		{"the integrator stopped after its verdict: its session goes", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-int", ID: "int-1", Started: 10})
			h.panesNow(shellPane("w1:int", "pj-int", h.root))
		}, []string{"pj-int int-1"}},
		{"the reviewer with its verify pending: its session stays", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-rev", ID: "rev-1", Started: 10})
			h.panesNow(shellPane("w1:rev", "pj-rev", h.root))
			h.a.mu.Lock()
			h.proj().verifyDue = true
			h.a.mu.Unlock()
		}, nil},
		{"the reviewer stopped once its review closed: its session goes", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-rev", ID: "rev-2", Started: 10})
			h.panesNow(shellPane("w1:rev", "pj-rev", h.root))
		}, []string{"pj-rev rev-2"}},
		{"the advisor stopped (obor restart --stop): its session goes", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-advisor", ID: "adv-1", Started: 10})
			h.panesNow(shellPane("w1:adv", "pj-advisor", h.root))
		}, []string{"pj-advisor adv-1"}},
		{"a restart that resumes (its restart lock held): the session stays", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-advisor", ID: "adv-2", Started: 10})
			h.panesNow(shellPane("w1:adv", "pj-advisor", h.root))
			lock := project.RestartLock(h.root, "", "pj-advisor")
			if ok, err := lock.Try(); !ok || err != nil {
				t.Fatalf("precondition: the restart lock: %v %v", ok, err)
			}
			t.Cleanup(func() { lock.Unlock() })
		}, nil},
		{"a fresh brief: the replaced session goes, the new one stays", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-advisor", ID: "adv-old", Started: 10})
			h.recordSession(store.Session{Agent: "pj-advisor", ID: "adv-new", Started: 20})
			h.panesNow(runningPane("w1:adv", "pj-advisor", h.root))
		}, []string{"pj-advisor adv-old"}},
		{"the lead stopped: its session stays", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-lead", ID: "lead-1", Started: 10})
			h.snap.Panes = []port.Pane{shellPane("w1:lead", "pj-lead", h.root)}
			h.connect()
		}, nil},
		{"a live pane: its session stays", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-int", ID: "int-live", Started: 10})
			h.panesNow(runningPane("w1:int", "pj-int", h.root))
		}, nil},
		{"serve not connected to the terminal: nothing goes", func(t *testing.T, h *harness) {
			h.recordSession(store.Session{Agent: "pj-int", ID: "int-nc", Started: 10})
			h.panesNow(shellPane("w1:int", "pj-int", h.root))
			h.a.mu.Lock()
			h.a.connected = false
			h.a.mu.Unlock()
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := deleteRig(t)
			c.setup(t, h)
			got := h.runDelete()
			if !slices.Equal(got, c.want) {
				t.Errorf("deleted %q, want %q", got, c.want)
			}
			for _, d := range c.want {
				if id := strings.Fields(d)[1]; deleteCalls(id) != 1 {
					t.Errorf("delkind asked %d times to delete %s, want once", deleteCalls(id), id)
				}
			}
		})
	}
}

// A kind's delete that fails is said once in serve's log and recorded as the delete's result with its warning: the
// session is deleted for obor all the same, the pass's other deletes go on, and the action is no failure (the stop,
// merge or drop it follows goes on). A kind with no delete call is skipped, said once per serve: no record, its
// session stays readable.
func TestSessionDeleteFailsSoft(t *testing.T) {
	t.Parallel()
	h := deleteRig(t)
	delCalls.Lock()
	delCalls.fail["fs-bad"] = true
	delCalls.Unlock()
	h.recordSession(store.Session{Agent: "pj-int", ID: "fs-bad", Started: 10})
	h.recordSession(store.Session{Agent: "pj-int", ID: "fs-ok", Started: 20})
	h.recordSession(store.Session{Agent: "pj-advisor", Kind: keepKind, ID: "fs-keep", Started: 10})
	h.recordSession(store.Session{Agent: "pj-advisor", Kind: keepKind, ID: "fs-keep2", Started: 20})
	h.panesNow(shellPane("w1:int", "pj-int", h.root), shellPane("w1:adv", "pj-advisor", h.root))

	got := h.runDelete()
	if want := []string{"pj-int fs-bad", "pj-int fs-ok"}; !slices.Equal(got, want) {
		t.Fatalf("deleted %q, want %q", got, want)
	}
	res := map[string]store.Deleted{}
	for _, r := range h.records() {
		if r.Task == store.SessionTask && r.Kind == event.KindResult {
			var d store.Deleted
			_ = json.Unmarshal(r.Data, &d)
			res[r.Step] = d
		}
	}
	if d := res[store.DeleteStep("pj-int", "fs-bad")]; d.Warning == "" || !strings.Contains(d.Warning, "database is locked") {
		t.Errorf("the failed delete's result %+v, want its warning", d)
	}
	if d := res[store.DeleteStep("pj-int", "fs-ok")]; d.Warning != "" || d.Said != "removed fs-ok" {
		t.Errorf("the good delete's result %+v, want its said line", d)
	}
	out := h.a.opt.Out.(interface{ String() string }).String()
	if n := strings.Count(out, "session delete of pj-int (delkind fs-bad) failed: "); n != 1 {
		t.Errorf("the failure said %d times in serve's log, want once:\n%s", n, out)
	}
	if !strings.Contains(out, "deleted session fs-ok of pj-int (delkind): removed fs-ok") {
		t.Errorf("serve's log does not say the delete of fs-ok:\n%s", out)
	}

	h.runDelete()
	out = h.a.opt.Out.(interface{ String() string }).String()
	if n := strings.Count(out, "kind keepkind has no session delete"); n != 1 {
		t.Errorf("the kind with no delete said %d times over two passes, want once:\n%s", n, out)
	}
	h.a.mu.Lock()
	cur, ok := h.proj().session("pj-advisor")
	h.a.mu.Unlock()
	if !ok || cur.ID != "fs-keep2" {
		t.Errorf("keepkind's session %+v %v, want it current, not deleted", cur, ok)
	}
	if deleteCalls("fs-bad") != 1 {
		t.Errorf("the failed delete ran %d times over two passes, want once", deleteCalls("fs-bad"))
	}
}

// A crash between a delete's kind call and its result leaves the intent pending: the restarted serve's replay skips
// the session from the intent on, and its first pass runs that delete again (the kind finds it gone: a success),
// whatever the state says now, and writes the one result; a later pass runs nothing more.
func TestSessionDeleteReplayFinishes(t *testing.T) {
	t.Parallel()
	h := deleteRig(t)
	s := store.Session{Agent: "pj-int", Kind: delKind, ID: "cr-1", Started: 10}
	h.recordSession(s)
	p := h.proj()
	h.a.mu.Lock()
	r, _, _, err := p.log.Begin(event.Intent{Key: event.Key{Task: store.SessionTask, Step: store.DeleteStep("pj-int", "cr-1")},
		Class: event.ClassDelete, Data: s}, h.clock.now())
	h.a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// the crash: serve's process ends with the intent written, the kind run, no result
	p.log.Close()
	h.a.closeLog()
	h.a = newTestApp(Options{Root: h.root, Now: func() time.Time { return h.clock.now() }, Env: func(string) string { return "" },
		Loop: func(root string) (*Loop, error) { return withCfg(root, &Loop{}), nil }}, h.panes, h.lanes)
	h.a.opt.Out = &strings.Builder{}
	h.panesNow(runningPane("w1:int", "pj-int", h.root)) // a new integrator runs: the state would keep a live session
	p = h.proj()
	h.a.mu.Lock()
	_, cur := p.session("pj-int")
	open := p.log.Open(r.Key())
	h.a.mu.Unlock()
	if cur || !open {
		t.Fatalf("precondition after the replay: current session %v (want none), intent pending %v (want true)", cur, open)
	}
	h.runDelete()
	if n := deleteCalls("cr-1"); n != 1 {
		t.Errorf("the replay's delete ran %d times, want once", n)
	}
	h.a.mu.Lock()
	done := p.log.Done(r.Key())
	h.a.mu.Unlock()
	if !done {
		t.Error("no result after the replay's pass")
	}
	h.runDelete()
	if n := deleteCalls("cr-1"); n != 1 {
		t.Errorf("a later pass ran the delete again (%d calls)", n)
	}
	results := 0
	for _, rec := range h.records() {
		if rec.Key() == r.Key() && rec.Kind == event.KindResult {
			results++
			var d store.Deleted
			if json.Unmarshal(rec.Data, &d); d.Warning != "" {
				t.Errorf("the replayed delete's result %+v, want no failure", d)
			}
		}
	}
	if results != 1 {
		t.Errorf("%d results of the delete, want one", results)
	}
}

// Serve's status carries the rule's to-delete count (obor stop waits on it): a stopped role agent's session counts,
// the stopped lead's does not; once the rule ran, none is left.
func TestStatusSessionsToDelete(t *testing.T) {
	t.Parallel()
	h := deleteRig(t)
	h.recordSession(store.Session{Agent: "pj-int", ID: "int-st", Started: 10})
	h.recordSession(store.Session{Agent: "pj-lead", ID: "lead-st", Started: 10})
	h.snap.Panes = []port.Pane{shellPane("w1:lead", "pj-lead", h.root), shellPane("w1:int", "pj-int", h.root)}
	h.connect()
	count := func() int {
		st := h.a.Status()
		if st.Project == nil {
			t.Fatal("no project in the status")
		}
		return st.Project.SessionsToDelete
	}
	if n := count(); n != 1 {
		t.Fatalf("status counts %d sessions to delete, want 1 (the integrator's, not the lead's)", n)
	}
	if got := h.runDelete(); !slices.Equal(got, []string{"pj-int int-st"}) {
		t.Fatalf("deleted %q, want the integrator's session", got)
	}
	if n := count(); n != 0 {
		t.Errorf("status counts %d sessions to delete after the rule ran, want 0", n)
	}
}

// The rule pass runs session.delete while obor stop's pause is in force (a pause gates dispatches, not the rules):
// a stopped role agent's session is deleted through the pass itself.
func TestSessionDeleteRunsUnderStopPause(t *testing.T) {
	t.Parallel()
	h := deleteRig(t)
	p := h.proj()
	if !h.a.record(p, event.Record{Task: event.PauseTask, Step: event.StepPaused, Kind: event.KindFact},
		event.Pause{Why: wire.StopPause}) {
		t.Fatal("the pause fact did not record")
	}
	h.recordSession(store.Session{Agent: "pj-advisor", ID: "adv-pause", Started: 10})
	h.panesNow(shellPane("w1:adv", "pj-advisor", h.root))
	h.a.mu.Lock()
	held := p.paused(h.a.opt.Now())
	h.a.mu.Unlock()
	if held == nil || held.Why != wire.StopPause {
		t.Fatalf("precondition: pause in force %+v, want obor stop's", held)
	}
	h.a.rulePass(context.Background(), []rule{{name: ruleSessionDelete, when: sessionDeleteRule}}, withCfg(h.root, &Loop{}))
	h.a.mu.Lock()
	deleted := p.folded.sessions.Deleted("pj-advisor", "adv-pause")
	h.a.mu.Unlock()
	if !deleted || deleteCalls("adv-pause") != 1 {
		t.Errorf("under the pause: deleted %v, delkind asked %d times; want the session deleted once", deleted,
			deleteCalls("adv-pause"))
	}
}

// The watchdog's transcript reads skip a deleted session: a pane whose agent's current session obor deleted is read
// from the pane's own transcript and kind, never the deleted session's.
func TestSessionPaneSkipsDeleted(t *testing.T) {
	t.Parallel()
	h := deleteRig(t)
	h.recordSession(store.Session{Agent: "pj-int", Kind: "codex", ID: "wd-1", Transcript: "/t/wd-1.jsonl", Started: 10})
	pane := runningPane("w1:int", "pj-int", h.root)
	pane.Transcript = "/t/pane.jsonl"
	h.panesNow(pane)
	p := h.proj()
	read := func() (string, string) {
		h.a.mu.Lock()
		defer h.a.mu.Unlock()
		got, kind := p.sessionPane(h.a.obs["w1:int"].pane)
		return got.Transcript, kind
	}
	if tr, kind := read(); tr != "/t/wd-1.jsonl" || kind != "codex" {
		t.Fatalf("precondition: the recorded session's transcript %q (%s), want /t/wd-1.jsonl (codex)", tr, kind)
	}
	if !h.a.record(p, event.Record{Task: store.SessionTask, Step: store.DeleteStep("pj-int", "wd-1"), Kind: event.KindIntent},
		store.Session{Agent: "pj-int", Kind: "codex", ID: "wd-1"}) {
		t.Fatal("the delete's intent refused")
	}
	if tr, kind := read(); tr != "/t/pane.jsonl" || kind != "claude" {
		t.Errorf("after the delete: transcript %q (%s), want the pane's /t/pane.jsonl (claude)", tr, kind)
	}
}
