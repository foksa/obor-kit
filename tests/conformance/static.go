//go:build conformance

// The static tier of the agent kinds (deep dive §6): help text, binary strings and on-disk files of the installed CLIs.
// No session, no model.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/config"
	pikind "obor/kinds/pi/kind"
)

const (
	claudeGo    = "kinds/claude/kind/kind.go"   // the Claude kind's source: its manifest
	claudeStart = "kinds/claude/kind/start.go"  // its start
	codexGo     = "kinds/codex/kind/kind.go"    // the Codex kind's source: its manifest
	codexStart  = "kinds/codex/kind/start.go"   // its start
	codexTurn   = "kinds/codex/kind/turn.go"    // its rollout reads
	opencodeGo  = "kinds/opencode/kind/kind.go" // the OpenCode kind's source
	piGo        = "kinds/pi/kind/kind.go"       // the pi kind's source
)

// kindOf is the agents.Kind name (the driver under test): a kit kind as obor links it (answered in process:
// livekinds.go); a project's plugin kind is a lab's (lab.kindOf).
func kindOf(name string) agents.Kind {
	if bin := config.KitKinds[name]; bin != "" {
		return agents.Plugins.Kind(name, bin, "")
	}
	panic("conformance: no agent kind " + name)
}

// output is the combined output of bin args, bounded by d.
func output(d time.Duration, bin string, args ...string) (string, error) {
	return outputEnv(d, nil, bin, args...)
}

// outputEnv is output with env replacing the inherited entries of the same name.
func outputEnv(d time.Duration, env []string, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = os.Environ()
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		cmd.Env = slices.DeleteFunc(cmd.Env, func(e string) bool { return strings.HasPrefix(e, k+"=") })
		cmd.Env = append(cmd.Env, kv)
	}
	b, err := cmd.CombinedOutput()
	return string(b), err
}

// tool is the installed CLI of kind name: its path and version. ok false: not installed (every id in ids SKIPs,
// naming where).
func tool(name string, ids map[string]string) (path, version string, ok bool) {
	path, err := exec.LookPath(name)
	if err != nil {
		for _, id := range names(ids) {
			report("SKIP", id, name+" is not installed", ids[id])
		}
		return "", "", false
	}
	v, _ := output(15*time.Second, path, "--version")
	version = versionOf(v)
	return path, version, true
}

// binaryHas reports which needles occur in the file at path (symlinks followed), read in chunks.
func binaryHas(path string, needles []string) (map[string]bool, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	found := map[string]bool{}
	longest := 0
	for _, n := range needles {
		longest = max(longest, len(n))
	}
	buf := make([]byte, 0, 4<<20)
	chunk := make([]byte, 4<<20)
	for {
		n, err := f.Read(chunk)
		buf = append(buf, chunk[:n]...)
		for _, needle := range needles {
			if !found[needle] && bytes.Contains(buf, []byte(needle)) {
				found[needle] = true
			}
		}
		if err == io.EOF {
			return found, nil
		}
		if err != nil {
			return found, err
		}
		if keep := longest - 1; len(buf) > keep {
			buf = append(buf[:0], buf[len(buf)-keep:]...)
		}
	}
}

// missing is the needles not in found, in their order.
func missing(needles []string, found map[string]bool) []string {
	var out []string
	for _, n := range needles {
		if !found[n] {
			out = append(out, n)
		}
	}
	return out
}

// helpOption is the text of the option flag in a --help listing: its line and the indented lines after it, up to the
// next option, joined by spaces; "" when no line starts with the flag.
func helpOption(help, flag string) string {
	lines := strings.Split(help, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if !strings.HasPrefix(t, flag+" ") && !strings.HasPrefix(t, flag+",") && t != flag {
			continue
		}
		text := t
		for _, next := range lines[i+1:] {
			n := strings.TrimSpace(next)
			if n == "" || strings.HasPrefix(n, "-") {
				break
			}
			text += " " + n
		}
		return text
	}
	return ""
}

// hasOption: some line of help lists flag as an option (first word, or after "-x, ").
func hasOption(help, flag string) bool {
	re := regexp.MustCompile(`(?m)^\s*(-\w, )?` + regexp.QuoteMeta(flag) + `\b`)
	return re.MatchString(help)
}

