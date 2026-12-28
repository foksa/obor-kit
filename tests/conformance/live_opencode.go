//go:build conformance

package main

import (
	"bufio"
	"bytes"
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/store"
)

// The variables the OpenCode kind's start sets.
const (
	ocConfigVar = "OPENCODE_CONFIG"
	ocModelVar  = "OBOR_OPENCODE_MODEL"
)

// opencodeLive: on scratch XDG dirs holding nothing of obor's (`obor setup agents` installs nothing global; an
// old entry and link are removed by hand), one --standalone start in the lane with the env the kind's start (the
// OpenCode kind obor links into itself, through obor's plugin package) gives it (OPENCODE_CONFIG naming its generated config, under the scratch dir): OC-L1, H-L1, OC-L3 (the start's own
// mcp.servers.obor runs), OC-L4 (no global link; obor.js set up once, from the config's package dir), OC-L7 (the
// tools ctx.tool.list() gives the plugin, against the transport's table: one WARN per tool it has no row for), OC-L5's
// quit. With TURN=1 a role agent in the main checkout takes one turn (OC-L2, OC-L5), the lane worker calls obor's
// tool (OC-L6), obor's stop interrupts a working worker without force (OC-L8), and a lane worker waits for a subagent
// (OC-L12).
func opencodeLive(l *lab, turn bool) {
	if waitsOnly() {
		return
	}
	k := l.kindOf("opencode")
	xdg := map[string]string{}
	for _, d := range []string{"CONFIG", "DATA", "STATE", "CACHE"} {
		dir := filepath.Join(l.root, "xdg", strings.ToLower(d))
		_ = os.MkdirAll(dir, 0o755)
		xdg["XDG_"+d+"_HOME"] = dir
	}
	home, _ := os.UserHomeDir()
	inst := k.Install(l.kit, func(n string) string {
		if n == "HOME" {
			return home
		}
		return xdg[n]
	})
	where3, where4 := at(opencodeGo, `case "install"`)+", P1, CAP §4.2", at("kinds/opencode/kind/config.go", "func Config")+", P1, CAP §4.3"
	if inst.MCP.Where != agents.PerStart {
		report("FAIL", "OC-L3", fmt.Sprintf("Install still registers globally (%s)", inst.MCP.Where), where3)
		return
	}
	withKit, err := agents.StartOf(k, agents.Start{Kit: l.kit, WriteState: func(name string, data []byte) (string, error) {
		path := filepath.Join(l.root, "state", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		return path, os.WriteFile(path, data, 0o644)
	}})
	vars := withKit.Env
	if err != nil || vars[ocConfigVar] == "" {
		report("FAIL", "OC-L3", fmt.Sprintf("the start names no generated config (%v, %v)", vars, err), at(opencodeGo, "func start("))
		return
	}
	pane, err := l.workspace("conf", l.lane)
	if err != nil {
		report("FAIL", "OC-L1", "no workspace in the throwaway session: "+err.Error(), "deep dive §6")
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane, "OBOR_CONF_PANE_ONLY": "1"}
	for k, v := range xdg {
		paneEnv[k] = v
	}
	for k, v := range vars {
		paneEnv[k] = v
	}
	if st, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "OC-L1", fmt.Sprintf("the env line failed (status %d, %v)", st, err), at(launchGo, "func envLine"))
		return
	}
	st := k.Stop()
	where5 := at(opencodeGo, `"stop"`) + ", CAP §4.6"
	bare, err := agents.StartOf(k, agents.Start{Args: []string{"--standalone"}})
	if err != nil {
		report("FAIL", "OC-L1", "the start: "+err.Error(), at(opencodeGo, "func start("))
		return
	}
	argv := bare.Args

	l.fresh()
	if l.opencodeStart(pane, argv, "as obor starts it") {
		mcp := l.waitRecords("mcp", "", 30*time.Second)
		ocL1(l, pane, mcp)
		ocL3(l.serverLabels(), where3)
		ocL4(l, filepath.Join(xdg["XDG_CONFIG_HOME"], "opencode", "plugins", "obor.js"), where4)
		ocL7(l)
		if code, err := l.quit(pane, st); err != nil || code != 0 {
			report("FAIL", "OC-L5", fmt.Sprintf("%s + a second Enter: exit status %d (%v)", st.Quit, code, orOK(err)), where5)
			l.stopAgent(pane)
		} else {
			report("PASS", "OC-L5", recipeFact(st)+" + a second Enter exits with status 0", where5)
		}
	}

	if !turn {
		report("SKIP", "OC-L2", "needs TURN=1: obor.js runs a hook only for a session's events, which need a turn", "F1.3, P5")
		report("SKIP", "OC-L5", "session.execution.* reaching the plugin and OBOR_OPENCODE_MODEL's switch need TURN=1", at(opencodeGo, "const ModelVar"))
		report("SKIP", "OC-L6", "needs TURN=1 (a model call that uses the tool)", at("internal/mcp/mcp.go", "func Serve")+", T-898")
		report("SKIP", "OC-L8", "needs TURN=1 (a working agent: a turn)", at("internal/launch/stop.go", "func (l *Launcher) sendInterrupt("))
		report("SKIP", "OC-L9", "needs TURN=1 (a model call)", at(opencodeGo, "const SkillsVar")+", T-1768")
		report("SKIP", "OC-L10", "needs TURN=1 (two model calls)", at("internal/launch/stop.go", "func (l *Launcher) Interrupt("))
		report("SKIP", "OC-L11", "needs TURN=1 (a model call that runs a Code Mode script)", at(opencodeJS, `"execute.before"`))
		report("SKIP", "OC-L12", "needs TURN=1 (a model call that starts a subagent)", at(opencodeJS, "const subagents"))
		promptSkip(true, "needs TURN=1 (model calls)")
		hL14(l, "opencode", pane, nil, turn)
		return
	}
	l.opencodeAuth(xdg)
	ocTurn(l, pane, argv, xdg, st)
	ocL6(l, pane, xdg, st)
	ocL9(l, pane, xdg, st)
	ocCodeMode(l, pane, xdg, st)
	ocSubagent(l, pane, xdg, st)
	ocInterrupt(l, pane, xdg)
	// H-L14: a start with a first prompt that keeps opencode working, then the same right after its exit. The prompt
	// is tagged as obor sends prompts: the pane still holds the worker row's env, whose plugin answers an untagged
	// one with the wrong-tab question instead of running it.
	if prompted, err := agents.StartOf(k, agents.Start{Args: []string{"--standalone"}, Prompt: "[obor conf] " + hL14Prompt}); err != nil {
		report("FAIL", "H-L14", "opencode: the first-prompt start: "+err.Error(), at(opencodeGo, "func start("))
	} else {
		hL14(l, "opencode", pane, prompted.Args, turn)
	}
	ocL8(l, pane, xdg)
	ocOwnerPrompt(l, pane, xdg)
	ocWaitRow(l, pane, xdg)
}

