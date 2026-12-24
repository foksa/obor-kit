//go:build conformance

// Command conformance checks the facts obor's drivers depend on in the tools they drive (deep dive §6:
// docs/research/agent-driver-deep-dive.md §6, the cases' design). It is a
// program behind the conformance build tag, outside `go test ./...`: run it with
// `make conformance [KIND=herdr|claude|codex|opencode|agy|pi|plugin|hc|rex] [TIER=static|live] [TURN=1]
// [TERMINAL=herdr|hc|rex]` (plugin: the kind protocol against a shell-script kind, static only; hc and rex: the probes of
// live_hc.go and live_rex.go, live only, run only when named; TERMINAL=hc or rex: the live tier's agent kinds start on hc (live_hcterm.go) or Rex (live_rexterm.go)
// instead of herdr; TERMINAL=herdr: each kind's worker started through obor's herdr adapter for the while-working row
// WW-L1 alone (live_working.go), which the hc and Rex tiers run too; FIT=1 with a TERMINAL: the Fit row FIT-L1 on the
// shell, no agent started, live_fit.go;
// NEWLINE=1 with a TERMINAL: the newline row NL-L1, the bytes each key a new line could be reaches a byte reader on the
// shell with, no agent started, live_newline.go; SERVER=1 with KIND=herdr: obor's start of a herdr server alone,
// live_server.go; ROLES=1 with KIND=rex: the role pane rows alone, serve and obor restart opening a missing role pane,
// live_rexroles.go; WAITS=1 with KIND=claude and TURN=1: the WAIT-claude rows alone, Claude's hooks around a wait on the
// owner, on a session of their own, live_waits_claude.go; the WAIT matrices run only when WAITS is set). Each check
// prints one line,
// `PASS|FAIL|SKIP|WARN <id> <fact> (<driver file:line>, CAP §x)`, and the last line sums them (CAP:
// docs/research/agent-cli-and-herdr-capabilities.md, the tools' facts).
// The exit status is 1 when any check FAILs. A tool that is not installed, or a check that cannot run (no auth, no
// TURN), SKIPs with why.
//
// Tiers: static (static.go and herdrStatic here: schema, help text, binary strings, files; no session, no model, and
// hooks.go: one row per kind's hook transport, the shim's and OpenCode's against a stub guard and agy's through the
// obor this tree builds; guard_transport.go: the shared row, every transport's answer to the calls the guard must
// deny) and live (live.go: one throwaway herdr session per kind, the agents started interactively in its panes; model
// calls only with TURN=1, a "Reply with exactly OK" after each of the interrupt row's two turns per kind). Two kinds'
// live tiers always make the calls their rows need: pi's extension's proof (a listed MCP tool, the guard's block, the
// Stop hook's block) is one tiny prompt on the
// cheapest Anthropic model, and its two resume rows (PI-L8, PI-L9) one each, so `TIER=live KIND=pi` always makes those
// three calls (TURN=1 adds the inbox row's turn); claude's CC-L10 (a worker's start, one job_next turn and its tool
// list) is one turn on the kind's starter model, so `TIER=live KIND=claude` makes that one call.
//
// WAITS=1 with KIND=opencode, agy or pi and TURN=1 runs the WAIT-<kind> rows alone: the kind's own events for a wait on
// the owner (live_waits.go); without WAITS no matrix runs.
//
// GUARDS=1 with KIND=codex and TURN=1 runs the GUARD-codex rows alone: what Codex's hooks can deny and hand the model
// (live_guard_codex.go); GUARDS=shell,mcp the named steps.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"obor/internal/herdr"
)

// out is this run's output.
var out = newRun(os.Stdout)

// report prints one check line.
func report(status, id, fact, where string) { out.report(status, id, fact, where) }

// cliReport is report for the static herdr rows: they read the installed herdr CLI's bundled schema, not a running server
// (H-L8 pings a running one).
func cliReport(status, id, fact, where string) {
	report(status, id, "installed herdr CLI: "+fact, where)
}

// at is "file:line" of the first line in file (relative to the repo root) containing needle; the bare file when none.
func at(file, needle string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return file
	}
	for i, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, needle) {
			return file + ":" + strconv.Itoa(i+1)
		}
	}
	return file
}

// kinds are the kinds the suite checks, in the order a run without KIND takes them.
var kinds = []string{"herdr", "claude", "codex", "opencode", "agy", "pi"}

