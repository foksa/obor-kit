package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/herdr/herdrtest"
	"obor/internal/project"
	"obor/internal/service"
	"obor/internal/testkit"
)

// obor mcp --check: the doctor line of the role's tools, the worker's row here (every role's line and the server
// itself: internal/mcp's tests); a bad flag is usage. obor has mcp: the binary knows the command.
func TestMcpCheck(t *testing.T) {
	t.Parallel()
	dir := testkit.Dir(t)
	const want = "MCP OK (worker: job_next, merge_preview, task_done)\n"
	if rc, stdout, stderr := run(t, dir, []string{"OBOR_ROLE=worker"}, "mcp", "--check"); rc != 0 || stdout != want || stderr != "" {
		t.Errorf("obor mcp --check as a worker: exit %d, %q, %q; want 0, %q", rc, stdout, stderr, want)
	}
	if rc, _, stderr := run(t, dir, nil, "mcp", "--bogus"); rc != 2 || !strings.Contains(stderr,
		"usage: obor mcp [--desktop] [--check]") {
		t.Errorf("obor mcp --bogus: exit %d, %q; want 2 and the usage", rc, stderr)
	}
	if rc, stdout, stderr := run(t, dir, []string{"OBOR_ROLE="}, "mcp", "--desktop", "--check"); rc != 0 ||
		stdout != "MCP OK (desktop: agent_screen, project_status, projects, task_report, tell_lead)\n" || stderr != "" {
		t.Errorf("obor mcp --desktop --check: exit %d, %q, %q; want the desktop doctor line", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, dir, []string{"HOME=/Users/tester"}, "help", "mcp"); rc != 0 || stderr != "" ||
		!strings.Contains(stdout, "usage: obor mcp [--desktop] [--check]\n") ||
		!strings.Contains(stdout, `{"mcpServers": {"obor": {"command": "/Users/tester/.obor/bin/obor", "args": ["mcp", "--desktop"]}}}`) {
		t.Errorf("obor help mcp: exit %d, %q, %q; want the usage line and the desktop app entry with HOME expanded", rc,
			stdout, stderr)
	}
	if rc, stdout, stderr := run(t, dir, nil, "has", "mcp"); rc != 0 || stdout+stderr != "" {
		t.Errorf("obor has mcp: exit %d, %q %q; want 0 and nothing", rc, stdout, stderr)
	}
}

// TestDesktopStatusShortNeedsYouAndOwnerWait: the projects tool's per-project text is obor status --short plus the
// lead's owner wait when one is in force: its needs-you lines and the owner wait, and nothing of the long status.
func TestDesktopStatusShortNeedsYouAndOwnerWait(t *testing.T) {
	p := testkit.NewDir(t)
	p.Config(testkit.Set("project.name", "proj"))
	now := time.Now()
	ss := wire.Status{Connected: true, Since: now.Add(-time.Hour).UTC().Format(time.RFC3339), Project: &wire.ProjectStatus{
		Name: "proj", Root: p.Root, Merging: true,
		Facts: []event.Record{{Seq: 1, Task: "T-03", Attempt: 1, Step: event.StepNeedsYou, Kind: event.KindFact,
			Data: []byte(`{"lane":"L-03","reason":"stalled"}`)}},
		OwnerWait: &wire.OwnerWaitStatus{Why: "the API key", Since: now.Add(-5 * time.Minute).Unix()},
	}}
	startFakeServe(t, p.Root, ss, "", "")
	got, err := statusShortAt(context.Background(), p.Root)
	if err != nil {
		t.Fatalf("statusShortAt: %v", err)
	}
	for _, want := range []string{
		"serve: up since ",
		"running: nothing",
		"needs-you T-03 (L-03): stalled",
		"waiting on owner: the API key (since ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("statusShortAt:\n%s\nwant %q", got, want)
		}
	}
	for _, absent := range []string{"full check", "queue", "task T-03"} {
		if strings.Contains(got, absent) {
			t.Errorf("statusShortAt prints %q:\n%s\nwant only status --short's lines and the owner wait", absent, got)
		}
	}
}