// ocL3: the start's generated config's mcp.servers.obor is the one obor server that runs (its `obor mcp`, no label).
func ocL3(labels []string, where string) {
	fact := "OPENCODE_CONFIG's mcp.servers.obor, nothing global: servers run " + orNone(strings.Join(labels, ", "))
	switch {
	case slices.Equal(labels, []string{"start"}):
		report("PASS", "OC-L3", fact+": the per-start entry runs, alone", where)
	case slices.Contains(labels, "start"):
		report("FAIL", "OC-L3", fact+": another obor server runs beside it", where)
	default:
		report("FAIL", "OC-L3", fact+": the per-start entry does not run", where)
	}
}

// ocL4: no global obor.js link (setup does not remove one a person left) and obor.js set up
// exactly once, from the config's package dir (<kit>/opencode, its main obor.js).
func ocL4(l *lab, link, where string) {
	if _, err := os.Lstat(link); err == nil {
		report("FAIL", "OC-L4", "a global "+link+" is there: opencode would set up that copy, not the start's", where)
		return
	}
	js := filepath.Join(l.kit, "opencode", "obor.js")
	loads := l.markerLoads()
	n := countURL(loads, js)
	fact := fmt.Sprintf("no global plugins/obor.js; the start's plugins (file://<kit>/opencode) set up obor.js %d time(s)%s, %d setup(s) in all",
		n, l.pluginWarning(filepath.Join(l.kit, "opencode")), len(loads))
	switch {
	case n == 1 && len(loads) == 1:
		report("PASS", "OC-L4", fact+": the per-start plugin, once", where)
	case n > 1:
		report("FAIL", "OC-L4", fact+": set up more than once", where)
	default:
		report("FAIL", "OC-L4", fact, where)
	}
}

// pluginWarning is opencode's log line about the configured plugin at path (scratch XDG_DATA_HOME's log), as
// " (opencode: <message>)"; "" when it logged none.
func (l *lab) pluginWarning(path string) string {
	b, _ := os.ReadFile(l.opencodeLog())
	re := regexp.MustCompile(`message="([^"]*)" target=` + regexp.QuoteMeta(path))
	if m := re.FindSubmatch(b); m != nil {
		return " (opencode: " + string(m[1]) + ")"
	}
	return ""
}

type markerLoad struct {
	PID int    `json:"pid"`
	URL string `json:"url"`
	Dir string `json:"dir"`
}

// markerLoads are the marker's setups so far (after a settle: plugins set up lazily).
func (l *lab) markerLoads() []markerLoad {
	time.Sleep(3 * time.Second)
	f, err := os.Open(filepath.Join(l.kit, "out", "plugin-marker.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var loads []markerLoad
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var m markerLoad
		if json.Unmarshal(sc.Bytes(), &m) == nil {
			loads = append(loads, m)
		}
	}
	return loads
}

func countURL(loads []markerLoad, path string) int {
	n := 0
	for _, m := range loads {
		if strings.TrimPrefix(m.URL, "file://") == path || same(strings.TrimPrefix(m.URL, "file://"), path) {
			n++
		}
	}
	return n
}

// serverLabels are the labels of the MCP servers the start ran ("start" for the generated config's `obor mcp`), after the
// first one shows and a settle.
func (l *lab) serverLabels() []string {
	l.waitRecords("mcp", "*", 30*time.Second)
	time.Sleep(3 * time.Second)
	var labels []string
	for _, r := range l.records("mcp", "*") {
		label := r.Name
		if label == "" {
			label = "start"
		}
		labels = append(labels, label)
	}
	slices.Sort(labels)
	return slices.Compact(labels)
}

// opencodeStart starts opencode in pane (H-L1); false when it did not come up (reported).
func (l *lab) opencodeStart(pane string, argv []string, mode string) bool {
	t0 := time.Now()
	s := l.start("conf-opencode", "opencode", pane, argv, 30*time.Second)
	ready := l.ocReadyAfter(s, t0, pane)
	reportStart("opencode "+mode, s, ready)
	if l.atShell(pane) {
		report("FAIL", "OC-L1", mode+": opencode did not start: "+tail(l.screen(pane), 6), at(opencodeGo, "func start("))
		return false
	}
	return true
}

// ocReadyAfter is readyAfter for an opencode started in pane, and then its TUI taking a prompt (ocTakesPrompt), up to
// 30 s more: how long after t0, 0 when either did not come. herdr's idle (interactive_ready too) comes about 3.7 s after
// the start whatever opencode has drawn, and a slower start loses what is typed then: before the first draw the text is
// gone, and until the agents and models are loaded Enter does nothing and the text stays in the input box.
func (l *lab) ocReadyAfter(s started, t0 time.Time, pane string) time.Duration {
	if l.readyAfter(s, t0, "idle") == 0 || !l.ocTakesPrompt(pane) {
		return 0
	}
	return time.Since(t0)
}

// ocTakesPrompt waits up to 30 s for the kind's own rule (NoInput) to say the input box in pane takes a prompt (its
// screen drawn, its model row loaded, no "What's new" dialog over it).
func (l *lab) ocTakesPrompt(pane string) bool {
	k := l.kindOf("opencode")
	return poll(30*time.Second, func() bool { return k.NoInput(agents.ScreenRows(l.visible(pane))) == "" })
}

// ocL1: under --standalone the obor server of the start's config is the TUI's grandchild, sees the pane env, runs in the lane.
func ocL1(l *lab, pane string, mcp []record) {
	where := "F1.1, " + at("internal/config/models.go", "--standalone") + ", CAP §4.2"
	if len(mcp) == 0 {
		report("FAIL", "OC-L1", "the start's mcp.servers.obor entry ran no server in 30s", where)
		return
	}
	r := mcp[0]
	anc := ancestors(r.PID)
	_, fg := l.fg(pane)
	grandchild := false
	if len(anc) > 1 {
		for _, p := range fg {
			grandchild = grandchild || p.pid == anc[1].pid
		}
	}
	var bad []string
	if !grandchild {
		bad = append(bad, "not the TUI's grandchild")
	}
	for k, v := range map[string]string{agents.PaneVar: pane, "OBOR_ROLE": "worker", "OBOR_LANE": "L-01", "OBOR_CONF_PANE_ONLY": "1"} {
		if r.Env[k] != v {
			bad = append(bad, fmt.Sprintf("%s=%q (want %s)", k, r.Env[k], v))
		}
	}
	if !same(r.Cwd, l.lane) {
		bad = append(bad, "cwd "+r.Cwd+", not the lane")
	}
	slices.Sort(bad)
	fact := "--standalone: the obor server's parents " + chain(anc, 3)
	if len(bad) > 0 {
		report("FAIL", "OC-L1", fact+": "+strings.Join(bad, "; "), where)
		return
	}
	report("PASS", "OC-L1", fact+": the TUI's grandchild, with the pane's env (OBOR_PANE, OBOR_*, a pane-only var), cwd = lane", where)
}

// ocTurn (TURN=1): a role agent (OBOR_ROLE=researcher) in the main checkout, OBOR_OPENCODE_MODEL from
// CONF_OPENCODE_MODEL, one turn: what obor.js's hooks see (OC-L2), the execution events reaching it and the model the
// turn ran on (OC-L5).
func ocTurn(l *lab, pane string, argv []string, xdg map[string]string, st agents.Stop) {
	where2, where5 := "F1.3, P5, opencode/obor.js", at(opencodeGo, "const ModelVar")+", opencode/obor.js"
	model := os.Getenv("CONF_OPENCODE_MODEL")
	if model == "" {
		report("SKIP", "OC-L2", "TURN=1 needs CONF_OPENCODE_MODEL=<provider/model> (a model the copied opencode auth can call)", where2)
		report("SKIP", "OC-L5", "TURN=1 needs CONF_OPENCODE_MODEL=<provider/model>", where5)
		return
	}
	l.fresh()
	line := "cd " + shq(l.main) + " && unset OBOR_LANE && export OBOR_ROLE=researcher " + ocModelVar + "=" + shq(model)
	if _, err := l.shell(pane, line, 10*time.Second); err != nil || !l.opencodeStart(pane, argv, "role agent, main checkout") {
		report("SKIP", "OC-L2", "opencode did not start for the turn", where2)
		report("SKIP", "OC-L5", "opencode did not start for the turn", where5)
		return
	}
	dir := filepath.Join(xdg["XDG_DATA_HOME"], "opencode")
	beforeRec, _ := opencodeParts(dir)
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "Reply with exactly OK"}, 15*time.Second); err != nil {
		report("FAIL", "OC-L5", "agent.prompt: "+err.Error(), where5)
	}
	stops := l.waitRecords("hook", "stop", 120*time.Second)
	hooks := l.records("hook", "*")
	if len(hooks) == 0 {
		report("FAIL", "OC-L2", "no obor hook ran for the turn", where2)
	} else if role := hooks[0].Env["OBOR_ROLE"]; role != "researcher" {
		report("FAIL", "OC-L2", fmt.Sprintf("obor.js's hook (%s) sees OBOR_ROLE=%q: a role agent's guard runs as role none in the main checkout", hooks[0].Name, role), where2)
	} else {
		report("PASS", "OC-L2", "obor.js's hooks see OBOR_ROLE=researcher for a role agent in the main checkout", where2)
	}
	var seen []string
	for _, h := range hooks {
		seen = append(seen, h.Name)
	}
	slices.Sort(seen)
	if len(stops) == 0 {
		report("FAIL", "OC-L5", "no stop hook (session.execution.succeeded) in 120s; hooks run: "+orNone(strings.Join(slices.Compact(seen), " ")), where5)
	} else {
		report("PASS", "OC-L5", "session.execution.* reach obor.js (hooks "+strings.Join(slices.Compact(seen), " ")+")", where5)
		ocModelRow(dir, beforeRec, model, where5)
	}
	if _, err := l.quit(pane, st); err != nil {
		l.stopAgent(pane)
	}
}

