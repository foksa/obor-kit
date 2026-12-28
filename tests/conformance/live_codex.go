//go:build conformance

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
)

// codexAllow is the environment Codex gives an MCP server besides env_vars and env (CAP §3.2: DEFAULT_ENV_VARS).
var codexAllow = []string{"HOME", "LOGNAME", "PATH", "SHELL", "USER", "__CF_USER_TEXT_ENCODING", "LANG", "LC_ALL", "TERM", "TMPDIR", "TZ"}

// codexLive: on a scratch CODEX_HOME (auth.json copied, removed after; a config.toml with the model and the scratch
// dirs trusted), a start with --no-daemon and then one without, each with --strict-config: CX-L1 per start, CX-L2,
// H-L1; with TURN=1 one turn on the first (CX-L3); then H-L11 on a third start, whose home holds the user's hooks.json
// (herdr's Codex integration) for that start alone.
func codexLive(l *lab, turn bool) {
	k := kindOf("codex")
	src := os.Getenv("CODEX_HOME")
	if src == "" {
		home, _ := os.UserHomeDir()
		src = filepath.Join(home, ".codex")
	}
	auth, err := os.ReadFile(filepath.Join(src, "auth.json"))
	if err != nil {
		skipAll("codex", "no Codex auth to copy ("+filepath.Join(src, "auth.json")+")")
		return
	}
	codexHome := filepath.Join(l.root, "codex-home")
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		report("FAIL", "CX-L1", err.Error(), "deep dive §6")
		return
	}
	authCopy := filepath.Join(codexHome, "auth.json")
	l.cleanups = append(l.cleanups, func() { _ = os.Remove(authCopy) })
	if err := os.WriteFile(authCopy, auth, 0o600); err != nil {
		report("FAIL", "CX-L1", err.Error(), "deep dive §6")
		return
	}
	config := ""
	if b, err := os.ReadFile(filepath.Join(src, "config.toml")); err == nil {
		if m := regexp.MustCompile(`(?m)^model\s*=.*$`).Find(b); m != nil {
			config = string(m) + "\n"
		}
	}
	for _, dir := range []string{l.lane, l.main, l.root} {
		config += fmt.Sprintf("\n[projects.%q]\ntrust_level = \"trusted\"\n", dir)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(config), 0o600); err != nil {
		report("FAIL", "CX-L1", err.Error(), "deep dive §6")
		return
	}

	if os.Getenv("WAITS") != "" { // the rows of Codex's hooks for a wait on the owner alone (live_waits_codex.go)
		cxWaits(l, codexHome, turn)
		delete(answerKinds, "codex") // no AN rows after them
		return
	}
	if os.Getenv("GUARDS") != "" { // the rows of what Codex's hooks can deny and hand in alone (live_guard_codex.go)
		if len(guardWanted("own")) > 0 {
			cxGuardOwn(l, codexHome, turn)
		}
		if len(guardWanted("lead")) > 0 {
			cxGuardLead(l, codexHome, turn)
		}
		cxGuards(l, codexHome, turn, guardWanted(cxGuardStepNames()...))
		delete(answerKinds, "codex")
		return
	}
	pane, err := l.workspace("conf", l.lane)
	if err != nil {
		report("FAIL", "CX-L1", "no workspace in the throwaway session: "+err.Error(), "deep dive §6")
		return
	}
	paneEnv := map[string]string{"CODEX_HOME": codexHome, "OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane,
		"OBOR_CONF_PANE_ONLY": "1"}
	if st, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "CX-L1", fmt.Sprintf("the env line failed (status %d, %v)", st, err), at(launchGo, "func envLine"))
		return
	}
	st := k.Stop()
	where2 := at(codexGo, `"not_ready":`) + ", " + at(codexGo, `"stop":`) + ", CAP §3.6"
	whereT := at("internal/launch/session.go", "func") + ", F4.5"
	quit := func(report2 bool) {
		code, err := l.quit(pane, st)
		switch {
		case err != nil || code != 0:
			if report2 {
				report("FAIL", "CX-L2", fmt.Sprintf("%s: exit status %d (%v)", st.Quit, code, orOK(err)), where2)
			}
			l.stopAgent(pane)
		case report2:
			report("PASS", "CX-L2", recipeFact(st)+" exits with status 0", where2)
		}
	}

	// 1: --no-daemon (with TURN=1 the turn).
	first, ok := l.codexStart(k, pane, "--no-daemon", []string{"--strict-config"}, false)
	switch {
	case !ok:
		report("SKIP", "CX-L3", "codex did not start", whereT)
	case turn:
		cxTurn(l, pane, codexHome, first)
	default:
		report("SKIP", "CX-L3", "needs TURN=1 (a model call)", whereT)
	}
	// CX-L6: a working agent interrupted through obor's own interrupt stays running and takes the next prompt.
	if ok {
		interruptLiveRow(l, pane, "codex", "CX-L6", turn)
	} else {
		report("SKIP", "CX-L6", "codex did not start", whereT)
	}
	if ok {
		quit(true)
	}

	// 2: the default (an eligible session may attach to Codex's daemon).
	l.fresh()
	if _, ok := l.codexStart(k, pane, "default (no --no-daemon)", []string{"--strict-config"}, true); ok {
		quit(false)
		if left := l.stragglers(); len(left) > 0 {
			var ps []string
			for _, p := range left {
				ps = append(ps, fmt.Sprintf("%s(%d)", p.name, p.pid))
			}
			out.note("codex: after /quit these processes still ran on the scratch CODEX_HOME (a daemon?): " + strings.Join(ps, ", "))
		}
	}

	// 3: H-L11 (H7): herdr's agent_session on a fresh --no-daemon start whose CODEX_HOME has the integration.
	hL11Start(l, k, pane, codexHome, src, turn)

	// 4: the repository's own server: CX-L3 reads the first turn's rollout.
	cxL4(l, pane, codexHome, turn)

	// 4b: the project's skill on the shipped worker start (CX-L5).
	cxL5(l, pane, codexHome, turn)

	// 4c: Codex's sandbox runs obor show from the lane, into the main checkout's shown folder (CX-L7).
	if ok {
		cxL7(l, pane, codexHome, turn)
	} else {
		report("SKIP", "CX-L7", "codex did not start", whereT)
	}

	// 4d: a start with no prompt, then its resume, hear of obor show from obor's SessionStart hook (CX-L8).
	if ok {
		cxL8(l, pane, codexHome, turn)
	} else {
		report("SKIP", "CX-L8", "codex did not start", whereT)
	}

	// 5: H-L14: a start with a first prompt that keeps codex working, then the same right after its exit.
	l.stopAgent(pane)
	hL14(l, "codex", pane, codexArgv(k, agents.Start{Kit: l.kit, Args: []string{"--strict-config"}, Prompt: hL14Prompt}),
		turn)

	// 6: WAIT-codex: obor's hooks report Codex's questions to serve.
	l.stopAgent(pane)
	cxWaitRow(l, pane, codexHome, turn)

	// 7: GUARD-codex: obor's guard refuses a worker's calls, and its start keeps the shell from taking typed text.
	cxGuardOwn(l, codexHome, turn)
	cxGuards(l, codexHome, turn, []string{"stdin-no-tty", "fail-block"})
}

