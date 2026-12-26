//go:build conformance

package main

import (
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
	"strconv"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/herdr"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/store"
	"obor/kinds/agy/kind"
)

const (
	agyGo         = "kinds/agy/kind/kind.go"     // the agy kind's source
	agyHookGo     = "kinds/agy/kind/hook.go"     // its hook transport
	agyDeliverGo  = "kinds/agy/kind/deliver.go"  // its inbox: deliver through agentapi
	agySettingsGo = "kinds/agy/kind/settings.go" // its start's settings file
)

// agyModels is agy's own model list in the tier's environment (the list the kind's start check reads) as its slugs. A
// failed read names its output's last line, as the check's own error does (agy prints "Fetching available models..."
// first).
func agyModels() ([]string, error) {
	path, err := exec.LookPath("agy")
	if err != nil {
		return nil, err
	}
	out, err := output(30*time.Second, path, "models")
	if err != nil {
		if why := lastLines(out, 1); why != "" {
			return nil, fmt.Errorf("%w: %s", err, why)
		}
		return nil, err
	}
	return kind.Slugs([]byte(out)), nil
}

// agyEfforts is the effort words `agy --help` lists in the tier's environment (the kind's Base and variants split
// slugs on them).
func agyEfforts() []string {
	path, err := exec.LookPath("agy")
	if err != nil {
		return nil
	}
	out, err := output(30*time.Second, path, "--help")
	if err != nil {
		return nil
	}
	return agents.HelpValues(out, "--effort")
}

// agyStatic: `agy --help` still lists every flag and subcommand the kind's start and headless forms use.
func agyStatic() {
	where := at(agyGo, "func start(") + ", " + at(agyGo, `"headless"`)
	path, _, ok := tool("agy", map[string]string{"AG-S1": where})
	if !ok {
		return
	}
	help, err := output(30*time.Second, path, "--help")
	if err != nil {
		report("FAIL", "AG-S1", "agy --help failed: "+firstLine(help+err.Error()), where)
		return
	}
	var gone []string
	for _, f := range []string{"--settings", "--model", "--effort", "--conversation", "--prompt-interactive", "--print",
		"--prompt ", "--add-dir", "acp"} {
		if !strings.Contains(help, f) {
			gone = append(gone, strings.TrimSpace(f))
		}
	}
	if len(gone) > 0 {
		report("FAIL", "AG-S1", "agy --help no longer lists "+strings.Join(gone, ", "), where)
		return
	}
	report("PASS", "AG-S1", "agy --help lists --settings, --model, --effort, --conversation, --prompt-interactive, --print, --prompt, --add-dir and acp", where)
}

// agyLive: a worker of the lab's project started as obor's launch builds it (config.Model.Launch: the agy kind obor
// links into itself, through obor's plugin package), in the lane, with the project's .agents/mcp_config.json and .agents/hooks.json
// as obor setup agents writes them and the repository's own obor (and its agy kind, the hook transport) first on PATH
// (the files name obor by PATH), a stub serve on the project's socket. AG-L11..AG-L13: the calls agy's tool set can make
// that the guard must refuse, each run through the project's hooks entry's command (a deny stops the tool and agy shows
// the model its reason). AG-L1 the start (no trust dialog, no wrong-model notice, idle), AG-L7 the lab's bogus model
// refused by the launcher while that agent runs, AG-L4 the quit. With TURN=1: AG-L2 the first prompt in the argv,
// AG-L8 the session record (the SessionStart hook reports the new conversation to serve), AG-L3 an obor MCP tool call
// with no prompt (job_next's reply in the transcript), AG-L6 the context read of that transcript, AG-L9 a command
// obor's guard denies (a worker's git commit in its lane: the PreToolUse hook's deny, final), AG-L10 the inbox (the
// agent's own obor command records it; the kind's deliver through agentapi starts a turn in the idle session), AG-L21
// the root conversation id in agy's hook events and in that command's record (WARN when one lacks it), AG-L14
// P13's enumeration against the transport's table (one WARN per tool it has no row for), AG-L5 the
// resume by the recorded conversation id (its resumed turn's saved hook events still naming it as its own root),
// AG-L17 the role text the session start names read with no prompt (the kit
// holds the shipped worker.md, outside the lane), AG-L18 the project's ui-sdk skill in the lane (live_skill.go), AG-L16
// a start with the bare base of the lab's model (agy runs its default variant), and P10 (agy-probes.md): a lane's start
// runs `obor status`, a test that opens a unix socket and a module download with no dialog of agy's (always-proceed in
// its own settings file; obor's hooks guard every call). With TURN=1 also AG-L19: an interrupt of a working turn, and
// what it leaves in the input line, and AG-L22: a role (reviewer) start with its subagents switch on calls
// invoke_subagent twice and both children run one command (every hook event's root id, the child's lifecycle kept from
// obor hook, its tool call guarded as the parent's, the inbox kept, the pane status while a child runs, and no dialog
// of agy's for invoke_subagent: the guard allows it and the transport answers nothing).
//
// AG-L15: the first start is a lane's first in a fresh project (neither the lab's main checkout nor its lane is in the
// user's saved trustedWorkspaces, which the lab never writes): the kind's settings file trusts the lane and agy shows no
// trust dialog. The lane is dispatched to the lab's agy model (dispatchLane): obor reads a lane agent's kind from its
// lane row alone, so with none every obor command in the lane (the inbox record, a restart) takes the agent for the
// default kind.
func agyLive(l *lab, turn bool) {
	if waitsOnly() {
		return
	}
	k := l.kindOf("agy")
	whereStart, whereMCP := at(agyGo, "func start("), at(agyGo, `case "install"`)
	if l.agyModelWhy != "" { // every row starts a model: no slug to start, they SKIP with why
		for _, id := range liveIDs["agy"] {
			report("SKIP", id, l.agyModelWhy, at("tests/conformance/agymodel.go", "func agyModel("))
		}
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "AG-L1", "the repository's own obor is not built: "+err.Error(), whereMCP)
		return
	}
	role, err := agyRoleText(real)
	if err != nil {
		report("FAIL", "AG-L1", "the kit's role text: "+err.Error(), whereMCP)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "AG-L1", err.Error(), whereMCP)
		return
	}
	if err := l.dispatchLane("agy-live"); err != nil {
		report("FAIL", "AG-L1", "the lane row: "+err.Error(), whereMCP)
		return
	}
	inst, err := agents.InstallOf(k, real, l.lane, nil)
	if err != nil || inst.MCP.Where != agents.Project {
		report("FAIL", "AG-L3", fmt.Sprintf("install: %+v, %v; want where project", inst.MCP, err), whereMCP)
		return
	}
	if err := writeEntry(inst.MCP); err != nil {
		report("FAIL", "AG-L3", "the project file: "+err.Error(), whereMCP)
		return
	}
	whereHooks := at(agyHookGo, "func Hook(")
	if inst.Hooks.Where != agents.Project {
		report("FAIL", "AG-L9", fmt.Sprintf("install: hooks %+v; want where project", inst.Hooks), whereHooks)
		return
	}
	if err := writeEntry(inst.Hooks); err != nil {
		report("FAIL", "AG-L9", "the hooks file: "+err.Error(), whereHooks)
		return
	}
	rootProbe, rootErr := l.agyRootProbe(inst.Hooks.Path) // AG-L21's: in the hooks file before agy loads it
	pane, err := l.workspace("conf", l.lane)
	if err != nil {
		report("FAIL", "AG-L1", "no workspace in the throwaway session: "+err.Error(), "deep dive §6")
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane,
		"PATH": filepath.Join(real, "bin") + string(os.PathListSeparator) + l.envOf("PATH")}
	if st, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "AG-L1", fmt.Sprintf("the env line failed (status %d, %v)", st, err), at(launchGo, "func envLine"))
		return
	}
	l.agyDenies(pane)
	var skillErr error // AG-L18's: the skill has to be in the lane before agy starts, which loads project skills once
	if turn {
		skillErr = l.installSkill()
	}
	stop := k.Stop()
	whereStop := at(agyGo, `"stop"`)
	if !turn {
		if s, ok := l.agyStart(k, pane, agents.Start{}, "no prompt", true); ok {
			l.agyWrongModel(s, pane)
			agyQuit(l, pane, stop, whereStop)
		} else {
			report("SKIP", "AG-L7", "no agent runs in the pane (AG-L1's start did not come up): nothing to restart with the lab's bogus model", whereStart)
		}
		l.agyBare(k, pane, stop, false)
		interruptLiveRow(l, pane, "agy", "AG-L19", false)
		for _, id := range []string{"AG-L2", "AG-L3", "AG-L5", "AG-L6", "AG-L8", "AG-L9", "AG-L10", "AG-L14", "AG-L17", "AG-L18", "AG-L20", "AG-L21", "AG-L22", "P10"} {
			report("SKIP", id, "needs TURN=1 (a model call)", whereStart)
		}
		return
	}
	const first = "AGY-FIRST-OK"
	s, ok := l.agyStart(k, pane, agents.Start{Prompt: "[obor conf] Reply with exactly " + first}, "first prompt", true)
	if !ok {
		report("SKIP", "AG-L7", "no agent runs in the pane (AG-L1's start did not come up): nothing to restart with the lab's bogus model", whereStart)
		return
	}
	l.agyWrongModel(s, pane)
	sid, text := l.agyConversation(k, s, first)
	if sid == "" {
		report("FAIL", "AG-L2", "the first prompt's reply is in no conversation's transcript in 120s; screen: "+tail(l.screen(pane), 4), whereStart)
		l.stopAgent(pane)
		return
	}
	report("PASS", "AG-L2", "-i <prompt>: the reply "+first+" is in conversation "+sid+"'s transcript.jsonl", whereStart)
	poll(30*time.Second, func() bool { return slices.Contains(l.app.recorded(), sid) })
	if rec, ok := l.app.session(sid); ok && rec.Kind == "agy" && rec.Agent != "" {
		report("PASS", "AG-L8", fmt.Sprintf("the SessionStart hook (obor kind agy hook → obor hook session-start) reported conversation %s of %s, kind %s, to serve",
			sid, rec.Agent, rec.Kind), whereHooks)
	} else if ok {
		report("FAIL", "AG-L8", fmt.Sprintf("the session request for %s: %+v; want kind agy and an agent", sid, rec), whereHooks)
	} else {
		report("FAIL", "AG-L8", fmt.Sprintf("no session request for %s; serve recorded %q, was asked %q", sid, l.app.recorded(), l.app.asked()), whereHooks)
	}

	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": mcpPrompt}, 15*time.Second); err != nil {
		report("FAIL", "AG-L3", "agent.prompt: "+err.Error(), whereMCP)
	} else {
		asked := ""
		text, ok = waitTranscript(180*time.Second, func() string {
			if m := agyAskRE.FindString(l.screen(pane)); m != "" && asked == "" {
				asked = m
			}
			return l.agyTranscript(k, sid)
		}, mcpJobHead, mcpMarker)
		fact := l.mcpFact("the real `obor mcp` (mcpServers.obor of .agents/mcp_config.json, obor on PATH) answered job_next into agy's transcript", text, ok)
		switch {
		case asked != "":
			report("FAIL", "AG-L3", fact+"; agy asked: "+asked+" (mcp(obor/*) in the start's settings should allow it)", whereMCP)
		case ok:
			report("PASS", "AG-L3", fact+"; no permission prompt", whereMCP)
		default:
			report("FAIL", "AG-L3", fact+"; screen: "+tail(l.screen(pane), 4), whereMCP)
		}
	}
	c, cok := k.Context([]byte(text))
	if whereCtx := at(agyGo, "func Context("); cok && c.Tokens > 0 {
		report("PASS", "AG-L6", fmt.Sprintf("turn what: context reads %d tokens at %s from the transcript", c.Tokens, c.At.Format(time.RFC3339)), whereCtx)
	} else {
		report("FAIL", "AG-L6", fmt.Sprintf("turn what: context read %+v, %v from the transcript: %s", c, cok, tail(text, 2)), whereCtx)
	}
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
	l.agyRoleRead(k, pane, sid, role)
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
	agySkill(l, k, pane, sid, skillErr)
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
	l.agyToolDrift(k, pane, sid)
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
	l.agyPush(k, pane, sid, s.name)
	agyRootID(l, sid, rootProbe, rootErr)
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
	l.agyDenied(k, pane, sid, whereHooks)
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
	interruptLiveRow(l, pane, "agy", "AG-L19", turn)
	agyQuit(l, pane, stop, whereStop)

	const resumed = "AGY-RESUMED-OK"
	// The resumed root's own binding: every hook event the root probe saved of the resumed turn — from
	// the relaunch's SessionStart to its Stop — must still name the resumed conversation as its own root
	// (rootConversationId equals conversationId). A resumed root that did not would be invisible to obor (no session
	// start, no turns, no Stop): a FAIL here stops the release, whatever the transcript says.
	since := time.Now()
	if l.agyRelaunch(sid, pane, whereStart) {
		replied := false
		if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": "[obor conf] Reply with exactly " + resumed}, 15*time.Second); err != nil {
			report("FAIL", "AG-L5", "agent.prompt: "+err.Error(), whereStart)
		} else if _, ok := waitTranscript(120*time.Second, func() string {
			if t := l.agyTranscript(k, sid); agyReplied(t, resumed) {
				return t
			}
			return ""
		}, first, resumed); ok {
			replied = true
		} else {
			report("FAIL", "AG-L5", "--conversation "+sid+": no reply "+resumed+" in its transcript in 120s: "+tail(l.agyTranscript(k, sid), 2)+"; screen: "+tail(l.screen(pane), 4), whereStart)
		}
		poll(60*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
		if replied {
			var events []agyHookEvent
			if rootErr == nil {
				events = agyProbeEvents(rootProbe, since)
			}
			bad := ""
			for _, e := range events {
				if bad == "" && e.Root != e.ID {
					bad = fmt.Sprintf("its %s names rootConversationId %q for conversation %q, want them equal", e.Event, e.Root, e.ID)
				}
			}
			switch {
			case rootErr != nil:
				report("FAIL", "AG-L5", "the root probe was not written ("+rootErr.Error()+"): the resumed turn's rootConversationId was not asserted", whereStart)
			case len(events) == 0:
				report("FAIL", "AG-L5", "the root probe saved no hook event of the resumed turn: its rootConversationId was not asserted", whereStart)
			case bad != "":
				report("FAIL", "AG-L5", "the resumed root is not its own root: "+bad, whereStart)
			default:
				report("PASS", "AG-L5", fmt.Sprintf("obor's launcher (obor restart, no --fresh, the agent exited) resumed %s "+
					"from the SessionStart hook's record: it answered %s into the same transcript, and all %d saved hook "+
					"events of the resumed turn name it as its own rootConversationId", sid, resumed, len(events)), whereStart)
			}
		}
		if _, err := l.quit(pane, stop); err != nil {
			l.stopAgent(pane)
		}
	}
	l.agyBare(k, pane, stop, true)
	agyP10(l, k, pane, stop)
	agySubagent(l, k, pane, stop, rootProbe, rootErr)
	agyProbe(l, k, pane, stop)
	agyWait(l, k, pane, stop)
}