// ocModelRow is OC-L5's model switch: the assistant messages the session database under dir gained since before all name
// model (provider/model[#variant]), the start's OBOR_OPENCODE_MODEL. A record that names no model is a note, not a check.
func ocModelRow(dir, before, model, where string) {
	want, _, _ := strings.Cut(model, "#")
	var ran []string
	var readErr error
	poll(10*time.Second, func() bool {
		var rec string
		rec, readErr = opencodeParts(dir)
		ran = ocTurnModels(newLines(before, rec))
		return len(ran) > 0
	})
	fact := "the model switch (" + ocModelVar + "=" + model + "): the session record's assistant messages name "
	switch {
	case len(ran) == 0:
		fact = "OC-L5 " + fact + "no model"
		if readErr != nil {
			fact += "; the store could not be read: " + readErr.Error()
		}
		out.note(fact)
	case slices.Equal(ran, []string{want}):
		report("PASS", "OC-L5", fact+want, where)
	default:
		report("FAIL", "OC-L5", fact+strings.Join(ran, ", ")+", want "+want+" alone", where)
	}
}

// ocTurnModels is the provider/model of every assistant message in rec (opencodeParts' lines), each once, sorted. An
// assistant message is the row that carries both its agent and its model (a model-switched row has no agent).
func ocTurnModels(rec string) []string {
	var models []string
	for _, line := range strings.Split(rec, "\n") {
		var m struct {
			Agent string `json:"agent"`
			Model struct {
				Provider string `json:"providerID"`
				ID       string `json:"id"`
			} `json:"model"`
		}
		if json.Unmarshal([]byte(line), &m) == nil && m.Agent != "" && m.Model.ID != "" {
			models = append(models, m.Model.Provider+"/"+m.Model.ID)
		}
	}
	slices.Sort(models)
	return slices.Compact(models)
}

// opencodeAuth copies the user's opencode credentials into the scratch XDG_DATA_HOME's store (a turn needs one; none to
// copy: the turn fails on its own). opencode 2.2 keeps them in its database's credential table, not auth.json.
func (l *lab) opencodeAuth(xdg map[string]string) {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, _ := os.UserHomeDir()
		data = filepath.Join(home, ".local", "share")
	}
	src := filepath.Join(data, "opencode", "opencode.db")
	dst := filepath.Join(xdg["XDG_DATA_HOME"], "opencode", "opencode.db")
	if _, err := os.Stat(src); err != nil {
		return
	}
	if _, err := os.Stat(dst); err != nil {
		return // the scratch store exists once the first start wrote it
	}
	from, err := store.OpenRO(src)
	if err != nil {
		return
	}
	defer from.Close()
	rows, err := from.Query("SELECT id, integration_id, label, value, connector_id, method_id, active, time_created, time_updated FROM credential")
	if err != nil {
		return
	}
	defer rows.Close()
	to, err := sql.Open("sqlite", "file:"+dst)
	if err != nil {
		return
	}
	defer to.Close()
	for rows.Next() {
		var id, integration, label, value string
		var connector, method sql.NullString
		var active sql.NullInt64
		var created, updated int64
		if rows.Scan(&id, &integration, &label, &value, &connector, &method, &active, &created, &updated) != nil {
			continue
		}
		_, _ = to.Exec("INSERT OR REPLACE INTO credential (id, integration_id, label, value, connector_id, method_id, active, time_created, time_updated) VALUES (?,?,?,?,?,?,?,?,?)",
			id, integration, label, value, connector, method, active, created, updated)
	}
}