// cxWaitRow is WAIT-codex: the shipped worker start (launchOf: the real kit, so its wait hooks and their hashes) asks one
// background question (request_user_input_async) and, on a model that has only the blocking tool and in Plan mode, one
// blocking question; the row answers each by its digit (2, Green), and serve (the lab's stub) gets each one's start and
// end from the hooks. A start whose hooks Codex does not trust is a FAIL naming it. A model that opens no dialog SKIPs
// the row, never WARN or PASS (scripts/conformance-live records a version only with no fail or skip).
func cxWaitRow(l *lab, pane, codexHome string, turn bool) {
	const id = "WAIT-codex"
	where := at("kinds/codex/kind/hook.go", "func HookArgs(") + ", " + at("kinds/codex/kind/hook.go", "func WaitEvents(")
	if !turn {
		report("SKIP", id, "needs TURN=1 (model calls)", where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", id, "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", id, err.Error(), where)
		return
	}
	start, err := l.launchOf("codex", "luna", real, nil, func(k string) string {
		if k == "CODEX_HOME" {
			return codexHome
		}
		return os.Getenv(k)
	})
	if err != nil {
		report("FAIL", id, "the launch of luna cannot be built: "+err.Error(), where)
		return
	}
	model := slices.Index(start.argv, "-m") + 1
	if model == 0 || model == len(start.argv) {
		report("FAIL", id, fmt.Sprintf("the launch names no model: %q", start.argv), where)
		return
	}
	blocking := slices.Clone(start.argv)
	blocking[model] = cxBlockingModel
	status, facts := "PASS", []string{}
	for _, q := range []struct {
		name string
		argv []string
		plan bool
	}{{"background", start.argv, false}, {"blocking", blocking, true}} {
		st, fact := cxWaitQuestion(l, pane, q.name, q.argv, q.plan)
		facts = append(facts, q.name+": "+fact)
		if st == "FAIL" || status == "PASS" {
			status = st
		}
	}
	report(status, id, strings.Join(facts, "; "), where)
}

// cxWaitQuestion is one question of WAIT-codex in a Codex of its own started with argv (plan: put in Plan mode first):
// PASS, FAIL or SKIP (no dialog opened) and what it saw.
func cxWaitQuestion(l *lab, pane, name string, argv []string, plan bool) (status, fact string) {
	t0 := time.Now()
	s := l.start("conf-codex-wait-"+name, "codex", pane, argv, 30*time.Second)
	defer func() {
		for i := 0; i < 4; i++ { // a turn still open, or a question left
			if a, err := l.agent(pane); err != nil || a.Status == "idle" || a.Status == "done" {
				break
			}
			_ = l.keys(pane, port.KeyEsc)
			time.Sleep(3 * time.Second)
		}
		if code, err := l.quit(pane, l.kindOf("codex").Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
	}()
	ready := l.readyAfter(s, t0, "idle")
	time.Sleep(2 * time.Second) // the hooks' review shows after the terminal's first idle
	if screen := l.visible(pane); cxWaitFrame(screen) == cxReview {
		return "FAIL", "Codex refused a hash of obor's hooks (kind.HookHash), so the start stops at its review: " + tail(screen, 8)
	}
	if ready == 0 || l.atShell(pane) {
		return "FAIL", "codex did not come up: " + answer(s) + "; " + tail(l.visible(pane), 6)
	}
	prompt := func(text string) error {
		_, err := l.call("agent.prompt", map[string]any{"target": pane, "text": text}, 15*time.Second)
		return err
	}
	if plan {
		if err := prompt("/plan"); err != nil {
			return "FAIL", "/plan: " + err.Error()
		}
		time.Sleep(3 * time.Second)
	}
	before := len(l.app.waitReqs())
	waits := func() []wire.WaitReq { return l.app.waitReqs()[before:] }
	tool := cxAsyncTool
	if plan {
		tool = cxBlockingTool
	}
	if err := prompt("[obor conf] " + fmt.Sprintf(cxWaitAsk, tool)); err != nil {
		return "FAIL", "agent.prompt: " + err.Error()
	}
	turnEnded := func() bool { // the prompt's own turn event is the first
		n := 0
		for _, w := range waits() {
			if w.Event == wire.WaitTurn {
				n++
			}
		}
		return n > 1
	}
	frame := ""
	poll(120*time.Second, func() bool {
		frame = cxWaitFrame(l.visible(pane))
		return frame != "" || turnEnded()
	})
	if frame == "" {
		if w := firstWait(waits(), wire.WaitStart); w != nil && !turnEnded() {
			return "FAIL", "a wait start reached serve but no dialog showed; waits: " + waitsFact(waits())
		}
		return "SKIP", "the model opened no dialog, or did not wait for its answer: " + tail(l.visible(pane), 6)
	}
	time.Sleep(2 * time.Second)
	// The open wait is the newest start: a question call Codex refused (a tool of another mode) started one before it.
	var start, end *wire.WaitReq
	for _, w := range waits() {
		switch w.Event {
		case wire.WaitStart:
			start, end = &w, nil
		case wire.WaitEnd:
			end = &w
		}
	}
	switch {
	case start == nil:
		return "FAIL", "the dialog " + frame + " showed and no wait start reached serve; waits: " + waitsFact(waits())
	case start.Agent != "cf-l-01" || start.Type != agents.DialogQuestion || start.ID == "" || start.Session == "" ||
		!strings.Contains(strings.ToLower(start.Text), "colour") || start.Background == plan:
		return "FAIL", fmt.Sprintf("the wait start %+v: want cf-l-01's question with its id and text, background %t", *start, !plan)
	case end != nil:
		return "FAIL", "the wait ended before the answer; waits: " + waitsFact(waits())
	}
	if frame == cxHeld {
		if err := l.keys(pane, port.KeyShiftLeft); err != nil {
			return "FAIL", "opening the held question: " + err.Error()
		}
		poll(10*time.Second, func() bool { return cxWaitFrame(l.visible(pane)) != cxHeld })
		time.Sleep(time.Second)
	}
	if cxWaitFrame(l.visible(pane)) == "" {
		return "SKIP", "the model ended its turn before the answer, and the question left"
	}
	if err := l.keys(pane, "2"); err != nil {
		return "FAIL", "the answer key 2: " + err.Error()
	}
	if !poll(60*time.Second, func() bool {
		return slices.ContainsFunc(waits(), func(w wire.WaitReq) bool {
			return w.Event == wire.WaitEnd && w.ID == start.ID && w.Session == start.Session
		})
	}) {
		return "FAIL", "no wait end of " + start.ID + " reached serve in 60 s after key 2; waits: " + waitsFact(waits()) +
			"; screen: " + tail(l.visible(pane), 6)
	}
	return "PASS", fmt.Sprintf("serve got the start (id %s, background %t, text %q) and, after key 2, the end of that id",
		start.ID, start.Background, start.Text)
}

// cxL4: codex starts as a worker of the lab's project with the repository's own `obor mcp` (not the stub) and
// one job_next call's rendered reply reaches the session's rollout. The start is the shipped launch's (launchOf), so a
// tool its own discovery cannot reach is a FAIL, not a pass the case's own config bought. A client
// that cannot list the server's tools, or cannot call one, leaves no such result.
func cxL4(l *lab, pane, codexHome string, turn bool) {
	where := at("internal/mcp/mcp.go", "func Serve") + ", F1.1, CAP §3.2, T-898"
	if !turn {
		report("SKIP", "CX-L4", "needs TURN=1 (a model call that uses the tool)", where)
		promptSkip(false, "needs TURN=1 (model calls)")
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "CX-L4", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "CX-L4", err.Error(), where)
		return
	}
	k := kindOf("codex")
	model, ok := liveModel("codex")
	if !ok {
		report("FAIL", "CX-L4", "obor init's starter list has no codex model", at("internal/setup/models.go", "var StarterModels")+", T-910")
		return
	}
	// The args are the shipped worker launch's, read in the environment the pane runs codex in: its scratch
	// CODEX_HOME. A switch off a server that home does not define would make codex refuse the start.
	start, err := l.launchOf("codex", model, real, nil, func(k string) string {
		if k == "CODEX_HOME" {
			return codexHome
		}
		return os.Getenv(k)
	})
	if err != nil {
		report("FAIL", "CX-L4", "the launch of "+model+" cannot be built: "+err.Error(), at("internal/config/models.go", "func (m Model) Launch")+", T-910")
		return
	}
	argv := start.argv
	l.fresh()
	t0 := time.Now()
	s := l.start("conf-codex-mcp", "codex", pane, argv, 30*time.Second)
	reportStart("codex real mcp", s, l.readyAfter(s, t0, "idle", "blocked"))
	if l.atShell(pane) {
		report("FAIL", "CX-L4", "codex did not start for the real server: "+answer(s)+"; "+tail(l.screen(pane), 4), where)
		return
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": mcpPrompt}, 15*time.Second); err != nil {
		report("FAIL", "CX-L4", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	text, ok := waitTranscript(180*time.Second, func() string { return rollouts(codexHome) }, mcpJobHead, mcpMarker)
	// The owner prompt rows on this start: codex's prompt hook hands a lead its lines alone, so its worker has no wrong-tab guard to answer them.
	promptRows(l, "codex", pane, nil)
	st := k.Stop()
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	fact := l.mcpFact("the real `obor mcp`'s job_next result reached a rollout under "+codexHome, text, ok)
	if ok {
		report("PASS", "CX-L4", fact, where)
	} else {
		report("FAIL", "CX-L4", fact, where)
	}
}

// cxSkillEntry are the parts of the skill's entry in Codex's skills list: "- ui-sdk: (file: r0/ui-sdk/SKILL.md)", with the
// description before the parenthesis when Codex gives it. The prompt carries neither.
var cxSkillEntry = []string{"- " + skillName + ": ", "/" + skillName + "/SKILL.md)"}

// cxL5 (TURN=1): codex started as obor launches a worker (launchOf, as CX-L4) sees the project's ui-sdk skill in the
// lab's lane (live_skill.go): Codex reads .agents/skills from the cwd up to the repository root, and obor's start
// turns off only its bundled skills (skills.bundled.enabled=false). The proof is the skill's entry in the list Codex
// gives the model (cxSkillEntry): its name and its SKILL.md, the description left out by Codex's own default
// (features.omit_skill_descriptions, on in 0.177.1). Only the rollouts this start writes count: the
// scratch CODEX_HOME holds the earlier starts' too.
func cxL5(l *lab, pane, codexHome string, turn bool) {
	where := at("internal/agents/agents.go", "skills.bundled.enabled") + ", " + at("skills/lead/agent-setup.md", "| a skill |") + ", T-1768"
	if !turn {
		report("SKIP", "CX-L5", "needs TURN=1 (a model call)", where)
		return
	}
	if err := l.installSkill(); err != nil {
		report("FAIL", "CX-L5", err.Error(), where)
		return
	}
	k := kindOf("codex")
	model, ok := liveModel("codex")
	if !ok {
		report("FAIL", "CX-L5", "obor init's starter list has no codex model", where)
		return
	}
	start, err := l.launchOf("codex", model, l.kit, nil, func(k string) string {
		if k == "CODEX_HOME" {
			return codexHome
		}
		return os.Getenv(k)
	})
	if err != nil {
		report("FAIL", "CX-L5", "the launch of "+model+" cannot be built: "+err.Error(), where)
		return
	}
	glob := filepath.Join(codexHome, "sessions", "*", "*", "*", "rollout-*.jsonl")
	before := filesOf(glob)
	l.fresh()
	t0 := time.Now()
	s := l.start("conf-codex-skill", "codex", pane, start.argv, 30*time.Second)
	reportStart("codex skill", s, l.readyAfter(s, t0, "idle", "blocked"))
	if l.atShell(pane) {
		report("FAIL", "CX-L5", "codex did not start: "+answer(s)+"; "+tail(l.screen(pane), 4), where)
		return
	}
	fact, ok := l.skillTurn(pane, func() string { return newFiles(glob, before) }, cxSkillEntry...)
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	if ok {
		report("PASS", "CX-L5", fact, where)
	} else {
		report("FAIL", "CX-L5", fact, where)
	}
}

// cxL7 (TURN=1): codex started as obor launches a worker (launchOf) runs obor show on a file in the lane, not the
// main checkout, from its sandbox; the page appears in the main checkout's shown folder (the start's --add-dir). The
// kit is the repository's own obor, so a write the sandbox refuses or a missing --add-dir shows here.
func cxL7(l *lab, pane, codexHome string, turn bool) {
	where := at("internal/config/config.go", "func (c *Config) RoleWriteDirs") + ", " + at("internal/agents/text.go", "ShowLine")
	if !turn {
		report("SKIP", "CX-L7", "needs TURN=1 (a model call)", where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "CX-L7", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "CX-L7", err.Error(), where)
		return
	}
	model, ok := liveModel("codex")
	if !ok {
		report("FAIL", "CX-L7", "obor init's starter list has no codex model", at("internal/setup/models.go", "var StarterModels")+", T-910")
		return
	}
	file := filepath.Join(l.lane, "show-me.md")
	content := "# Shown from the lane\n"
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		report("FAIL", "CX-L7", "the lane's file: "+err.Error(), where)
		return
	}
	// The command names the repository's own kit binary by path: a login shell's profile may put the machine's
	// installed obor first on PATH.
	obor := filepath.Join(real, "bin", "obor")
	start, err := l.launchOf("codex", model, real, nil, func(k string) string {
		if k == "CODEX_HOME" {
			return codexHome
		}
		return os.Getenv(k)
	})
	if err != nil {
		report("FAIL", "CX-L7", "the launch of "+model+" cannot be built: "+err.Error(), where)
		return
	}
	shownDir := filepath.Join(l.main, ".obor", "state", "shown")
	before := filesOf(filepath.Join(shownDir, "*.json"))
	glob := filepath.Join(codexHome, "sessions", "*", "*", "*", "rollout-*.jsonl")
	beforeRollout := filesOf(glob)
	l.fresh()
	t0 := time.Now()
	s := l.start("conf-codex-show", "codex", pane, start.argv, 30*time.Second)
	reportStart("codex show", s, l.readyAfter(s, t0, "idle", "blocked"))
	if l.atShell(pane) {
		report("FAIL", "CX-L7", "codex did not start: "+answer(s)+"; "+tail(l.screen(pane), 4), where)
		return
	}
	prompt := "[obor conf] Run this shell command with your shell tool in your current working directory, once, then " +
		"reply with its output line and nothing else: " + shq(obor) + " show show-me.md"
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", "CX-L7", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	var record string
	ok = poll(120*time.Second, func() bool {
		for name := range filesOf(filepath.Join(shownDir, "*.json")) {
			if before[name] {
				continue
			}
			b, err := os.ReadFile(name)
			if err != nil {
				continue
			}
			var rec struct {
				ID      string `json:"id"`
				Path    string `json:"path"`
				Kind    string `json:"kind"`
				ShownAt int64  `json:"shown"`
			}
			if json.Unmarshal(b, &rec) != nil || rec.ID == "" || rec.Path == "" {
				continue
			}
			record = name
			if !same(filepath.Dir(rec.Path), l.lane) || rec.Path != file {
				return false
			}
			body, err := os.ReadFile(filepath.Join(shownDir, fmt.Sprintf("%s.1", rec.ID)))
			if err != nil || string(body) != content {
				return false
			}
			return true
		}
		return false
	})
	// Say why a record was left out: the record's path and the file's content.
	why := ""
	if !ok {
		if record != "" {
			b, _ := os.ReadFile(record)
			why += "; record " + filepath.Base(record) + ": " + firstLine(string(b))
		}
		why += "; screen: " + tail(l.visible(pane), 8) + "; new rollout: " + tail(newFiles(glob, beforeRollout), 6)
	}
	k := kindOf("codex")
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	if !ok {
		report("FAIL", "CX-L7", "no shown page of "+file+" in "+shownDir+" 120 s after the prompt"+why, where)
		return
	}
	report("PASS", "CX-L7", "a sandboxed Codex shell command ran obor show on "+file+" from the lane; its page is "+
		filepath.Base(record)+" in "+shownDir, where)
}

// cxShowAsk is CX-L8's prompt: it names neither obor nor the command.
const cxShowAsk = "Use no tool. From your instructions: which command shows the owner a file? Reply with that command alone."

// cxL8 (TURN=1): codex started as obor launches a worker, with no prompt, knows obor show at its first turn, and so does
// the resume of that session: each start adds the line once (obor's SessionStart hook) and its answer names the command.
// A start that stops at "Hooks need review" is a FAIL naming it.
func cxL8(l *lab, pane, codexHome string, turn bool) {
	where := at("cmd/obor/kinds.go", "func codexHook(") + ", " + at("kinds/codex/kind/hook.go", "func SessionContext(")
	if !turn {
		report("SKIP", "CX-L8", "needs TURN=1 (model calls)", where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "CX-L8", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	model, ok := liveModel("codex")
	if !ok {
		report("FAIL", "CX-L8", "obor init's starter list has no codex model", at("internal/setup/models.go", "var StarterModels")+", T-910")
		return
	}
	glob := filepath.Join(codexHome, "sessions", "*", "*", "*", "rollout-*.jsonl")
	before := filesOf(glob)
	line := agents.ShowLine("worker")
	read := func() cxShowSeen { return cxShowRead(newFiles(glob, before), line) }
	var facts []string
	for _, name := range []string{"a start with no prompt", "its resume"} {
		was := read()
		if name == "its resume" && was.session == "" {
			report("FAIL", "CX-L8", strings.Join(facts, "; ")+"; the rollout names no session to resume", where)
			return
		}
		start, err := l.launchAs("worker", l.lane, "codex", model, real, was.session, nil, func(k string) string {
			if k == "CODEX_HOME" {
				return codexHome
			}
			return os.Getenv(k)
		})
		if err != nil {
			report("FAIL", "CX-L8", name+": the launch of "+model+" cannot be built: "+err.Error(), where)
			return
		}
		if why := l.cxShowTurn(pane, start.argv, func() bool { return read().turns > was.turns }); why != "" {
			report("FAIL", "CX-L8", name+": "+why, where)
			return
		}
		now := read()
		fact := fmt.Sprintf("%s: the show line added %d time(s), the answer %q", name, now.lines-was.lines, now.answer)
		if now.lines-was.lines != 1 || !strings.Contains(now.answer, "obor show") {
			report("FAIL", "CX-L8", fact+"; want it once and an answer naming obor show", where)
			return
		}
		facts = append(facts, fact)
	}
	report("PASS", "CX-L8", strings.Join(facts, "; "), where)
}

// cxShowTurn starts codex in pane with argv, asks cxShowAsk, waits for ended and quits: why it failed ("": it did not).
func (l *lab) cxShowTurn(pane string, argv []string, ended func() bool) (why string) {
	l.fresh()
	t0 := time.Now()
	s := l.start("conf-codex-show-line", "codex", pane, argv, 30*time.Second)
	defer func() {
		if code, err := l.quit(pane, l.kindOf("codex").Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
	}()
	ready := l.readyAfter(s, t0, "idle")
	time.Sleep(2 * time.Second) // the hooks' review shows after the terminal's first idle
	if screen := l.visible(pane); cxWaitFrame(screen) == cxReview {
		return "Codex refused a hash of obor's hooks (kind.HookHash): " + tail(screen, 8)
	}
	if ready == 0 || l.atShell(pane) {
		return "codex did not come up: " + answer(s) + "; " + tail(l.visible(pane), 6)
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": cxShowAsk}, 15*time.Second); err != nil {
		return "agent.prompt: " + err.Error()
	}
	if !poll(120*time.Second, ended) {
		return "the turn did not end 120 s after the prompt: " + tail(l.visible(pane), 8)
	}
	return ""
}

// cxShowSeen is what CX-L8 reads of its session's rollout: the session's id, its ended turns, how often a message that
// is not the model's own carries the worker's agents.ShowLine wording, and the model's last message.
type cxShowSeen struct {
	session      string
	turns, lines int
	answer       string
}

func cxShowRead(rollout, want string) (seen cxShowSeen) {
	for _, line := range strings.Split(rollout, "\n") {
		var item struct {
			Type    string `json:"type"`
			Payload struct {
				ID      string `json:"id"`
				Type    string `json:"type"`
				Role    string `json:"role"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &item) != nil {
			continue
		}
		p := item.Payload
		switch {
		case item.Type == "session_meta" && seen.session == "":
			seen.session = p.ID
		case item.Type == "event_msg" && p.Type == "task_complete":
			seen.turns++
		case item.Type == "response_item" && p.Type == "message":
			text := ""
			for _, c := range p.Content {
				text += c.Text
			}
			if p.Role == "assistant" {
				seen.answer = text
			} else {
				seen.lines += strings.Count(text, want)
			}
		}
	}
	return seen
}

// rollouts is the text of every session rollout under the scratch CODEX_HOME: a turn's tool results are its lines.
func rollouts(dir string) string {
	files, _ := filepath.Glob(filepath.Join(dir, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	var b strings.Builder
	for _, f := range files {
		if c, err := os.ReadFile(f); err == nil {
			b.Write(c)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// hL11Start (H7): a fresh codex --no-daemon start in a CODEX_HOME holding herdr's Codex integration (the user's
// hooks.json, whose SessionStart it runs), and when agent_session reaches agent.get: what the start alone gives, and with
// TURN=1 how long after the first turn it arrives (codex dispatches SessionStart with the session's first turn, not at
// TUI startup). The scratch home has neither the user's `[features] hooks = true` nor its hook trust, so the start
// carries --enable hooks and --dangerously-bypass-hook-trust; obor's real launch adds neither (the user's home has
// both). hooks.json is removed after, so the lab's next start is its usual one.
func hL11Start(l *lab, k agents.Kind, pane, codexHome, src string, turn bool) {
	where := at("internal/launch/session.go", "func (l *Launcher) reportRollout") + ", H7, F4.3"
	hooks, err := os.ReadFile(filepath.Join(src, "hooks.json"))
	if err != nil {
		report("SKIP", "H-L11", "herdr's Codex integration is not installed ("+filepath.Join(src, "hooks.json")+"), so no agent_session can be reported", where)
		return
	}
	hooksPath := filepath.Join(codexHome, "hooks.json")
	if err := os.WriteFile(hooksPath, hooks, 0o644); err != nil {
		report("FAIL", "H-L11", err.Error(), where)
		return
	}
	defer func() { _ = os.Remove(hooksPath) }()
	argv := codexArgv(k, agents.Start{Kit: l.kit, Args: []string{"--strict-config", "--enable", "hooks",
		"--dangerously-bypass-hook-trust"}})
	t0 := time.Now()
	s := l.start("conf-codex-session", "codex", pane, argv, 30*time.Second)
	if l.readyAfter(s, t0, "idle", "blocked") == 0 {
		report("FAIL", "H-L11", "codex did not come up for the session probe: "+answer(s)+"; "+tail(l.screen(pane), 4), where)
		l.stopAgent(pane)
		return
	}
	before, _ := l.agent(pane)
	fact := fmt.Sprintf("a fresh codex --no-daemon start with herdr's Codex integration: agent.get reported agent_session %s when the start was ready (%.1fs after it began)",
		sessionFact(before.Session), time.Since(t0).Seconds())
	if turn {
		if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "Reply with exactly OK"}, 15*time.Second); err != nil {
			report("FAIL", "H-L11", "the probe's first turn: agent.prompt: "+err.Error(), where)
			l.stopAgent(pane)
			return
		}
		prompted := time.Now()
		var a agentInfo
		filled := poll(60*time.Second, func() bool {
			var err error
			a, err = l.agent(pane)
			return err == nil && a.Session != nil
		})
		after := time.Since(prompted)
		switch {
		case !filled:
			fact += fmt.Sprintf("; still none %.1fs after the first prompt", after.Seconds())
		case before.Session != nil:
			fact += "; no change needed after the first turn"
		default:
			fact += fmt.Sprintf("; %s arrived %.1fs after the first prompt", sessionFact(a.Session), after.Seconds())
		}
	} else {
		fact += "; whether it arrives at the first turn needs TURN=1"
	}
	report("PASS", "H-L11", fact, where)
	st := k.Stop()
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}

// codexArgv is the kind's argv for in (agents.StartOf: its fixed flag, --no-daemon, first);
// nil when the start fails (the start that follows then fails, reported).
func codexArgv(k agents.Kind, in agents.Start) []string {
	l, err := agents.StartOf(k, in)
	if err != nil {
		out.note("codex: the kind's start failed: " + err.Error())
	}
	return l.Args
}

// codexUp starts codex in pane with the driver's argv for args after the seed args (config.UpgradeKindArgs: the lab's
// config has them, as obor init writes them) (H-L1 per start), without --no-daemon when daemon is
// true (the probe of Codex's own default): the screen once it is up; ok false when it did not come up, the screen then
// herdr's answer and the last lines.
func (l *lab) codexUp(k agents.Kind, pane, mode string, args []string, daemon bool) (string, bool) {
	argv := codexArgv(k, agents.Start{Kit: l.kit, Args: append(slices.Clone(config.UpgradeKindArgs["codex"]), args...)})
	if daemon {
		argv = slices.DeleteFunc(argv, func(a string) bool { return a == "--no-daemon" })
	}
	t0 := time.Now()
	s := l.start("conf-codex", "codex", pane, argv, 30*time.Second)
	ready := l.readyAfter(s, t0, "idle", "blocked")
	reportStart("codex "+mode, s, ready)
	if l.atShell(pane) {
		return answer(s) + "; " + tail(l.screen(pane), 4), false
	}
	return l.visible(pane), true
}

// codexStart is codexUp and its checks: CX-L2's update screen and CX-L1 for mode. The MCP record of the start; ok
// false when codex did not come up (reported).
func (l *lab) codexStart(k agents.Kind, pane, mode string, args []string, daemon bool) (record, bool) {
	where1 := at(codexStart, "func start(") + ", F1.1, P3, CAP §3.2"
	screen, ok := l.codexUp(k, pane, mode, args, daemon)
	if !ok {
		report("FAIL", "CX-L1", mode+": codex did not start: "+screen, where1)
		return record{}, false
	}
	where2 := at(codexGo, "const updatePattern") + ", T-570"
	switch {
	case k.NotReady(screen) != "" || strings.Contains(strings.ToLower(screen), "update available"):
		report("FAIL", "CX-L2", mode+": an update screen shows with check_for_update_on_startup=false: "+tail(screen, 4), where2)
	default:
		report("PASS", "CX-L2", mode+": no update screen with check_for_update_on_startup=false", where2)
	}
	mcp := l.waitRecords("mcp", "", 20*time.Second)
	if len(mcp) == 0 {
		report("FAIL", "CX-L1", mode+": no obor MCP server ran in 20s; screen: "+tail(screen, 4), where1)
		return record{}, true
	}
	cxL1(l, pane, mode, mcp[0], where1)
	return mcp[0], true
}

// cxL1: the MCP server sees only the allowlist and the forwarded variables, runs in the lane, as a child of the codex
// process in the pane.
func cxL1(l *lab, pane, mode string, r record, where string) {
	var bad []string
	for k, v := range map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane, agents.Pin: "1"} {
		if r.Env[k] != v {
			bad = append(bad, fmt.Sprintf("%s=%q (want %s)", k, r.Env[k], v))
		}
	}
	for _, k := range []string{"OBOR_CONF_PANE_ONLY", "HERDR_SOCKET_PATH", "HERDR_PANE_ID"} {
		if _, ok := r.Env[k]; ok {
			bad = append(bad, k+" leaked (not forwarded)")
		}
	}
	// PWD, SHLVL, _: set by bash, as the kit's bin/obor is a bash shim (the stub's wrapper here, bin/obor in a kit).
	allow := append(append(slices.Clone(codexAllow), agents.EnvVars...), agents.Pin)
	allow = append(allow, "PWD", "SHLVL", "_", "OLDPWD")
	var extra []string
	for _, k := range names(r.Env) {
		if !slices.Contains(allow, k) {
			extra = append(extra, k)
		}
	}
	if !same(r.Cwd, l.lane) {
		bad = append(bad, "cwd "+r.Cwd+", not the lane")
	}
	anc := ancestors(r.PID)
	shell, _ := l.fg(pane)
	inPane := false
	for _, p := range anc {
		inPane = inPane || p.pid == shell
	}
	parentIsCodex := len(anc) > 0 && r.PPID == anc[0].pid && strings.Contains(anc[0].name, "codex")
	if !parentIsCodex || !inPane {
		bad = append(bad, "its parents "+chain(anc, 4)+" are not the pane's codex (a daemon?)")
	}
	slices.Sort(bad)
	fact := fmt.Sprintf("%s: the MCP server's parents %s; env beyond the allowlist and forwarded vars: %s", mode, chain(anc, 3),
		orNone(strings.Join(extra, " ")))
	if len(bad) > 0 {
		report("FAIL", "CX-L1", fact+": "+strings.Join(bad, "; "), where)
		return
	}
	report("PASS", "CX-L1", fact+"; OBOR_ROLE, OBOR_LANE, OBOR_PANE forwarded, pane-only vars (HERDR_PANE_ID too) not, cwd = lane", where)
}

// cxTurn (TURN=1): one prompt typed by herdr; a rollout appears and the codex process holds it open (reportRollout).
func cxTurn(l *lab, pane, codexHome string, mcp record) {
	where := at("internal/launch/session.go", "func") + ", F4.5"
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "Reply with exactly OK"}, 15*time.Second); err != nil {
		report("FAIL", "CX-L3", "agent.prompt: "+err.Error(), where)
		return
	}
	var rollout string
	poll(120*time.Second, func() bool {
		files, _ := filepath.Glob(filepath.Join(codexHome, "sessions", "*", "*", "*", "rollout-*.jsonl"))
		if len(files) > 0 {
			rollout = files[0]
		}
		return rollout != ""
	})
	if rollout == "" {
		report("FAIL", "CX-L3", "no rollout under the scratch CODEX_HOME 120s after the prompt", where)
		return
	}
	poll(120*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
	pid := mcp.PPID
	if _, fg := l.fg(pane); pid == 0 {
		for _, p := range fg {
			if strings.Contains(p.name, "codex") {
				pid = p.pid
			}
		}
	}
	o, _ := output(10*time.Second, "lsof", "-p", fmt.Sprint(pid), "-Fn")
	if !strings.Contains(o, rollout) {
		report("FAIL", "CX-L3", fmt.Sprintf("the codex process %d does not hold %s open (lsof)", pid, filepath.Base(rollout)), where)
		return
	}
	report("PASS", "CX-L3", fmt.Sprintf("after the first turn rollout %s exists and codex (pid %d) holds it open", filepath.Base(rollout), pid), where)
}