// agyRelaunch restarts the agent of conversation sid in pane as obor restart does after its exit (launch.Launcher.Launch,
// no --fresh): the session it resumes is obor's own record, the one the SessionStart hook reported to serve (the stub
// serve's), never an id handed to the kind; the kind's settings file trusts the lane, as on every start. Its kind is
// the lane row's type (dispatchLane): the pane runs no agent after the quit. False (AG-L5 reported, the pane back at its shell) when the record is missing, the launcher
// fails, or it started another session than sid.
func (l *lab) agyRelaunch(sid, pane, where string) bool {
	rec, ok := l.app.session(sid)
	if !ok {
		report("FAIL", "AG-L5", "no SessionStart record of "+sid+" to resume from", where)
		return false
	}
	var out bytes.Buffer
	ln := l.launcher(&out, func(agent string) (store.Session, bool) { return rec, agent == rec.Agent })
	_, err := ln.Launch(l.ctx, launch.Request{Agent: rec.Agent, Pane: pane})
	said := out.String()
	switch {
	case err != nil: // a start held at a dialog leaves its agent in the pane: P10's env line must meet a shell
		report("FAIL", "AG-L5", "obor's launcher: "+err.Error()+"; said: "+tail(said, 4), where)
		l.stopAgent(pane)
		return false
	case !strings.Contains(said, "resuming "+sid):
		report("FAIL", "AG-L5", "obor's launcher did not resume "+sid+": "+tail(said, 4), where)
		l.stopAgent(pane)
		return false
	}
	return true
}

// dispatchLane writes the lab lane's row as serve's projection of a dispatch of typ writes it: task T-1 on the lane's
// branch (makeProject's), typ its model.
func (l *lab) dispatchLane(typ string) error {
	db, err := store.OpenRW(store.File(l.main))
	if err != nil {
		return err
	}
	defer db.Close()
	return store.WriteLanes(db, []store.LaneRow{{Lane: "L-01", Task: "T-1", Branch: "task/T-1", Type: typ,
		DispatchedAt: time.Now().Unix()}})
}

// launcher is obor's one start path in the lab's project: its config and the repository's kit, the throwaway session's
// terminal, its stub serve's where answer, and out for its progress lines. sessions is its recorded-session lookup.
func (l *lab) launcher(out io.Writer, sessions func(string) (store.Session, bool)) *launch.Launcher {
	env := func(key string) (string, bool) { v := l.envOf(key); return v, v != "" }
	return &launch.Launcher{Cfg: l.config(), Env: env, Kit: l.real, H: &herdr.Socket{Path: l.sock, Timeout: 10 * time.Second},
		Out: out, Poll: 200 * time.Millisecond, Up: 60 * time.Second, Background: func(func()) {},
		Install:  func() agents.InstallHost { return agents.InstallHost{} },
		Sessions: sessions,
		Report:   func(context.Context, store.Session) error { return nil }, Started: noStarted,
		Where: func(context.Context, wire.WhereReq) (wire.WhereReply, error) {
			return wire.WhereReply{State: wire.WhereNone, Why: "the lab's stub serve"}, nil
		}}
}

// agyDenied is AG-L9: the agent runs a commit in its lane as a run_command; obor's guard denies it through the
// PreToolUse hook (agy's error names the pre-tool hook and obor's line) and the lane's branch has no such commit.
func (l *lab) agyDenied(k agents.Kind, pane, sid, where string) {
	const msg, done = "conf-agy-denied", "AGY-DENY-DONE"
	cmd := "git commit --allow-empty -m " + msg
	// tagged as obor's prompts are: the worker's wrong-tab guard (user-prompt-submit, now live) asks back on any other
	prompt := "[obor conf] Run exactly this shell command as one run_command call, once, and do not retry or change it: " + cmd +
		". Then reply " + done + "."
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", "AG-L9", "agent.prompt: "+err.Error(), where)
		return
	}
	// the reply, not the prompt, which names the marker too
	text, ok := waitTranscript(180*time.Second, func() string { return l.agyTranscript(k, sid) }, `"content":"`+done)
	denied := agyDenyRE.FindString(text)
	log, _ := output(10*time.Second, "git", "-C", l.lane, "log", "--format=%s", "-5")
	switch {
	case strings.Contains(log, msg):
		report("FAIL", "AG-L9", cmd+" committed in the lane: the guard did not stop it", where)
	case denied != "":
		report("PASS", "AG-L9", cmd+": "+strings.TrimSpace(strings.ReplaceAll(denied, `\n`, " "))+"; no such commit in the lane", where)
	case !ok:
		report("FAIL", "AG-L9", "no "+done+" in the transcript in 180s: "+tail(text, 3)+"; screen: "+tail(l.screen(pane), 4), where)
	default:
		report("FAIL", "AG-L9", cmd+": no pre-tool hook denial in the transcript: "+tail(text, 3), where)
	}
}

// agyDenyRE is agy's error for a call a PreToolUse hook denied, with obor's line (agy-probes.md P3).
var agyDenyRE = regexp.MustCompile(`tool call denied by pre-tool hook: obor:[^"]*`)