func main() {
	kind, tier, turn := os.Getenv("KIND"), os.Getenv("TIER"), os.Getenv("TURN") == "1"
	if tier == "" {
		tier = "static"
	}
	if err := toRepoRoot(); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL conformance:", err)
		os.Exit(2)
	}
	if kind == "rex" { // the Rex rows (live_rex.go): live only, and only when named
		if tier == "live" {
			rexLive()
		} else {
			report("SKIP", "REX", "Rex has rows in the live tier only (TIER=live)", "tests/conformance/live_rex.go")
		}
		fmt.Println(out.summary())
		if out.failed() {
			os.Exit(1)
		}
		return
	}
	if kind == "keys" || kind == "dialogs" || kind == "access" { // the agent console's probes (live_dialogs.go): live only, and only when named
		if tier == "live" {
			probes(kind, turn)
		} else {
			report("SKIP", "DLG", "the console probes run in the live tier only (TIER=live)", "tests/conformance/live_dialogs.go")
		}
		fmt.Println(out.summary())
		if out.failed() {
			os.Exit(1)
		}
		return
	}
	if kind == "start" { // the agent console's start probe (live_start.go): live only, and only when named
		if tier == "live" {
			startProbe(turn)
		} else {
			report("SKIP", "ST", "the start probe runs in the live tier only (TIER=live)", startPlan)
		}
		fmt.Println(out.summary())
		if out.failed() {
			os.Exit(1)
		}
		return
	}
	if kind == "hc" { // the hc probes (live_hc.go): live only, and only when named
		if tier == "live" {
			hcLive(turn)
		} else {
			report("SKIP", "HC", "hc has probes in the live tier only (TIER=live)", "tests/conformance/live_hc.go")
		}
		fmt.Println(out.summary())
		if out.failed() {
			os.Exit(1)
		}
		return
	}
	all := kinds
	if tier == "static" { // the kind protocol has no live tier: its kind is a script, no CLI (plugin.go)
		all = append(all[:len(all):len(all)], "plugin", "herdrapp")
	}
	run := all
	if kind != "" {
		run = nil
		for _, k := range all {
			if k == kind {
				run = []string{k}
			}
		}
		if run == nil {
			report("SKIP", "kind", "no checks for kind "+kind+" (kinds: "+strings.Join(all, " ")+")", "tests/conformance")
		}
	}
	switch tier {
	case "static":
		for _, k := range run {
			static[k]()
		}
		hookTransports()  // one row per hook transport, whichever kinds the run names
		guardTransports() // the shared row: every transport's answer to the calls the guard must deny
	case "live":
		switch os.Getenv("TERMINAL") { // the kinds' starts on hc (live_hcterm.go) or Rex (live_rexterm.go); herdr otherwise
		case "hc":
			liveOnHC(run, turn)
		case "rex":
			liveOnRex(run, turn)
		case "herdr":
			liveOnHerdr(run, turn)
		default:
			live(run, turn)
		}
	default:
		report("SKIP", "tier", "no tier "+tier+" (tiers: static, live)", "tests/conformance")
	}
	fmt.Println(out.summary())
	if out.failed() {
		os.Exit(1)
	}
}

// static is each kind's static tier.
var static = map[string]func(){"herdr": herdrStatic, "claude": claudeStatic, "codex": codexStatic, "opencode": opencodeStatic,
	"agy": agyStatic, "pi": piStatic, "plugin": pluginStatic, "herdrapp": herdrappStatic}

// toRepoRoot moves to the directory holding go.mod, so the driver files named in the lines resolve.
func toRepoRoot() error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return os.Chdir(d)
		}
		if filepath.Dir(d) == d {
			return fmt.Errorf("no go.mod above %s", dir)
		}
	}
}

// schema is the part of `herdr api schema --json` the checks read.
type schema struct {
	Protocol int `json:"protocol"`
	Schemas  struct {
		Request struct {
			OneOf []struct {
				Properties struct {
					Method struct {
						Const string `json:"const"`
					} `json:"method"`
					Params struct {
						Ref string `json:"$ref"`
					} `json:"params"`
				} `json:"properties"`
			} `json:"oneOf"`
			Defs map[string]def `json:"$defs"`
		} `json:"request"`
		Success struct {
			Defs map[string]def `json:"$defs"`
		} `json:"success_response"`
	} `json:"schemas"`
}

// def is a JSON schema object: its property names and required ones (oneOf: the variants).
type def struct {
	Properties map[string]json.RawMessage `json:"properties"`
	Required   []string                   `json:"required"`
	OneOf      []def                      `json:"oneOf"`
}

func (d def) requires(name string) bool {
	for _, r := range d.Required {
		if r == name {
			return true
		}
	}
	return false
}

func herdrStatic() {
	const sock = "internal/herdr/socket.go"
	path, err := exec.LookPath("herdr")
	if err != nil {
		report("SKIP", "H-S1", "herdr is not installed", sock+", CAP §5.1")
		report("SKIP", "H-S2", "herdr is not installed", at(sock, "func checkProtocol")+", CAP §5.1")
		return
	}
	version := herdrVersion(path)
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(path, "api", "schema", "--json")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		cliReport("FAIL", "H-S1", "herdr api schema --json failed: "+strings.TrimSpace(firstLine(stderr.String()+err.Error())), sock+", CAP §5.1")
		return
	}
	var s schema
	if err := json.Unmarshal(stdout.Bytes(), &s); err != nil || len(s.Schemas.Request.OneOf) == 0 {
		cliReport("FAIL", "H-S1", "herdr api schema --json is not the schema obor reads (no request methods)", sock+", CAP §5.1")
		return
	}
	methodParams(s, sock)
	subscriptions(s, sock)
	protocol(s, version)
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return l
}