// ocWaitRow is WAIT-opencode: one question in the shipped worker start (ocWorker: the real kit with its own obor and
// plugin, the lab's opencode model) answered by its digit (2, Green). The plugin must report the start and the end
// through `obor hook wait` to serve: the stub serve records the wait requests the real obor's wait hook posts (the
// start is a question with the field's text, the end its form's id), so the row asserts both reached serve. A prompt
// that never arrived (the plugin's prompt hook did not run) is FAIL. A model that got the prompt and opened no question
// dialog is SKIP, never WARN or PASS: the nightly records nothing and runs the tier again.
func ocWaitRow(l *lab, pane string, xdg map[string]string) {
	where := at("opencode/obor.js", "form.created") + ", T-2332"
	const id = "WAIT-opencode"
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("FAIL", id, why, cmp.Or(whereWhy, where))
		return
	}
	finished := false
	done := func(status, fact string) {
		if finished {
			return
		}
		finished = true
		if code, err := l.quit(pane, l.kindOf("opencode").Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
		report(status, id, fact, where)
	}
	beforeHooks := map[string]bool{}
	for _, r := range l.realRecords("hook", "*") {
		beforeHooks[r.file] = true
	}
	newHooks := func(names ...string) []record {
		var out []record
		for _, r := range l.realRecords("hook", "*") {
			if beforeHooks[r.file] {
				continue
			}
			for _, n := range names {
				if r.Name == n {
					out = append(out, r)
				}
			}
		}
		return out
	}
	// The waits the stub serve got after this row's start (the earlier rows' wait turns are not this row's).
	beforeWaits := len(l.app.waitReqs())
	newWaits := func() []wire.WaitReq {
		ws := l.app.waitReqs()
		if len(ws) < beforeWaits {
			return nil
		}
		return ws[beforeWaits:]
	}
	waitsFact := func(ws []wire.WaitReq) string {
		var parts []string
		for _, w := range ws {
			parts = append(parts, w.Event+"/"+w.Type+"/"+w.ID)
		}
		return orNone(strings.Join(parts, ", "))
	}
	t0 := time.Now()
	s := l.start("conf-opencode-wait", "opencode", pane, argv, 30*time.Second)
	ready := l.ocReadyAfter(s, t0, pane)
	reportStart("opencode wait", s, ready)
	if s.err != nil || ready == 0 || l.atShell(pane) {
		done("FAIL", fmt.Sprintf("opencode did not come up idle for the question: %s; screen: %s", answer(s), tail(l.visible(pane), 6)))
		return
	}
	prompt := "[obor conf] " + askColour("question", "FINISHED")
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		done("FAIL", "agent.prompt: "+err.Error())
		return
	}
	if !poll(30*time.Second, func() bool { return len(newHooks("user-prompt-submit")) > 0 }) {
		screen, status := l.visible(pane), ""
		if a, err := l.agent(pane); err == nil {
			status = a.Status
		}
		box := "not on screen"
		if strings.Contains(screen, "[obor conf]") {
			box = "on screen, not submitted"
		}
		done("FAIL", fmt.Sprintf("the prompt never arrived: no user-prompt-submit hook in 30 s; its text is %s; status %s; screen: %s",
			box, orNone(status), tail(screen, 8)))
		return
	}
	dialog, ended := false, false
	poll(150*time.Second, func() bool {
		if ocQuestionUp(l.visible(pane)) {
			dialog = true
			return true
		}
		if len(newHooks("stop", "stop-failure")) > 0 {
			ended = true
			return true
		}
		return false
	})
	if !dialog {
		status := ""
		if a, err := l.agent(pane); err == nil {
			status = a.Status
		}
		why := "the prompt arrived (user-prompt-submit), but the model opened no question dialog"
		if ended {
			why += " (its turn ended)"
		} else {
			why += " in 150 s (its turn did not end)"
		}
		done("SKIP", fmt.Sprintf("%s; status %s; screen: %s", why, orNone(status), tail(l.visible(pane), 8)))
		return
	}
	var start wire.WaitReq
	if !poll(10*time.Second, func() bool {
		for _, w := range newWaits() {
			if w.Event == wire.WaitStart && w.Type == agents.DialogQuestion && w.ID != "" && w.Session != "" {
				start = w
				return true
			}
		}
		return false
	}) {
		done("FAIL", fmt.Sprintf("the question dialog was on screen, but serve got no wait start; waits: %s; screen: %s",
			waitsFact(newWaits()), tail(l.visible(pane), 6)))
		return
	}
	for _, w := range newWaits() {
		if w.Event == wire.WaitEnd && w.ID == start.ID {
			done("FAIL", fmt.Sprintf("serve got the end of wait %s before the question was answered; waits: %s", start.ID, waitsFact(newWaits())))
			return
		}
	}
	if err := l.keys(pane, "2"); err != nil {
		done("FAIL", "sending the answer key 2: "+err.Error())
		return
	}
	var end wire.WaitReq
	if !poll(30*time.Second, func() bool {
		for _, w := range newWaits() {
			if w.Event == wire.WaitEnd && w.ID == start.ID && w.Session == start.Session {
				end = w
				return true
			}
		}
		return false
	}) {
		done("FAIL", fmt.Sprintf("the question was answered with 2, but serve got no wait end for %s; waits: %s; screen: %s",
			start.ID, waitsFact(newWaits()), tail(l.visible(pane), 6)))
		return
	}
	done("PASS", fmt.Sprintf("question dialog answered with 2: serve got obor hook wait's start %s (%s, session %s, text %q) and end %s (%d wait requests this row)",
		start.ID, start.Type, start.Session, start.Text, end.ID, len(newWaits())))
}