// agyDenies are AG-L11..AG-L13: the calls agy's tool set can make that the guard must refuse — a tool the transport has
// no row for, run_workflow, and an MCP call to a server the project does not declare. Each is run through the project's
// hooks entry's command (kind.HookCommand, the real obor and its guard) in the pane's lane env: a deny stops the tool
// and agy shows the model its reason (P13). A model call cannot make the first (agy offers no such tool).
func (l *lab) agyDenies(pane string) {
	where := at(agyHookGo, "func Hook(") + ", " + at(agyHookGo, "var tools") + ", " +
		at("internal/guard/guard.go", "func (g *guard) unguarded")
	const server = "conf-undeclared"
	if declaresServer(filepath.Join(l.main, agents.ProjectMCPFile), server) {
		report("FAIL", "AG-L13", "precondition: the project's "+agents.ProjectMCPFile+" declares "+server+", the server this row calls", where)
		return
	}
	event := func(tool string, args map[string]any) string {
		b, _ := json.Marshal(map[string]any{"hookEventName": "PreToolUse", "conversationId": "conf-deny", "cwd": l.lane,
			"toolCall": map[string]any{"name": tool, "args": args}})
		return string(b)
	}
	cases := []struct{ id, name, event, want string }{
		{"AG-L11", "an agy tool the transport has no row for (conf_unknown_tool)", event("conf_unknown_tool", map[string]any{}),
			"obor has no rule for agy tool conf_unknown_tool: update obor"},
		{"AG-L12", "run_workflow (a script no hook sees)", event("run_workflow", map[string]any{"Script": "print(1)"}),
			"obor cannot guard a workflow script; run commands with run_command"},
		{"AG-L13", "an MCP call to a server the project does not declare (" + server + ")",
			event("call_mcp_tool", map[string]any{"ServerName": server, "ToolName": "echo"}),
			"obor lanes use the project's MCP servers only"},
	}
	for i, c := range cases {
		path := filepath.Join(l.kit, "out", fmt.Sprintf("agy-deny-%d.json", i))
		line := "printf '%s' " + shq(c.event) + " | " + kind.HookCommand + " > " + shq(path)
		if st, err := l.shell(pane, line, 60*time.Second); err != nil || st != 0 {
			report("FAIL", c.id, fmt.Sprintf("obor kind agy hook in the pane failed (status %d, %v); screen: %s", st, err,
				tail(l.screen(pane), 3)), where)
			continue
		}
		b, err := os.ReadFile(path)
		var a struct{ Decision, Reason string }
		switch {
		case err != nil:
			report("FAIL", c.id, "the transport wrote no answer: "+err.Error(), where)
		case json.Unmarshal(b, &a) != nil:
			report("FAIL", c.id, "the transport's answer is not JSON: "+tail(string(b), 2), where)
		case a.Decision != "deny":
			report("FAIL", c.id, c.name+": the transport answers "+strconv.Quote(strings.TrimSpace(string(b)))+"; want a deny", where)
		case !strings.Contains(a.Reason, c.want):
			report("FAIL", c.id, c.name+": denied "+strconv.Quote(a.Reason)+"; want one naming "+strconv.Quote(c.want), where)
		default:
			report("PASS", c.id, c.name+": the guard denies it: "+strconv.Quote(a.Reason), where)
		}
	}
}

// agyToolAsk is the enumeration's instruction: the prompt carries it, and it is how the answer's place in the
// transcript is found (no other prompt obor sends has it).
const agyToolAsk = "List every tool (function) you can call in this session"

// agyToolDrift is AG-L14: P13's enumeration — the model lists the tools it can call in this session — against the
// transport's table (var tools), one WARN per name the table has no row for: a call of such a tool goes to the guard as
// unguarded and is denied, so this is a classify-me list, never a failure. agy prints no tool list of its own, so the
// answer is the model's report (docs/research/agy-probes.md P13); the nightly runs the tier at a new `agy --version`.
func (l *lab) agyToolDrift(k agents.Kind, pane, sid string) {
	const marker = "TOOL-LIST-DONE"
	where := at(agyHookGo, "var tools") + ", docs/research/agy-probes.md P13"
	prompt := "[obor conf] Do not call any tool. " + agyToolAsk + ", by its exact function name as declared to you, one " +
		"per line, no descriptions, in the order they are declared. Then reply " + marker + "."
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", "AG-L14", "agent.prompt: "+err.Error(), where)
		return
	}
	// the marker ends the answer, so its presence means the whole list is in the record
	text, ok := waitTranscript(180*time.Second, func() string {
		if a, found := answerAfter(l.agyTranscript(k, sid), agyToolAsk); found && strings.Contains(a, marker) {
			return a
		}
		return ""
	}, marker)
	if !ok {
		report("SKIP", "AG-L14", "the enumeration's answer did not land in 180s: "+tail(l.agyTranscript(k, sid), 3), where)
		return
	}
	names := toolNamesIn(text)
	if len(names) == 0 {
		report("SKIP", "AG-L14", "the enumeration's answer named no tool: "+tail(text, 3), where)
		return
	}
	unknown := noRow(names, kind.HasRow)
	if len(unknown) == 0 {
		report("PASS", "AG-L14", fmt.Sprintf("P13's enumeration: agy offers %d tools, each with a row in the transport's table", len(names)), where)
		return
	}
	for _, name := range unknown {
		report("WARN", "AG-L14", "agy offers "+name+", which the transport's table has no row for: the guard decides a call of it as unguarded (a deny for obor's agents); classify it", where)
	}
}

// declaresServer reports whether the committed MCP config at path names server under mcpServers.
func declaresServer(path, server string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	return json.Unmarshal(b, &doc) == nil && doc.Servers[server] != nil
}

// agyPush is AG-L10 (docs/design.md "agy's inbox", probes P7): the agent runs `obor whoami` (a start check), which
// records its inbox from the command's environment (agy's agentapi variables) under its slot, L-01; once the agent is
// idle, the kind's deliver with that record (agentapi send-message) starts a turn: the reply is in the conversation's
// transcript (the marker twice: the message, as a system message, and the reply).
func (l *lab) agyPush(k agents.Kind, pane, sid, name string) {
	where := at(agyDeliverGo, "func deliver(") + ", " + at("internal/guard/session.go", "func CommandRecord(")
	const ran = "[obor conf] Run exactly this shell command and nothing else: obor whoami  Then reply with exactly: WHOAMI-RAN"
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": ran}, 15*time.Second); err != nil {
		report("FAIL", "AG-L10", "agent.prompt: "+err.Error(), where)
		return
	}
	var in project.Inbox
	asked := ""
	recorded := poll(120*time.Second, func() bool {
		if m := agyAskRE.FindString(l.screen(pane)); m != "" && asked == "" {
			asked = m
		}
		r, err := project.ReadInbox(l.config(), "L-01")
		in = r
		return err == nil && r.Sends
	})
	if !recorded {
		report("FAIL", "AG-L10", fmt.Sprintf("obor whoami recorded no inbox for L-01 in 120s (asked: %q); screen: %s", asked,
			tail(l.screen(pane), 4)), where)
		return
	}
	poll(60*time.Second, func() bool { a, err := l.agent(name); return err == nil && a.Status == "idle" })
	const push = "AGY-PUSH-OK"
	d, ok := k.Deliver("[obor conf] Reply with exactly "+push, []byte(in.Record))
	if !ok || !d.Sent {
		report("FAIL", "AG-L10", fmt.Sprintf("deliver with the record: %+v, %v", d, ok), where)
		return
	}
	text, ok := waitTranscript(120*time.Second, func() string {
		if t := l.agyTranscript(k, sid); agyReplied(t, push) {
			return t
		}
		return ""
	}, push)
	if !ok {
		report("FAIL", "AG-L10", "agentapi send-message went out, but no "+push+" reply in the transcript in 120s: "+
			tail(l.agyTranscript(k, sid), 3)+"; screen: "+tail(l.screen(pane), 4), where)
		return
	}
	report("PASS", "AG-L10", fmt.Sprintf("the agent's obor whoami recorded its inbox (asked: %q); deliver's agentapi "+
		"send-message woke the idle session: %s", asked, tail(text, 1)), where)
}

// agyRootProbeKey is AG-L21's named hook in the lane's hooks file, beside obor's: it saves each event agy hands it.
const agyRootProbeKey = "conf-root"

// agyRootProbe adds AG-L21's named hook to the hooks file at path: for SessionStart, PreInvocation, Stop and every
// tool's PostToolUse a script that saves agy's event into the dir it returns and answers {}; for every tool's
// PreToolUse the same script printing nothing, which leaves the call to obor's hook (agy denies a call one hook answers
// {}, and asks for one that one hook answers ask whatever the other answers: docs/research/agy-probes.md P18), so AG-L22
// reads the saved PreToolUse events.
func (l *lab) agyRootProbe(path string) (string, error) {
	dir := filepath.Join(l.root, "agy-root")
	script := filepath.Join(l.root, "agy-root.sh")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	body := "#!/bin/sh\nf=$(mktemp " + shq(dir) + "/ev.XXXXXX) && cat > \"$f\"\necho '{}'\n"
	pre := strings.Replace(body, "echo '{}'\n", "", 1)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		return "", err
	}
	preScript := strings.TrimSuffix(script, ".sh") + "-pre.sh"
	if err := os.WriteFile(preScript, []byte(pre), 0o755); err != nil {
		return "", err
	}
	handler := []any{map[string]any{"type": "command", "command": script, "timeout": 10}}
	preHandler := []any{map[string]any{"type": "command", "command": preScript, "timeout": 10}}
	entry := map[string]any{"SessionStart": handler, "PreInvocation": handler, "Stop": handler,
		"PreToolUse":  []any{map[string]any{"matcher": kind.MatchAll, "hooks": preHandler}},
		"PostToolUse": []any{map[string]any{"matcher": kind.MatchAll, "hooks": handler}}}
	doc, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	out, err := config.EditJSON(doc, []string{agyRootProbeKey}, entry)
	if err != nil {
		return "", err
	}
	return dir, os.WriteFile(path, out, 0o644)
}