// hasSubcommand: some line of help lists sub as a subcommand (first word on an indented line, maybe "a, b").
func hasSubcommand(help, sub string) bool {
	re := regexp.MustCompile(`(?m)^\s+(\w[\w-]*, )?` + regexp.QuoteMeta(sub) + `(,|\s)`)
	return re.MatchString(help)
}

func claudeStatic() {
	ids := map[string]string{"CC-S1": at(claudeGo, "var efforts") + ", CAP §2.1", "CC-S2": "hooks/hooks.json, CAP §2.3",
		"CC-S3": ".claude-plugin/plugin.json, hooks/hooks.json"}
	path, _, ok := tool("claude", ids)
	if !ok {
		return
	}
	help, err := output(30*time.Second, path, "--help")
	if err != nil {
		report("FAIL", "CC-S1", "claude --help failed: "+firstLine(help+err.Error()), ids["CC-S1"])
	} else {
		ccS1(help, ids["CC-S1"])
	}
	ccS2(path, ids["CC-S2"])
	ccS3(path, ids["CC-S3"])
}

// ccS1: --effort lists exactly the driver's efforts; the flags the driver and the guard use are there.
func ccS1(help, where string) {
	want := kindOf("claude").Efforts()
	effort := helpOption(help, "--effort")
	m := regexp.MustCompile(`\(([^)]*)\)`).FindStringSubmatch(effort)
	var got []string
	if m != nil {
		for _, e := range strings.Split(m[1], ",") {
			got = append(got, strings.TrimSpace(e))
		}
	}
	if !slices.Equal(got, want) {
		report("FAIL", "CC-S1", fmt.Sprintf("--effort lists %q, the driver takes %q", got, want), where)
	} else {
		report("PASS", "CC-S1", "--effort lists exactly "+strings.Join(want, " "), where)
	}
	flags := []string{"--mcp-config", "--strict-mcp-config", "--settings", "--setting-sources", "--resume", "--session-id", "--print", "--permission-mode", "--plugin-dir"}
	var gone []string
	for _, f := range flags {
		if !hasOption(help, f) {
			gone = append(gone, f)
		}
	}
	if !regexp.MustCompile(`(?m)^\s*-p, --print\b`).MatchString(help) {
		gone = append(gone, "-p (short for --print)")
	}
	where = at(claudeStart, "func start(") + ", " + at(claudeGo, `"headless"`) + ", CAP §2.1"
	if len(gone) > 0 {
		report("FAIL", "CC-S1", "claude --help no longer lists "+strings.Join(gone, ", "), where)
		return
	}
	report("PASS", "CC-S1", "claude --help lists "+strings.Join(flags, ", ")+" and -p", where)
}

// ccS2: every event hooks/hooks.json names is a hook event of the installed claude. The hooks doc is online; the
// binary's strings are the offline proxy for its event list (an event name is a quoted string in its bundle).
func ccS2(path, where string) {
	b, err := os.ReadFile("hooks/hooks.json")
	if err != nil {
		report("FAIL", "CC-S2", "hooks/hooks.json: "+err.Error(), where)
		return
	}
	var f struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(b, &f); err != nil || len(f.Hooks) == 0 {
		report("FAIL", "CC-S2", "hooks/hooks.json names no hook events", where)
		return
	}
	events := names(f.Hooks)
	if fi, err := os.Stat(path); err != nil || fi.Size() < 1<<20 {
		report("SKIP", "CC-S2", "claude at "+path+" is no single binary to read the event names from", where)
		return
	}
	var needles []string
	for _, e := range events {
		needles = append(needles, `"`+e+`"`)
	}
	found, err := binaryHas(path, needles)
	if err != nil {
		report("FAIL", "CC-S2", "reading the claude binary: "+err.Error(), where)
		return
	}
	if gone := missing(needles, found); len(gone) > 0 {
		report("FAIL", "CC-S2", "hook events hooks/hooks.json names but the claude binary does not: "+strings.Join(gone, ", "), where)
		return
	}
	report("PASS", "CC-S2", "the claude binary names every hook event hooks/hooks.json uses: "+strings.Join(events, ", ")+
		" (binary strings, not the online hooks doc)", where)
}

