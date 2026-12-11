package sessions

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
	agykind "obor/kinds/agy/kind"
	clkind "obor/kinds/claude/kind"
	cxkind "obor/kinds/codex/kind"
	ockind "obor/kinds/opencode/kind"
	pikind "obor/kinds/pi/kind"
)

// testListers are the kit kinds' session listings, as cmd/obor names them.
var testListers = map[string]agents.SessionLister{
	agykind.Name: agykind.ListSessions,
	clkind.Name:  clkind.ListSessions,
	cxkind.Name:  cxkind.ListSessions,
	ockind.Name:  ockind.ListSessions,
	pikind.Name:  pikind.ListSessions,
}

func TestMain(m *testing.M) { testkit.Main(m) }

// fakeHome points every session store at empty temp dirs and OBOR_STATE_HOME at one of them: a test never reads or
// writes the developer's stores.
func fakeHome(t *testing.T) (home, tmp string) {
	t.Helper()
	home, tmp = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, ".pi", "agent"))
	t.Setenv("OBOR_STATE_HOME", filepath.Join(home, "state"))
	return home, tmp
}

// runPrune is Run as the tests call it: discovery reads the fixture's probe root (under fakeHome's TMPDIR), never
// the machine's probe roots — a leftover probe in /tmp or /Users/Shared is no fixture's session.
func runPrune(t *testing.T, opt Options) error {
	t.Helper()
	if opt.Probes == nil {
		opt.Probes = []string{filepath.Join(os.Getenv("TMPDIR"), "obc-claude-1")}
	}
	return Run(project.OSEnv, opt)
}

// write puts data at path, making its dirs.
func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// testClaudeDir is Claude's project dir name for cwd (the kind's encoding, kept here so the test builds a store the
// way Claude does).
func testClaudeDir(cwd string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '-'
	}, cwd)
}

// claudeSession writes a Claude transcript for id in cwd's project dir, plus its tool result.
func claudeSession(t *testing.T, home, cwd, id, body string) string {
	t.Helper()
	file := filepath.Join(home, ".claude", "projects", testClaudeDir(cwd), id+".jsonl")
	write(t, file, body)
	write(t, filepath.Join(filepath.Dir(file), id, "tool.txt"), "tool")
	return file
}

// codexRow is one fake state database thread.
type codexRow struct {
	ID, Cwd, Source, Rollout string
}

// codexSession writes Codex's state and history databases in home/.codex.
func codexSession(t *testing.T, home string, rows []codexRow, items map[string]string) {
	t.Helper()
	codexSessionAt(t, filepath.Join(home, ".codex"), rows, items)
}

// codexSessionAt writes Codex's state and history databases in dir.
func codexSessionAt(t *testing.T, dir string, rows []codexRow, items map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE threads (id TEXT, cwd TEXT, source TEXT, rollout_path TEXT)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO threads VALUES (?, ?, ?, ?)`, r.ID, r.Cwd, r.Source, r.Rollout); err != nil {
			t.Fatal(err)
		}
	}
	hist, err := sql.Open("sqlite", filepath.Join(dir, "thread_history_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Close()
	if _, err := hist.Exec(`CREATE TABLE thread_items (thread_id TEXT, item_json TEXT)`); err != nil {
		t.Fatal(err)
	}
	for id, item := range items {
		if _, err := hist.Exec(`INSERT INTO thread_items VALUES (?, ?)`, id, item); err != nil {
			t.Fatal(err)
		}
	}
}

// opencodeSession writes OpenCode's database in home/xdg/opencode.
func opencodeSession(t *testing.T, home string, rows map[string]string, messages map[string]string) {
	t.Helper()
	opencodeSessionAt(t, filepath.Join(home, "xdg", "opencode"), rows, messages)
}

// opencodeSessionAt writes OpenCode's database in dir.
func opencodeSessionAt(t *testing.T, dir string, rows map[string]string, messages map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		`CREATE TABLE session_v2 (id TEXT, directory TEXT)`,
		`CREATE TABLE session_message (session_id TEXT, data TEXT)`,
		`CREATE TABLE part (session_id TEXT, data TEXT)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for id, dir := range rows {
		if _, err := db.Exec(`INSERT INTO session_v2 VALUES (?, ?)`, id, dir); err != nil {
			t.Fatal(err)
		}
	}
	for id, data := range messages {
		if _, err := db.Exec(`INSERT INTO session_message VALUES (?, ?)`, id, data); err != nil {
			t.Fatal(err)
		}
	}
}

// agySession writes agy's summaries row and its conversation db + brain dir.
func agySession(t *testing.T, home, id, cwd string) {
	t.Helper()
	base := filepath.Join(home, ".gemini", "antigravity-cli")
	write(t, filepath.Join(base, "conversations", id+".db"), "conv")
	write(t, filepath.Join(base, "brain", id, "transcript.jsonl"), "brain")
	dir := base
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(base, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (conversation_id TEXT, workspace_uris TEXT)`); err != nil {
		t.Fatal(err)
	}
	uris, _ := json.Marshal([]string{"file://" + cwd})
	if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?, ?)`, id, string(uris)); err != nil {
		t.Fatal(err)
	}
}

// piSession writes a pi session file in its default agent dir.
func piSession(t *testing.T, home, cwd, id, body string) string {
	t.Helper()
	dir := filepath.Join(home, ".pi", "agent", "sessions", "--"+strings.ReplaceAll(cwd, "/", "-")+"--")
	file := filepath.Join(dir, "2026-01-01T00-00-00_"+id+".jsonl")
	write(t, file, fmt.Sprintf(`{"type":"session","id":%q,"cwd":%q}`+"\n", id, cwd)+body)
	return file
}