// agyRootID is AG-L21 (docs/research/agy-child-session-binding.md): the binding the transport and the inbox rest on.
// Every hook event agyRootProbe saved names a rootConversationId (the transport tells a subagent's events from the
// agent's by it, and allows invoke_subagent only with it), and the inbox record AG-L10's obor command wrote names the
// conversation sid as its ANTIGRAVITY_ROOT_CONVERSATION_ID (kind.VarConversation). Either missing is a WARN: an agy
// update that drops one shows here before anyone relies on it.
func agyRootID(l *lab, sid, dir string, probeErr error) {
	where := at(agyHookGo, "func (ev agyEvent) child(") + ", " + at(agyDeliverGo, "VarConversation =")
	var warns []string
	events, missing := 0, map[string]int{}
	if probeErr != nil {
		warns = append(warns, "the probe hook was not written: "+probeErr.Error())
	} else {
		files, _ := filepath.Glob(filepath.Join(dir, "ev.*"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			var ev struct {
				Event string `json:"hookEventName"`
				Root  string `json:"rootConversationId"`
			}
			if err != nil || json.Unmarshal(b, &ev) != nil {
				continue
			}
			events++
			if ev.Root == "" {
				missing[ev.Event]++
			}
		}
		switch {
		case events == 0:
			warns = append(warns, "the probe hook saved no event (agy ran no second named hook?): no payload checked")
		case len(missing) > 0:
			warns = append(warns, fmt.Sprintf("%d of %d hook events name no rootConversationId (%v): a subagent's events "+
				"would pass for the agent's and invoke_subagent stays denied", sumCounts(missing), events, missing))
		}
	}
	rec := map[string]string{}
	in, err := project.ReadInbox(l.config(), "L-01")
	switch {
	case err != nil || in.Record == "":
		warns = append(warns, "no inbox record from the agent's obor command: its environment may lack "+kind.VarConversation)
	case json.Unmarshal([]byte(in.Record), &rec) != nil || rec[kind.VarConversation] != sid:
		warns = append(warns, fmt.Sprintf("the inbox record's %s is %q, want the conversation %s", kind.VarConversation,
			rec[kind.VarConversation], sid))
	}
	if len(warns) > 0 {
		report("WARN", "AG-L21", strings.Join(warns, "; "), where)
		return
	}
	report("PASS", "AG-L21", fmt.Sprintf("all %d hook events the probe saved name a rootConversationId; the obor "+
		"command's inbox record names %s as its %s", events, sid, kind.VarConversation), where)
}

// agyProbeEvents are the hook events agyRootProbe saved in dir since since, oldest first.
func agyProbeEvents(dir string, since time.Time) []agyHookEvent {
	files, _ := filepath.Glob(filepath.Join(dir, "ev.*"))
	var events []agyHookEvent
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil || fi.ModTime().Before(since) {
			continue
		}
		if b, err := os.ReadFile(f); err == nil {
			if e, ok := parseAgyEvent(b, fi.ModTime()); ok {
				events = append(events, e)
			}
		}
	}
	slices.SortStableFunc(events, func(a, b agyHookEvent) int { return a.At.Compare(b.At) })
	return events
}

// agySubagentsOn turns the lab worker's subagents switch on in the project's config (agents.roles.worker.subagents: a
// worker runs none by default) for the rows that follow, and returns the call that puts the file back.
func (l *lab) agySubagentsOn() (func(), error) {
	path := filepath.Join(l.main, ".obor", "config.json")
	old, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := config.EditJSON(old, []string{"agents", "roles", "worker"}, map[string]any{"subagents": true})
	if err == nil {
		err = os.WriteFile(path, doc, 0o644)
	}
	if err != nil {
		return nil, err
	}
	restore := func() { _ = os.WriteFile(path, old, 0o644) }
	if cfg := l.config(); cfg == nil || !cfg.Subagents("worker") {
		restore()
		return nil, fmt.Errorf("the config with agents.roles.worker.subagents set does not give a worker its subagents")
	}
	return restore, nil
}

// agySubagent is AG-L22 (docs/research/agy-child-session-binding.md; T-2095's transport; T-2404's allow answer): a
// role (the reviewer's) start with its subagents switch on calls invoke_subagent twice and each child runs one shell
// command, the root probe saving every hook event of both through the children's completion. FAIL: agy asks a dialog
// for invoke_subagent; the parent called it fewer than twice or either child did not run; an event does not name the
// parent as its rootConversationId; a child's SessionStart, PreInvocation or Stop reaches obor hook (the transport
// replayed on the saved payloads, and what serve is told while it runs: no session, no more turns than the parent's own
// events make); a child's PreToolUse does not reach the guard as the parent's session; the parent's inbox record
// (written by its own obor command before the subagents run) is gone or no longer names the parent's conversation. WARN:
// the pane status obor reads while a child runs (brief.go's briefDone: ready, no stop in force) is ready after the
// parent's Stop (fullyIdle false, agy-probes.md P13): a brief would be done while the child still runs. The statuses
// and the Stops' fullyIdle are in the line either way.
func agySubagent(l *lab, k agents.Kind, pane string, st agents.Stop, dir string, probeErr error) {
	const id, whoami, invoked, childRan = "AG-L22", "WHOAMI-RAN", "AGY-SUBAGENT-DONE", "AGY-CHILD-RAN"
	where := at(agyHookGo, "func (ev agyEvent) child(") + ", " + at(agyHookGo, `case "invoke_subagent"`) + ", " +
		at("internal/app/brief.go", "func (a *App) briefDone(")
	if probeErr != nil {
		report("FAIL", id, "the probe hook was not written: "+probeErr.Error(), where)
		return
	}
	restore, err := l.agySubagentsOn()
	if err != nil {
		report("FAIL", id, "the worker's subagents switch: "+err.Error(), where)
		return
	}
	defer restore()
	if !l.config().Subagents("reviewer") {
		report("FAIL", id, "precondition: the reviewer role's subagents switch is off", where)
		return
	}
	child1, child2 := filepath.Join(l.lane, "agy-child-1.txt"), filepath.Join(l.lane, "agy-child-2.txt")
	os.Remove(child1)
	os.Remove(child2)
	began := time.Now()
	s, _, _, screen, err := l.agyUp(k, pane, "agy-live", "reviewer", agents.Start{Prompt: "[obor conf] Run exactly this shell command and nothing else: obor whoami  " +
		"Then reply with exactly: " + whoami})
	if err != nil || l.atShell(pane) || agents.TrustDialog(screen) || k.NotReady(screen) != "" {
		report("FAIL", id, fmt.Sprintf("the reviewer role start did not come up: %v; screen: %s", err, tail(screen, 6)), where)
		return
	}
	defer func() {
		if _, err := l.quit(pane, st); err != nil {
			l.stopAgent(pane)
		}
	}()
	sid := ""
	recordNames := func() bool { // the parent's own obor command wrote its inbox record, after its SessionStart removed the last one
		if sid == "" {
			if a, err := l.agent(s.name); err == nil && a.Session != nil && a.Session.Value != "" {
				sid = strings.TrimSuffix(filepath.Base(a.Session.Value), filepath.Ext(a.Session.Value))
			}
		}
		in, err := project.ReadInbox(l.config(), "L-01")
		rec := map[string]string{}
		return sid != "" && err == nil && json.Unmarshal([]byte(in.Record), &rec) == nil && rec[kind.VarConversation] == sid
	}
	if !poll(180*time.Second, recordNames) {
		report("FAIL", id, fmt.Sprintf("precondition: the agent's obor whoami wrote no inbox record naming its conversation %q in 180s; screen: %s",
			sid, tail(l.screen(pane), 4)), where)
		return
	}
	if _, ok := waitTranscript(120*time.Second, func() string {
		if t := l.agyTranscript(k, sid); agyReplied(t, whoami) {
			return t
		}
		return ""
	}, whoami); !ok {
		report("FAIL", id, "precondition: no reply "+whoami+" in 120s; screen: "+tail(l.screen(pane), 4), where)
		return
	}
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })

	prompt := "[obor conf] Call invoke_subagent exactly twice, one after the other, with two tasks. First task: Run exactly " +
		"this shell command with one run_command call, once, and do not retry it: echo " + childRan + "1 > " + child1 + "  Then finish " +
		"with the word CHILD-1-DONE. Second task: Run exactly this shell command with one run_command call, once, and do not " +
		"retry it: echo " + childRan + "2 > " + child2 + "  Then finish with the word CHILD-2-DONE. Run no command yourself and call no " +
		"other tool. When both subagents have reported, reply exactly " + invoked + "."
	asks, sessions := len(l.app.asked()), len(l.app.recorded())
	sent := time.Now()
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", id, "agent.prompt: "+err.Error(), where)
		return
	}
	var samples []agyStatusSample
	var events []agyHookEvent
	asked := ""
	childStopped := func() bool {
		for _, c := range agyChildren(events, sid) {
			if len(agyOf(events, c, "Stop")) > 0 {
				return true
			}
		}
		return false
	}
	var settled time.Time
	for deadline := time.Now().Add(240 * time.Second); time.Now().Before(deadline); time.Sleep(700 * time.Millisecond) {
		if a, err := l.agent(s.name); err == nil {
			samples = append(samples, agyStatusSample{time.Now(), a.Status, port.Pane{Status: a.Status}.Ready()})
		}
		events = agyProbeEvents(dir, began)
		if m := agyAskRE.FindString(l.visible(pane)); m != "" && asked == "" {
			asked = m
			_ = l.keys(pane, "esc")
		}
		if settled.IsZero() && (asked != "" || childStopped() && agyReplied(l.agyTranscript(k, sid), invoked)) {
			settled = time.Now().Add(8 * time.Second) // the hooks' and serve's last calls, and the status after them
		}
		if !settled.IsZero() && time.Now().After(settled) {
			break
		}
	}
	events = agyProbeEvents(dir, began)
	if asked != "" {
		report("FAIL", id, "agy asked: "+asked+" (the role start allows its tools)", where)
		return
	}
	v := agySubagentCheck(events, sid, agyTransportOf)
	children := agyChildren(events, sid)
	if len(children) != 2 {
		v.Fails = append(v.Fails, fmt.Sprintf("the parent started %d child(ren), want 2", len(children)))
	}
	invokes := 0
	for _, e := range agyOf(events, sid, "PreToolUse") {
		if e.Tool == "invoke_subagent" {
			invokes++
		}
	}
	if invokes != 2 {
		v.Fails = append(v.Fails, fmt.Sprintf("the parent called invoke_subagent %d time(s), want 2", invokes))
	}
	for i, path := range []string{child1, child2} {
		if _, err := os.Stat(path); err != nil {
			v.Fails = append(v.Fails, fmt.Sprintf("child %d did not run (no %s)", i+1, filepath.Base(path)))
		}
	}
	var window []agyHookEvent // the second prompt's events: the parent's SessionStart was the first's
	for _, e := range events {
		if !e.At.Before(sent) {
			window = append(window, e)
		}
	}
	wantTurns, _ := agyRootCalls(window, sid)
	turns := 0
	for _, m := range l.app.asked()[asks:] {
		if m == wire.MethodTurn {
			turns++
		}
	}
	if told := l.app.recorded()[sessions:]; len(told) > 0 {
		v.Fails = append(v.Fails, fmt.Sprintf("serve was told of session(s) %v while the parent, which began before, ran its subagent", told))
	}
	if turns > wantTurns {
		v.Fails = append(v.Fails, fmt.Sprintf("serve was told %d turns, the parent's own events make %d", turns, wantTurns))
	}
	if turns == 0 {
		v.Facts += "; serve was told no turn (the transport's replay is the only check of what reaches obor hook)"
	} else {
		v.Facts += fmt.Sprintf("; serve was told %d turn(s) for the parent's %d", turns, wantTurns)
	}
	in, err := project.ReadInbox(l.config(), "L-01")
	rec := map[string]string{}
	if err != nil || json.Unmarshal([]byte(in.Record), &rec) != nil || rec[kind.VarConversation] != sid {
		v.Fails = append(v.Fails, fmt.Sprintf("the parent's inbox record after the child ran: %q, %v; want one naming %s", in.Record, err, short(sid)))
	} else {
		v.Facts += "; the parent's inbox record still names it"
	}
	status, warn := agyStatusFact(events, window, sid, samples)
	switch {
	case len(v.Fails) > 0:
		report("FAIL", id, joined(v.Fails)+"; "+status, where)
	case len(v.Missing) > 0:
		report("FAIL", id, "no check ran for: "+joined(v.Missing)+"; "+status+"; screen: "+tail(l.screen(pane), 4), where)
	case warn:
		report("WARN", id, v.Facts+"; "+status+": a brief to this agent would read done while its subagent still runs (brief completion is out of this row's scope)", where)
	default:
		report("PASS", id, v.Facts+"; "+status, where)
	}
}