// ccS3: the installed claude accepts this kit's plugin: `.claude-plugin/plugin.json` and hooks/hooks.json validate. Run
// from the repo root (toRepoRoot), so "." is the plugin root.
func ccS3(path, where string) {
	o, err := output(60*time.Second, path, "plugin", "validate", ".")
	if err != nil {
		report("FAIL", "CC-S3", "claude plugin validate: "+firstLine(o+err.Error()), where)
		return
	}
	if !strings.Contains(o, "Validation passed") {
		report("FAIL", "CC-S3", "claude plugin validate printed no \"Validation passed\": "+firstLine(o), where)
		return
	}
	report("PASS", "CC-S3", "claude plugin validate accepted the kit's plugin", where)
}

func codexStatic() {
	ids := map[string]string{
		"CX-S1": at(codexStart, "func start(") + ", CAP §3.1",
		"CX-S2": at(codexGo, "var efforts") + ", CAP §3.1",
		"CX-S3": at(codexTurn, "func LastTurn") + ", CAP §3.4",
	}
	path, _, ok := tool("codex", ids)
	if !ok {
		return
	}
	cxS1(path, ids["CX-S1"])
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		h, _ := os.UserHomeDir()
		home = filepath.Join(h, ".codex")
	}
	cxS2(filepath.Join(home, "models_cache.json"), ids["CX-S2"])
	cxS3(filepath.Join(home, "sessions"), ids["CX-S3"])
}

// cxS1: the flags and subcommands obor and the guard use, and the -c keys obor sets, in the codex binary.
func cxS1(path, where string) {
	help, err := output(30*time.Second, path, "--help")
	if err != nil {
		report("FAIL", "CX-S1", "codex --help failed: "+firstLine(help+err.Error()), where)
		return
	}
	var gone []string
	for _, f := range []string{"-m", "-c", "--no-daemon", "--strict-config"} {
		if !hasOption(help, f) {
			gone = append(gone, f)
		}
	}
	for _, s := range []string{"resume", "exec"} {
		if !hasSubcommand(help, s) {
			gone = append(gone, "subcommand "+s)
		}
	}
	if len(gone) > 0 {
		report("FAIL", "CX-S1", "codex --help no longer lists "+strings.Join(gone, ", "), where)
	} else {
		report("PASS", "CX-S1", "codex --help lists -m, -c, --no-daemon, --strict-config, resume, exec", where)
	}
	// The -c settings obor passes: the update check, the effort, obor's own server, and the role-class switches (the
	// user's plugins, app connectors and bundled skills and their skills off; no subagents). --strict-config rejects
	// a key path this Codex release does not know, so a rename shows here; a scratch CODEX_HOME keeps the reader's
	// own config out of it.
	keys := []string{
		"check_for_update_on_startup=false",
		"model_reasoning_effort=low",
		`mcp_servers.obor.command="obor"`,
		`mcp_servers.obor.env_vars=["OBOR_ROLE"]`,
		`mcp_servers.obor.default_tools_approval_mode="approve"`,
		"features.plugins=false",
		"features.apps=false",
		"skills.bundled.enabled=false",
		"agents.enabled=false",
		"skills.config=[]",
	}
	home, err := os.MkdirTemp("", "obor-conformance-codex-")
	if err != nil {
		report("FAIL", "CX-S1", "a scratch CODEX_HOME: "+err.Error(), where)
		return
	}
	defer os.RemoveAll(home)
	args := []string{"app-server", "--print-startup-config", "--strict-config"}
	keyNames := make([]string, len(keys))
	for i, k := range keys {
		args = append(args, "-c", k)
		keyNames[i], _, _ = strings.Cut(k, "=")
	}
	out, err := outputEnv(30*time.Second, []string{"CODEX_HOME=" + home}, path, args...)
	where = at(codexStart, "func start(") + ", CAP §3.2"
	switch {
	case err != nil:
		report("FAIL", "CX-S1", "the codex binary refuses a -c key obor sets: "+codexConfigError(out, err), where)
	default:
		report("PASS", "CX-S1", "the codex binary takes the -c keys obor sets: "+strings.Join(keyNames, ", "), where)
	}
}