// TestDesktopReadUsesServeDefinitionPath: the desktop app's bare PATH has no rex; a project on Rex is read with the
// PATH its own serve definition holds (launchd's plist or systemd's unit), and with no definition the server's own
// PATH is kept (no rex on PATH).
func TestDesktopReadUsesServeDefinitionPath(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "linux":
	default:
		t.Skip("no launchd or systemd serve definition on " + runtime.GOOS)
	}
	p := testkit.NewPlain(t)
	lane := p.PlainLane("L-01", "task/T-01")
	p.Config(testkit.Set("project.name", "proj"))
	if err := project.RecordKind(p.Root, "rex"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	agent := cfg.LaneAgent("L-01")
	if agent == "" {
		t.Fatal("precondition: no agent for L-01")
	}
	const barePATH = "/usr/bin:/bin:/usr/sbin:/sbin"
	binDir := t.TempDir()
	script := `#!/bin/sh
case "$3" in
server.version) printf '%s\n' '{"rex_version":"0.1.0","api_revision":31}' ;;
server.status) printf '%s\n' '{"instance_id":"i1"}' ;;
session.list) printf '%s\n' '{"sessions":[{"session_id":"s1","label":"work"}]}' ;;
session.list_blocks) printf '%s\n' '{"blocks":[{"block_id":"block:1","label":"` + agent + `","creator_name":"com.superlogical.terminal"}]}' ;;
com.superlogical.terminal.process) printf '%s\n' '{"child":{"pid":10,"name":"claude"},"foreground":{"pid":20,"name":"zsh","cwd":"` + lane + `"}}' ;;
com.superlogical.terminal.program_status) printf '%s\n' '{"records":[]}' ;;
target.resolve) printf '%s\n' '{"results":[{"status":"resolved","target":{"session_id":"s1","window_id":"w1"}}]}' ;;
com.superlogical.terminal.format) printf '%s\n' '{"content":"one\ntwo\nthree"}' ;;
*) echo "unexpected method $3" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("PATH", barePATH)
	var defFile string
	if runtime.GOOS == "darwin" {
		defFile = filepath.Join(home, "Library", "LaunchAgents", "obor.serve.proj.plist")
		if err := os.MkdirAll(filepath.Dir(defFile), 0o755); err != nil {
			t.Fatal(err)
		}
		plist := "<plist version=\"1.0\">\n<dict>\n<key>EnvironmentVariables</key>\n<dict>\n<key>PATH</key>\n<string>" +
			binDir + ":" + barePATH + "</string>\n</dict>\n</dict>\n</plist>\n"
		if err := os.WriteFile(defFile, []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
	} else {
		unitDir := filepath.Join(home, ".config", "systemd", "user")
		if err := os.MkdirAll(unitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		defFile = filepath.Join(unitDir, "obor-serve-proj.service")
		unit := "[Service]\nEnvironment=\"PATH=" + binDir + ":" + barePATH + "\"\n"
		if err := os.WriteFile(defFile, []byte(unit), 0o644); err != nil {
			t.Fatal(err)
		}
		old := service.ExecSystemctl
		service.ExecSystemctl = func(context.Context, ...string) ([]byte, error) {
			return []byte("UnitPath=" + unitDir + "\n"), nil
		}
		t.Cleanup(func() { service.ExecSystemctl = old })
	}
	ctx := context.Background()
	if got, err := readAt(ctx, p.Root, agent, 5); err != nil || got != "one\ntwo\nthree\n" {
		t.Errorf("readAt with the serve definition's PATH: %q, %v; want the pane read through rex", got, err)
	}
	if err := os.Remove(defFile); err != nil {
		t.Fatal(err)
	}
	if _, err := readAt(ctx, p.Root, agent, 5); err == nil || !strings.Contains(err.Error(), "no rex on PATH") {
		t.Errorf("readAt with no definition: %v; want the server's own PATH and its no-rex refusal", err)
	}
}

// TestDesktopRootRefusals: the root-taking reads return obor read's, obor spec show's and obor send's own refusal
// lines as errors: a missing agent or task, a store with no record, serve down; and the task report text carries the
// stored title, the task's state and the latest report.
func TestDesktopRootRefusals(t *testing.T) {
	p := testkit.New(t)
	lane := p.Lane("L-01", "task/T-01")
	p.Config(testkit.Set("project.name", "proj"), testkit.Set("agents.roles.integrator", ""))
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	agent := cfg.LaneAgent("L-01")
	h := p.Herdr()
	h.Agent("w1:p1", agent, "idle", lane, func(p *herdrtest.Pane) {
		p.Label, p.Screen = agent, "the pane's screen"
	})
	srv := herdrtest.Serve(t, h)
	t.Setenv("HERDR_SOCKET_PATH", srv.Path)
	ctx := context.Background()
	if _, err := readAt(ctx, p.Root, "pj-nobody", 10); err == nil ||
		err.Error() != "FAIL unknown agent pj-nobody (no lane, role or recorded session)" {
		t.Errorf("readAt unknown agent: %v; want obor read's FAIL line", err)
	}
	if got, err := readAt(ctx, p.Root, agent, 5); err != nil || got != "the pane's screen\n" {
		t.Errorf("readAt known agent: %q, %v; want the pane's screen", got, err)
	}
	if _, err := taskReportAt(ctx, p.Root, "T-99"); err == nil ||
		!strings.HasPrefix(err.Error(), "FAIL no store for T-99 at ") {
		t.Errorf("taskReportAt no store: %v; want obor spec show --report's FAIL line", err)
	}
	p.Spec("T-01", "# T-01 — Desktop reads\n\nDifficulty: easy\n")
	if _, err := taskReportAt(ctx, p.Root, "T-99"); err == nil ||
		err.Error() != "FAIL no spec for T-99 in obor serve's store (obor spec set T-99 <path>)" {
		t.Errorf("taskReportAt unknown task: %v; want obor spec show's refusal line", err)
	}
	if got, err := taskReportAt(ctx, p.Root, "T-01"); err != nil ||
		got != "T-01 — Desktop reads\nstate: never dispatched\n\nT-01 report: none yet\n" {
		t.Errorf("taskReportAt: %q, %v; want title, state and the none-yet report", got, err)
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := tellLeadAt(short, p.Root, "hi"); err == nil ||
		!strings.HasPrefix(err.Error(), "FAIL obor serve is not running") {
		t.Errorf("tellLeadAt serve down: %v; want obor send's FAIL line", err)
	}
}

// `obor mcp --desktop` is the owner's own: started with OBOR_ROLE or from inside a lane's or role's worktree it
// prints one line and exits 2, sending nothing.
func TestMcpDesktopRefusedForAgents(t *testing.T) {
	t.Parallel()
	dir := testkit.Dir(t)
	if rc, stdout, stderr := run(t, dir, []string{"OBOR_ROLE=worker"}, "mcp", "--desktop"); rc != 2 ||
		stdout != "" || strings.Count(stderr, "\n") != 1 ||
		stderr != "obor mcp --desktop is only for the owner's own session: OBOR_ROLE=worker is set\n" {
		t.Errorf("--desktop with OBOR_ROLE: exit %d, %q, %q; want 2, no stdout and one refusal line", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, dir, []string{"OBOR_ROLE=lead"}, "mcp", "--desktop", "--check"); rc != 2 ||
		stdout != "" || strings.Count(stderr, "\n") != 1 ||
		!strings.Contains(stderr, "OBOR_ROLE=lead is set") {
		t.Errorf("--desktop --check with OBOR_ROLE: exit %d, %q, %q; want 2 and one refusal line", rc, stdout, stderr)
	}
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	env := []string{"OBOR_ROLE="}
	if rc, stdout, stderr := run(t, p.LaneDir("L-01"), env, "mcp", "--desktop"); rc != 2 || stdout != "" ||
		strings.Count(stderr, "\n") != 1 || !strings.Contains(stderr, "lane L-01's worktree") {
		t.Errorf("--desktop from a lane worktree: exit %d, %q, %q; want 2 and one refusal line naming the lane", rc,
			stdout, stderr)
	}
	if rc, stdout, stderr := run(t, p.LaneDir("reviewer"), env, "mcp", "--desktop"); rc != 2 || stdout != "" ||
		strings.Count(stderr, "\n") != 1 || !strings.Contains(stderr, "a role's worktree") {
		t.Errorf("--desktop from a role worktree: exit %d, %q, %q; want 2 and one refusal line naming the role worktree",
			rc, stdout, stderr)
	}
}

// mcpAnswer is one answer of the desktop MCP server on stdout.
type mcpAnswer struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

// mcpToolResult is a tool call's answer text.
type mcpToolResult struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}

// runDesktopMCP runs `obor mcp --desktop` with env, sends lines on stdin and returns its answers by id; it checks
// the process exits 0 with no stderr at EOF. want is the number of answers expected.
func runDesktopMCP(t *testing.T, env []string, lines []string, want int) map[int]mcpAnswer {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, oborBin, "mcp", "--desktop")
	cmd.Dir, cmd.WaitDelay = "/", 5*time.Second
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(stdin, strings.Join(append(lines, ""), "\n"))
	answers := map[int]mcpAnswer{}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(nil, 1<<20)
	for len(answers) < want && sc.Scan() {
		var a mcpAnswer
		if err := json.Unmarshal(sc.Bytes(), &a); err != nil || a.ID < 1 || a.Error != nil {
			t.Fatalf("answer %q: %v; want an answer for one of ids 1-%d", sc.Text(), err, want)
		}
		if _, dup := answers[a.ID]; dup {
			t.Fatalf("a second answer for id %d: %s", a.ID, sc.Text())
		}
		answers[a.ID] = a
	}
	stdin.Close()
	if len(answers) != want {
		t.Fatalf("obor mcp --desktop: %d answers; want %d", len(answers), want)
	}
	if err := cmd.Wait(); err != nil || stderr.Len() > 0 {
		t.Fatalf("obor mcp --desktop at EOF: %v, stderr %q; want exit 0 and no stderr", err, stderr.String())
	}
	return answers
}

// mcpToolText is the one text of tool answer id.
func mcpToolText(t *testing.T, answers map[int]mcpAnswer, id int) string {
	t.Helper()
	var r mcpToolResult
	if err := json.Unmarshal(answers[id].Result, &r); err != nil || r.IsError || len(r.Content) != 1 {
		t.Fatalf("tool answer %d: %s; want one text", id, answers[id].Result)
	}
	return r.Content[0].Text
}

// writeServeDefinition writes name's installed serve definition under home with vars as its environment: a launchd
// plist on darwin, a systemd user unit on linux (with a fake systemctl naming its unit directory, a binary test host
// having no user manager). It returns the PATH the app runs with: the bare system PATH, plus that fake on linux.
func writeServeDefinition(t *testing.T, home, name string, vars []service.EnvVar) string {
	t.Helper()
	const barePATH = "/usr/bin:/bin:/usr/sbin:/sbin"
	escape := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	quoteUnitEnv := func(v string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(v) + `"`
	}
	switch runtime.GOOS {
	case "darwin":
		dir := filepath.Join(home, "Library", "LaunchAgents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		b.WriteString("<plist version=\"1.0\">\n<dict>\n<key>EnvironmentVariables</key>\n<dict>\n")
		for _, v := range vars {
			b.WriteString("<key>" + escape(v.Name) + "</key>\n<string>" + escape(v.Value) + "</string>\n")
		}
		b.WriteString("</dict>\n</dict>\n</plist>\n")
		if err := os.WriteFile(filepath.Join(dir, "obor.serve."+name+".plist"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return barePATH
	case "linux":
		unitDir := filepath.Join(home, ".config", "systemd", "user")
		if err := os.MkdirAll(unitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		b.WriteString("[Service]\n")
		for _, v := range vars {
			b.WriteString("Environment=" + quoteUnitEnv(v.Name+"="+v.Value) + "\n")
		}
		if err := os.WriteFile(filepath.Join(unitDir, "obor-serve-"+name+".service"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		binDir := t.TempDir()
		script := "#!/bin/sh\nprintf 'UnitPath=" + unitDir + "\\n'\n"
		if err := os.WriteFile(filepath.Join(binDir, "systemctl"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return binDir + ":" + barePATH
	default:
		t.Skip("no launchd or systemd serve definition on " + runtime.GOOS)
		return ""
	}
}

// TestMcpDesktopServes: the binary as the app starts it (cwd /, HOME and the bare PATH, only the project list's state
// home; the project's serve definition names its terminal's socket; on linux a temp PATH entry holds only a fake
// systemctl naming the unit directory) lists the five tools and answers projects, project_status, task_report,
// agent_screen and tell_lead with what the CLI commands print; tell_lead sends a desktop SendReq to the target
// project's serve.
func TestMcpDesktopServes(t *testing.T) {
	t.Parallel()
	p := testkit.New(t)
	lane := p.Lane("L-01", "task/T-01")
	p.Config(testkit.Set("project.name", "proj"), testkit.Set("agents.roles.integrator", ""))
	p.Spec("T-01", "# T-01 — Desktop reads\n\nDifficulty: easy\n")
	p.SubmitAgo("L-01", 60, "Summary: desktop report.")
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	agent := cfg.LaneAgent("L-01")
	if agent == "" {
		t.Fatal("precondition: no agent for L-01")
	}
	h := p.Herdr()
	h.Agent("w1:p1", agent, "blocked", lane, func(p *herdrtest.Pane) {
		p.Label, p.Screen = agent, "the pane's screen"
	})
	srv := herdrtest.Serve(t, h)
	q := testkit.NewPlain(t)
	q.Config(testkit.Set("project.name", "target"), testkit.Set("agents.roles.integrator", ""),
		testkit.Set("project.agent_prefix", "tg"))
	_, target := startFakeServe(t, q.Root, wire.Status{}, "SENT to tg-lead in target (posted to its session)", "")
	stateHome := t.TempDir()
	writeProjects(t, testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": stateHome}),
		map[string]string{"proj": p.Root, "target": q.Root})
	home := t.TempDir()
	path := writeServeDefinition(t, home, "proj", []service.EnvVar{
		{Name: "PATH", Value: "/usr/bin:/bin:/usr/sbin:/sbin"},
		{Name: "HERDR_SOCKET_PATH", Value: srv.Path},
	})
	answers := runDesktopMCP(t, []string{
		"HOME=" + home,
		"PATH=" + path,
		"OBOR_STATE_HOME=" + stateHome,
	}, []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"projects","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"project_status","arguments":{"project":"proj"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"task_report","arguments":{"project":"proj","task":"T-01"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"agent_screen","arguments":{"project":"proj","agent":"` + agent + `","lines":5}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"tell_lead","arguments":{"project":"target","text":"hello target"}}}`,
	}, 7)
	var list struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(answers[2].Result, &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	if strings.Join(names, ",") != "agent_screen,project_status,projects,task_report,tell_lead" {
		t.Errorf("tools/list %q; want the five desktop tools", names)
	}
	if got := mcpToolText(t, answers, 3); !strings.Contains(got, "project proj ("+p.Root+")") || !strings.Contains(got, "serve: down (") {
		t.Errorf("projects: %q; want the project's block and its serve-down line", got)
	}
	if got := mcpToolText(t, answers, 4); !strings.Contains(got, "serve: down (") || !strings.Contains(got, "L-01") {
		t.Errorf("project_status: %q; want obor status' text with the lane", got)
	}
	if got := mcpToolText(t, answers, 5); !strings.HasPrefix(got, "T-01 — Desktop reads\nstate: ") ||
		!strings.Contains(got, "Summary: desktop report.") {
		t.Errorf("task_report: %q; want the title, its state and the latest report", got)
	}
	if got := mcpToolText(t, answers, 6); got != "the pane's screen\n" {
		t.Errorf("agent_screen: %q; want the pane's screen as obor read prints it", got)
	}
	if got := mcpToolText(t, answers, 7); got != "SENT to tg-lead in target (posted to its session)" {
		t.Errorf("tell_lead: %q; want serve's SENT reply", got)
	}
	calls, _ := target.requests()
	if len(calls) != 1 || target.sentMethods()[0] != wire.MethodSend || !calls[0].Desktop || calls[0].Note != "hello target" ||
		calls[0].From != "" || calls[0].Role != "" || calls[0].Agent != "" || calls[0].Root != project.Physical(q.Root) {
		t.Errorf("tell_lead's send request: %+v %q; want a desktop send from the owner to target", calls,
			target.sentMethods())
	}
}

// A project's read takes its installed serve definition's variables: the app's own terminal variable, if it has
// one, loses to the definition's.
func TestMcpDesktopServeDefinitionWinsOverAppTerminal(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	lane := p.PlainLane("L-01", "task/T-01")
	p.Config(testkit.Set("project.name", "proj"))
	cfg, err := config.Load(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	agent := cfg.LaneAgent("L-01")
	if agent == "" {
		t.Fatal("precondition: no agent for L-01")
	}
	h := p.Herdr()
	h.Agent("w1:p1", agent, "blocked", lane, func(p *herdrtest.Pane) {
		p.Label, p.Screen = agent, "the definition's pane"
	})
	defSrv := herdrtest.Serve(t, h)
	appH := herdrtest.New()
	appH.Agent("w1:p1", agent, "blocked", lane, func(p *herdrtest.Pane) {
		p.Label, p.Screen = agent, "the app's pane"
	})
	appSrv := herdrtest.Serve(t, appH)
	stateHome := t.TempDir()
	writeProjects(t, testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": stateHome}),
		map[string]string{"proj": p.Root})
	home := t.TempDir()
	path := writeServeDefinition(t, home, "proj", []service.EnvVar{
		{Name: "PATH", Value: "/usr/bin:/bin:/usr/sbin:/sbin"},
		{Name: "HERDR_SOCKET_PATH", Value: defSrv.Path},
	})
	answers := runDesktopMCP(t, []string{
		"HOME=" + home,
		"PATH=" + path,
		"OBOR_STATE_HOME=" + stateHome,
		"HERDR_SOCKET_PATH=" + appSrv.Path,
	}, []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"agent_screen","arguments":{"project":"proj","agent":"` + agent + `","lines":5}}}`,
	}, 2)
	if got := mcpToolText(t, answers, 2); got != "the definition's pane\n" {
		t.Errorf("agent_screen: %q; want the definition's socket's pane", got)
	}
	for _, r := range appSrv.Requests() {
		if r.Method == "pane.read" {
			t.Errorf("the app's HERDR_SOCKET_PATH was read: %+v; want the definition's socket", r)
		}
	}
}

// obor mcp through the binary: one JSON-RPC message per line on stdin and stdout (the protocol, never the out buffer),
// the handshake and the role's tools, and a job_next with obor serve down as a tool error. The notification is answered
// with nothing, and EOF (after the answers: the SDK drops a call still running at EOF, as a client that hung up wants)
// ends the server with exit 0. It runs as a lane worker's does: in the lane, no OBOR_AGENT.
func TestMcpBinaryServes(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	lane := p.PlainLane("L-01", "")
	p.Config() // the caller's name derives from it
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, oborBin, "mcp")
	cmd.Dir, cmd.WaitDelay = lane, 5*time.Second
	cmd.Env = append(os.Environ(), "OBOR_ROLE=worker", "OBOR_LANE=L-01", "OBOR_STATE_HOME="+p.Base+"/no-serve", callDown)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(stdin, strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"job_next","arguments":{}}}`,
		"",
	}, "\n"))
	type answer struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
	}
	lines := map[int]string{} // by id: the SDK answers calls concurrently, in any order
	answers := map[int]answer{}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(nil, 1<<20)
	for len(lines) < 3 && sc.Scan() {
		var a answer
		if err := json.Unmarshal(sc.Bytes(), &a); err != nil || a.ID < 1 || a.ID > 3 || lines[a.ID] != "" {
			t.Fatalf("answer %q: %v; want one answer each for ids 1-3", sc.Text(), err)
		}
		lines[a.ID], answers[a.ID] = sc.Text(), a
	}
	stdin.Close()
	if len(lines) != 3 {
		t.Fatalf("obor mcp: %d answers; want 3: %v", len(lines), lines)
	}
	if sc.Scan() {
		t.Errorf("obor mcp: a fourth line %q; want none (the notification gets no answer)", sc.Text())
	}
	if err := cmd.Wait(); err != nil || stderr.Len() > 0 {
		t.Fatalf("obor mcp at EOF: %v, stderr %q; want exit 0 and no stderr", err, stderr.String())
	}
	if !strings.Contains(lines[1], `"protocolVersion":"2025-06-18"`) || !strings.Contains(lines[1], `"serverInfo":{"name":"obor"`) {
		t.Errorf("initialize: %s; want the client's version and obor", lines[1])
	}
	if !strings.Contains(lines[2], `"name":"job_next"`) || !strings.Contains(lines[2], `"name":"task_done"`) ||
		strings.Contains(lines[2], `"name":"accept"`) {
		t.Errorf("tools/list: %s; want the worker's two tools only", lines[2])
	}
	var tool struct {
		Content []struct{ Text string } `json:"content"`
		IsError bool                    `json:"isError"`
	}
	if err := json.Unmarshal(answers[3].Result, &tool); err != nil || !tool.IsError || len(tool.Content) != 1 ||
		!strings.Contains(tool.Content[0].Text, "obor serve is not running") {
		t.Errorf("job_next, serve down: %s; want a tool error naming it", answers[3].Result)
	}
}