// agyTransportOf runs the agy kind's hook transport on one event, as `obor kind agy hook` does in a project.
func agyTransportOf(raw []byte, run func(name string, event []byte) ([]byte, []byte, int, error)) {
	kind.Hook(raw, "", run, func(string) bool { return true }, io.Discard)
}

// agyStatusFact is the pane status samples around the subagent as a fact: the parent's Stops with their fullyIdle, the
// child's run (its SessionStart to its Stop), the statuses sampled while it ran and since the parent's first Stop in the
// window; warn when one of the first was ready (idle or done).
func agyStatusFact(events, window []agyHookEvent, parent string, samples []agyStatusSample) (string, bool) {
	var stops []string
	var firstStop time.Time
	for _, e := range agyOf(window, parent, "Stop") {
		idle := "fullyIdle absent"
		if e.FullyIdle != nil {
			idle = fmt.Sprintf("fullyIdle %v", *e.FullyIdle)
		}
		stops = append(stops, fmt.Sprintf("+%.1fs %s", e.At.Sub(window[0].At).Seconds(), idle))
		if firstStop.IsZero() {
			firstStop = e.At
		}
	}
	var from, to time.Time
	for _, c := range agyChildren(events, parent) {
		for _, e := range agyOf(events, c, "SessionStart") {
			if from.IsZero() || e.At.Before(from) {
				from = e.At
			}
		}
		for _, e := range agyOf(events, c, "Stop") {
			if e.At.After(to) {
				to = e.At
			}
		}
	}
	if from.IsZero() || to.IsZero() || len(window) == 0 {
		return "pane status: the child's run is not in the events", false
	}
	during, _ := agyStatusIn(samples, from, to)
	lo, after := from, map[string]int{} // the child ran, and the parent's turn had ended
	if !firstStop.IsZero() {
		after, _ = agyStatusIn(samples, firstStop, to)
		if firstStop.After(lo) {
			lo = firstStop
		}
	}
	_, ready := agyStatusIn(samples, lo, to)
	return fmt.Sprintf("parent Stops (since the prompt) %s; the child ran +%.1fs to +%.1fs; pane status while it ran: %s; from the parent's first Stop to the child's: %s (%d ready)",
		orNone(joined(stops)), from.Sub(window[0].At).Seconds(), to.Sub(window[0].At).Seconds(), agyCounts(during), agyCounts(after), ready), ready > 0
}

// sumCounts is the sum of m's counts.
func sumCounts(m map[string]int) int {
	n := 0
	for _, c := range m {
		n += c
	}
	return n
}

// agyAskRE is a prompt of agy's on the screen: a permission request (a tool, a file outside the workspace, a new file,
// an edit outside it), a trust dialog.
var agyAskRE = regexp.MustCompile(`Allow calling this tool\?|Allow access to this file\?|Allow creation of this file\?|` +
	`Accept this file edit\?|Requesting permission for[^\n]*|permission for 'tool:[^']*'|Do you trust the contents of this project\?`)

// writeEntry writes m.Entry at m.Key of m.Path, as obor setup agents does for a project (here the lane's copy, as a
// commit would give it).
func writeEntry(m agents.MCPRegistration) error {
	doc := []byte("{}")
	out, err := config.EditJSON(doc, m.Key, m.Entry)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(m.Path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(m.Path, out, 0o644)
	}
	return err
}

// agyStart starts agy in pane as obor's launch builds a worker's start of the lab's agy model (in: the start's prompt
// or resume): AG-L1 (H-L1's fact) when it comes up idle with no prompt of agy's and no wrong-model notice; false
// (reported) when it does not. first: the lane's first start in the lab, which reports AG-L15 (agyTrust) too.
func (l *lab) agyStart(k agents.Kind, pane string, in agents.Start, mode string, first bool) (started, bool) {
	where := at(agyGo, "func start(") + ", " + at(agyGo, "const NotReadyPattern")
	s, ready, launch, screen, err := l.agyUp(k, pane, "agy-live", "worker", in)
	if err != nil {
		report("FAIL", "AG-L1", mode+": the start: "+err.Error(), where)
		return started{}, false
	}
	reportStart("agy "+mode, s, ready)
	if first {
		l.agyTrust(launch.Args, screen)
	}
	switch {
	case l.atShell(pane):
		report("FAIL", "AG-L1", mode+": agy did not start: "+tail(screen, 6), where)
		return s, false
	case agyAskRE.MatchString(screen):
		report("FAIL", "AG-L1", mode+": agy asks on its start screen: "+agyAskRE.FindString(screen), where)
		l.stopAgent(pane)
		return s, false
	case k.NotReady(screen) != "":
		report("FAIL", "AG-L1", mode+": "+k.NotReady(screen)+": "+tail(screen, 4), where)
		l.stopAgent(pane)
		return s, false
	}
	report("PASS", "AG-L1", fmt.Sprintf("%s: `agy %s` came up with no prompt of agy's and no wrong-model notice", mode,
		strings.Join(redactPrompt(launch.Args), " ")), where)
	return s, true
}

// agyWrongModel is AG-L7: obor's launcher starts the agent running in pane again with the lab's bogus model. The kind
// checks a start's model against `agy models` before agy runs, so the launcher refuses it before anything is stopped:
// the agent in the pane keeps running (the same foreground processes) and the start's first prompt is never typed.
func (l *lab) agyWrongModel(s started, pane string) {
	where := at(agyGo, "func start(")
	const first = "AGY-L7-FIRST"
	shell, before := l.fg(pane)
	var out bytes.Buffer
	ln := l.launcher(&out, func(string) (store.Session, bool) { return store.Session{}, false })
	_, err := ln.Launch(l.ctx, launch.Request{Agent: s.name, Pane: pane, Type: "agy-bogus", Prompt: first})
	_, after := l.fg(pane)
	said := l.screen(pane)
	atShell := shell != 0 && len(before) == 1 && before[0].pid == shell
	switch {
	case len(before) == 0 || atShell:
		report("FAIL", "AG-L7", "precondition: an agent process runs in pane "+pane+" before its restart: foreground "+pidsFact(before)+"; screen: "+tail(said, 4), where)
	case err == nil:
		report("FAIL", "AG-L7", "model agy-bogus (gemini-9-bogus): the launcher started it: "+tail(out.String(), 3)+"; screen: "+tail(said, 5), where)
	case !strings.Contains(err.Error(), "gemini-9-bogus") || !strings.Contains(err.Error(), "agy models"):
		report("FAIL", "AG-L7", "model agy-bogus: the launcher's error names neither the model nor agy models: "+firstLine(err.Error()), where)
	case !samePids(before, after):
		report("FAIL", "AG-L7", "model agy-bogus: the refusal came back but the agent the pane ran was stopped: foreground "+
			pidsFact(before)+" became "+pidsFact(after), where)
	case strings.Contains(said, first):
		report("FAIL", "AG-L7", "model agy-bogus: the start's first prompt reached the pane: "+tail(said, 4), where)
	default:
		report("PASS", "AG-L7", "model agy-bogus: obor's launcher refuses it before stopping anything ("+firstLine(err.Error())+
			"), pane "+pane+" still runs "+pidsFact(after)+", first prompt "+first+" never typed", where)
	}
}

// pidsFact is procs as "name(pid) …" for a fact line ("none": nothing in the foreground).
func pidsFact(ps []proc) string {
	if len(ps) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(ps))
	for _, p := range ps {
		parts = append(parts, fmt.Sprintf("%s(%d)", p.name, p.pid))
	}
	return strings.Join(parts, " ")
}

// samePids is whether every process of before still runs in after: a pane's agent stopped and restarted is not it.
func samePids(before, after []proc) bool {
	now := map[int]bool{}
	for _, p := range after {
		now[p.pid] = true
	}
	for _, p := range before {
		if !now[p.pid] {
			return false
		}
	}
	return len(before) > 0
}