func TestDiscoverReadsEachKind(t *testing.T) {
	home, tmp := fakeHome(t)
	probe := filepath.Join(tmp, "obc-claude-1", "proj")
	table := []struct {
		kind, id, cwd string
	}{
		{"claude", "p1", probe},
		{"codex", "c1", "/work/proj-wt/L-01"},
		{"opencode", "o1", "/work/proj-wt/L-02"},
		{"agy", "a1", "/work/proj-wt/L-03"},
		{"pi", "s1", "/work/proj-wt/L-04"},
	}
	claudeSession(t, home, probe, "p1", "claude-body")
	guardian := "019c0000-0000-7000-8000-000000000001"
	codexSession(t, home, []codexRow{
		{"c1", table[1].cwd, "cli", ""},
		{guardian, "/work/proj-wt/L-09", `{"subagent":{"other":"guardian"}}`, ""},
	}, map[string]string{"c1": "codex-history"})
	opencodeSession(t, home, map[string]string{"o1": table[2].cwd}, map[string]string{"o1": "opencode-messages"})
	agySession(t, home, "a1", table[3].cwd)
	piSession(t, home, table[4].cwd, "s1", "pi-body")

	found, warns := Discover(project.OSEnv, nil, []string{tmp}, testListers)
	if len(warns) != 0 {
		t.Fatalf("warnings = %v", warns)
	}
	byID := map[string]Found{}
	for _, f := range found {
		byID[f.ID] = f
	}
	for _, c := range table {
		f, ok := byID[c.id]
		if !ok {
			t.Errorf("%s %s: not discovered", c.kind, c.id)
			continue
		}
		if f.Kind != c.kind {
			t.Errorf("%s: kind %q, want %s", c.id, f.Kind, c.kind)
		}
		if c.kind == "claude" {
			// Claude encodes a cwd, so a probe's exact path is not recoverable: the flag is what the plan reads.
			if !f.Probe {
				t.Errorf("claude %s: cwd under %s is no probe", c.id, tmp)
			}
		} else if agents.CleanPath(f.Cwd) != agents.CleanPath(c.cwd) {
			t.Errorf("%s: cwd %q, want %s", c.id, f.Cwd, c.cwd)
		}
		if f.Bytes == 0 {
			t.Errorf("%s %s: bytes 0, want its store's size", c.kind, c.id)
		}
	}
	if _, ok := byID[guardian]; ok {
		t.Error("a Codex guardian thread was discovered: it is not obor's")
	}
	if want := int64(len("claude-body") + len("tool")); byID["p1"].Bytes != want {
		t.Errorf("claude bytes = %d, want the transcript and its tool result (%d)", byID["p1"].Bytes, want)
	}
	if want := int64(len("codex-history")); byID["c1"].Bytes != want {
		t.Errorf("codex bytes = %d, want its history payload (%d)", byID["c1"].Bytes, want)
	}
	if want := int64(len("opencode-messages")); byID["o1"].Bytes != want {
		t.Errorf("opencode bytes = %d, want its message payload (%d)", byID["o1"].Bytes, want)
	}
	if want := int64(len("conv") + len("brain")); byID["a1"].Bytes != want {
		t.Errorf("agy bytes = %d, want its conversation db and brain (%d)", byID["a1"].Bytes, want)
	}
}

// testProject is one test project: a root, its lanes dir and its recorded sessions (deleted included, as
// loadProjects reads them). Its config has four lanes, so L-07 is a lane beyond the count.
func testProject(t *testing.T, name, root, lanes string) Project {
	t.Helper()
	cfg := &config.Config{Root: root, Data: config.Data{Lanes: config.Lanes{Count: 4}}}
	return Project{Name: name, Root: root, LanesDir: lanes, FactsKnown: true, LiveKnown: true, cfg: cfg,
		Facts: []store.Session{
			{Agent: name + "-l-01", Kind: "claude", ID: "work-recorded", Task: "T-done"},
			{Agent: name + "-int", Kind: "claude", ID: "role-recorded", Task: "T-done"},
			{Agent: name + "-lead", Kind: "claude", ID: "lead-recorded"},
			{Agent: name + "-l-02", Kind: "claude", ID: "recorded-deleted", Task: "T-done"},
		},
	}
}