// codexConfigError is why a strict-config run failed: Codex's JSON answer names the key it refuses.
func codexConfigError(out string, err error) string {
	var e struct {
		Error struct {
			Data struct {
				Detail string `json:"detail"`
			} `json:"data"`
		} `json:"error"`
	}
	if i := strings.IndexByte(out, '{'); i >= 0 {
		line, _, _ := strings.Cut(out[i:], "\n")
		_ = json.Unmarshal([]byte(line), &e)
	}
	if e.Error.Data.Detail != "" {
		return firstLine(e.Error.Data.Detail)
	}
	return firstLine(out + err.Error())
}

// cxS2: the efforts of the built-in (listed) models in Codex's models cache ⊆ the driver's efforts ⊆ their union.
func cxS2(cache, where string) {
	b, err := os.ReadFile(cache)
	if err != nil {
		report("SKIP", "CX-S2", "no models cache to read ("+err.Error()+")", where)
		return
	}
	var f struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
			Levels     []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		report("FAIL", "CX-S2", cache+" is not the models cache this check reads: "+err.Error(), where)
		return
	}
	efforts := kindOf("codex").Efforts()
	union := map[string]bool{}
	var unknown []string
	listed := 0
	for _, m := range f.Models {
		if m.Visibility != "list" {
			continue
		}
		listed++
		for _, l := range m.Levels {
			union[l.Effort] = true
			if !slices.Contains(efforts, l.Effort) {
				unknown = append(unknown, m.Slug+":"+l.Effort)
			}
		}
	}
	var unused []string
	for _, e := range efforts {
		if !union[e] {
			unused = append(unused, e)
		}
	}
	switch {
	case listed == 0:
		report("FAIL", "CX-S2", cache+" lists no built-in models", where)
	case len(unknown) > 0:
		report("FAIL", "CX-S2", "built-in models take efforts the driver refuses: "+strings.Join(unknown, ", "), where)
	case len(unused) > 0:
		report("FAIL", "CX-S2", "the driver takes efforts no built-in model has: "+strings.Join(unused, ", "), where)
	default:
		report("PASS", "CX-S2", fmt.Sprintf("the %d built-in models' efforts are exactly the driver's %s", listed, strings.Join(efforts, " ")), where)
	}
}