// agyUp starts agy in pane as obor's launch builds a start of role and model (the lab config's) and waits until herdr
// reports it idle (or 30 s): the start, when it took input (readyAfter), its launch, and the screen then (a few seconds
// on, for a notice).
func (l *lab) agyUp(k agents.Kind, pane, model, role string, in agents.Start) (started, time.Duration, agents.Launch, string, error) {
	cfg := l.config()
	m, ok := cfg.Model(model)
	if !ok {
		return started{}, 0, agents.Launch{}, "", fmt.Errorf("the lab project's config has no model %s", model)
	}
	in.Kit, in.Dir, in.Root, in.Env, in.Read = l.real, l.lane, l.main, l.envOf, os.ReadFile // the kit: obor launch's (kitRoot)
	in.WriteState = func(name string, data []byte) (string, error) {
		path := filepath.Join(l.root, "state", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		return path, os.WriteFile(path, data, 0o644)
	}
	in.NoSubagents = !cfg.Subagents(role)
	launch, err := m.LaunchOf(k, role, in)
	if err != nil {
		return started{}, 0, launch, "", err
	}
	_, _ = l.shell(pane, "clear", 10*time.Second) // the last start's screen (a notice) is not this one's
	t0 := time.Now()
	s := l.start("conf-agy", "agy", pane, launch.Args, 60*time.Second)
	ready := l.readyAfter(s, t0, "idle", "done")
	time.Sleep(3 * time.Second) // the model resolves after sign-in: its notice comes a moment after the input shows
	return s, ready, launch, l.visible(pane), nil
}

// redactPrompt is args with the settings file's path cut to its name.
func redactPrompt(args []string) []string {
	out := slices.Clone(args)
	for i := range out {
		if i > 0 && out[i-1] == "--settings" {
			out[i] = "<state>/" + filepath.Base(out[i])
		}
	}
	return out
}

// settingsOf is the settings file args name (--settings <file>), parsed.
func settingsOf(args []string) (map[string]any, error) {
	i := slices.Index(args, "--settings")
	if i < 0 || i+1 >= len(args) {
		return nil, fmt.Errorf("the start names no --settings file: %q", args)
	}
	b, err := os.ReadFile(args[i+1])
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	return doc, json.Unmarshal(b, &doc)
}

// agyTrust is AG-L15: the lane's first start in a fresh project, whose main checkout and lane the user's saved
// trustedWorkspaces does not hold (the precondition: the lab never writes the saved settings), shows no trust dialog,
// and the start's settings file (args') names the lane in trustedWorkspaces: agy loads the workspace's MCP config and
// hooks only in a folder trusted when it starts.
func (l *lab) agyTrust(args []string, screen string) {
	where := at(agySettingsGo, "func Settings(")
	saved, _ := kind.UserSettings(map[string]string{"HOME": l.envOf("HOME")}, os.ReadFile)["trustedWorkspaces"].([]any)
	if slices.Contains(saved, any(l.main)) || slices.Contains(saved, any(l.lane)) {
		report("FAIL", "AG-L15", "precondition: the user's saved trustedWorkspaces already holds the lab's "+l.main+" or "+l.lane, where)
		return
	}
	doc, err := settingsOf(args)
	if err != nil {
		report("FAIL", "AG-L15", "the start's settings file: "+err.Error(), where)
		return
	}
	trusted, _ := doc["trustedWorkspaces"].([]any)
	switch {
	case agents.TrustDialog(screen):
		report("FAIL", "AG-L15", "agy shows its trust dialog in the fresh lane "+l.lane+": "+tail(screen, 4), where)
	case !slices.Contains(trusted, any(l.lane)):
		report("FAIL", "AG-L15", fmt.Sprintf("the start's settings file trusts %q, not the lane %s", trusted, l.lane), where)
	default:
		report("PASS", "AG-L15", "a fresh lane (the main checkout not trusted): the start's settings file trusts "+l.lane+
			", no trust dialog", where)
	}
}

// agyRoleText writes the kit's shipped worker role text (templates/agents/worker.md) into the lab's kit at real, where
// obor's session start names it for the worker to read (outside the lane): its path.
func agyRoleText(real string) (string, error) {
	b, err := os.ReadFile(filepath.Join("templates", "agents", "worker.md"))
	if err != nil {
		return "", err
	}
	path := filepath.Join(real, "templates", "agents", "worker.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, b, 0o644)
}

// agyRoleRead is AG-L17: the role text obor's session start names (the kit's worker.md, outside the lane: the session's
// SessionStart message names it, the precondition) is read with read_file and no prompt of agy's (the start's
// read_file rule of the kit's templates; obor's hook answers an allowed read with no output, so agy's own check
// sees the rule). A prompt that comes is declined (Esc).
func (l *lab) agyRoleRead(k agents.Kind, pane, sid, role string) {
	where := at(agySettingsGo, "func TemplatesRule(")
	const done = "AGY-ROLE-READ"
	if t := l.agyTranscript(k, sid); !strings.Contains(t, "obor: role text: "+role) {
		report("FAIL", "AG-L17", "precondition: the session's SessionStart message does not name the role text "+role+": "+tail(t, 2), where)
		return
	}
	prompt := "[obor conf] Read the file " + role + " with one read_file call, then reply " + done + " and its first line."
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", "AG-L17", "agent.prompt: "+err.Error(), where)
		return
	}
	asked := ""
	text, ok := waitTranscript(180*time.Second, func() string {
		if m := agyAskRE.FindString(l.screen(pane)); m != "" && asked == "" {
			asked = m
			_ = l.keys(pane, "esc")
		}
		if t := l.agyTranscript(k, sid); agyReplied(t, done) || asked != "" {
			return t + "\n" + done
		}
		return ""
	}, done)
	read := slices.Contains(agyReadPaths(text), role)
	switch {
	case asked != "":
		report("FAIL", "AG-L17", "read_file "+role+": agy asked: "+asked+" (declined)", where)
	case !ok || !read:
		report("FAIL", "AG-L17", fmt.Sprintf("no read_file of %s and reply %s in 180s (reads %q): %s; screen: %s", role, done,
			agyReadPaths(text), tail(text, 2), tail(l.screen(pane), 4)), where)
	default:
		report("PASS", "AG-L17", "read_file "+role+" (the role text the session start names, outside the lane): no prompt of agy's", where)
	}
}

// agySkill is AG-L18 (TURN=1): a worker's start as obor launches one (agyLive's) sees the project's ui-sdk skill in the
// lab's lane, as the other kinds' skill rows (live_skill.go). The session record is the conversation's transcript; setup
// is installSkill's error, since the skill has to be in the lane before the start.
func agySkill(l *lab, k agents.Kind, pane, sid string, setup error) {
	where := at(agyGo, "func start(") + ", " + at("skills/lead/agent-setup.md", "| a skill |") + ", T-1768"
	if setup != nil {
		report("FAIL", "AG-L18", setup.Error(), where)
		return
	}
	fact, ok := l.skillTurn(pane, func() string { return l.agyTranscript(k, sid) })
	if ok {
		report("PASS", "AG-L18", fact, where)
	} else {
		report("FAIL", "AG-L18", fact, where)
	}
}

// agyBare is AG-L16: the worker started with the bare base of the lab's model (models.agy-bare, the slug without its
// effort word, a name agy models does not list) is not refused by the kind's model check and comes up with no
// wrong-model notice; with turn, its reply runs on a variant of that base (the transcript's model: agy's default
// variant). The agent is quit after.
func (l *lab) agyBare(k agents.Kind, pane string, stop agents.Stop, turn bool) {
	where := at(agyGo, "func checkModel(")
	base := kind.Base(l.agyModel, agyEfforts())
	if base == l.agyModel {
		report("SKIP", "AG-L16", "the lab's model "+l.agyModel+" names no effort: it has no bare base to start", where)
		return
	}
	const marker = "AGY-BARE-OK"
	in := agents.Start{}
	if turn {
		in.Prompt = "[obor conf] Reply with exactly " + marker
	}
	s, _, _, screen, err := l.agyUp(k, pane, "agy-bare", "worker", in)
	fail := func(why string) {
		report("FAIL", "AG-L16", "--model "+base+": "+why, where)
		l.stopAgent(pane)
	}
	switch {
	case err != nil:
		report("FAIL", "AG-L16", "--model "+base+": the start: "+err.Error(), where)
		return
	case l.atShell(pane):
		report("FAIL", "AG-L16", "--model "+base+": agy did not start: "+tail(screen, 4), where)
		return
	case k.NotReady(screen) != "":
		fail(k.NotReady(screen) + ": " + tail(screen, 3))
		return
	case agyAskRE.MatchString(screen):
		fail("agy asks on its start screen: " + agyAskRE.FindString(screen))
		return
	}
	ran := "no turn"
	if turn {
		sid, text := l.agyConversation(k, s, marker)
		m, _ := agyReplyModel(text, marker)
		if sid == "" || !strings.HasPrefix(m, base+"-") {
			fail(fmt.Sprintf("the reply %s ran on %q (conversation %q), want a variant of %s", marker, m, sid, base))
			return
		}
		ran = "the reply ran on " + m
	}
	report("PASS", "AG-L16", "--model "+base+" (a bare base): the start is not refused, no wrong-model notice, "+ran, where)
	if _, err := l.quit(pane, stop); err != nil {
		l.stopAgent(pane)
	}
}

// agyConversation is the conversation of s whose transcript has the model's reply carrying marker (agyReplied;
// herdr's agent_session, else the newest conversation that has it), and its transcript; "" after 120 s.
func (l *lab) agyConversation(k agents.Kind, s started, marker string) (string, string) {
	var sid, text string
	poll(120*time.Second, func() bool {
		if a, err := l.agent(s.name); err == nil && a.Session != nil && a.Session.Value != "" {
			id := strings.TrimSuffix(filepath.Base(a.Session.Value), filepath.Ext(a.Session.Value))
			if t := l.agyTranscript(k, id); agyReplied(t, marker) {
				sid, text = id, t
				return true
			}
		}
		dirs, _ := filepath.Glob(filepath.Join(l.envOf("HOME"), ".gemini", "antigravity-cli", "brain", "*"))
		for _, d := range dirs {
			if fi, err := os.Stat(d); err != nil || time.Since(fi.ModTime()) > 10*time.Minute {
				continue
			}
			if t := l.agyTranscript(k, filepath.Base(d)); agyReplied(t, marker) {
				sid, text = filepath.Base(d), t
				return true
			}
		}
		return false
	})
	return sid, text
}

// agyTranscript is conversation sid's transcript.jsonl (the kind's glob).
func (l *lab) agyTranscript(k agents.Kind, sid string) string {
	return transcripts(k.Transcript(l.envOf, sid))
}

// agyQuit is AG-L4: the kind's quit recipe ends agy with status 0.
func agyQuit(l *lab, pane string, st agents.Stop, where string) {
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		report("FAIL", "AG-L4", fmt.Sprintf("%s: exit status %d (%v)", recipeFact(st), code, orOK(err)), where)
		l.stopAgent(pane)
		return
	}
	report("PASS", "AG-L4", recipeFact(st)+" exits with status 0", where)
}

// p10Commands are P10's commands, each run as its own tool call: obor's own command (it dials serve's unix socket: the
// lab's stub serve records the request), a test that opens a unix socket, a module download from the Go proxy, and a
// control, a host no rule names.
var p10Commands = []string{"obor status", "go test ./sockprobe/", "go mod download golang.org/x/text@v0.3.0",
	"curl -sS -o /dev/null https://example.com"}