func TestPlanClassesAndNeverRows(t *testing.T) {
	p := testProject(t, "pj", "/pj", "/pj-wt")
	p.Live = []Live{{Agent: "pj-l-02", Session: "work-live"}}
	found := []Found{
		{Kind: "claude", ID: "probe", Probe: true},
		{Kind: "claude", ID: "work-none", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "beyond-count", Cwd: "/pj-wt/L-07"},
		{Kind: "claude", ID: "stranger", Cwd: "/pj-wt/my-feature"},
		{Kind: "claude", ID: "work-recorded", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "role-recorded", Cwd: "/pj"},
		{Kind: "claude", ID: "lead-recorded", Cwd: "/pj"},
		{Kind: "claude", ID: "recorded-deleted", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "work-live", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "owner", Cwd: "/pj"},
	}
	plan := PlanSessions(found, []Project{p})
	got := map[string]Class{}
	for _, it := range plan.Sessions() {
		got[it.ID] = it.Class
	}
	want := map[string]Class{
		"probe":        ClassProbe,
		"work-none":    ClassWorktree,
		"beyond-count": ClassWorktree, // L-07 with lanes.count 4: a lane beyond the count is obor's own
	}
	for id, class := range want {
		if got[id] != class {
			t.Errorf("%s: class %v, want %v", id, got[id], class)
		}
	}
	// Recorded (deleted included), live, the owner's root session and a session in a directory that is not an
	// obor worktree are never planned; the last is counted as kept not-obor's, once, in its directory.
	for _, id := range []string{"work-recorded", "role-recorded", "lead-recorded", "recorded-deleted", "work-live", "owner", "stranger"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s: planned (class %v), want kept", id, got[id])
		}
	}
	if len(plan.KeptNotOwn) != 1 || plan.KeptNotOwn[0] != (KeptDir{Project: "pj", Dir: "my-feature", Count: 1}) {
		t.Errorf("KeptNotOwn = %+v, want pj/my-feature ×1 (the stranger session alone)", plan.KeptNotOwn)
	}

	// A project whose terminal or store could not be read is kept, except its probe leftovers, which need neither.
	p.LiveKnown = false
	if plan := PlanSessions(found, []Project{p}); plan.Count() != 1 || plan.Sessions()[0].ID != "probe" {
		t.Errorf("live unknown: plan %+v, want the probe leftover alone", plan.Sessions())
	}
	p.LiveKnown = true
	p.FactsKnown = false
	if plan := PlanSessions(found, []Project{p}); plan.Count() != 1 || plan.Sessions()[0].ID != "probe" {
		t.Errorf("store unknown: plan %+v, want the probe leftover alone", plan.Sessions())
	}
}

// A recorded role session is serve's whatever work is open for its agent: the reviewer's session (its fact's
// task empty, as a role's is) is not a candidate, at the root or in a worktree. An unrecorded worktree session
// beside it is planned, so the plan is not empty by accident.
func TestReviewRoleOpenWork(t *testing.T) {
	cfg := &config.Config{Root: "/pj", Data: config.Data{Lanes: config.Lanes{Count: 4}}}
	p := Project{Name: "pj", Root: "/pj", LanesDir: "/pj-wt", FactsKnown: true, LiveKnown: true, cfg: cfg,
		Facts: []store.Session{
			{Agent: "pj-rev", Kind: "codex", ID: "rev-root"},
			{Agent: "pj-rev", Kind: "codex", ID: "rev-wt"},
		}}
	found := []Found{
		{Kind: "codex", ID: "rev-root", Cwd: "/pj"},
		{Kind: "codex", ID: "rev-wt", Cwd: "/pj-wt/L-01"},
		{Kind: "codex", ID: "free-wt", Cwd: "/pj-wt/L-01"},
	}
	plan := PlanSessions(found, []Project{p})
	if plan.Count() != 1 || plan.Sessions()[0].ID != "free-wt" || plan.Sessions()[0].Class != ClassWorktree {
		t.Errorf("plan %+v, want the unrecorded free-wt alone (the reviewer's recorded sessions are serve's)", plan.Sessions())
	}
}

