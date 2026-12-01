package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// liveRecord is Options.Inboxed as cmd/obor wires it: the project's record for the agent's slot, live.
func liveRecord(t *testing.T, root string) func(string) (string, bool) {
	t.Helper()
	return func(agent string) (string, bool) {
		cfg, err := config.Load(root)
		if err != nil {
			return "", false
		}
		return project.InboxLive(cfg, agent)
	}
}

// socketFile makes a path that exists and names a socket (project.Inbox.Live stats it): a session whose socket is there.
func socketFile(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// An inbox registration records a lost record for the session serve holds (the same fact a SessionStart writes), and
// an identical one writes nothing. A refused record stays refused when the identical record is registered again: the
// lead's lead_lines call still hands the held lines (its hooks are the fallback). A changed record is live again and
// the delivery pass posts the next line; a fresh session's SessionStart (Began) clears a refusal of an identical
// record. A role agent's registration records its lane's slot with its own session.
func TestInboxRegistration(t *testing.T) {
	t.Parallel()
	now := time.Now()
	root := lineRoot(t)
	// One lane: a worker's registration records its lane's slot (project.InboxSlot) as a lane agent's does.
	if err := os.WriteFile(filepath.Join(root, ".obor", "config.json"), []byte(
		`{"version":2,"project":{"name":"proj","agent_prefix":"pj"},"lanes":{"count":1},`+
			`"agents":{"roles":{"integrator":"","reviewer":""}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a, p := lineApp(t, root, &now)
	a.opt.Inboxed = liveRecord(t, p.root)
	if _, err := a.sessionCall(*wire.SessionRequest(p.root, store.Session{Agent: "pj-lead", Kind: "claude", ID: "s1",
		Pane: "w:lead", Source: "SessionStart hook"})); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := project.ReadInbox(cfg, "lead"); err == nil {
		t.Fatal("precondition: pj-lead has an inbox record")
	}
	ms := ServeMem(t, a)
	register := func(id, agent string, in project.Inbox, session string, began bool) string {
		t.Helper()
		reply, err := ms.Call(t, &wire.InboxReq{Envelope: wire.Envelope{Root: p.root, Agent: agent, CallID: id},
			Session: session, Record: in, Began: began})
		if err != nil {
			t.Fatalf("inbox %s: %v", id, err)
		}
		return reply
	}
	queue := func(id, text string) {
		t.Helper()
		if _, err := a.sendCall(wire.SendReq{Envelope: wire.Envelope{Root: p.root, CallID: id, Role: "lead"},
			From: "other", Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	record := func() project.Inbox {
		t.Helper()
		in, err := project.ReadInbox(cfg, "lead")
		if err != nil {
			t.Fatalf("no inbox record of the lead: %v", err)
		}
		return in
	}

	// A lost record heals: recorded for the session serve holds.
	sock := socketFile(t, t.TempDir(), "lead.sock")
	if r := register("i1", "pj-lead", project.Inbox{Socket: sock}, "", false); r != "RECORDED lead" {
		t.Errorf("a lost record's registration replied %q, want RECORDED lead", r)
	}
	if in := record(); in.Socket != sock || in.Session != "s1" {
		t.Errorf("record %+v; want the socket and the session serve holds (s1)", in)
	}
	before, err := os.Stat(project.InboxFile(p.root, "lead"))
	if err != nil {
		t.Fatal(err)
	}
	if r := register("i2", "pj-lead", project.Inbox{Socket: sock}, "", false); r != "UNCHANGED lead" {
		t.Errorf("an identical registration replied %q, want UNCHANGED lead", r)
	}
	if after, err := os.Stat(project.InboxFile(p.root, "lead")); err != nil || !os.SameFile(before, after) {
		t.Errorf("an identical registration rewrote the record (%v)", err)
	}

	// The dial refused (its socket file still there): an identical registration keeps the mark, and the lead's hook
	// takes the held line.
	if err := project.RefuseInbox(cfg, "lead", record(), "connection refused"); err != nil {
		t.Fatal(err)
	}
	queue("q1", "hello")
	if r := register("i3", "pj-lead", project.Inbox{Socket: sock}, "s1", false); r != "UNCHANGED lead" {
		t.Errorf("an identical registration of a refused record replied %q, want UNCHANGED lead", r)
	}
	if in := record(); in.Refused != "connection refused" {
		t.Errorf("record %+v after an identical registration; want its refused mark kept", in)
	}
	if mode, _ := a.leadLines(p); mode != agents.LinesHooks {
		t.Fatalf("leadLines with a refused record = %q; want its hooks", mode)
	}
	lines, err := ms.Call(t, &wire.LeadLinesReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-lead", Role: "lead",
		CallID: "h1"}})
	if err != nil || !strings.Contains(lines, "hello") || len(p.out.Queued()) != 0 {
		t.Errorf("lead_lines = %q, %v (%d queued); want the held line handed", lines, err, len(p.out.Queued()))
	}

	// A changed record (a new token) is live again: the next line is posted.
	if r := register("i4", "pj-lead", project.Inbox{Socket: sock, Token: "t2"}, "s1", false); r != "RECORDED lead" {
		t.Errorf("a changed registration replied %q, want RECORDED lead", r)
	}
	if in := record(); in.Refused != "" || in.Token != "t2" {
		t.Errorf("record %+v after a changed registration; want the new one, not refused", in)
	}
	if mode, _ := a.leadLines(p); mode != agents.LinesInbox {
		t.Errorf("leadLines after a changed record = %q; want its inbox", mode)
	}
	queue("q2", "again")
	posts := &inboxSpy{}
	a.deliver(context.Background(), p, withAppCfg(a, &Loop{Prompter: &FakeAgents{}, Inbox: posts}))
	if len(posts.calls) != 1 || !strings.Contains(posts.calls[0], "again") || len(p.out.Queued()) != 0 {
		t.Errorf("posted %q, %d queued; want the next line posted once", posts.calls, len(p.out.Queued()))
	}

	// A fresh session's SessionStart registers the identical record: the refusal is cleared.
	if err := project.RefuseInbox(cfg, "lead", record(), "connection refused"); err != nil {
		t.Fatal(err)
	}
	if r := register("i5", "pj-lead", project.Inbox{Socket: sock, Token: "t2"}, "s1", true); r != "RECORDED lead" {
		t.Errorf("a SessionStart registration of a refused record replied %q, want RECORDED lead", r)
	}
	if in := record(); in.Refused != "" {
		t.Errorf("record %+v after a SessionStart registration; want the refusal cleared", in)
	}

	// A role agent's registration records its lane's slot, for its own session (serve holds none).
	workerSock := socketFile(t, t.TempDir(), "worker.sock")
	if r := register("w1", "pj-l-01", project.Inbox{Socket: workerSock}, "w1", false); r != "RECORDED L-01" {
		t.Errorf("the worker's registration replied %q, want RECORDED L-01", r)
	}
	if in, err := project.ReadInbox(cfg, "L-01"); err != nil || in.Socket != workerSock || in.Session != "w1" {
		t.Errorf("worker record %+v, %v; want its socket and the request's session", in, err)
	}

	// Refused: an agent the config gives no slot, a record with no socket.
	if _, err := ms.Call(t, &wire.InboxReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-nobody", CallID: "n1"},
		Record: project.Inbox{Socket: sock}}); err == nil || !strings.Contains(err.Error(), "pj-nobody holds no slot") {
		t.Errorf("an agent with no slot: %v; want the refusal naming it", err)
	}
	if _, err := ms.Call(t, &wire.InboxReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-lead", CallID: "n2"}}); err == nil ||
		!strings.Contains(err.Error(), "names no socket") {
		t.Errorf("a record with no socket: %v; want the refusal", err)
	}
}

// A prompt or stop hook's registration never takes a live inbox record from another session of its agent: the late
// hook of an older session (an OpenCode lead with two root sessions) leaves the record of the session that holds the
// agent's lines, and the reply says why. A SessionStart's registration takes it, a dead or refused record is replaced
// as any other, and a registration of the record's own session is recorded or unchanged as before.
func TestInboxRegistrationKeepsAnotherLiveSessionsRecord(t *testing.T) {
	t.Parallel()
	now := time.Now()
	a, p := lineApp(t, lineRoot(t), &now)
	ms := ServeMem(t, a)
	cfg, err := config.Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	sockA := socketFile(t, t.TempDir(), "a.sock")
	sockB := socketFile(t, t.TempDir(), "b.sock")
	dead := filepath.Join(t.TempDir(), "gone.sock") // no file: its session ended
	old := func(in project.Inbox) {
		t.Helper()
		if err := project.WriteInbox(cfg, "lead", in); err != nil {
			t.Fatal(err)
		}
	}
	record := func() project.Inbox {
		t.Helper()
		in, err := project.ReadInbox(cfg, "lead")
		if err != nil {
			t.Fatalf("no inbox record of the lead: %v", err)
		}
		return in
	}
	register := func(id string, in project.Inbox, session string, began bool) string {
		t.Helper()
		reply, err := ms.Call(t, &wire.InboxReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-lead", CallID: id},
			Session: session, Record: in, Began: began})
		if err != nil {
			t.Fatalf("inbox %s: %v", id, err)
		}
		return reply
	}
	rows := []struct {
		name, reply string
		old, in     project.Inbox
		session     string
		began       bool
		want        project.Inbox
	}{
		{"a SessionStart of session B takes a live record of session A's",
			"RECORDED lead", project.Inbox{Socket: sockA, Session: "A"}, project.Inbox{Socket: sockB}, "B", true,
			project.Inbox{Socket: sockB, Session: "B"}},
		{"a prompt of session B keeps a live record of session A's",
			"KEPT lead: live session A", project.Inbox{Socket: sockA, Session: "A"}, project.Inbox{Socket: sockB}, "B",
			false, project.Inbox{Socket: sockA, Session: "A"}},
		{"a stop of session B keeps a live record of session A's",
			"KEPT lead: live session A", project.Inbox{Socket: sockA, Session: "A", Token: "tA"},
			project.Inbox{Socket: sockB, Token: "tB"}, "B", false, project.Inbox{Socket: sockA, Session: "A", Token: "tA"}},
		{"a prompt of session B replaces a dead record of session A's",
			"RECORDED lead", project.Inbox{Socket: dead, Session: "A"}, project.Inbox{Socket: sockB}, "B", false,
			project.Inbox{Socket: sockB, Session: "B"}},
		{"a stop of session B replaces a refused record of session A's",
			"RECORDED lead", project.Inbox{Socket: sockA, Session: "A", Refused: "connection refused"},
			project.Inbox{Socket: sockB}, "B", false, project.Inbox{Socket: sockB, Session: "B"}},
		{"a changed record of the session it names is recorded as before",
			"RECORDED lead", project.Inbox{Socket: sockA, Session: "A"}, project.Inbox{Socket: sockA, Token: "t2"}, "A",
			false, project.Inbox{Socket: sockA, Session: "A", Token: "t2"}},
		{"an identical record of the session it names is unchanged as before",
			"UNCHANGED lead", project.Inbox{Socket: sockA, Session: "A"}, project.Inbox{Socket: sockA, Session: "A"}, "A",
			false, project.Inbox{Socket: sockA, Session: "A"}},
	}
	for i, c := range rows {
		old(c.old)
		reply := register(fmt.Sprintf("r%d", i), c.in, c.session, c.began)
		if reply != c.reply {
			t.Errorf("%s: replied %q, want %q", c.name, reply, c.reply)
		}
		if in := record(); in != c.want {
			t.Errorf("%s: record %+v, want %+v", c.name, in, c.want)
		}
	}
}