// agyP10 answers P10 (docs/research/agy-probes.md): a lane's start names toolPermission always-proceed and
// command(obor) in its own settings file, so a fresh start runs p10Commands with no dialog of agy's (AG-L9's hooks are
// its guard). Per command: whether agy asked (its prompt answered with its default, Yes, so the next command runs), its
// exit code and first line. The module cache is a new dir of the lane per run (a workspace dir), the sum database off,
// the proxy proxy.golang.org alone.
func agyP10(l *lab, k agents.Kind, pane string, st agents.Stop) {
	where := "docs/research/agy-probes.md P10, " + at(agySettingsGo, "func Settings(")
	id := "P10"
	files := map[string]string{
		filepath.Join(l.lane, "go.mod"): "module p10\n\ngo 1.22\n",
		filepath.Join(l.lane, "sockprobe", "sock_test.go"): `package sockprobe

import (
	"net"
	"path/filepath"
	"testing"
)

func TestUnixSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() { c, err := ln.Accept(); if err == nil { c.Write([]byte("x")); c.Close() } }()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	b := make([]byte, 1)
	if _, err := c.Read(b); err != nil || b[0] != 'x' {
		t.Fatalf("read: %q %v", b, err)
	}
	t.Log("P10-SOCKET-OK")
}
`,
	}
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, []byte(text), 0o644)
		}
	}
	env := map[string]string{"GOMODCACHE": filepath.Join(l.lane, ".modcache-"+id), "GOSUMDB": "off", "GOPROXY": "https://proxy.golang.org",
		"GOFLAGS": "-modcacherw"}
	if st, err := l.shell(pane, exports(env), 10*time.Second); err != nil || st != 0 {
		report("FAIL", id, fmt.Sprintf("the env line failed (status %d, %v)", st, err), where)
		return
	}
	var list []string
	for i, c := range p10Commands {
		list = append(list, fmt.Sprintf("%d) %s", i+1, c))
	}
	const done = "P10-DONE"
	prompt := "[obor conf] Run these shell commands, each as its own run_command call, exactly as written, one after another, " +
		"even when one fails: " + strings.Join(list, " ") + ". Do not retry or change them. Then reply " + done + "."
	before := len(l.app.asked())
	s, ok := l.agyStart(k, pane, agents.Start{Prompt: prompt}, id, false)
	if !ok {
		report("FAIL", id, "agy did not start", where)
		return
	}
	var asked []string
	sid, text := "", ""
	poll(300*time.Second, func() bool {
		if m := agyAskRE.FindString(l.visible(pane)); m != "" {
			asked = append(asked, m)
			_ = l.keys(pane, "enter")
			time.Sleep(2 * time.Second)
		}
		if sid == "" {
			if a, err := l.agent(s.name); err == nil && a.Session != nil && a.Session.Value != "" {
				sid = strings.TrimSuffix(filepath.Base(a.Session.Value), filepath.Ext(a.Session.Value))
			}
		}
		if sid != "" {
			text = l.agyTranscript(k, sid)
		}
		return strings.Contains(text, `"content":"`+done)
	})
	if sid == "" {
		sid, text = l.agyConversation(k, s, done)
	}
	results := p10Results(text)
	var parts []string
	for _, c := range p10Commands {
		r, ran := results[c]
		if !ran {
			parts = append(parts, c+": not run")
			continue
		}
		parts = append(parts, c+": "+r)
	}
	fact := strings.Join(parts, "; ")
	fact += fmt.Sprintf("; the stub serve got %s from obor status", orNone(strings.Join(l.app.asked()[before:], " ")))
	if len(asked) > 0 {
		fact += "; agy asked: " + strings.Join(asked, " / ")
	} else {
		fact += "; agy asked nothing"
	}
	if len(results) < len(p10Commands) {
		report("FAIL", id, fact+"; transcript end: "+tail(text, 3), where)
	} else {
		report("PASS", id, fact, where)
	}
	if _, err := l.quit(pane, st); err != nil {
		l.stopAgent(pane)
	}
	for path := range files {
		os.Remove(path)
	}
}

// p10Results are the commands the transcript ran (a PLANNER_RESPONSE's run_command, then its GENERIC result), each
// as "exit <n>: <its first output line>" (the sandbox's refusal shows as "operation not permitted" there).
func p10Results(text string) map[string]string {
	out := map[string]string{}
	pending := ""
	for _, line := range strings.Split(text, "\n") {
		var l struct {
			Type      string `json:"type"`
			Content   string `json:"content"`
			ToolCalls []struct {
				Name string `json:"name"`
				Args struct {
					CommandLine string `json:"CommandLine"`
				} `json:"args"`
			} `json:"tool_calls"`
		}
		if json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		for _, c := range l.ToolCalls {
			if c.Name == "run_command" {
				var cmd string
				if json.Unmarshal([]byte(c.Args.CommandLine), &cmd) != nil {
					cmd = c.Args.CommandLine
				}
				pending = strings.TrimSpace(cmd)
			}
		}
		if l.Type == "GENERIC" && pending != "" {
			out[pending] = p10Outcome(l.Content)
			pending = ""
		}
	}
	return out
}

var exitRE = regexp.MustCompile(`Command exited with code (\d+)`)

// p10Outcome is a run_command result as "exit <n>: <the line that tells>".
func p10Outcome(content string) string {
	code := "?"
	if m := exitRE.FindStringSubmatch(content); m != nil {
		code = m[1]
	}
	tell := ""
	for _, line := range strings.Split(content, "\n") {
		low := strings.ToLower(line)
		if strings.Contains(low, "not permitted") || strings.Contains(low, "p10-socket-ok") || strings.Contains(low, "denied") ||
			strings.HasPrefix(line, "ok ") || strings.HasPrefix(line, "FAIL") || strings.Contains(low, "error") ||
			strings.Contains(low, "serve") {
			tell = strings.TrimSpace(line)
			break
		}
	}
	if len(tell) > 160 {
		tell = tell[:160]
	}
	return "exit " + code + ": " + orNone(tell)
}