func TestSize(t *testing.T) {
	for _, c := range []struct {
		n    int64
		want string
	}{{0, "0 B"}, {999, "999 B"}, {1000, "1.0 KB"}, {1500000, "1.5 MB"}, {2500000000, "2.5 GB"}} {
		if got := Size(c.n); got != c.want {
			t.Errorf("Size(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

func TestProbeSessionsUnderRoot(t *testing.T) {
	root := "/tmp/obd-dialog-1"
	found := []Found{
		{Kind: "codex", ID: "c1", Cwd: root + "/proj"},
		{Kind: "pi", ID: "p1", Cwd: "/elsewhere", Transcript: root + "/sessions/a.jsonl"},
		{Kind: "claude", ID: "cl1", Cwd: root + "/proj", Transcript: "/home/.claude/projects/" + testClaudeDir(root+"/proj") + "/cl1.jsonl"},
		{Kind: "codex", ID: "c2", Cwd: "/Users/u/work"},
		{Kind: "codex", ID: "c3", Cwd: "/tmp/obd-dialog-1-evil/x"},
	}
	got := ProbeSessions(found, root)
	var ids []string
	for _, f := range got {
		ids = append(ids, f.ID)
	}
	if strings.Join(ids, ",") != "c1,p1,cl1" {
		t.Errorf("ProbeSessions = %v, want c1,p1,cl1 (the root's own and a prefixed sibling are outside)", ids)
	}
}

// projectRoot makes a test project: its config, .obor dir and lanes dir, registered for obor projects.
func projectRoot(t *testing.T, name string) (root, lanes string) {
	t.Helper()
	base := t.TempDir()
	root, lanes = filepath.Join(base, name), filepath.Join(base, name+"-wt")
	if err := os.MkdirAll(filepath.Join(root, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(lanes, 0o755); err != nil {
		t.Fatal(err)
	}
	// The config's lanes dir is symlink-resolved; a session written under the unresolved lanes would not decode
	// back to it (Claude encodes the cwd it is given), so hand tests the resolved form.
	lanes = agents.CleanPath(lanes)
	cfg := `{"version":2,"project":{"name":"` + name + `","agent_prefix":"pj"},"lanes":{"dir":"../` + name + `-wt","count":2}}`
	write(t, filepath.Join(root, ".obor", "config.json"), cfg)
	if _, err := project.Register(root, project.OSEnv); err != nil {
		t.Fatal(err)
	}
	return root, lanes
}

// projectStore writes facts into root's store.
func projectStore(t *testing.T, root string, facts []store.Session) {
	t.Helper()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, s := range facts {
		data, _ := json.Marshal(s)
		if _, err := db.Exec(`INSERT INTO events (seq, ts, task, attempt, step, kind, class, data) VALUES
			(?, '2026-12-09T00:00:00Z', ?, 0, ?, 'fact', 'F', ?)`, i+1, store.SessionTask, store.StepSession, data); err != nil {
			t.Fatal(err)
		}
	}
}

// projectDelete writes s's delete intent into root's store at seq (as serve writes it: from the intent on, the
// session is deleted for every reader, its fact stays recorded).
func projectDelete(t *testing.T, root string, s store.Session, seq int) {
	t.Helper()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	data, _ := json.Marshal(s)
	if _, err := db.Exec(`INSERT INTO events (seq, ts, task, attempt, step, kind, class, data) VALUES
		(?, '2026-12-09T00:00:00Z', ?, 0, ?, 'intent', 'D', ?)`, seq, store.SessionTask, store.DeleteStep(s.Agent, s.ID), data); err != nil {
		t.Fatal(err)
	}
}

// stubCLI writes an executable that logs its argv (one line) and exits with code.
func stubCLI(t *testing.T, dir, name, log string, code int) {
	t.Helper()
	body := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"%s $*\" >> '%s'\nexit %d\n", name, log, code)
	write(t, filepath.Join(dir, name), body)
	if err := os.Chmod(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRunDryRunCountsAndDeletesNothing(t *testing.T) {
	home, tmp := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	probe := filepath.Join(tmp, "obc-claude-1", "proj")
	if err := os.MkdirAll(probe, 0o755); err != nil {
		t.Fatal(err)
	}

	// Recorded: an integrator's root session and a lane worker's session — serve's, never prune's.
	roleFile := claudeSession(t, home, root, "role-1", "role-body")
	workFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-1", "work-body")
	// Unrecorded worktree session: planned.
	noneFile := claudeSession(t, home, filepath.Join(lanes, "L-02"), "work-none", "none-body")
	// Never: the lead's recorded session, an open task's recorded session, and the owner's root session.
	leadFile := claudeSession(t, home, root, "lead-1", "lead-body")
	openFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-open", "open-body")
	ownerFile := claudeSession(t, home, root, "owner-1", "owner-body")
	// Probe leftovers: planned.
	probeFile := claudeSession(t, home, probe, "probe-1", "probe-body")
	// A person's own worktree kept under the lanes dir: its unrecorded session is kept, never planned.
	if err := os.MkdirAll(filepath.Join(lanes, "my-feature"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Codex: a lane worker's recorded thread, a guardian, the owner's root thread, and an unrecorded thread in
	// the person's my-feature worktree.
	codexSession(t, home, []codexRow{
		{"cx-work", filepath.Join(lanes, "L-01"), "cli", ""},
		{"cx-guard", filepath.Join(lanes, "L-01"), `{"subagent":{"other":"guardian"}}`, ""},
		{"cx-owner", root, "cli", ""},
		{"cx-stranger", filepath.Join(lanes, "my-feature"), "cli", ""},
	}, map[string]string{"cx-work": "cx-work-history"})
	// agy probe leftover, deleted by the agy CLI (a stub).
	agySession(t, home, "agy-probe", probe)
	// pi probe leftover in its default dir.
	piFile := piSession(t, home, probe, "pi-probe", "pi-body")

	projectStore(t, root, []store.Session{
		{Agent: "pj-int", Kind: "claude", ID: "role-1", Transcript: roleFile, Task: "T-1"},
		{Agent: "pj-l-01", Kind: "claude", ID: "work-1", Transcript: workFile, Task: "T-1"},
		{Agent: "pj-l-01", Kind: "claude", ID: "work-open", Transcript: openFile, Task: "T-2"},
		{Agent: "pj-lead", Kind: "claude", ID: "lead-1", Transcript: leadFile},
		{Agent: "pj-l-01", Kind: "codex", ID: "cx-work", Task: "T-1"},
		{Agent: "pj-gone", Kind: "claude", ID: "gone-1"}, // an agent the config no longer names: serve never deletes it
	})

	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "calls.log")
	for _, name := range []string{"codex", "opencode", "agy"} {
		stubCLI(t, bin, name, log, 0)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	live := func(*config.Config) ([]Live, error) { return nil, nil } // no panes: everything stopped
	var out strings.Builder
	if err := runPrune(t, Options{Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	for _, want := range []string{"probe leftovers:", "worktree sessions:",
		"    L-02: 1 sessions", // the planned worktree directory, under its per-kind line
		"proj: 1 sessions kept in my-feature: not an obor worktree",
		"proj: 4 recorded sessions: serve deletes these itself",
		"proj: 2 recorded sessions kept: the lead's, and sessions of agents the config no longer names",
		"proj claude", "dry run: nothing deleted; 4 sessions,", "in 2 classes", "VACUUM"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "\nsession facts:\n") {
		t.Errorf("report has the removed class:\n%s", report)
	}
	for _, file := range []string{probeFile, workFile, noneFile, roleFile, leadFile, openFile, ownerFile, piFile} {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s: dry run deleted it: %v", file, err)
		}
	}
	if b, err := os.ReadFile(log); err == nil && strings.TrimSpace(string(b)) != "" {
		t.Errorf("dry run ran a delete CLI: %q", b)
	}
}

func TestRunYesCallsKindDeletesAndListsFailures(t *testing.T) {
	home, tmp := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	probe := filepath.Join(tmp, "obc-claude-1", "proj")
	if err := os.MkdirAll(probe, 0o755); err != nil {
		t.Fatal(err)
	}

	// Unrecorded: a lane worktree session and a codex worktree thread — deleted. Recorded: the integrator's
	// root session — serve's, kept.
	workFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-1", "work-body")
	roleFile := claudeSession(t, home, root, "role-1", "role-body")
	probeFile := claudeSession(t, home, probe, "probe-1", "probe-body")
	codexSession(t, home, []codexRow{{"cx-work", filepath.Join(lanes, "L-01"), "cli", ""}}, nil)
	agySession(t, home, "agy-probe", probe)
	projectStore(t, root, []store.Session{
		{Agent: "pj-int", Kind: "claude", ID: "role-1", Transcript: roleFile, Task: "T-1"},
	})

	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "calls.log")
	stubCLI(t, bin, "codex", log, 0)
	stubCLI(t, bin, "opencode", log, 0)
	stubCLI(t, bin, "agy", log, 1) // a failing delete is listed, never fatal
	write(t, filepath.Join(bin, "agy"), "#!/bin/sh\nprintf 'boom\\n' >&2\nexit 1\n")
	if err := os.Chmod(filepath.Join(bin, "agy"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	live := func(*config.Config) ([]Live, error) { return nil, nil }
	var out strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatalf("a failed delete ended the run: %v", err)
	}
	report := out.String()
	if !strings.Contains(report, "FAIL agy agy-probe") || !strings.Contains(report, "boom") {
		t.Errorf("report lacks the failed agy delete:\n%s", report)
	}
	if !strings.Contains(report, "deleted 3 of 4 sessions") || !strings.Contains(report, "1 failed") {
		t.Errorf("report lacks the delete and failure counts:\n%s", report)
	}
	for _, file := range []string{probeFile, workFile} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("%s still there (%v), want deleted", file, err)
		}
	}
	if _, err := os.Stat(roleFile); err != nil {
		t.Errorf("the recorded role session was deleted (%v), want kept for serve", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("no delete CLI ran: %v", err)
	}
	if !strings.Contains(string(data), "codex delete cx-work --force") {
		t.Errorf("codex delete not called: %q", data)
	}
	if strings.Contains(string(data), "opencode") {
		t.Errorf("opencode delete called with no opencode session: %q", data)
	}
}

// A recorded stopped role session is not deleted by --yes, and the store's current session is unchanged: serve
// deletes it itself, with its intent, so a restart never resumes a file prune removed.
func TestReviewPruneLeavesCurrentFact(t *testing.T) {
	home, _ := fakeHome(t)
	root, _ := projectRoot(t, "proj")
	roleFile := claudeSession(t, home, root, "role-1", "role-body")
	projectStore(t, root, []store.Session{
		{Agent: "pj-int", Kind: "claude", ID: "role-1", Transcript: roleFile},
	})
	if cur, ok := store.CurrentAt(root, "pj-int"); !ok || cur.ID != "role-1" {
		t.Fatalf("precondition: current %+v %v, want role-1", cur, ok)
	}
	live := func(*config.Config) ([]Live, error) { return nil, nil }
	var out strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(roleFile); err != nil {
		t.Errorf("the recorded role session's file is gone (%v), want it kept for serve", err)
	}
	if cur, ok := store.CurrentAt(root, "pj-int"); !ok || cur.ID != "role-1" {
		t.Errorf("current after prune %+v %v, want role-1 unchanged", cur, ok)
	}
	if !strings.Contains(out.String(), "nothing to prune") {
		t.Errorf("report = %q, want nothing to prune (its only session is recorded)", out.String())
	}
}

// A worktree that gains a live pane after the plan: its sessions are skipped at delete time (the pane is read
// again per project), another worktree's session in the same run is still deleted.
func TestRunYesSkipsWorktreeWithPaneGainedAfterPlan(t *testing.T) {
	home, _ := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	gained1 := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-1", "one")
	gained2 := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-2", "two")
	freeFile := claudeSession(t, home, filepath.Join(lanes, "L-02"), "work-3", "three")
	projectStore(t, root, nil)
	calls := 0
	live := func(*config.Config) ([]Live, error) {
		calls++
		if calls == 1 {
			return nil, nil // the plan's snapshot: no pane anywhere
		}
		// at delete time a person's agent runs in L-01 (another session than either saved one)
		return []Live{{Agent: "person", Session: "someone-else", Cwd: filepath.Join(lanes, "L-01")}}, nil
	}
	var out strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("pane reads = %d, want 2 (the plan's and the delete-time re-read)", calls)
	}
	for _, file := range []string{gained1, gained2} {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s was deleted (%v), want kept: its worktree gained a live pane", file, err)
		}
	}
	if _, err := os.Stat(freeFile); !os.IsNotExist(err) {
		t.Errorf("%s still there (%v), want deleted (its worktree has no pane)", freeFile, err)
	}
	report := out.String()
	if !strings.Contains(report, "skipped 2") || !strings.Contains(report, "deleted 1 of 3 sessions") {
		t.Errorf("report lacks the skip and delete counts:\n%s", report)
	}
}

// Panes that cannot be read again at delete time: the whole project is skipped, said; a probe leftover (no
// project) in the same run is still deleted.
func TestRunYesSkipsProjectWhenPanesUnreadableAtDelete(t *testing.T) {
	home, tmp := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	workFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-1", "work-body")
	probeFile := claudeSession(t, home, filepath.Join(tmp, "obc-claude-1", "proj"), "probe-1", "probe-body")
	projectStore(t, root, nil)
	calls := 0
	live := func(*config.Config) ([]Live, error) {
		calls++
		if calls == 1 {
			return nil, nil
		}
		return nil, errors.New("boom")
	}
	var out strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(workFile); err != nil {
		t.Errorf("%s was deleted (%v), want kept: its project's panes could not be read again", workFile, err)
	}
	if _, err := os.Stat(probeFile); !os.IsNotExist(err) {
		t.Errorf("%s still there (%v), want the probe leftover deleted", probeFile, err)
	}
	report := out.String()
	want := "WARN proj: its terminal's panes could not be read again (boom): its sessions are kept"
	if !strings.Contains(report, want) {
		t.Errorf("report lacks %q:\n%s", want, report)
	}
	if !strings.Contains(report, "1 skipped") {
		t.Errorf("report lacks the skipped count:\n%s", report)
	}
}

// An unrecorded worktree session and a probe leftover are deleted as before; a recorded-but-deleted session
// (its fact and delete intent in the store) stays prune's never-delete, and the recorded line is dry-run only.
func TestRunYesDeletesUnrecordedWorktreeAndProbe(t *testing.T) {
	home, tmp := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	workFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-1", "work-body")
	probeFile := claudeSession(t, home, filepath.Join(tmp, "obc-claude-1", "proj"), "probe-1", "probe-body")
	deletedFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "del-1", "del-body")
	delFact := store.Session{Agent: "pj-l-01", Kind: "claude", ID: "del-1", Transcript: deletedFile, Task: "T-1"}
	projectStore(t, root, []store.Session{delFact})
	projectDelete(t, root, delFact, 2)
	if !store.SessionDeletedAt(root, "del-1") {
		t.Fatal("precondition: del-1 is not marked deleted in the store")
	}
	live := func(*config.Config) ([]Live, error) { return nil, nil }
	var out strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{workFile, probeFile} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("%s still there (%v), want deleted", file, err)
		}
	}
	if _, err := os.Stat(deletedFile); err != nil {
		t.Errorf("the recorded (deleted) session was deleted (%v), want kept: recorded sessions are serve's", err)
	}
	report := out.String()
	if !strings.Contains(report, "deleted 2 of 2 sessions") || !strings.Contains(report, "0 failed") {
		t.Errorf("report lacks the delete counts:\n%s", report)
	}
	if strings.Contains(report, "serve deletes these itself") {
		t.Errorf("a --yes report carries the dry run's recorded line:\n%s", report)
	}
}

// A stopped project (obor stop: its entry stays in the list, its marker written) is pruned as a running one is: its
// unrecorded worktree session is planned and deleted, its recorded session kept (serve's).
func TestRunPrunesStoppedProject(t *testing.T) {
	home, _ := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	if err := project.WriteStopMarker(root, project.StopMarker{Why: "test"}); err != nil {
		t.Fatal(err)
	}
	if !project.Stopped(root) || len(project.Projects(project.OSEnv)) != 0 {
		t.Fatalf("precondition: stopped %v, listed as running %v", project.Stopped(root), project.Projects(project.OSEnv))
	}
	noneFile := claudeSession(t, home, filepath.Join(lanes, "L-02"), "work-none", "none-body")
	recFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-rec", "rec-body")
	projectStore(t, root, []store.Session{{Agent: "pj-l-01", Kind: "claude", ID: "work-rec", Transcript: recFile, Task: "T-1"}})
	live := func(*config.Config) ([]Live, error) { return nil, nil }

	var dry strings.Builder
	if err := runPrune(t, Options{Out: &dry, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"worktree sessions:", "    L-02: 1 sessions", "proj: 1 recorded sessions: serve deletes these itself"} {
		if !strings.Contains(dry.String(), want) {
			t.Errorf("dry run lacks %q:\n%s", want, dry.String())
		}
	}
	var out strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(noneFile); !os.IsNotExist(err) {
		t.Errorf("the stopped project's unrecorded worktree session is still there (%v), want deleted:\n%s", err, out.String())
	}
	if _, err := os.Stat(recFile); err != nil {
		t.Errorf("the stopped project's recorded session was deleted (%v), want kept: recorded sessions are serve's", err)
	}
	if !strings.Contains(out.String(), "deleted 1 of 1 sessions") {
		t.Errorf("report lacks the delete count:\n%s", out.String())
	}
}

// A Claude session started in a worktree subdirectory is that worktree's: without a live pane it is a
// candidate, and a live pane in the worktree keeps it. Precondition first, with no live pane, so the kept
// reading cannot pass because nothing was discovered.
func TestVerifyClaudeSubdirectoryLive(t *testing.T) {
	home, _ := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	file := claudeSession(t, home, filepath.Join(lanes, "L-01", "src"), "sub-live", "body")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("precondition: transcript %s: %v", file, err)
	}
	projectStore(t, root, nil)
	run := func(live func(*config.Config) ([]Live, error)) string {
		t.Helper()
		var out strings.Builder
		if err := runPrune(t, Options{Out: &out, Live: live, Listers: testListers}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	noLive := func(*config.Config) ([]Live, error) { return nil, nil }
	if report := run(noLive); !strings.Contains(report, "proj claude 1 sessions") {
		t.Fatalf("precondition: no-live report:\n%s\nwant the subdirectory session planned", report)
	}
	// A pane in L-01 (another session than the saved one) keeps it: same worktree, however the pane names it.
	liveInWorktree := func(*config.Config) ([]Live, error) {
		return []Live{{Agent: "person", Session: "elsewhere", Cwd: filepath.Join(lanes, "L-01")}}, nil
	}
	if report := run(liveInWorktree); !strings.Contains(report, "nothing to prune") {
		t.Errorf("live-pane report:\n%s\nwant nothing to prune (the session is L-01's, and L-01 is live)", report)
	}
}

// The same subdirectory session under --yes, with a live pane in its worktree on every read: its file stays.
func TestVerifyClaudeSubdirectoryDelete(t *testing.T) {
	home, _ := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	file := claudeSession(t, home, filepath.Join(lanes, "L-01", "src"), "sub-del", "body")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("precondition: transcript %s: %v", file, err)
	}
	projectStore(t, root, nil)
	live := func(*config.Config) ([]Live, error) {
		return []Live{{Agent: "person", Session: "elsewhere", Cwd: filepath.Join(lanes, "L-01")}}, nil
	}
	var out strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("transcript deleted (%v), want kept: a pane runs in its worktree\nreport:\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "nothing to prune") {
		t.Errorf("report:\n%s\nwant nothing to prune", out.String())
	}
}

// A Claude session in a worktree subdirectory with no live pane is a candidate of its project, counted in
// the dry run.
func TestClaudeSubdirectoryNoLiveIsCandidate(t *testing.T) {
	home, _ := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	file := claudeSession(t, home, filepath.Join(lanes, "L-01", "src"), "sub-free", "body")
	projectStore(t, root, nil)
	live := func(*config.Config) ([]Live, error) { return nil, nil }
	var out strings.Builder
	if err := runPrune(t, Options{Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	for _, want := range []string{"worktree sessions:", "proj claude 1 sessions", "dry run: nothing deleted; 1 sessions,"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the dry run deleted the transcript (%v)", err)
	}
}

// An encoded dir matching two worktrees is ambiguous: kept in the dry run, counted there, and kept under --yes
// too. The two worktrees are one project's L-01 and a second project's L-02, whose lanes dir sits inside that
// L-01, so a session in the L-02 is a subdirectory of the L-01 and the L-02 itself.
func TestClaudeAmbiguousEncodingKept(t *testing.T) {
	home, _ := fakeHome(t)
	base := t.TempDir()
	root, lanes := filepath.Join(base, "proj"), filepath.Join(base, "proj-wt")
	root2 := filepath.Join(base, "proj2")
	lanes2 := filepath.Join(lanes, "L-01") // proj2's lanes dir, inside proj's L-01 lane
	for _, dir := range []string{filepath.Join(root, ".obor"), filepath.Join(root2, ".obor"),
		filepath.Join(lanes2, "L-02")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lanes = agents.CleanPath(lanes)
	lanes2 = filepath.Join(lanes, "L-01")
	write(t, filepath.Join(root, ".obor", "config.json"),
		`{"version":2,"project":{"name":"proj","agent_prefix":"pj"},"lanes":{"dir":"../proj-wt","count":2}}`)
	write(t, filepath.Join(root2, ".obor", "config.json"),
		`{"version":2,"project":{"name":"proj2","agent_prefix":"pj"},"lanes":{"dir":"../proj-wt/L-01","count":2}}`)
	for _, r := range []string{root, root2} {
		if _, err := project.Register(r, project.OSEnv); err != nil {
			t.Fatal(err)
		}
	}
	file := claudeSession(t, home, filepath.Join(lanes2, "L-02"), "amb-1", "body")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("precondition: transcript %s: %v", file, err)
	}
	projectStore(t, root, nil)
	projectStore(t, root2, nil)
	live := func(*config.Config) ([]Live, error) { return nil, nil }
	var out strings.Builder
	if err := runPrune(t, Options{Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	if !strings.Contains(report, "1 ambiguous, kept") {
		t.Errorf("dry-run report:\n%s\nwant the ambiguous count, 1 ambiguous, kept", report)
	}
	if !strings.Contains(report, "nothing to prune") {
		t.Errorf("dry-run report:\n%s\nwant nothing to prune (an ambiguous session is no candidate)", report)
	}
	var yes strings.Builder
	if err := runPrune(t, Options{Yes: true, Out: &yes, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the ambiguous transcript was deleted (%v), want kept\nreport:\n%s", err, yes.String())
	}
}

// A Claude session in a directory under lanes.dir that is not an obor worktree: the dry run counts it as kept
// in that directory (its transcript stays). An encoded dir matching an own lane and a non-own directory (here
// <lanes>/L-01-backup, whose encoding starts with <lanes>/L-01's) is ambiguous: kept, never planned.
func TestReviewClaudeKeptWorktreeReported(t *testing.T) {
	home, _ := fakeHome(t)
	root, lanes := projectRoot(t, "proj")
	for _, name := range []string{"my-feature", "L-01-backup"} {
		if err := os.MkdirAll(filepath.Join(lanes, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	keptFile := claudeSession(t, home, filepath.Join(lanes, "my-feature"), "claude-kept", "body")
	ambFile := claudeSession(t, home, filepath.Join(lanes, "L-01-backup"), "claude-amb", "body")
	for _, file := range []string{keptFile, ambFile} {
		if _, err := os.Stat(file); err != nil {
			t.Fatalf("precondition: transcript %s: %v", file, err)
		}
	}
	projectStore(t, root, nil)
	live := func(*config.Config) ([]Live, error) { return nil, nil }
	var out strings.Builder
	if err := runPrune(t, Options{Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	if !strings.Contains(report, "proj: 1 sessions kept in my-feature: not an obor worktree") {
		t.Errorf("dry-run report:\n%s\nwant the kept line for my-feature, 1 session", report)
	}
	if !strings.Contains(report, "1 ambiguous, kept") {
		t.Errorf("dry-run report:\n%s\nwant the ambiguous count, 1 ambiguous, kept", report)
	}
	if !strings.Contains(report, "nothing to prune") {
		t.Errorf("dry-run report:\n%s\nwant nothing to prune (neither session is planned)", report)
	}
	for _, file := range []string{keptFile, ambFile} {
		if _, err := os.Stat(file); err != nil {
			t.Errorf("the dry run deleted the transcript %s (%v), want kept", file, err)
		}
	}
}

func TestDiscoverProbeScratchStores(t *testing.T) {
	_, tmp := fakeHome(t)
	root := filepath.Join(tmp, "obc-lab-1")
	lane := filepath.Join(root, "proj-wt", "L-01")
	codexSessionAt(t, filepath.Join(root, "codex-home"), []codexRow{{"cx-probe", lane, "cli", ""}}, nil)
	opencodeSessionAt(t, filepath.Join(root, "xdg", "data", "opencode"),
		map[string]string{"oc-probe": lane}, map[string]string{"oc-probe": "payload"})

	found, warns := Discover(project.OSEnv, nil, []string{root}, testListers)
	if len(warns) != 0 {
		t.Fatalf("warnings = %v", warns)
	}
	byID := map[string]Found{}
	for _, f := range found {
		byID[f.ID] = f
	}
	for id, want := range map[string]string{
		"cx-probe": filepath.Join(root, "codex-home"),
		"oc-probe": filepath.Join(root, "xdg", "data"),
	} {
		f, ok := byID[id]
		if !ok {
			t.Errorf("%s: a probe's scratch store was not discovered", id)
			continue
		}
		if !f.Probe {
			t.Errorf("%s: not a probe leftover (cwd %s)", id, f.Cwd)
		}
		key := "CODEX_HOME"
		if f.Kind == "opencode" {
			key = "XDG_DATA_HOME"
		}
		if f.Env[key] != want {
			t.Errorf("%s: env %s = %q, want %q", id, key, f.Env[key], want)
		}
	}
	probes := ProbeSessions(found, root)
	if len(probes) != 2 {
		t.Errorf("ProbeSessions = %+v, want the two scratch-store sessions", probes)
	}
}

// recordingDeleter is one kind's delete that records the environment it saw, and fails when fail is set.
type recordingDeleter struct {
	env  func(string) string
	fail bool
}

func (r *recordingDeleter) HasSessionDelete() bool { return true }

func (r *recordingDeleter) DeleteSession(env func(string) string, ref agents.SessionRef) (string, error) {
	r.env = env
	if r.fail {
		return "", fmt.Errorf("boom %s", ref.ID)
	}
	return "deleted " + ref.ID, nil
}

func TestDeleteUsesTheSessionsStoreEnvAndListsFailures(t *testing.T) {
	t.Setenv("CODEX_HOME", "/user/codex")
	scratch := &recordingDeleter{}
	Delete(project.OSEnv, []Item{{Found: Found{Kind: "codex", ID: "cx",
		Env: map[string]string{"CODEX_HOME": "/probe/codex"}}}}, Deleters{"codex": scratch})
	if got := scratch.env("CODEX_HOME"); got != "/probe/codex" {
		t.Errorf("delete saw CODEX_HOME %q, want the session's scratch store", got)
	}
	user := &recordingDeleter{}
	Delete(project.OSEnv, []Item{{Found: Found{Kind: "codex", ID: "cx"}}}, Deleters{"codex": user})
	if got := user.env("CODEX_HOME"); got != "/user/codex" {
		t.Errorf("delete saw CODEX_HOME %q, want the caller's", got)
	}
	failing := &recordingDeleter{fail: true}
	warns := Delete(project.OSEnv, []Item{{Found: Found{Kind: "codex", ID: "cx"}, Project: "proj"}},
		Deleters{"codex": failing})
	if len(warns) != 1 || warns[0].ID != "cx" || warns[0].Project != "proj" ||
		!strings.Contains(warns[0].Why, "boom cx") {
		t.Errorf("warnings = %+v, want one FAIL for cx with its error", warns)
	}
	none := Delete(project.OSEnv, []Item{{Found: Found{Kind: "codex", ID: "cx"}}}, Deleters{})
	if len(none) != 1 || !strings.Contains(none[0].Why, "no session delete") {
		t.Errorf("warnings = %+v, want a kind with no delete named", none)
	}
}

func TestRunWithoutListersFails(t *testing.T) {
	if err := runPrune(t, Options{Out: io.Discard}); err == nil {
		t.Fatal("Run with no kind's listing: nil, want its refusal")
	}
}