// cxS3: the newest real rollout: its first line is a session for the driver, LastTurn finds a turn in it, and a
// token_count's rate_limits window has the fields the driver reads.
func cxS3(sessions, where string) {
	var newest string
	var newestAt time.Time
	_ = filepath.WalkDir(sessions, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.ModTime().After(newestAt) {
			newest, newestAt = p, fi.ModTime()
		}
		return nil
	})
	if newest == "" {
		report("SKIP", "CX-S3", "no rollout under "+sessions, where)
		return
	}
	b, err := os.ReadFile(newest)
	if err != nil {
		report("FAIL", "CX-S3", err.Error(), where)
		return
	}
	k := kindOf("codex")
	first, _, _ := bytes.Cut(b, []byte("\n"))
	s, okSession := k.Session(first)
	_, okTurn := k.LastTurn(b)
	window := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() && !window {
		var l struct {
			Type    string `json:"type"`
			Payload struct {
				Type       string `json:"type"`
				RateLimits *struct {
					Primary *struct {
						UsedPercent *float64 `json:"used_percent"`
						ResetsAt    *int64   `json:"resets_at"`
					} `json:"primary"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Type != "event_msg" || l.Payload.Type != "token_count" {
			continue
		}
		if r := l.Payload.RateLimits; r != nil && r.Primary != nil && r.Primary.UsedPercent != nil && r.Primary.ResetsAt != nil {
			window = true
		}
	}
	name := filepath.Base(newest)
	var bad []string
	if !okSession {
		bad = append(bad, "line 1 is no session_meta Session reads")
	}
	if !okTurn {
		bad = append(bad, "LastTurn finds no turn")
	}
	if !window {
		bad = append(bad, "no token_count rate_limits.primary {used_percent, resets_at}")
	}
	if len(bad) > 0 {
		report("FAIL", "CX-S3", "newest rollout "+name+": "+strings.Join(bad, "; "), where)
		return
	}
	report("PASS", "CX-S3", "newest rollout "+name+": session "+s.ID+", a last turn, a rate_limits window", where)
}

func opencodeStatic() {
	ids := map[string]string{
		"OC-S1": at(opencodeGo, "func start(") + ", " + at(opencodeGo, `"headless"`) + ", CAP §4.1",
		"OC-S2": "opencode/obor.js, CAP §4.3",
	}
	path, _, ok := tool("opencode", ids)
	if !ok {
		return
	}
	help, err := output(30*time.Second, path, "--help")
	if err != nil {
		report("FAIL", "OC-S1", "opencode --help failed: "+firstLine(help+err.Error()), ids["OC-S1"])
	} else {
		ocS1(help, ids["OC-S1"])
	}
	nodeTests("OC-S2", "opencode/obor.js", "opencode/obor.test.js", ids["OC-S2"])
}

// ocS1: the TUI's flags obor uses, still no --model (the model goes by the start's env), and the subcommands
// the guard denies as headless (kinds/opencode/kind.go describe's headless: run, acp, serve, api).
func ocS1(help, where string) {
	flags, _, _ := strings.Cut(help, "GLOBAL FLAGS") // the TUI command's own flags
	var gone []string
	for _, f := range []string{"--standalone", "--auto", "--prompt", "--session"} {
		if !hasOption(flags, f) {
			gone = append(gone, f)
		}
	}
	for _, sub := range []string{"run", "acp", "serve", "api"} {
		if !hasSubcommand(help, sub) {
			gone = append(gone, "subcommand "+sub)
		}
	}
	if len(gone) > 0 {
		report("FAIL", "OC-S1", "opencode --help no longer lists "+strings.Join(gone, ", "), where)
	} else {
		report("PASS", "OC-S1", "opencode --help lists --standalone, --auto, --prompt, --session and the subcommands the guard denies as headless (run, acp, serve, api)", where)
	}
	where = at(opencodeGo, "func start(") + ", CAP §4.1"
	if hasOption(flags, "--model") || hasOption(flags, "-m") {
		report("WARN", "OC-S1", "the TUI command takes --model now: the start env's plugin path for the model can retire", where)
		return
	}
	report("PASS", "OC-S1", "the TUI command still takes no --model (the model goes through the start's env and obor.js)", where)
}

// nodeTests is node parsing js and running its unit tests (OC-S2 and PI-S2): the extension's behaviour is tested only
// there, and node is the one requirement.
func nodeTests(id, js, tests, where string) {
	node, err := exec.LookPath("node")
	if err != nil {
		report("SKIP", id, "node is not installed", where)
		return
	}
	if o, err := output(30*time.Second, node, "--check", js); err != nil {
		report("FAIL", id, "node --check "+js+": "+firstLine(o+err.Error()), where)
		return
	}
	o, err := output(120*time.Second, node, "--test", tests)
	if err != nil {
		report("FAIL", id, "node --test "+tests+": "+lastLines(o, 3), where)
		return
	}
	report("PASS", id, "node --check "+js+" and node --test "+tests+": "+testCount(o), where)
}

// lastLines is the last n non-empty lines of s, joined by " / ".
func lastLines(s string, n int) string {
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines[max(0, len(lines)-n):], " / ")
}

// testCount is node --test's "pass N" summary line ("" when there is none).
func testCount(o string) string {
	for _, l := range strings.Split(o, "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "ℹ")); strings.HasPrefix(l, "pass ") {
			return l
		}
	}
	return "passed"
}

func piStatic() {
	ids := map[string]string{
		"PI-S1": at(piGo, "func describe(") + ", " + at(piGo, "var efforts") + ", pi-probes P1, P8",
		"PI-S2": "pi/obor.js, pi/obor.test.js",
		"PI-S3": "pi/obor.js, pi/verified-version, tests/conformance/pi_paths.mjs",
	}
	// The extension's tests run wherever node is, pi installed or not: they are its behaviour's only test.
	nodeTests("PI-S2", "pi/obor.js", "pi/obor.test.js", ids["PI-S2"])
	path, version, ok := tool("pi", map[string]string{"PI-S1": ids["PI-S1"], "PI-S3": ids["PI-S3"]})
	if !ok {
		return
	}
	if help, err := output(30*time.Second, path, "--help"); err != nil {
		report("FAIL", "PI-S1", "pi --help failed: "+firstLine(help+err.Error()), ids["PI-S1"])
	} else {
		piS1(help, ids["PI-S1"])
	}
	piS3(path, version, ids["PI-S3"])
}

// piS3: the path the guard checks for a write or an edit is the path the installed pi writes: piPath against the
// installed pi's resolveToCwd (dist/core/tools/path-utils.js), over the forms toolEvent maps
// (tests/conformance/pi_paths.mjs). A row that finds no pi package to read FAILs: it proves nothing.
func piS3(path, version, where string) {
	node, err := exec.LookPath("node")
	if err != nil {
		report("SKIP", "PI-S3", "node is not installed", where)
		return
	}
	verified := verifiedPiVersion()
	if verified == "" {
		report("FAIL", "PI-S3", "pi/verified-version names no pi version: the row has nothing to check pi against", where)
		return
	}
	o, err := output(60*time.Second, node, "tests/conformance/pi_paths.mjs", path)
	if err != nil {
		report("FAIL", "PI-S3", "tests/conformance/pi_paths.mjs: "+firstLine(o+err.Error()), where)
		return
	}
	var r piPathsResult
	if err := json.Unmarshal([]byte(o), &r); err != nil {
		report("FAIL", "PI-S3", "tests/conformance/pi_paths.mjs printed no rows: "+firstLine(o), where)
		return
	}
	status, fact := piPathsVerdict(r, version, verified)
	report(status, "PI-S3", fact, where)
}

// verifiedPiVersion is the pi version pi/verified-version names ("" when it names none).
func verifiedPiVersion() string {
	b, err := os.ReadFile("pi/verified-version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// piS1: the flags the kind's start and its live tier use, the --thinking levels and the headless subcommands are
// pi's own: the kind's manifest (describe, asked of the kind itself) against the installed CLI's help.
func piS1(help, where string) {
	out, err := pikind.Handle("describe", []byte(`{"version":1}`))
	if err != nil {
		report("FAIL", "PI-S1", "the pi kind's describe: "+err.Error(), where)
		return
	}
	var m struct {
		Efforts  []string `json:"efforts"`
		Headless struct {
			PrintFlag   bool     `json:"print_flag"`
			Flags       []string `json:"flags"`
			Subcommands []string `json:"subcommands"`
		} `json:"headless"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		report("FAIL", "PI-S1", "the pi kind's manifest: "+err.Error(), where)
		return
	}
	var gone []string
	for _, f := range []string{"--approve", "--extension", "--model", "--thinking", "--name", "--list-models", "--session-id", "--session-dir", "--offline"} {
		if !hasOption(help, f) {
			gone = append(gone, f)
		}
	}
	if m.Headless.PrintFlag && !hasOption(help, "--print") {
		gone = append(gone, "--print")
	}
	for _, f := range m.Headless.Flags {
		if !hasOption(help, f) {
			gone = append(gone, f)
		}
	}
	for _, sub := range m.Headless.Subcommands {
		if !piSubcommand(help, sub) {
			gone = append(gone, "subcommand "+sub)
		}
	}
	if levels := piThinking(help); !slices.Equal(levels, m.Efforts) {
		gone = append(gone, fmt.Sprintf("--thinking lists %q, the manifest takes %q", levels, m.Efforts))
	}
	if len(gone) > 0 {
		report("FAIL", "PI-S1", "pi --help no longer matches the pi kind's manifest: "+strings.Join(gone, ", "), where)
		return
	}
	report("PASS", "PI-S1", "pi --help lists the kind's flags, its --thinking levels ("+strings.Join(m.Efforts, " ")+") and its headless subcommands ("+strings.Join(m.Headless.Subcommands, " ")+")", where)
}

// piSubcommand: pi's Commands listing names sub as `pi <sub> …`.
func piSubcommand(help, sub string) bool {
	return regexp.MustCompile(`(?m)^\s+pi\s+` + regexp.QuoteMeta(sub) + `(,|\s)`).MatchString(help)
}

// piThinking is the --thinking option's level list ("Set thinking level: off, minimal, …"), or nil.
func piThinking(help string) []string {
	_, list, ok := strings.Cut(helpOption(help, "--thinking"), "Set thinking level:")
	if !ok {
		return nil
	}
	var levels []string
	for _, l := range strings.Split(list, ",") {
		levels = append(levels, strings.TrimSpace(l))
	}
	return levels
}