func herdrVersion(path string) string {
	b, err := exec.Command(path, "--version").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimPrefix(strings.TrimSpace(string(b)), "herdr ")
}

// methodParams is H-S1 for requests: each method in herdr.Sent is in the schema and takes every param obor sends.
func methodParams(s schema, sock string) {
	params := map[string]string{} // method → its params def name
	for _, m := range s.Schemas.Request.OneOf {
		params[m.Properties.Method.Const] = strings.TrimPrefix(m.Properties.Params.Ref, "#/schemas/request/$defs/")
	}
	for _, method := range names(herdr.Sent) {
		where := at("internal/herdr/contract.go", `"`+method+`":`) + ", CAP §5.1"
		ref, ok := params[method]
		if !ok {
			cliReport("FAIL", "H-S1", "method "+method+" is not in herdr's schema", where)
			continue
		}
		d := s.Schemas.Request.Defs[ref]
		var missing []string
		for _, p := range herdr.Sent[method] {
			if _, ok := d.Properties[p]; !ok {
				missing = append(missing, p)
			}
		}
		if len(missing) > 0 {
			cliReport("FAIL", "H-S1", fmt.Sprintf("method %s has no param %s in %s", method, strings.Join(missing, ", "), ref), where)
			continue
		}
		cliReport("PASS", "H-S1", fmt.Sprintf("method %s takes %s", method, paramList(herdr.Sent[method])), where)
	}
}

func paramList(p []string) string {
	if len(p) == 0 {
		return "no params"
	}
	return strings.Join(p, ", ")
}

// subscriptions is H-S1 for events.subscribe: each type obor subscribes to exists with its params, and
// pane.agent_status_changed still requires pane_id (the stream subscribes one pane at a time).
func subscriptions(s schema, sock string) {
	variants := map[string]def{}
	if sub, ok := s.Schemas.Request.Defs["Subscription"]; ok {
		for _, v := range sub.OneOf {
			var ty struct {
				Const string `json:"const"`
			}
			_ = json.Unmarshal(v.Properties["type"], &ty)
			variants[ty.Const] = v
		}
	}
	for _, typ := range names(herdr.SentSubscriptions) {
		where := at("internal/herdr/contract.go", `"`+typ+`":`) + ", CAP §5.1"
		v, ok := variants[typ]
		if !ok {
			cliReport("FAIL", "H-S1", "subscription type "+typ+" is not in herdr's schema", where)
			continue
		}
		var missing []string
		for _, p := range herdr.SentSubscriptions[typ] {
			if _, ok := v.Properties[p]; !ok {
				missing = append(missing, p)
			}
		}
		if len(missing) > 0 {
			cliReport("FAIL", "H-S1", fmt.Sprintf("subscription %s has no param %s", typ, strings.Join(missing, ", ")), where)
			continue
		}
		if typ == "pane.agent_status_changed" && !v.requires("pane_id") {
			cliReport("FAIL", "H-S1", "subscription pane.agent_status_changed no longer requires pane_id: the per-pane subscribe is outdated", where)
			continue
		}
		cliReport("PASS", "H-S1", fmt.Sprintf("subscription %s takes %s", typ, paramList(herdr.SentSubscriptions[typ])), where)
	}
}

// protocol is H-S2: the schema's protocol against obor's, and the capabilities herdr declares in ping's answer. A
// newer protocol is a WARN (herdr ignores unknown fields on both sides; H-S1 guards what obor sends), an older one a FAIL.
func protocol(s schema, version string) {
	where := at("internal/herdr/socket.go", "func checkProtocol") + ", CAP §5.1"
	var caps []string
	if c, ok := s.Schemas.Success.Defs["ServerCapabilities"]; ok {
		caps = names(c.Properties)
	}
	fact := fmt.Sprintf("herdr %s bundles the schema of protocol %d (obor needs >= %d); capabilities in it: %s", version, s.Protocol, herdr.Protocol, paramList(caps))
	switch {
	case s.Protocol < herdr.Protocol:
		cliReport("FAIL", "H-S2", fact, where)
	case s.Protocol > herdr.Protocol:
		cliReport("WARN", "H-S2", fact+"; newer than obor's, accepted: H-S1 guards what obor sends, read herdr's release notes for the rest", where)
	default:
		cliReport("PASS", "H-S2", fact, where)
	}
}