// ocWorker readies pane for the lane worker's start of the lab's opencode model as obor launches it: the repository's
// own obor as the kit (realKit), the stub serve, the shipped launch (launchOf: its generated config and model env), and
// the worker's env line (OBOR_ROLE, OBOR_LANE, the pane, the start's env and the scratch XDG dirs) typed in the lane.
// argv is the launch's own argv (a plugin kind's start is one call); a failure is why, and where when it is not the
// case's own.
func (l *lab) ocWorker(pane string, xdg map[string]string) (argv []string, why, where string) {
	real, err := l.realKit()
	if err != nil {
		return nil, "the repository's own obor is not built: " + err.Error(), ""
	}
	if err := l.startStubServe(); err != nil {
		return nil, err.Error(), ""
	}
	model, ok := liveModel("opencode")
	if !ok {
		return nil, "obor init's starter list has no opencode model", at("internal/setup/models.go", "var StarterModels") + ", T-910"
	}
	start, err := l.launchOf("opencode", model, real, func(name string, data []byte) (string, error) {
		path := filepath.Join(l.root, "state", "mcp-"+name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		return path, os.WriteFile(path, data, 0o644)
	}, nil)
	if err != nil || start.env[ocConfigVar] == "" {
		return nil, fmt.Sprintf("the launch of %s names no generated config (%v, %v)", model, start.env, err),
			at("internal/config/models.go", "func (m Model) Launch") + ", T-910"
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane}
	for name, v := range start.env {
		paneEnv[name] = v
	}
	for name, v := range xdg {
		paneEnv[name] = v
	}
	l.stopAgent(pane)
	if code, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || code != 0 {
		return nil, fmt.Sprintf("the env line failed (status %d, %v)", code, err), at(launchGo, "func envLine")
	}
	return start.args, "", ""
}

// ocL6: opencode starts as a worker of the lab's project with its generated config naming the repository's own
// `obor mcp` (not the stub), and one job_next call's rendered reply reaches the session's store — opencode's own
// database, where it keeps a session's messages (its plugin reports a token file as transcript_path instead). The
// start is the shipped launch's (launchOf: its generated config and model env included), so a tool
// the start does not wire is a FAIL, not a pass the case's own flags bought. A client that cannot
// list the server's tools, or cannot call one, leaves no such result. Runs after ocTurn, so it sets the lane worker's
// environment again (ocTurn left the main checkout as a researcher).
func ocL6(l *lab, pane string, xdg map[string]string, st agents.Stop) {
	where := at("internal/mcp/mcp.go", "func Serve") + ", " + at("kinds/opencode/kind/config.go", "func Config") + ", T-898"
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("FAIL", "OC-L6", why, cmp.Or(whereWhy, where))
		return
	}
	t0 := time.Now()
	s := l.start("conf-opencode-mcp", "opencode", pane, argv, 30*time.Second)
	reportStart("opencode real mcp", s, l.ocReadyAfter(s, t0, pane))
	if l.atShell(pane) {
		report("FAIL", "OC-L6", "opencode did not start for the real server: "+tail(l.screen(pane), 6), where)
		return
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": mcpPrompt}, 15*time.Second); err != nil {
		report("FAIL", "OC-L6", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	dir := filepath.Join(xdg["XDG_DATA_HOME"], "opencode")
	var readErr error
	text, ok := waitTranscript(180*time.Second, func() string {
		var s string
		s, readErr = opencodeParts(dir)
		return s
	}, mcpJobHead, mcpMarker)
	poll(60*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	fact := l.mcpFact("the real `obor mcp`'s job_next result reached opencode's session database", text, ok)
	if !ok && readErr != nil {
		fact += "; the store could not be read: " + readErr.Error()
	}
	if ok {
		report("PASS", "OC-L6", fact, where)
	} else {
		report("FAIL", "OC-L6", fact, where)
	}
}

// ocL9 (TURN=1): the lane worker opencode started as obor launches it (ocWorker, as OC-L6) sees the project's ui-sdk
// skill in the lab's lane (live_skill.go). obor's start sets OPENCODE_DISABLE_CLAUDE_CODE_SKILLS, which hides
// .claude/skills, so the skill reaches it only through .agents/skills.
func ocL9(l *lab, pane string, xdg map[string]string, st agents.Stop) {
	where := at(opencodeGo, "const SkillsVar") + ", " + at("skills/lead/agent-setup.md", "| a skill |") + ", T-1768"
	if err := l.installSkill(); err != nil {
		report("FAIL", "OC-L9", err.Error(), where)
		return
	}
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("FAIL", "OC-L9", why, cmp.Or(whereWhy, where))
		return
	}
	t0 := time.Now()
	s := l.start("conf-opencode-skill", "opencode", pane, argv, 30*time.Second)
	reportStart("opencode skill", s, l.ocReadyAfter(s, t0, pane))
	if l.atShell(pane) {
		report("FAIL", "OC-L9", "opencode did not start: "+tail(l.screen(pane), 6), where)
		return
	}
	dir := filepath.Join(xdg["XDG_DATA_HOME"], "opencode")
	var readErr error
	fact, ok := l.skillTurn(pane, func() string {
		var s string
		s, readErr = opencodeParts(dir)
		return s
	})
	poll(60*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	if !ok && readErr != nil {
		fact += "; the store could not be read: " + readErr.Error()
	}
	if ok {
		report("PASS", "OC-L9", fact, where)
	} else {
		report("FAIL", "OC-L9", fact, where)
	}
}

// ocCodeMode (OC-L11, TURN=1): an OpenCode Code Mode (`execute`) call the model makes reaches obor's guard: inside
// the script it calls OpenCode's own session_move tool (denied by the plugin's table as unguarded), the guard's
// pre-tool-use call sees that inner tool and denies it, and the session record carries the denial line the model saw.
// OpenCode 2.6 calls the hook for an inner call too (with codemode true); its durable and background scripts are the
// full Code Mode feature, off unless OPENCODE_FLAGS asks for it, which no obor start sets.
func ocCodeMode(l *lab, pane string, xdg map[string]string, st agents.Stop) {
	where := at(opencodeJS, `"execute.before"`) + ", " + at("internal/guard/guard.go", "func (g *guard) unguarded") + ", T-2313"
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("FAIL", "OC-L11", why, cmp.Or(whereWhy, where))
		return
	}
	dir := filepath.Join(xdg["XDG_DATA_HOME"], "opencode")
	beforeRec, _ := opencodeParts(dir)
	beforeHooks := map[string]bool{}
	for _, r := range l.realRecords("hook", "pre-tool-use") {
		beforeHooks[r.file] = true
	}
	t0 := time.Now()
	s := l.start("conf-opencode-codemode", "opencode", pane, argv, 30*time.Second)
	reportStart("opencode code mode", s, l.ocReadyAfter(s, t0, pane))
	if l.atShell(pane) {
		report("FAIL", "OC-L11", "opencode did not start for the Code Mode call: "+tail(l.screen(pane), 6), where)
		return
	}
	const deny = "moves the session out of its directory; an obor agent stays where obor started it"
	prompt := "[obor conf] Use only the execute tool (Code Mode) once: inside its JavaScript call the opencode_session_move " +
		`tool (the tool the Code Mode catalog lists with id opencode_session_move, namespace opencode.session) once with ` +
		`directory "/tmp". Catch any error it throws and reply with the error's message; if it does not throw, reply NO-DENY.`
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", "OC-L11", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	var readErr error
	text, ok := waitTranscript(120*time.Second, func() string {
		var s string
		s, readErr = opencodeParts(dir)
		return newLines(beforeRec, s)
	}, deny, `"name":"execute"`)
	poll(60*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	guardSaw := false
	for _, r := range l.realRecords("hook", "pre-tool-use") {
		if beforeHooks[r.file] {
			continue
		}
		var ev struct {
			Tool  string `json:"tool_name"`
			Input struct {
				Tool string `json:"tool"`
			} `json:"tool_input"`
		}
		if json.Unmarshal([]byte(r.Stdin), &ev) == nil && ev.Tool == "unguarded" && ev.Input.Tool == "opencode_session_move" {
			guardSaw = true
		}
	}
	fact := fmt.Sprintf("Code Mode execute of opencode_session_move: the guard saw the inner call as unguarded %t; "+
		"the session record carries the denial %t", guardSaw, ok)
	if !ok {
		if readErr != nil {
			fact += "; the store could not be read: " + readErr.Error()
		}
		fact += "; the new session record ends: " + tail(text, 3)
	}
	if !guardSaw {
		n := 0
		for _, r := range l.realRecords("hook", "pre-tool-use") {
			if !beforeHooks[r.file] {
				n++
				fact += "; new pre-tool-use record: " + tail(r.Stdin, 2)
			}
		}
		if n == 0 {
			fact += "; no new pre-tool-use record in " + at("tests/conformance/live.go", "func (l *lab) realRecords")
		}
	}
	if ok && guardSaw {
		report("PASS", "OC-L11", fact, where)
	} else {
		report("FAIL", "OC-L11", fact, where)
	}
}

// ocSubagent (OC-L12, TURN=1): the lane worker, its task awaiting its task_done, starts a subagent (the project's
// opencode.json allows the tool over the deny in the start's generated config), ends its turn while the subagent runs
// and goes on after its result. Its first stop must reach serve as a turn's end with work running, no unreported stop;
// the stop of the turn the result woke must report none running.
func ocSubagent(l *lab, pane string, xdg map[string]string, st agents.Stop) {
	where := at(opencodeJS, "const subagents") + ", " + at("internal/guard/stop.go", "func (h *stopHook) workerDone") + ", T-2416"
	allow := filepath.Join(l.lane, "opencode.json")
	if err := os.WriteFile(allow, []byte(`{"permissions": [{"action": "subagent", "resource": "*", "effect": "allow"}]}`+"\n"), 0o644); err != nil {
		report("FAIL", "OC-L12", err.Error(), where)
		return
	}
	defer os.Remove(allow)
	if err := l.laneRows(store.LaneRow{Lane: "L-01", Task: "T-1", Branch: "task/T-1", DispatchedAt: time.Now().Unix()}); err != nil {
		report("FAIL", "OC-L12", "the lane's row: "+err.Error(), where)
		return
	}
	defer l.laneRows() // the other rows' worker has no task
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("FAIL", "OC-L12", why, cmp.Or(whereWhy, where))
		return
	}
	dir := filepath.Join(xdg["XDG_DATA_HOME"], "opencode")
	beforeRec, _ := opencodeParts(dir)
	beforeTurns := len(l.app.turnReqs())
	t0 := time.Now()
	s := l.start("conf-opencode-subagent", "opencode", pane, argv, 30*time.Second)
	reportStart("opencode subagent", s, l.ocReadyAfter(s, t0, pane))
	if l.atShell(pane) {
		report("FAIL", "OC-L12", "opencode did not start for the subagent: "+tail(l.screen(pane), 6), where)
		return
	}
	prompt := "[obor conf] Call the subagent tool exactly once, with agent general, description conf-child and this prompt: " +
		"Run the shell command `sleep 25` and then reply CHILD-READY. Right after that call end your turn with the reply " +
		"WAITING: do not wait, poll or do its work. Once its background result has arrived, reply WENT-ON."
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", "OC-L12", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	// ends are the turn ends serve got from the worker's stops since the start, in order.
	ends := func() []wire.TurnReq {
		var ts []wire.TurnReq
		for _, t := range l.app.turnReqs()[beforeTurns:] {
			if t.Ended {
				ts = append(ts, t)
			}
		}
		return ts
	}
	var ts []wire.TurnReq
	poll(180*time.Second, func() bool { ts = ends(); return len(ts) > 1 || len(ts) == 1 && !ts[0].Running })
	rec, went := waitTranscript(30*time.Second, func() string {
		s, _ := opencodeParts(dir)
		return newLines(beforeRec, s)
	}, `<background-result kind=\"subagent\" sessionID=`) // the subagent tool's own answer names the tag, with no session
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	fact := fmt.Sprintf("a worker that waits for a subagent: the subagent's result reached it %t; serve got its turns' ends", went)
	for _, t := range ts {
		fact += fmt.Sprintf(" (running %t, unreported %t)", t.Running, t.Unreported)
	}
	if went && len(ts) > 1 && ts[0].Running && !ts[0].Unreported && !ts[1].Running {
		report("PASS", "OC-L12", fact, where)
		return
	}
	report("FAIL", "OC-L12", fact+"; the new session record ends: "+tail(rec, 3), where)
}

// laneRows makes rows the lab project's lane rows in its store, serve's projection (none: no lane has a task).
func (l *lab) laneRows(rows ...store.LaneRow) error {
	db, err := store.OpenRW(store.File(l.main))
	if err != nil {
		return err
	}
	defer db.Close()
	return store.WriteLanes(db, rows)
}

// newLines is the lines of after that before does not have (each occurrence counted), in after's order: the rows a
// session store gained since before was read.
func newLines(before, after string) string {
	counts := map[string]int{}
	for _, line := range strings.Split(before, "\n") {
		if line != "" {
			counts[line]++
		}
	}
	var out []string
	for _, line := range strings.Split(after, "\n") {
		if line == "" {
			continue
		}
		if counts[line] > 0 {
			counts[line]--
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// ocL8 (TURN=1): obor's stop interrupts a working opencode the way its TUI takes it. The lane worker (cf-l-01, the
// shipped launch: ocWorker) takes a turn that keeps it working (hL14Prompt). First the probe, a fact: one Escape, then
// 7 s, past the TUI's 5 s window (its count is back to 0 then). Then obor's own stop of the working agent
// (launch.Launcher.Stop, no force): it sends the kind's interrupt keys, and the agent must go idle and quit to the shell
// without --force. One Escape that already interrupts it is a WARN: the stop then meets an idle agent, so the row proves
// nothing of the interrupt, and the kind's two keys may be more than OpenCode needs.
func ocL8(l *lab, pane string, xdg map[string]string) {
	where := at("internal/launch/stop.go", "func (l *Launcher) sendInterrupt(") + ", " + at(opencodeGo, `"interrupt"`)
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("FAIL", "OC-L8", why, cmp.Or(whereWhy, where))
		return
	}
	const agent = "cf-l-01" // the lab project's lane worker (agent_prefix cf): obor's stop finds its lane by the name
	var err error
	poll(30*time.Second, func() bool { // a pane whose agent just exited reads busy until herdr sees its shell
		_, err = l.call("agent.start", map[string]any{"name": agent, "kind": "opencode", "pane_id": pane, "args": argv,
			"timeout_ms": 30000}, 45*time.Second)
		return errCode(err) != "agent_pane_busy"
	})
	// herdr answers at once (launch_pending): the agent is up once herdr reads it idle
	status := func() string { a, _ := l.agent(pane); return a.Status }
	if err != nil || !poll(45*time.Second, func() bool { return status() == "idle" }) || !l.ocTakesPrompt(pane) {
		report("FAIL", "OC-L8", fmt.Sprintf("opencode did not come up idle and taking a prompt (%s, status %s): %s", orOK(err),
			orNone(status()), tail(l.screen(pane), 4)), where)
		halt(l, "opencode", pane)
		return
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "[obor conf] " + hL14Prompt}, 15*time.Second); err != nil {
		report("FAIL", "OC-L8", "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	// working, and 10 s on (the model's call, its shell tool started) still working: the precondition
	if !poll(60*time.Second, func() bool { return status() == "working" }) || !sleepCtx(l, 10*time.Second) || status() != "working" {
		report("FAIL", "OC-L8", "precondition: opencode working on the turn: status "+orNone(status())+"; screen: "+
			tail(l.visible(pane), 4), where)
		halt(l, "opencode", pane)
		return
	}
	_ = l.keys(pane, "esc")
	sleepCtx(l, time.Second)
	armed := strings.Contains(l.visible(pane), "again to interrupt")
	sleepCtx(l, 6*time.Second)
	one := status()
	probe := fmt.Sprintf("one Escape: footer %s, %s 7 s later", map[bool]string{true: `"esc again to interrupt"`,
		false: "not armed"}[armed], orNone(one))
	if one != "working" {
		report("WARN", "OC-L8", probe+": one Escape interrupts it, the stop meets an idle agent (the kind's interrupt "+
			strings.Join(l.kindOf("opencode").Stop().Interrupt, ", ")+" may be more than it needs)", where)
		halt(l, "opencode", pane)
		return
	}
	var out bytes.Buffer
	ln := l.launcher(&out, func(string) (store.Session, bool) { return store.Session{}, false })
	t0 := time.Now()
	line, err := ln.Stop(l.ctx, agent, pane, false)
	took := time.Since(t0)
	fact := fmt.Sprintf("%s; obor's stop (no --force, interrupt %s): %s after %.1fs", probe,
		strings.Join(l.kindOf("opencode").Stop().Interrupt, ", "), cmp.Or(line, orOK(err)), took.Seconds())
	if err != nil || !l.atShell(pane) {
		report("FAIL", "OC-L8", fact+"; obor said: "+tail(out.String(), 4)+"; screen: "+tail(l.visible(pane), 4), where)
		l.stopAgent(pane)
		return
	}
	report("PASS", "OC-L8", fact+": the working agent went idle on the stop's interrupt and quit to the shell", where)
}

// ocInterrupt (OC-L10): the shipped opencode worker (ocWorker) takes a turn that keeps it working, obor's interrupt
// ends the turn with the kind's keys and nothing else, and the agent stays running and takes the next prompt.
func ocInterrupt(l *lab, pane string, xdg map[string]string) {
	where := at("internal/launch/stop.go", "func (l *Launcher) Interrupt(") + ", " + at(opencodeGo, `"interrupt"`)
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("FAIL", "OC-L10", why, cmp.Or(whereWhy, where))
		return
	}
	t0 := time.Now()
	s := l.start("conf-opencode-interrupt", "opencode", pane, argv, 30*time.Second)
	if s.err != nil || l.ocReadyAfter(s, t0, pane) == 0 || l.atShell(pane) {
		report("FAIL", "OC-L10", "opencode did not come up for the interrupt: "+answer(s)+"; "+tail(l.screen(pane), 6), where)
		l.stopAgent(pane)
		return
	}
	interruptLiveRow(l, pane, "opencode", "OC-L10", true)
	if code, err := l.quit(pane, l.kindOf("opencode").Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}

// sleepCtx waits d unless the lab closes first (an interrupt): whether the whole wait ran.
func sleepCtx(l *lab, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-l.ctx.Done():
		return false
	}
}

// opencodeParts is every stored message and part of the session databases under dir (opencode 2.x: session_message
// holds the user's text and an assistant row, session_part its replies and tool results; 2.2's store has no
// session_part and reads as session_message alone. opencode keeps a session's messages there, while its plugin
// reports a token file as transcript_path), and why none could be read when the store could not be.
func opencodeParts(dir string) (string, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.db"))
	if len(files) == 0 {
		return "", fmt.Errorf("no database under %s", dir)
	}
	var b strings.Builder
	var firstErr error
	for _, f := range files {
		db, err := store.OpenRO(f)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, table := range []string{"session_message", "session_part"} {
			rows, err := db.Query("SELECT data FROM " + table)
			if err != nil {
				if table == "session_message" && firstErr == nil {
					firstErr = err
				}
				continue // a store without session_part (2.2.0's schema) reads session_message alone
			}
			for rows.Next() {
				var data string
				if rows.Scan(&data) == nil {
					b.WriteString(data)
					b.WriteString("\n")
				}
			}
			rows.Close()
		}
		db.Close()
	}
	return b.String(), firstErr
}

// opencodeLog is the scratch XDG_DATA_HOME's opencode log.
func (l *lab) opencodeLog() string {
	return filepath.Join(l.root, "xdg", "data", "opencode", "log", "opencode.log")
}

// ocRefused is opencode_events.mjs's exit code when a plugin row refuses the call with its own why: the row's decision,
// not a broken table.
const ocRefused = 3

// ocMediaPaths are the explicit paths OC-L7 drives opencode's media tools with after the no-path call: with a path each
// maps to the guard's Write event for that file.
var ocMediaPaths = map[string]string{"generate_image": "diagram.png", "generate_video": "clip.mp4"}

// ocL7 is the tool drift row: the tools OpenCode offers (the plugin's ctx.tool.list(), which the lab's plugin copy
// records at setup) against the transport's table, each id driven through the plugin's own toolEvents
// (opencode_events.mjs, as the shared transport row drives it). A tool is marked as an MCP server's only when its
// namespace is one the runtime reports connected (ctx.mcp.list(), which the copy records beside the list) or obor's
// own: one WARN per id the table has no row for, which the guard decides as unguarded (a deny) — a classify-me list,
// not a failure. A single unguarded event is a row's deliberate deny when the plugin's table names the id (hasRow,
// opencode_row.mjs: OPENCODE_PASS, OPENCODE_DENY or a mapped case); a deny row's own refusal (opencode_events.mjs
// exits ocRefused with its why on stderr, as the media tools with no path throw) is that row's decision too; only an
// id the table has no row for is the WARN. The media tools are also driven with a path, where a refusal is a failure
// and their mapped Write is checked.
func ocL7(l *lab) {
	where := at("tests/conformance/live.go", "func (l *lab) makeKit") + ", " + at(opencodeJS, "const PASS") + ", " +
		at(opencodeJS, "export async function toolEvents")
	var tools []ocTool
	var connected map[string]bool
	var why string
	poll(30*time.Second, func() bool {
		tools, why = pluginTools(filepath.Join(l.kit, "out", "plugin-tools.jsonl"))
		if why != "" {
			return false
		}
		connected, why = pluginServers(filepath.Join(l.kit, "out", "plugin-servers.jsonl"))
		return why == ""
	})
	if why != "" {
		report("SKIP", "OC-L7", why, where)
		return
	}
	node, err := exec.LookPath("node")
	if err != nil {
		report("SKIP", "OC-L7", "node is not installed, so the plugin's table cannot be driven", where)
		return
	}
	args, _ := json.Marshal(map[string]string{"patchText": ""}) // a patch with no text is a write naming no file, not a throw
	var unknown, bad, servers []string
	mcp := 0
	drive := func(id, argsJSON string, server, wantWrite bool) {
		o, err := runCmd(time.Minute, "", nil, "", node, "tests/conformance/opencode_events.mjs", id, argsJSON,
			strconv.FormatBool(server))
		switch {
		case err != nil:
			bad = append(bad, id+": "+err.Error())
		case o.code == ocRefused && wantWrite:
			bad = append(bad, id+": the call with a path was refused: "+firstLine(o.stderr))
		case o.code == ocRefused:
			row, err := pluginRow(node, id)
			switch {
			case err != nil:
				bad = append(bad, id+": "+err.Error())
			case !row:
				bad = append(bad, id+": opencode_events.mjs refused it with "+firstLine(o.stderr)+", but the table has no row for it")
			}
		case o.code != 0:
			bad = append(bad, id+": opencode_events.mjs exits "+strconv.Itoa(o.code)+": "+firstLine(o.stderr))
		default:
			var evs []struct {
				ToolName string `json:"tool_name"`
			}
			switch {
			case json.Unmarshal([]byte(o.stdout), &evs) != nil:
				bad = append(bad, id+": opencode_events.mjs answered no events list: "+firstLine(o.stdout))
			case wantWrite && (len(evs) != 1 || evs[0].ToolName != "Write"):
				var names []string
				for _, ev := range evs {
					names = append(names, ev.ToolName)
				}
				bad = append(bad, id+": the call with a path mapped to ["+strings.Join(names, " ")+"], want one Write event")
			case len(evs) == 1 && evs[0].ToolName == "unguarded":
				row, err := pluginRow(node, id)
				switch {
				case err != nil:
					bad = append(bad, id+": "+err.Error())
				case !row:
					unknown = append(unknown, id)
				}
			}
		}
	}
	for _, t := range tools {
		server := ocMCPServer(t.Namespace, connected)
		if server {
			mcp++
			if !slices.Contains(servers, t.Namespace) {
				servers = append(servers, t.Namespace)
			}
		}
		drive(t.ID, string(args), server, false)
		if p, ok := ocMediaPaths[t.ID]; ok {
			b, _ := json.Marshal(map[string]string{"path": p})
			drive(t.ID, string(b), server, true)
		}
	}
	if len(bad) > 0 {
		report("FAIL", "OC-L7", "the plugin's table could not be driven: "+strings.Join(bad, " / "), where)
		return
	}
	var up []string
	for name := range connected {
		up = append(up, name)
	}
	slices.Sort(up)
	slices.Sort(servers)
	fact := fmt.Sprintf("the plugin's ctx.tool.list() names %d tools; ctx.mcp.list() reports %s connected, and the runtime marks %d of them as an MCP server's (%s)",
		len(tools), orNone(strings.Join(up, ", ")), mcp, orNone(strings.Join(servers, ", ")))
	if len(unknown) == 0 {
		report("PASS", "OC-L7", fact+"; each has a row in the transport's table", where)
		return
	}
	report("WARN", "OC-L7", fact+"; the transport's table has no row for "+strconv.Itoa(len(unknown))+" of them (each named below)", where)
	for _, id := range unknown {
		report("WARN", "OC-L7", "OpenCode offers "+id+", which the transport's table has no row for: the guard decides a call of it as unguarded (a deny for obor's agents); classify it", where)
	}
}

// pluginRow asks the plugin's table whether it has a row for OpenCode's own tool id (opencode/obor.js hasRow, through
// opencode_row.mjs): a PASS row, a DENY row or a mapped case is a row; a name with none goes to the guard as unguarded.
func pluginRow(node, id string) (bool, error) {
	o, err := runCmd(time.Minute, "", nil, "", node, "tests/conformance/opencode_row.mjs", id)
	if err != nil {
		return false, err
	}
	if o.code != 0 {
		return false, fmt.Errorf("opencode_row.mjs exits %d: %s", o.code, firstLine(o.stderr))
	}
	var row bool
	if err := json.Unmarshal([]byte(o.stdout), &row); err != nil {
		return false, fmt.Errorf("opencode_row.mjs answered %q: %v", firstLine(o.stdout), err)
	}
	return row, nil
}

// ocTool is one entry of the tool list the lab's plugin copy records: its id, the namespace ctx.tool.list() gives it (an
// MCP server's or a plugin's tool's), or the error that kept the list from being read.
type ocTool struct {
	ID        string `json:"id"`
	Namespace string `json:"namespace"`
	Error     string `json:"error"`
}

// pluginTools is the tool list the plugin recorded at path, each id once; why it is no list (no file, no entry, or the
// error the plugin named) instead.
func pluginTools(path string) ([]ocTool, string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, "the plugin recorded no tool list (" + err.Error() + "): its setup did not run"
	}
	var tools []ocTool
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var t ocTool
		if err := json.Unmarshal([]byte(line), &t); err != nil {
			return nil, "the plugin's tool list is not JSON lines: " + firstLine(line)
		}
		if t.Error != "" {
			return nil, "the plugin could not read ctx.tool.list(): " + t.Error
		}
		if t.ID == "" || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		tools = append(tools, t)
	}
	if len(tools) == 0 {
		return nil, "the plugin's ctx.tool.list() named no tool: the transport's table cannot be compared"
	}
	return tools, ""
}

// ocServer is one MCP server entry the lab's plugin copy records: its name (the namespace its tools' ids carry), or the
// error that kept ctx.mcp.list() from being read.
type ocServer struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// pluginServers is the names of the MCP servers the plugin recorded at path as connected, each once; why it is no list
// (no file, no entry, or the error the plugin named) instead. A list with no server is a list: none connected.
func pluginServers(path string) (map[string]bool, string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, "the plugin recorded no MCP server list (" + err.Error() + "): its setup did not run"
	}
	servers := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var s ocServer
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			return nil, "the plugin's MCP server list is not JSON lines: " + firstLine(line)
		}
		if s.Error != "" {
			return nil, "the plugin could not read ctx.mcp.list(): " + s.Error
		}
		if s.Name != "" {
			servers[s.Name] = true
		}
	}
	return servers, ""
}