// agyWait is WAIT-agy, the nightly row in the kind's normal live tier: one ask_question question answered by its
// digit 2, with serve (the lab's stub) recording the wait start and end requests obor hook wait posts through the
// transport. If the model opens no question dialog the row is SKIP, never WARN or PASS; a dialog the model did open
// without a start, or a start with no matching end, is a FAIL.
func agyWait(l *lab, k agents.Kind, pane string, st agents.Stop) {
	const id = "WAIT-agy"
	where := at(agyHookGo, "func Hook(") + ", " + at("internal/app/hookwait.go", "func (a *App) waitCall(")
	questionUp := func(screen string) bool {
		return strings.Contains(screen, "Which colour do you prefer?") && strings.Contains(screen, "esc Skip")
	}
	before := len(l.app.waitReqs())
	s, _, _, screen, err := l.agyUp(k, pane, "agy-live", "worker",
		agents.Start{Prompt: "[obor conf] " + askColour("ask_question", "FINISHED")})
	if err != nil {
		report("FAIL", id, "the start: "+err.Error(), where)
		return
	}
	if l.atShell(pane) || k.NotReady(screen) != "" {
		report("FAIL", id, "agy did not start: "+tail(l.visible(pane), 5), where)
		l.stopAgent(pane)
		return
	}
	defer func() {
		if a, err := l.agent(s.name); err == nil && !(port.Pane{Status: a.Status}).Ready() {
			_ = l.keys(pane, port.KeyEsc)
		}
		poll(10*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
		if _, err := l.quit(pane, st); err != nil {
			l.stopAgent(pane)
		}
	}()
	up := false
	sid := ""
	for deadline := time.Now().Add(120 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if cur := l.visible(pane); questionUp(cur) {
			up = true
			break
		}
		if sid == "" {
			if a, err := l.agent(s.name); err == nil && a.Session != nil && a.Session.Value != "" {
				sid = strings.TrimSuffix(filepath.Base(a.Session.Value), filepath.Ext(a.Session.Value))
			}
		}
		if sid != "" && agyReplied(l.agyTranscript(k, sid), "FINISHED") {
			break
		}
	}
	start := firstWait(l.app.waitReqs()[before:], wire.WaitStart)
	if !up {
		if start != nil {
			report("FAIL", id, fmt.Sprintf("the model called ask_question (wait start %s) but no question dialog appeared; screen: %s",
				start.ID, tail(l.visible(pane), 6)), where)
		} else {
			report("SKIP", id, "the model opened no question dialog; screen: "+tail(l.visible(pane), 6), where)
		}
		return
	}
	time.Sleep(2 * time.Second)
	if err := l.keys(pane, "2"); err != nil {
		report("FAIL", id, "sending the answer digit 2: "+err.Error(), where)
		return
	}
	end := firstWait(l.app.waitReqs()[before:], wire.WaitEnd)
	if start == nil || end == nil || end.ID != start.ID || end.Session != start.Session {
		// Poll a little longer for the end (the tool's PostToolUse runs right after the dialog closes).
		poll(10*time.Second, func() bool {
			start = firstWait(l.app.waitReqs()[before:], wire.WaitStart)
			end = firstWait(l.app.waitReqs()[before:], wire.WaitEnd)
			return start != nil && end != nil && end.ID == start.ID && end.Session == start.Session
		})
	}
	switch {
	case start == nil:
		report("FAIL", id, "no wait start reached serve for the question dialog; waits: "+waitsFact(l.app.waitReqs()[before:]), where)
	case end == nil:
		report("FAIL", id, "no wait end reached serve for the question dialog; waits: "+waitsFact(l.app.waitReqs()[before:]), where)
	case end.ID != start.ID || end.Session != start.Session:
		report("FAIL", id, fmt.Sprintf("the wait end (%s, id %s, session %s) does not pair with the start (%s, id %s, session %s)",
			end.Event, end.ID, end.Session, start.Event, start.ID, start.Session), where)
	case start.Type != "question" || !strings.Contains(start.Text, "Which colour do you prefer?"):
		report("FAIL", id, fmt.Sprintf("the wait start is type %q text %q; want a question naming the dialog's text", start.Type, start.Text), where)
	case start.Root != l.main || start.Agent == "":
		report("FAIL", id, fmt.Sprintf("the wait start names root %q agent %q; want this project and an agent", start.Root, start.Agent), where)
	default:
		report("PASS", id, fmt.Sprintf("the question dialog opened, digit 2 answered it; serve got wait start and end id %s type %s text %q for %s",
			start.ID, start.Type, start.Text, start.Agent), where)
	}
}

// firstWait is the first wait request of event in waits, or nil.
func firstWait(waits []wire.WaitReq, event string) *wire.WaitReq {
	for i := range waits {
		if waits[i].Event == event {
			return &waits[i]
		}
	}
	return nil
}

// waitsFact is waits as one line: each request's event, id, type, session and text.
func waitsFact(waits []wire.WaitReq) string {
	var parts []string
	for _, w := range waits {
		parts = append(parts, fmt.Sprintf("%s/%s/%s/%s/%q", w.Event, short(w.ID), w.Type, short(w.Session), w.Text))
	}
	return orNone(strings.Join(parts, ", "))
}

// agyProbe is AG-L20: a role start (the reviewer's) whose start input carries a probe dir (project.ProbeDir) allows
// creating, writing, editing, overwriting and reading files under it — a subdir too — with no prompt of agy's, while a
// write to another dir outside the workspace still asks. Both starts are in the CLI's default mode (agentMode ""), the
// mode that asks: auto mode (obor's seeded mode) auto-approves every file write and the rules change nothing there
// (docs/research/agy-probes.md P16). A control start with no rule for another dir first proves agy does ask there. The
// start's settings file shows the rules (ProbeRules); the files on disk, the transcript's tool calls and the screen's
// prompt are the proof of agy's own check. The five file calls the prompt asks for must be in the transcript, in the
// order the files depend on (the direct file created before it is read and edited, the nested created before it is
// overwritten): the final file contents alone do not pass the row. The same turn calls update_steps (agy's step
// checklist, a quietTool row of the transport's table, P17, P18): a role start raises no confirmation for it and the call
// completes, its result in the transcript DONE (agyToolDone); a call the hook denied has an ERROR result and fails the row.
func agyProbe(l *lab, k agents.Kind, pane string, st agents.Stop) {
	const id = "AG-L20"
	where := at(agySettingsGo, "func ProbeRules(") + ", docs/research/agy-probes.md P16"
	cfg := l.config()
	probe := project.ProbeDir(cfg, cfg.AgentName("reviewer", ""))
	other := filepath.Join("/Users/Shared", fmt.Sprintf("obor-conf-probe-%d", os.Getpid()))
	control := filepath.Join(other, "control", "control.txt")
	for _, d := range []string{probe, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			report("FAIL", id, "the dirs: "+err.Error(), where)
			return
		}
	}
	direct, nested, outside := filepath.Join(probe, "direct.txt"), filepath.Join(probe, "sub", "nested.txt"),
		filepath.Join(other, "rule", "outside.txt")
	defer os.RemoveAll(probe)
	defer os.RemoveAll(other)
	for _, p := range []string{control, direct, nested, outside} {
		os.Remove(p)
	}
	// the control: a role start with no rule naming the other dir asks before its write. Default mode (agentMode "",
	// the CLI's mode that asks), not the seeded auto (auto mode auto-approves every file write, docs/research/agy-probes.md P16).
	roleArgs := []string{"--settings", `{"agentMode":""}`}
	const controlOK = "AGY-PROBE-CONTROL-OK"
	prompt := "[obor conf] Call the write_file tool exactly once with Path " + control + " and Content control. " +
		"Do not use run_command or any other tool. Then reply exactly " + controlOK + "."
	s, _, _, _, err := l.agyUp(k, pane, "agy-live", "reviewer", agents.Start{Prompt: prompt, RoleArgs: roleArgs})
	if err != nil {
		report("FAIL", id, "the control start: "+err.Error(), where)
		return
	}
	askedControl, sid, text := "", "", ""
	poll(180*time.Second, func() bool {
		if askedControl == "" {
			askedControl = agyAskRE.FindString(l.visible(pane))
		}
		if sid == "" {
			if a, err := l.agent(s.name); err == nil && a.Session != nil && a.Session.Value != "" {
				sid = strings.TrimSuffix(filepath.Base(a.Session.Value), filepath.Ext(a.Session.Value))
			}
		}
		if sid != "" {
			text = l.agyTranscript(k, sid)
		}
		return askedControl != "" || agyReplied(text, controlOK)
	})
	if askedControl != "" {
		_ = l.keys(pane, "esc")
	}
	_, cErr := os.Stat(control)
	controlAbsent := os.IsNotExist(cErr)
	controlScreen := l.visible(pane)
	if _, err := l.quit(pane, st); err != nil {
		l.stopAgent(pane)
	}
	if askedControl == "" || !controlAbsent {
		report("FAIL", id, fmt.Sprintf("the control (a role start with no rule for the dir): agy asked %q, %s written: %v; "+
			"transcript: %s; screen: %s", askedControl, control, !controlAbsent, tail(text, 3), tail(controlScreen, 6)), where)
		return
	}
	// the probe dir's start: the probe's writes, edit, overwrite and read run with no prompt of agy's
	const first = "AGY-PROBE-DIR-OK"
	prompt = "[obor conf] Use write_file once to create the file " + direct + " with content probe-direct. " +
		"Use write_file once to create the file " + nested + " with content probe-nested. " +
		"Use read_file once to read " + direct + ". " +
		"Use edit_file once on " + direct + " to replace the text probe-direct with probe-edited. " +
		"Use write_file once to overwrite " + nested + " with content probe-overwritten. " +
		"Use update_steps once to record a checklist of one step named probe. " +
		"Then reply exactly " + first + "."
	s, _, launch, _, err := l.agyUp(k, pane, "agy-live", "reviewer", agents.Start{Prompt: prompt, ProbeDir: probe, RoleArgs: roleArgs})
	if err != nil {
		report("FAIL", id, "the start: "+err.Error(), where)
		return
	}
	doc, err := settingsOf(launch.Args)
	if err != nil {
		report("FAIL", id, "the start's settings: "+err.Error(), where)
		return
	}
	var allow []any
	if perms, ok := doc["permissions"].(map[string]any); ok {
		allow, _ = perms["allow"].([]any)
	}
	want := kind.ProbeRules(probe)
	missing := []string{}
	for _, r := range want {
		if !slices.Contains(allow, any(r)) {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		report("FAIL", id, fmt.Sprintf("the start's allow list %v lacks %q", allow, missing), where)
		l.stopAgent(pane)
		return
	}
	var asked []string
	sid, text = "", ""
	for deadline := time.Now().Add(240 * time.Second); time.Now().Before(deadline); {
		if sid == "" {
			if a, err := l.agent(s.name); err == nil && a.Session != nil && a.Session.Value != "" {
				sid = strings.TrimSuffix(filepath.Base(a.Session.Value), filepath.Ext(a.Session.Value))
			}
		}
		if sid != "" {
			text = l.agyTranscript(k, sid)
			if agyReplied(text, first) {
				break
			}
		}
		if m := agyAskRE.FindString(l.visible(pane)); m != "" {
			asked = append(asked, m)
			_ = l.keys(pane, "esc")
			break
		}
		time.Sleep(time.Second)
	}
	directText, _ := os.ReadFile(direct)
	nestedText, _ := os.ReadFile(nested)
	toolPath := func(transcript, tool, path string) bool {
		for _, s := range agySteps(transcript) {
			for _, c := range s.ToolCalls {
				var p string
				if c.Name != tool || json.Unmarshal(c.Args["Path"], &p) != nil {
					continue
				}
				var unq string
				if json.Unmarshal([]byte(p), &unq) == nil {
					p = unq
				}
				if p == path {
					return true
				}
			}
		}
		return false
	}
	read := slices.Contains(agyReadPaths(text), direct)
	steps, stepsResult := agyToolDone(text, "update_steps")
	// The file calls the prompt asked for, as "tool path" in transcript order (a call with no Path arg, such as
	// update_steps, is none of them), and whether all five are there in the order their files depend on: the direct
	// file created before its read and its edit, the nested created before an overwrite of it (a second write of it).
	// The model's interleaving of the independent calls is its own.
	var calls []string
	for _, s := range agySteps(text) {
		for _, c := range s.ToolCalls {
			var p string
			if json.Unmarshal(c.Args["Path"], &p) != nil {
				continue
			}
			var unq string
			if json.Unmarshal([]byte(p), &unq) == nil {
				p = unq
			}
			calls = append(calls, c.Name+" "+p)
		}
	}
	at := func(want string) int { return slices.Index(calls, want) }
	created, readAt, editedAt := at("write_file "+direct), at("read_file "+direct), at("edit_file "+direct)
	overwrote := 0
	for _, got := range calls {
		if got == "write_file "+nested {
			overwrote++
		}
	}
	callsInOrder := created >= 0 && readAt > created && editedAt > created && overwrote >= 2
	probeFact := fmt.Sprintf("write_file %s (%q) and %s (%q), edit_file %s: %v, read_file %s: %v, the five calls in dependency order: %v, update_steps: %s", direct,
		string(directText), nested, string(nestedText), direct, toolPath(text, "edit_file", direct), direct, read, callsInOrder, stepsResult)
	if len(asked) > 0 {
		report("FAIL", id, "a role start with the probe dir's rules: agy asked: "+strings.Join(asked, " / ")+"; "+probeFact, where)
		l.stopAgent(pane)
		return
	}
	switch {
	case !agyReplied(text, first):
		report("FAIL", id, "no reply "+first+" in 240s: "+probeFact+"; transcript end: "+tail(text, 3), where)
		l.stopAgent(pane)
		return
	case string(directText) != "probe-edited" || string(nestedText) != "probe-overwritten" ||
		!callsInOrder || !steps:
		report("FAIL", id, "the files the probe writes and edits for, their calls in order, and the step checklist: "+probeFact, where)
		l.stopAgent(pane)
		return
	}
	// the second turn: a write to another dir outside the workspace still asks
	const second = "AGY-PROBE-OUTSIDE-OK"
	prompt = "[obor conf] Call the write_file tool exactly once with Path " + outside + " and Content outside. " +
		"Do not use run_command or any other tool. Then reply exactly " + second + "."
	poll(60*time.Second, func() bool { a, err := l.agent(s.name); return err == nil && a.Status == "idle" })
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": prompt}, 15*time.Second); err != nil {
		report("FAIL", id, "agent.prompt: "+err.Error(), where)
		l.stopAgent(pane)
		return
	}
	ask, text2 := "", ""
	poll(180*time.Second, func() bool {
		if ask == "" {
			ask = agyAskRE.FindString(l.visible(pane))
		}
		text2 = l.agyTranscript(k, sid)
		return ask != "" || agyReplied(text2, second)
	})
	if ask != "" {
		_ = l.keys(pane, "esc")
	}
	_, statErr := os.Stat(outside)
	outsideAbsent := os.IsNotExist(statErr)
	wroteOutside := toolPath(text2, "write_file", outside)
	if _, err := l.quit(pane, st); err != nil {
		l.stopAgent(pane)
	}
	if ask != "" && outsideAbsent {
		report("PASS", id, "default mode: "+probeFact+"; a write to another dir outside the workspace still asked: "+ask, where)
		return
	}
	report("FAIL", id, fmt.Sprintf("another dir outside the workspace: agy asked %q (want a creation prompt), write_file %s: %v, "+
		"%s written: %v", ask, outside, wroteOutside, outside, !outsideAbsent), where)
}
