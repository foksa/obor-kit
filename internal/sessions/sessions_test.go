package sessions

import (
	"database/sql"
	"encoding/json"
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

// project is one test project: a root, its lanes dir and a role lookup.
func testProject(t *testing.T, name, root, lanes string) Project {
	t.Helper()
	return Project{Name: name, Root: root, LanesDir: lanes, Lead: name + "-lead",
		Role: func(agent string) string {
			switch {
			case agent == name+"-lead":
				return "lead"
			case strings.HasPrefix(agent, name+"-l-"):
				return "worker"
			case agent == name+"-int":
				return "integrator"
			}
			return ""
		},
		Closed: map[string]bool{"T-done": true, "T-dropped": true}, FactsKnown: true, LiveKnown: true,
		Facts: []store.Session{
			{Agent: name + "-l-01", Kind: "claude", ID: "work-closed", Task: "T-done"},
			{Agent: name + "-l-02", Kind: "claude", ID: "work-open", Task: "T-open"},
			{Agent: name + "-lead", Kind: "claude", ID: "work-lead", Task: "T-done"},
			{Agent: name + "-int", Kind: "claude", ID: "role-closed", Task: "T-done"},
			{Agent: name + "-int", Kind: "claude", ID: "role-open", Task: "T-open"},
			{Agent: name + "-lead", Kind: "claude", ID: "lead", Task: ""},
			{Agent: "stranger", Kind: "claude", ID: "stranger", Task: "T-done"},
			{Agent: name + "-l-02", Kind: "claude", ID: "work-live", Task: "T-done"},
		},
	}
}

func TestPlanClassesAndNeverRows(t *testing.T) {
	p := testProject(t, "pj", "/pj", "/pj-wt")
	live := Live{Agent: "pj-l-02", Session: "work-live"}
	p.Live = []Live{live}
	found := []Found{
		{Kind: "claude", ID: "probe", Probe: true},
		{Kind: "claude", ID: "work-none", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "work-closed", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "work-open", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "work-lead", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "work-live", Cwd: "/pj-wt/L-01/x"},
		{Kind: "claude", ID: "role-closed", Cwd: "/pj"},
		{Kind: "claude", ID: "role-open", Cwd: "/pj"},
		{Kind: "claude", ID: "owner", Cwd: "/pj"},
		{Kind: "claude", ID: "lead", Cwd: "/pj"},
		{Kind: "claude", ID: "stranger", Cwd: "/pj"},
	}
	plan := PlanSessions(found, []Project{p})
	got := map[string]Class{}
	for _, it := range plan.Sessions() {
		got[it.ID] = it.Class
	}
	want := map[string]Class{
		"probe":       ClassProbe,
		"work-none":   ClassWorktree,
		"work-closed": ClassWorktree,
		"role-closed": ClassFact,
	}
	for id, class := range want {
		if got[id] != class {
			t.Errorf("%s: class %v, want %v", id, got[id], class)
		}
	}
	for _, id := range []string{"work-open", "work-lead", "work-live", "role-open", "owner", "lead", "stranger"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s: planned (class %v), want kept", id, got[id])
		}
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
	cfg := `{"version":2,"project":{"name":"` + name + `","agent_prefix":"pj"},"lanes":{"dir":"../` + name + `-wt","count":2}}`
	write(t, filepath.Join(root, ".obor", "config.json"), cfg)
	if _, err := project.Register(root, project.OSEnv); err != nil {
		t.Fatal(err)
	}
	return root, lanes
}

// projectStore writes facts and ended tasks into root's store.
func projectStore(t *testing.T, root string, facts []store.Session, ended []string) {
	t.Helper()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seq := 0
	for _, s := range facts {
		seq++
		data, _ := json.Marshal(s)
		if _, err := db.Exec(`INSERT INTO events (seq, ts, task, attempt, step, kind, class, data) VALUES
			(?, '2026-12-09T00:00:00Z', ?, 0, ?, 'fact', 'F', ?)`, seq, store.SessionTask, store.StepSession, data); err != nil {
			t.Fatal(err)
		}
	}
	for _, task := range ended {
		seq++
		if _, err := db.Exec(`INSERT INTO events (seq, ts, task, attempt, step, kind, class, data) VALUES
			(?, '2026-12-09T00:00:00Z', ?, 1, 'merged', 'fact', 'F', '{}')`, seq, task); err != nil {
			t.Fatal(err)
		}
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

	// Class 3: a stopped integrator's root session, its task merged.
	roleFile := claudeSession(t, home, root, "role-1", "role-body")
	// Class 2: a lane worker's session of a merged task from a fact, and one with no fact.
	workFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-1", "work-body")
	noneFile := claudeSession(t, home, filepath.Join(lanes, "L-02"), "work-none", "none-body")
	// Never: the lead's, an open task's, and the owner's root session.
	leadFile := claudeSession(t, home, root, "lead-1", "lead-body")
	openFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-open", "open-body")
	ownerFile := claudeSession(t, home, root, "owner-1", "owner-body")
	// Class 1: a probe leftover.
	probeFile := claudeSession(t, home, probe, "probe-1", "probe-body")
	// Codex: a lane worker's thread of a merged task, a guardian, and the owner's root thread.
	codexSession(t, home, []codexRow{
		{"cx-work", filepath.Join(lanes, "L-01"), "cli", ""},
		{"cx-guard", filepath.Join(lanes, "L-01"), `{"subagent":{"other":"guardian"}}`, ""},
		{"cx-owner", root, "cli", ""},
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
	}, []string{"T-1"})

	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "calls.log")
	for _, name := range []string{"codex", "opencode", "agy"} {
		stubCLI(t, bin, name, log, 0)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	live := func(*config.Config) ([]Live, error) { return nil, nil } // no panes: everything stopped
	var out strings.Builder
	if err := Run(project.OSEnv, Options{Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	for _, want := range []string{"probe leftovers:", "worktree sessions:", "session facts:",
		"proj claude", "dry run: nothing deleted", "VACUUM"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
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

	workFile := claudeSession(t, home, filepath.Join(lanes, "L-01"), "work-1", "work-body")
	roleFile := claudeSession(t, home, root, "role-1", "role-body")
	probeFile := claudeSession(t, home, probe, "probe-1", "probe-body")
	codexSession(t, home, []codexRow{{"cx-work", filepath.Join(lanes, "L-01"), "cli", ""}}, nil)
	agySession(t, home, "agy-probe", probe)
	projectStore(t, root, []store.Session{
		{Agent: "pj-int", Kind: "claude", ID: "role-1", Transcript: roleFile, Task: "T-1"},
		{Agent: "pj-l-01", Kind: "claude", ID: "work-1", Transcript: workFile, Task: "T-1"},
		{Agent: "pj-l-01", Kind: "codex", ID: "cx-work", Task: "T-1"},
	}, []string{"T-1"})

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
	if err := Run(project.OSEnv, Options{Yes: true, Out: &out, Live: live, Listers: testListers}); err != nil {
		t.Fatalf("a failed delete ended the run: %v", err)
	}
	report := out.String()
	if !strings.Contains(report, "FAIL agy agy-probe") || !strings.Contains(report, "boom") {
		t.Errorf("report lacks the failed agy delete:\n%s", report)
	}
	if !strings.Contains(report, "failed") {
		t.Errorf("report lacks the failure count:\n%s", report)
	}
	for _, file := range []string{probeFile, workFile, roleFile} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("%s still there (%v), want deleted", file, err)
		}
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
	if err := Run(project.OSEnv, Options{Out: io.Discard}); err == nil {
		t.Fatal("Run with no kind's listing: nil, want its refusal")
	}
}
