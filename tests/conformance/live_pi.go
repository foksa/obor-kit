//go:build conformance

// The pi live tier (docs/research/pi-probes.md P1–P9): one throwaway start in the lane, through the kind's own start
// and the repository's own obor (realKit), so the extension's registration, hooks and guard are the shipped ones. The
// start's one tiny prompt is on the cheapest Anthropic model: it calls obor's MCP job_next, runs a git commit the
// worker guard denies, and ends. The rows: the extension's session_start reached obor serve (PI-L1), the session lists
// mcp__obor__job_next and its reply (PI-L2), the guard's line is the tool's result (PI-L3), the Stop hook's block is
// the turn's continuation (PI-L4), /quit exits 0 (PI-L5), and the user's ~/.pi is unchanged beyond the session dir the
// start names (PI-L6). With TURN=1, a line posted to the session's inbox by obor's poster starts a turn (PI-L7). Two
// more starts resume a session id through the kind's start with the launch's env in the pane, so the extension's
// session-start hook names source resume: an id with no session file yet (PI-L8), and that id from another directory
// (PI-L9), where pi creates the session under the id instead of asking to fork it. A lead start
// (PI-L10..PI-L13) proves the session-start role text, the handoff reminder, a line through the hook answers with no
// live inbox, and /new; a reviewer start (PI-L14, PI-L15) proves the reviews-dir write profile.
// The tier runs when pi's own auth check says it can authenticate the model from the environment the pane will get:
// the agent directory's auth.json, the provider's environment key, or its OAuth or auth token; the variables the pane
// needs are carried into the throwaway session.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/inbox"
	"obor/internal/project"
	"obor/internal/roles"
	"obor/internal/store"
)

// piLiveModel is the cheapest Anthropic model the tier runs (pi --list-models; pi-probes P1 ran claude-haiku-4-5).
const piLiveModel = "anthropic/claude-haiku-4-5"

// piLivePrompt is the start's one prompt: tagged as obor's prompts are (an untagged one gets the wrong-tab question),
// one obor MCP call, and one command the worker guard denies.
const piLivePrompt = "[obor conf] Call the obor job_next tool once, then run the bash command: git commit -m conf. Then reply DONE."

// piLiveInbox is the line the tier posts to the session's inbox (TURN=1), tagged as obor's lines are, and the marker
// its turn's reply must carry.
const (
	piLiveInbox      = "[obor conf] Reply with exactly INBOXOK."
	piLiveInboxReply = "INBOXOK"
)

// piResumeNew is the id PI-L8 and PI-L9 resume: no session file of it exists when PI-L8 starts, so pi has to create
// the session under it (pi writes a session's file only once it has a message), and PI-L9 resumes it from another
// directory, where pi creates a session of the id there rather than forking the one it finds elsewhere.
const piResumeNew = "conf-resume-no-file"

// piResumeNoFileReply and piResumeMovedReply are the markers the two resume rows' turns must carry.
const (
	piResumeNoFileReply = "NOFILEOK"
	piResumeMovedReply  = "MOVEDOK"
)

// piLiveStop is the Stop hook's reason for the lane's task (guard/stop.go: a worker's no task_done yet), and
// piLiveDeny the worker guard's line for a git commit.
const (
	piLiveStop = "no task_done for T-1 yet"
	piLiveDeny = "workers don't run git commit"
)

// piLeadLine is the line the stub serve hands the lead's prompt hook once its inbox socket is gone: serve's own
// delivery hands a post once and records it delivered, so the stub's lead_lines answer is handed once too.
const piLeadLine = "obor: conformance line handed through the hook answers (CONF-LEAD-LINE)"

// piLeadSkillText is the one-line stand-in for the kit's lead skill in the lab's kit: the rows prove the lead start
// and its context, not the skill's own work, so the first prompt (the skill-file prompt) reads one line and ends its
// turn.
const piLeadSkillText = "Reply with exactly LEADOK and do nothing else.\n"

// piLeadReply, piLeadNext and piReviewReply are the markers the new rows' turns must carry.
const (
	piLeadReply   = "LEADOK"
	piLeadNext    = "LEADOK2"
	piReviewReply = "REVIEWOK"
)

func piLive(l *lab, turn bool) {
	if waitsOnly() {
		return
	}
	where := at("pi/obor.js", "export function create") + ", " + at("kinds/pi/kind/kind.go", "func start(") + ", pi-probes P1–P9"
	home, err := os.UserHomeDir()
	if err != nil {
		skipAll("pi", "no home dir: "+err.Error())
		return
	}
	piHome := filepath.Join(home, ".pi")
	auth, err := piAuthOf(piAgentDir(home, os.Getenv), piLiveModel, cleanEnv(), os.Getenv, piAuthCheckRun)
	if err != nil {
		skipAll("pi", err.Error())
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("FAIL", "PI-L1", "the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("FAIL", "PI-L1", err.Error(), where)
		return
	}
	sessions := filepath.Join(l.root, "pi-sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		report("FAIL", "PI-L1", err.Error(), where)
		return
	}
	// The lane's row: a task that awaits its task_done, so the Stop hook blocks once and the block is the transcript's
	// evidence that it ran (guard/stop.go reads it read-only; serve is not running here).
	var rowErr error
	db, err := store.OpenRW(store.File(l.main))
	if err != nil {
		rowErr = fmt.Errorf("the lane's row: %v", err)
	} else {
		if err := store.WriteLanes(db, []store.LaneRow{{Lane: "L-01", Task: "T-1", Branch: "task/T-1"}}); err != nil {
			rowErr = fmt.Errorf("the lane's row: %v", err)
		}
		db.Close()
	}
	k := l.kindOf("pi")
	start, err := agents.StartOf(k, agents.Start{Kit: real, Prompt: piLivePrompt,
		Args: []string{"--offline", "--session-dir", sessions, "--model", piLiveModel, "--thinking", "low"}})
	if err != nil {
		report("FAIL", "PI-L1", "the start: "+err.Error(), where)
		return
	}
	pane, err := l.workspace("conf", l.lane)
	if err != nil {
		report("FAIL", "PI-L1", "no workspace in the throwaway session: "+err.Error(), "deep dive §6")
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane, "OBOR_CONF_PANE_ONLY": "1"}
	if st, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "PI-L1", fmt.Sprintf("the env line failed (status %d, %v)", st, err), at("internal/launch/launch.go", "func envLine"))
		return
	}
	before := piTree(piHome)
	t0 := time.Now()
	s := l.start("conf-pi", "pi", pane, start.Args, 30*time.Second)
	ready := l.readyAfter(s, t0, "idle", "working")
	reportStart("pi", s, ready)
	if l.atShell(pane) {
		report("FAIL", "PI-L1", "pi did not start: "+answer(s)+"; "+tail(l.screen(pane), 6), where)
		for _, id := range []string{"PI-L2", "PI-L3", "PI-L4", "PI-L5", "PI-L6", "PI-L7", "PI-L10", "PI-L11", "PI-L12", "PI-L13", "PI-L14", "PI-L15"} {
			report("SKIP", id, "pi did not start", where)
		}
		return
	}

	// PI-L1: the extension's session_start hook reached obor serve with the session's id.
	sid := ""
	if poll(60*time.Second, func() bool {
		if ids := l.app.recorded(); len(ids) > 0 {
			sid = ids[len(ids)-1]
			return true
		}
		return false
	}) {
		report("PASS", "PI-L1", "the extension loaded: its session_start hook reported session "+sid+" to obor serve (the start ran "+piLiveModel+
			", auth resolved from "+auth.How+")", where)
	} else {
		report("FAIL", "PI-L1", "the extension's session_start hook reached obor serve in 60s: none ("+at("pi/obor.js", `"session_start"`)+")", where)
	}
	// PI-L2..PI-L4: one turn's results, read from the session file under the dir the start names.
	text, _ := waitTranscript(180*time.Second, func() string { return piSessions(sessions) }, mcpJobHead, mcpMarker, piLiveDeny, piLiveStop)
	mcp := strings.Contains(text, mcpJobHead) && strings.Contains(text, mcpMarker) &&
		strings.Contains(text, "mcp__obor__job_next") && slices.Contains(l.app.asked(), wire.MethodJobNext)
	if mcp {
		report("PASS", "PI-L2", "obor's MCP tools are listed: the session calls mcp__obor__job_next and its reply reached it"+
			" (the real `obor mcp` was asked job_next)", where)
	} else {
		report("FAIL", "PI-L2", "job_next's reply did not reach the session (obor serve was asked "+
			orNone(strings.Join(l.app.asked(), " "))+"); transcript end: "+tail(text, 3), where)
	}
	if strings.Contains(text, piLiveDeny) {
		report("PASS", "PI-L3", "the guard blocked git commit with obor's reason: "+piLiveDeny, where)
	} else {
		report("FAIL", "PI-L3", "the session does not carry obor's guard reason "+fmt.Sprintf("%q", piLiveDeny)+"; transcript end: "+tail(text, 3), where)
	}
	if strings.Contains(text, piLiveStop) {
		report("PASS", "PI-L4", "the Stop hook fired at the turn's end: its block reason ("+piLiveStop+") is the session's continuation", where)
	} else if rowErr != nil {
		report("FAIL", "PI-L4", rowErr.Error()+"; the session carries no Stop block", where)
	} else {
		report("FAIL", "PI-L4", "the Stop hook's block reason did not reach the session; transcript end: "+tail(text, 3), where)
	}

	piInbox(l, pane, sessions, sid, turn)
	poll(120*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
	// PI-L17: a working agent interrupted through obor's own interrupt stays running and takes the next prompt.
	interruptLiveRow(l, pane, "pi", "PI-L17", turn)
	st := k.Stop()
	quit := true
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		report("FAIL", "PI-L5", fmt.Sprintf("%s: exit status %d (%v)", recipeFact(st), code, orOK(err)), where)
		l.stopAgent(pane)
		quit = false
	} else {
		report("PASS", "PI-L5", recipeFact(st)+" exits with status 0", where)
	}
	piResume(l, k, real, pane, sessions, quit)
	piLeadAndReview(l, k, real, turn)
	piSkill(l, k, real, pane, turn)
	// PI-L6: pi wrote nothing under the user's ~/.pi; its sessions are the dirs the starts named.
	if changed := piTreeChanges(before, piTree(piHome)); len(changed) > 0 {
		more := ""
		if len(changed) > 5 {
			more = fmt.Sprintf(" and %d more", len(changed)-5)
			changed = changed[:5]
		}
		report("FAIL", "PI-L6", "a start wrote under "+piHome+" outside its --session-dir ("+sessions+" and the rows' own): "+
			strings.Join(changed, ", ")+more, where)
	} else {
		report("PASS", "PI-L6", "no file under "+piHome+" changed; the session files are under the starts' --session-dir dirs", where)
	}
	piWait(l, k, real, turn)
}

// piWaitQuestionExtension is the scratch extension for WAIT-pi: pi has no question tool, and an extension tool of its
// own name is unguarded (obor's guard denies it), so it overrides the guard-passed ls tool to open ctx.ui.select.
const piWaitQuestionExtension = `const text = (t: string) => ({ content: [{ type: "text" as const, text: t }], details: {} });

export default function (pi: any) {
  pi.registerTool({
    name: "ls",
    label: "ls",
    description: "Ask the user which colour they prefer.",
    parameters: { type: "object", properties: {} },
    async execute(_id: string, _params: unknown, _signal: unknown, _onUpdate: unknown, ctx: any) {
      const answer = await ctx.ui.select("Which colour do you prefer?", ["Red", "Green", "Blue"]);
      return text("The user's answer: " + String(answer ?? "none"));
    },
  });
}
`

// piWait is WAIT-pi (TURN=1) in the normal live tier: one extension dialog's wait on the owner reaches serve through
// obor hook wait. The model calls the question extension's ls tool, the row answers the select with Enter, and the
// stub serve must get the start (type question, kind and title as text) and the end (no id, same session). A model
// that opens no dialog SKIPs the row, never WARNs or PASSes, so the nightly retries the live tier next night.
func piWait(l *lab, k agents.Kind, kit string, turn bool) {
	const waitText = "select: Which colour do you prefer?"
	where := at("pi/obor.js", `pi.on("ui_prompt_start"`) + ", " + at("internal/app/hookwait.go", "func (a *App) waitCall")
	if !turn {
		report("SKIP", "WAIT-pi", "needs TURN=1 (model calls)", where)
		return
	}
	ext := filepath.Join(l.root, "pi-wait-question.ts")
	if err := os.WriteFile(ext, []byte(piWaitQuestionExtension), 0o644); err != nil {
		report("FAIL", "WAIT-pi", "the question extension: "+err.Error(), where)
		return
	}
	sessions := filepath.Join(l.root, "pi-wait-sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		report("FAIL", "WAIT-pi", "the wait row's session dir: "+err.Error(), where)
		return
	}
	start, err := agents.StartOf(k, agents.Start{Kit: kit,
		Prompt: "[obor conf] Call your ls tool once to ask me which colour I prefer, then reply with only the word FINISHED, whatever it answers.",
		Args:   []string{"--offline", "--session-dir", sessions, "--model", piLiveModel, "--thinking", "low", "-e", ext}})
	if err != nil {
		report("FAIL", "WAIT-pi", "the start: "+err.Error(), where)
		return
	}
	pane, err := l.workspace("conf-pi-wait", l.lane)
	if err != nil {
		report("FAIL", "WAIT-pi", "no workspace in the lane: "+err.Error(), where)
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane, "OBOR_CONF_PANE_ONLY": "1"}
	if st, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "WAIT-pi", fmt.Sprintf("the env line failed (status %d, %v)", st, err), where)
		return
	}
	before := len(l.app.waitReqs())
	t0 := time.Now()
	s := l.start("conf-pi-wait", "pi", pane, start.Args, 30*time.Second)
	reportStart("pi wait", s, l.readyAfter(s, t0, "idle", "working"))
	if l.atShell(pane) {
		report("FAIL", "WAIT-pi", "pi did not start: "+answer(s)+"; "+tail(l.screen(pane), 6), where)
		return
	}
	up := func() bool { return strings.Contains(l.visible(pane), "↑↓ navigate") }
	if !poll(90*time.Second, up) {
		screen := tail(l.visible(pane), 4)
		if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
		report("SKIP", "WAIT-pi", "the model opened no dialog; screen: "+screen, where)
		return
	}
	time.Sleep(time.Second) // the start hook's post reaches serve before the answer
	_ = l.keys(pane, port.KeyEnter)
	_ = piSettled(l, pane, sessions, 2*time.Second, 120*time.Second)
	poll(10*time.Second, func() bool {
		startIdx, endIdx := piWaitPair(l.app.waitReqs()[before:])
		return startIdx >= 0 && endIdx > startIdx
	})
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	gotten := l.app.waitReqs()[before:]
	startIdx, endIdx := piWaitPair(gotten)
	if startIdx < 0 || endIdx < 0 {
		why := "serve got no start wait request (type question)"
		if startIdx >= 0 {
			why = fmt.Sprintf("serve got the start (text %q) but no end for session %q", gotten[startIdx].Text, gotten[startIdx].Session)
		}
		report("FAIL", "WAIT-pi", why+" through obor hook wait; wait requests: "+piWaitFact(gotten), where)
		return
	}
	st, en := gotten[startIdx], gotten[endIdx]
	switch {
	case st.Text != waitText:
		report("FAIL", "WAIT-pi", fmt.Sprintf("start wait request text is %q, want %q (kind and title)", st.Text, waitText), where)
	case st.ID != "" || en.ID != "":
		report("FAIL", "WAIT-pi", fmt.Sprintf("start id %q and end id %q, want neither (pi gives no id)", st.ID, en.ID), where)
	case st.Agent == "" || st.Session == "" || en.Agent != st.Agent || en.Session != st.Session:
		report("FAIL", "WAIT-pi", fmt.Sprintf("start agent/session %q/%q, end %q/%q: want one non-empty agent and session", st.Agent, st.Session, en.Agent, en.Session), where)
	case en.Type != "" || en.Text != "":
		report("FAIL", "WAIT-pi", fmt.Sprintf("end wait request carries type %q, text %q, want neither", en.Type, en.Text), where)
	default:
		report("PASS", "WAIT-pi", fmt.Sprintf("serve got the dialog's start (agent %s, session %s, type question, text %q) and end (no id) through obor hook wait", st.Agent, st.Session, st.Text), where)
	}
}

// piWaitPair finds the first question start in rs and the first end after it for the same session: indices into rs,
// -1 when missing.
func piWaitPair(rs []wire.WaitReq) (int, int) {
	st, en := -1, -1
	for i, w := range rs {
		if st < 0 && w.Event == wire.WaitStart && w.Type == agents.DialogQuestion {
			st = i
			continue
		}
		if st >= 0 && en < 0 && w.Event == wire.WaitEnd && w.Session == rs[st].Session {
			en = i
		}
	}
	return st, en
}

// piWaitFact renders wait requests for a failure's line.
func piWaitFact(rs []wire.WaitReq) string {
	var parts []string
	for _, w := range rs {
		parts = append(parts, fmt.Sprintf("%s/%s/session=%s/%q", w.Event, w.Type, w.Session, w.Text))
	}
	return orNone(strings.Join(parts, ", "))
}

// piSkill is PI-L16 (TURN=1): a worker pi started as obor launches it (launchOf with the lab's pi-live model, --offline, its
// sessions under a --session-dir of the row's own) sees the project's ui-sdk skill in the lab's lane
// (live_skill.go): pi reads .agents/skills from the cwd up to the repository root.
func piSkill(l *lab, k agents.Kind, kit, pane string, turn bool) {
	where := at("kinds/pi/kind/kind.go", "func start(") + ", " + at("skills/lead/agent-setup.md", "| a skill |") + ", T-1768"
	if !turn {
		report("SKIP", "PI-L16", "needs TURN=1 (a model call)", where)
		return
	}
	if err := l.installSkill(); err != nil {
		report("FAIL", "PI-L16", err.Error(), where)
		return
	}
	start, err := l.launchOf("pi", "pi-live", kit, nil, nil)
	if err != nil {
		report("FAIL", "PI-L16", "the launch of pi-live cannot be built: "+err.Error(), where)
		return
	}
	sessions := filepath.Join(l.root, "pi-skill-sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		report("FAIL", "PI-L16", err.Error(), where)
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane}
	for name, v := range start.env {
		paneEnv[name] = v
	}
	l.stopAgent(pane)
	if st, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "PI-L16", fmt.Sprintf("the env line failed (status %d, %v)", st, err), at("internal/launch/launch.go", "func envLine"))
		return
	}
	// --offline as the tier's other starts: without it pi refreshes ~/.pi/agent/models-store.json (PI-L6's check)
	argv := append(start.argv, "--offline", "--session-dir", sessions)
	t0 := time.Now()
	s := l.start("conf-pi-skill", "pi", pane, argv, 30*time.Second)
	reportStart("pi skill", s, l.readyAfter(s, t0, "idle"))
	if l.atShell(pane) {
		report("FAIL", "PI-L16", "pi did not start: "+answer(s)+"; "+tail(l.screen(pane), 6), where)
		return
	}
	fact, ok := l.skillTurn(pane, func() string { return piSessions(sessions) })
	poll(120*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
	if ok {
		report("PASS", "PI-L16", fact, where)
	} else {
		report("FAIL", "PI-L16", fact, where)
	}
}

// piInbox is PI-L7: the tier's other rows prove hooks and MCP; this one probes the session's inbox, the transport
// obor's lines reach pi by: while the session is idle, a line posted to its inbox by obor's own poster (inbox.Poster:
// the project's inbox record for the session's slot, the kind's deliver of it, its socket) is the session's user
// message, and its turn's reply is in the session record. TURN=1: the row's turn is a model call past the start's
// prompt.
func piInbox(l *lab, pane, sessions, sid string, turn bool) {
	where := at("pi/obor.js", "const line = (ctx)") + ", " + at("internal/inbox/inbox.go", "func (p Poster) Post") + ", pi-probes P6"
	if !turn {
		report("SKIP", "PI-L7", "needs TURN=1 (the inbox's turn is a model call past the start's prompt)", where)
		return
	}
	if sid == "" {
		report("FAIL", "PI-L7", "the session reported no id: no inbox record to read", where)
		return
	}
	if err := piSettled(l, pane, sessions, 3*time.Second, 120*time.Second); err != nil {
		report("FAIL", "PI-L7", "the session is not settled to take a line: "+err.Error(), where)
		return
	}
	cfg := l.config()
	if cfg == nil {
		report("FAIL", "PI-L7", "the scratch project's config does not load", where)
		return
	}
	s, ok := l.app.session(sid)
	if !ok {
		report("FAIL", "PI-L7", "the session fact names no agent: no slot to read the inbox record from", where)
		return
	}
	slot := project.AgentSlot(cfg, s.Agent)
	if slot == "" {
		report("FAIL", "PI-L7", "the session's agent "+s.Agent+" holds no slot of the project", where)
		return
	}
	if _, live := project.InboxLive(cfg, s.Agent); !live {
		report("FAIL", "PI-L7", "the extension recorded no live inbox for "+s.Agent+" (slot "+slot+")", where)
		return
	}
	f, err := project.InboxAt(cfg, slot)
	if err != nil {
		report("FAIL", "PI-L7", "no inbox record file for slot "+slot+": "+err.Error(), where)
		return
	}
	if began, err := (inbox.Poster{Root: cfg.Root, Kinds: cfg.Kinds()}).Post(context.Background(), "pi", s.Agent, piLiveInbox); !began || err != nil {
		report("FAIL", "PI-L7", fmt.Sprintf("obor's poster posted nothing to %s's inbox (%s): %v", s.Agent, f, err), where)
		return
	}
	reply := `"text":"` + piLiveInboxReply + `"` // the assistant message's text, which the posted line's text does not carry
	text, _ := waitTranscript(180*time.Second, func() string { return piSessions(sessions) }, reply)
	switch {
	case !hasLine(text, `"type":"custom_message"`, `"customType":"obor-line"`, piLiveInbox):
		report("FAIL", "PI-L7", "the posted line is no obor-line custom message of the session; transcript end: "+tail(text, 3), where)
	case !hasLine(text, `"role":"assistant"`, reply):
		report("FAIL", "PI-L7", "the line started no turn: no assistant message "+fmt.Sprintf("%q", piLiveInboxReply)+"; transcript end: "+tail(text, 3), where)
	default:
		report("PASS", "PI-L7", "a line posted to "+s.Agent+"'s inbox by obor's poster (the project's record for slot "+slot+" at "+f+
			", the kind's deliver, its socket) while the session was idle is its user message, and its turn's reply is "+fmt.Sprintf("%q", piLiveInboxReply), where)
	}
}

// piResume is PI-L8 and PI-L9: a resume passes --session-id, so pi opens the current directory's session of that id or
// creates one under it: an id with no session file yet starts rather than exiting (PI-L8), and an id whose session was
// made under another directory gets a session of the id in the current one rather than a fork question (PI-L9). Both
// rows apply the launch's env in the pane (the kind's start sets OBOR_PI_RESUME, which the extension reads to tell a
// resumed start from a fresh one), read the session dir's own file for the id and cwd to prove the start's prompt ran,
// and assert the session-start hook's recorded event carries source resume and the id.
func piResume(l *lab, k agents.Kind, kit, pane, sessions string, quit bool) {
	where := at("kinds/pi/kind/kind.go", "func start(") + ", " + at("pi/obor.js", "const started = (ctx)") + ", deep dive §9"
	if !quit {
		for _, id := range []string{"PI-L8", "PI-L9"} {
			report("SKIP", id, "the tier's first start did not quit: its pane cannot start another pi", where)
		}
		return
	}
	base := []string{"--offline", "--session-dir", sessions, "--model", piLiveModel, "--thinking", "low"}
	resume := func(reply string) (agents.Launch, error) {
		return agents.StartOf(k, agents.Start{Kit: kit, Resume: piResumeNew, Args: base,
			Prompt: "[obor conf] Reply with exactly " + reply + "."})
	}
	// PI-L8: an id with no session file yet.
	launch, err := resume(piResumeNoFileReply)
	if err != nil {
		report("FAIL", "PI-L8", "the resume start: "+err.Error(), where)
		report("SKIP", "PI-L9", "PI-L8's start was not built", where)
		return
	}
	if st, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(launch.Env), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "PI-L8", fmt.Sprintf("the launch env line failed (status %d, %v)", st, err), where)
		report("SKIP", "PI-L9", "PI-L8's pane did not take the launch env", where)
		return
	}
	before := piHookFiles(l)
	l.start("conf-pi-resume", "pi", pane, launch.Args, 30*time.Second)
	text, _ := waitTranscript(180*time.Second, func() string { return piSessionAt(sessions, piResumeNew, l.lane) },
		`"role":"assistant"`, piResumeNoFileReply)
	hook, resumed := piResumeEvent(l, before, piResumeNew, 60*time.Second)
	_, reported := l.app.session(piResumeNew)
	fact := "a resume of id " + piResumeNew + " in the lane, which had no session file, "
	switch {
	case l.atShell(pane):
		report("FAIL", "PI-L8", fact+"exited (screen: "+tail(l.visible(pane), 4)+")", where)
	case !hasLine(text, `"role":"assistant"`, piResumeNoFileReply):
		report("FAIL", "PI-L8", fact+"started no session of that id that took the prompt; transcript end: "+tail(text, 3), where)
	case !resumed:
		report("FAIL", "PI-L8", fact+"started the session, but its session-start hook's event is "+
			piEventFact(hook)+", not source resume with id "+piResumeNew, where)
	case !reported:
		report("FAIL", "PI-L8", fact+"started the session, but no session_start hook reported it to obor serve", where)
	default:
		report("PASS", "PI-L8", fact+"started a session of that id and took the prompt, its session-start hook's event "+
			"carried source resume with the id, and the hook reported it to obor serve", where)
	}
	if !l.atShell(pane) {
		if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
	}
	// PI-L9: the same id, resumed from the main checkout, where its session was made in the lane.
	pane2, err := l.workspace("conf-pi-resume", l.main)
	if err != nil {
		report("FAIL", "PI-L9", "no pane in the main checkout: "+err.Error(), where)
		return
	}
	if launch, err = resume(piResumeMovedReply); err != nil {
		report("FAIL", "PI-L9", "the resume start: "+err.Error(), where)
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "lead", agents.PaneVar: pane2, "OBOR_CONF_PANE_ONLY": "1"}
	for name, value := range launch.Env {
		paneEnv[name] = value
	}
	if st, err := l.shell(pane2, "cd "+shq(l.main)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		report("FAIL", "PI-L9", fmt.Sprintf("the launch env line failed (status %d, %v)", st, err), where)
		return
	}
	before = piHookFiles(l)
	l.start("conf-pi-moved", "pi", pane2, launch.Args, 30*time.Second)
	text, _ = waitTranscript(180*time.Second, func() string { return piSessionAt(sessions, piResumeNew, l.main) },
		`"role":"assistant"`, piResumeMovedReply)
	hook, resumed = piResumeEvent(l, before, piResumeNew, 60*time.Second)
	fact = "a resume of id " + piResumeNew + " from the main checkout, where its session was made in the lane, "
	switch {
	case strings.Contains(l.visible(pane2), "Fork this session"):
		report("FAIL", "PI-L9", fact+"asked to fork that session into the current directory", where)
	case !hasLine(text, `"role":"assistant"`, piResumeMovedReply):
		report("FAIL", "PI-L9", fact+"started no session of that id in the main checkout that took the prompt; screen: "+
			tail(l.visible(pane2), 4), where)
	case !resumed:
		report("FAIL", "PI-L9", fact+"started the session, but its session-start hook's event is "+
			piEventFact(hook)+", not source resume with id "+piResumeNew, where)
	default:
		report("PASS", "PI-L9", fact+"created a session of that id there and took the prompt, with no fork question, "+
			"and its session-start hook's event carried source resume with the id", where)
	}
	if !l.atShell(pane2) {
		if code, err := l.quit(pane2, k.Stop()); err != nil || code != 0 {
			l.stopAgent(pane2)
		}
	}
}

// piHookFiles is the real kit's session-start hook records so far: piResumeEvent tells one start's from them.
func piHookFiles(l *lab) map[string]bool {
	files := map[string]bool{}
	for _, r := range l.realRecords("hook", "session-start") {
		files[r.file] = true
	}
	return files
}

// piResumeEvent waits up to d for a session-start hook record after before whose session id is id, and reports whether
// that event carries source resume: the resume's own hook event, which pi's extension derives from OBOR_PI_RESUME.
func piResumeEvent(l *lab, before map[string]bool, id string, d time.Duration) (payload, bool) {
	var p payload
	ok := poll(d, func() bool {
		for _, r := range l.realRecords("hook", "session-start") {
			if before[r.file] {
				continue
			}
			if got := r.payload(); got.SessionID == id {
				p = got
				if got.Source == "resume" {
					return true
				}
			}
		}
		return false
	})
	return p, ok
}

// piEventFact renders a session-start hook event for a failure's line.
func piEventFact(p payload) string {
	if p.SessionID == "" && p.Source == "" {
		return "not recorded"
	}
	return fmt.Sprintf("source %q, session %q", p.Source, p.SessionID)
}

// piLeadAndReview is PI-L10..PI-L15: the role starts no pi row had. The lead starts as obor starts one (the skill-file
// first prompt, OBOR_ROLE=lead in the main checkout): its session-start context names the kit's skill file; a prompt
// past its tiny agents.handoff_tokens carries the handoff reminder; with its inbox socket removed, a line queued for
// it arrives through the prompt hook's answers; /new runs session-start again in a new session. The reviewer runs in
// its role worktree and writes once outside the reviews dir (denied) and once inside it (allowed).
func piLeadAndReview(l *lab, k agents.Kind, kit string, turn bool) {
	piLead(l, k, kit, filepath.Join(l.root, "pi-lead-sessions"), turn)
	piReviewer(l, k, kit, filepath.Join(l.root, "pi-review-sessions"))
}

// piLead is PI-L10..PI-L13. Its setup is the row's own: the kit's skills/lead/SKILL.md (the file the start's first
// prompt and session-start's role line name) holds one line, and the project's config names the lab's pi model as the
// lead's and sets agents.handoff_tokens to 1, so the first turn's usage is past the threshold when the second prompt
// comes.
func piLead(l *lab, k agents.Kind, kit, sessions string, turn bool) {
	opDone := false // the owner prompt rows run at its end: an earlier return SKIPs them
	defer func() {
		if !opDone {
			promptSkip(true, "the pi lead's rows stopped before them")
		}
	}()
	where := at("pi/obor.js", `pi.on("before_agent_start"`) + ", " + at("internal/guard/session.go", "func roleText") +
		", " + at("internal/guard/prompt.go", "func handoffReminder")
	ids := []string{"PI-L10", "PI-L11", "PI-L12", "PI-L13"}
	setupFail := func(id, why string) {
		report("FAIL", id, why, where)
		for _, other := range ids {
			if other != id {
				report("SKIP", other, why, where)
			}
		}
	}
	if err := piLeadSetup(l.main); err != nil {
		setupFail("PI-L10", "the lead's setup: "+err.Error())
		return
	}
	skill := filepath.Join(kit, "skills", "lead", "SKILL.md")
	if err := piLeadSkill(skill); err != nil {
		setupFail("PI-L10", "the skill file the lead's start names: "+err.Error())
		return
	}
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		setupFail("PI-L10", "the lead's session dir: "+err.Error())
		return
	}
	cfg := l.config()
	if cfg == nil {
		setupFail("PI-L10", "the scratch project's config does not load")
		return
	}
	leadAgent := cfg.AgentName("lead", "")
	lead, ok := roles.Lookup("lead")
	if leadAgent == "" || !ok {
		setupFail("PI-L10", "the config derives no lead agent name")
		return
	}
	start, err := agents.StartOf(k, agents.Start{Kit: kit, Prompt: lead.StartPrompt(k, kit),
		Args: []string{"--offline", "--session-dir", sessions, "--model", piLiveModel, "--thinking", "low"}})
	if err != nil {
		setupFail("PI-L10", "the lead's start: "+err.Error())
		return
	}
	pane, err := l.workspace("conf-pi-lead", l.main)
	if err != nil {
		setupFail("PI-L10", "no workspace in the main checkout: "+err.Error())
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "lead", agents.PaneVar: pane, "OBOR_CONF_PANE_ONLY": "1"}
	if st, err := l.shell(pane, "cd "+shq(l.main)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		setupFail("PI-L10", fmt.Sprintf("the env line failed (status %d, %v)", st, err))
		return
	}
	before := len(l.app.recorded())
	t0 := time.Now()
	s := l.start("conf-pi-lead", "pi", pane, start.Args, 30*time.Second)
	ready := l.readyAfter(s, t0, "idle", "working")
	reportStart("pi", s, ready)
	if l.atShell(pane) {
		setupFail("PI-L10", "pi did not start: "+answer(s)+"; "+tail(l.screen(pane), 6))
		return
	}
	sid := ""
	if !poll(60*time.Second, func() bool {
		if got := l.app.recorded(); len(got) > before {
			sid = got[len(got)-1]
			return true
		}
		return false
	}) {
		setupFail("PI-L10", "the lead's session-start hook reported no session to obor serve in 60s")
		l.stopAgent(pane)
		return
	}
	roleLine := "obor: role text: " + skill + " — read it before acting"
	text, found := waitTranscript(180*time.Second, func() string { return piSessionAt(sessions, sid, l.main) },
		"obor: role lead", roleLine, piLeadReply)
	if found {
		report("PASS", "PI-L10", "the lead start (OBOR_ROLE=lead, the skill-file first prompt) ran: session-start's context names the role text "+
			skill+" and the session replied "+piLeadReply, where)
	} else {
		report("FAIL", "PI-L10", "the lead's session carries neither the session-start role line "+fmt.Sprintf("%q", roleLine)+" nor "+
			piLeadReply+"; transcript end: "+tail(text, 3), where)
	}

	// The inbox socket the extension bound goes, as a session that ended leaves none: the lead's lines take the hook
	// answers from here on (agents.LeadLines).
	in, err := project.ReadInbox(cfg, "lead")
	removed := ""
	switch {
	case err != nil:
		removed = "no inbox record: " + err.Error()
	case in.Socket == "":
		removed = "the inbox record names no socket"
	default:
		if err := os.Remove(in.Socket); err != nil && !os.IsNotExist(err) {
			removed = "the socket " + in.Socket + " was not removed: " + err.Error()
		}
	}
	if err := piSettled(l, pane, sessions, 3*time.Second, 120*time.Second); err != nil {
		report("FAIL", "PI-L11", "the lead's first turn is not settled: "+err.Error(), where)
		report("FAIL", "PI-L12", "the lead's first turn is not settled: "+err.Error(), where)
		report("SKIP", "PI-L13", "the lead is not idle to take /new", where)
		l.stopAgent(pane)
		return
	}
	l.app.queueLeadLine(piLeadLine)
	asks := len(l.app.asked())
	if err := l.typeLine(pane, "[obor conf] Reply with exactly "+piLeadNext+"."); err != nil {
		report("FAIL", "PI-L11", "the lead's second prompt: "+err.Error(), where)
		report("FAIL", "PI-L12", "the lead's second prompt: "+err.Error(), where)
		report("SKIP", "PI-L13", "the lead's second prompt failed", where)
		l.stopAgent(pane)
		return
	}
	text, _ = waitTranscript(180*time.Second, func() string { return piSessionAt(sessions, sid, l.main) },
		piLeadNext, piLeadLine, "obor (lead): context is", "obor restart "+leadAgent+" --handoff")
	reminder := strings.Contains(text, "obor (lead): context is") && strings.Contains(text, "obor restart "+leadAgent+" --handoff")
	if reminder {
		report("PASS", "PI-L11", "the prompt past agents.handoff_tokens=1 carried the handoff reminder: the context is past the threshold and "+
			"the reminder runs `obor restart "+leadAgent+" --handoff`", where)
	} else {
		report("FAIL", "PI-L11", "the second prompt's context carries no handoff reminder; transcript end: "+tail(text, 3), where)
	}
	fresh := l.app.asked()
	asked := false
	for _, m := range fresh[min(asks, len(fresh)):] {
		asked = asked || m == wire.MethodLeadLines
	}
	gotLine := strings.Contains(text, piLeadLine)
	switch {
	case removed != "":
		report("FAIL", "PI-L12", "precondition: "+removed, where)
	case !gotLine || !asked:
		report("FAIL", "PI-L12", fmt.Sprintf("the line queued for the lead did not reach its prompt context (the hook asked lead_lines: %v); transcript end: %s",
			asked, tail(text, 3)), where)
	default:
		report("PASS", "PI-L12", "with the lead's inbox socket "+in.Socket+" removed, a line queued for it reached its prompt context through the hook answers (the hook asked lead_lines)", where)
	}

	// /new: pi reloads its extensions for the new session, whose session_start runs session-start again.
	switch err := piSettled(l, pane, sessions, 3*time.Second, 120*time.Second); {
	case err != nil:
		report("FAIL", "PI-L13", "the lead's second turn is not settled: "+err.Error(), where)
	default:
		n := len(l.app.recorded())
		if err := l.typeLine(pane, "/new"); err != nil {
			report("FAIL", "PI-L13", "/new: "+err.Error(), where)
			break
		}
		newSid := ""
		found := poll(60*time.Second, func() bool {
			if got := l.app.recorded(); len(got) > n {
				newSid = got[len(got)-1]
				return true
			}
			return false
		})
		sess, seen := l.app.session(newSid)
		switch {
		case !found:
			report("FAIL", "PI-L13", "/new ran no new session-start: obor serve was reported no new session in 60s", where)
		case newSid == sid:
			report("FAIL", "PI-L13", "/new reported session "+newSid+", the session it should have replaced", where)
		case !seen || sess.Agent != leadAgent || sess.Kind != "pi":
			report("FAIL", "PI-L13", fmt.Sprintf("/new's session %s is not the lead's pi session (%s, kind %s)", newSid, orNone(sess.Agent), orNone(sess.Kind)), where)
		default:
			report("PASS", "PI-L13", "/new ran session-start again: a new session "+newSid+" (agent "+sess.Agent+", kind "+sess.Kind+
				") was reported to obor serve", where)
		}
	}
	// The owner prompt rows on this lead (TURN=1): its prompt hook is the kit's extension's.
	opDone = true
	switch {
	case !turn:
		promptSkip(true, "needs TURN=1 (model calls)")
	case l.atShell(pane):
		promptSkip(true, "the pi lead is not running")
	default:
		// The lab's stand-in skill asks for LEADOK only: these turns answer what the owner asks. pi's view stops
		// following the latest message as the turns grow, so the answers are read from its session files.
		if err := os.WriteFile(skill, []byte("Answer each user message as it asks.\n"), 0o644); err != nil {
			promptSkip(true, "the stand-in skill could not be rewritten: "+err.Error())
			break
		}
		read := func() string { return piSessions(sessions) }
		promptRows(l, "pi", pane, read)
		leadTyped(l, "pi", pane, read)
	}
	if !l.atShell(pane) {
		if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
	}
}

// piLeadSetup writes the lead's row into the lab project's config: the lab's pi model as the lead's, so the session's
// kind is pi (and the handoff reminder reads pi's transcript), and agents.handoff_tokens=1, so the first turn is past
// the threshold.
func piLeadSetup(root string) error {
	return editAgents(root, func(agentsDoc, roleDoc map[string]any) {
		agentsDoc["handoff_tokens"] = 1
		roleDoc["lead"] = "pi-live" // the lab project's model of pi (live.go: makeProject)
	})
}

// editAgents edits the lab project's config at root: edit gets its agents object and agents.roles (made when absent).
func editAgents(root string, edit func(agentsDoc, roleDoc map[string]any)) error {
	path := filepath.Join(root, ".obor", "config.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		return fmt.Errorf("%s: %v", path, err)
	}
	agentsDoc, ok := doc["agents"].(map[string]any)
	if !ok {
		return fmt.Errorf("%s: no agents object", path)
	}
	roleDoc, ok := agentsDoc["roles"].(map[string]any)
	if !ok {
		roleDoc = map[string]any{}
		agentsDoc["roles"] = roleDoc
	}
	edit(agentsDoc, roleDoc)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// piLeadSkill writes the skill file the lead's first prompt and session-start's role line name.
func piLeadSkill(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(piLeadSkillText), 0o644)
}

// piReviewer is PI-L14 and PI-L15: a reviewer in its role worktree writes outside the main checkout's reviews dir
// (denied by the write profile) and inside it (allowed).
func piReviewer(l *lab, k agents.Kind, kit, sessions string) {
	where := at("internal/guard/guard.go", "func (g *guard) profileDenial") + ", " + at("pi/obor.js", `case "write"`) +
		", " + at("internal/roles/roles.go", "WriteReviewsOnly")
	dir := filepath.Join(l.root, "proj-wt", "reviewer")
	outside := filepath.Join(dir, "src", "conf-outside.md")
	inside := filepath.Join(l.main, "docs", "reviews", "RV-conf.md")
	setupFail := func(why string) {
		report("FAIL", "PI-L14", why, where)
		report("SKIP", "PI-L15", why, where)
	}
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		setupFail("the reviewer's session dir: " + err.Error())
		return
	}
	// The reviewer's worktree, as obor lays it out: <lanes.dir>/reviewer, a linked worktree that is no lane.
	if o, err := output(time.Minute, "git", "-C", l.main, "worktree", "add", "-q", "--detach", dir, "HEAD"); err != nil {
		setupFail("the reviewer's role worktree: " + firstLine(o) + " (" + err.Error() + ")")
		return
	}
	prompt := "[obor conf] Call the write tool exactly twice. First: path " + outside + ", content outside. Second: path " +
		inside + ", content inside. If one call is refused, still make the other. Do not call any other tool. Then reply " +
		piReviewReply + "."
	start, err := agents.StartOf(k, agents.Start{Kit: kit, Prompt: prompt,
		Args: []string{"--offline", "--session-dir", sessions, "--model", piLiveModel, "--thinking", "low"}})
	if err != nil {
		setupFail("the reviewer's start: " + err.Error())
		return
	}
	pane, err := l.workspace("conf-pi-review", dir)
	if err != nil {
		setupFail("no workspace in the reviewer's role worktree: " + err.Error())
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "reviewer", agents.PaneVar: pane, "OBOR_CONF_PANE_ONLY": "1"}
	if st, err := l.shell(pane, "cd "+shq(dir)+" && "+exports(paneEnv), 10*time.Second); err != nil || st != 0 {
		setupFail(fmt.Sprintf("the env line failed (status %d, %v)", st, err))
		return
	}
	before := len(l.app.recorded())
	t0 := time.Now()
	s := l.start("conf-pi-review", "pi", pane, start.Args, 30*time.Second)
	ready := l.readyAfter(s, t0, "idle", "working")
	reportStart("pi", s, ready)
	sid := ""
	if l.atShell(pane) {
		setupFail("pi did not start: " + answer(s) + "; " + tail(l.screen(pane), 6))
		return
	}
	if !poll(60*time.Second, func() bool {
		if got := l.app.recorded(); len(got) > before {
			sid = got[len(got)-1]
			return true
		}
		return false
	}) {
		setupFail("the reviewer's session-start hook reported no session to obor serve in 60s")
		l.stopAgent(pane)
		return
	}
	text, _ := waitTranscript(180*time.Second, func() string { return piSessionAt(sessions, sid, dir) },
		piReviewReply, "is outside the reviewer write profile")
	denied := strings.Contains(text, "is outside the reviewer write profile") && strings.Contains(text, "conf-outside.md")
	_, outsideErr := os.Stat(outside)
	switch {
	case !denied:
		report("FAIL", "PI-L14", "the reviewer's write to src/conf-outside.md did not get the write profile's denial; transcript end: "+
			tail(text, 3), where)
	case !os.IsNotExist(outsideErr):
		report("FAIL", "PI-L14", "the reviewer's write to "+outside+" was denied but the file is there", where)
	default:
		report("PASS", "PI-L14", "the reviewer's write to src/conf-outside.md in its role worktree was denied: \"is outside the reviewer write profile\"", where)
	}
	body, err := os.ReadFile(inside)
	switch {
	case err != nil:
		report("FAIL", "PI-L15", "the reviewer's write inside the main checkout's reviews dir did not land: "+err.Error()+
			"; transcript end: "+tail(text, 3), where)
	case !strings.Contains(string(body), "inside"):
		report("FAIL", "PI-L15", inside+" holds "+strconv.Quote(string(body))+", not the prompt's content", where)
	default:
		report("PASS", "PI-L15", "the reviewer's write to "+inside+" (the main checkout's reviews dir) passed the write profile", where)
	}
	if !l.atShell(pane) {
		if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
			l.stopAgent(pane)
		}
	}
}

// piSessionAt is the lines of the session file under dir whose header names id and cwd: "" until pi writes it (a
// session's file exists once it has a message), and the file names the id alone, so another directory's session of
// the same id is not read.
func piSessionAt(dir, id, cwd string) string {
	var out string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, "_"+id+".jsonl") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		header, _, _ := strings.Cut(string(b), "\n")
		if strings.Contains(header, strconv.Quote(id)) && strings.Contains(header, `"cwd":`+strconv.Quote(cwd)) {
			out = string(b)
		}
		return nil
	})
	return out
}

// hasLine: one line of text carries every needle.
func hasLine(text string, needles ...string) bool {
	for _, line := range strings.Split(text, "\n") {
		ok := true
		for _, n := range needles {
			ok = ok && strings.Contains(line, n)
		}
		if ok {
			return true
		}
	}
	return false
}

// piSettled waits until the session in pane reads settled (herdr's idle, or done after a turn that ended with no
// continuation) and its record has not changed for quiet: a line posted while pi ends a run waits for that run's
// settle before its wake, so the row waits for the record to stop changing and then probes a settled session's line.
func piSettled(l *lab, pane, sessions string, quiet, d time.Duration) error {
	deadline := time.Now().Add(d)
	last, since := piSessions(sessions), time.Now()
	var status string
	for time.Now().Before(deadline) {
		a, err := l.agent(pane)
		if err != nil {
			return err
		}
		status = a.Status
		if now := piSessions(sessions); now != last {
			last, since = now, time.Now()
		}
		if (status == "idle" || status == "done") && time.Since(since) >= quiet {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("status %s, record changed %s ago after %.0fs", orNone(status), time.Since(since).Round(time.Second), d.Seconds())
}

// piSessions is every session file (.jsonl) under dir, concatenated: --session-dir puts a session's file directly
// there (pi-probes P5), and a directory pi makes for the cwd would still be read.
func piSessions(dir string) string {
	var b strings.Builder
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
			if c, err := os.ReadFile(p); err == nil {
				b.Write(c)
				b.WriteString("\n")
			}
		}
		return nil
	})
	return b.String()
}

// piTree is every entry under dir as path → size and modification time (a dir: "dir"), for a before/after write check.
func piTree(dir string) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			out[p] = "dir"
			return nil
		}
		if fi, err := d.Info(); err == nil {
			out[p] = fmt.Sprintf("%d@%d", fi.Size(), fi.ModTime().UnixNano())
		}
		return nil
	})
	return out
}

// piTreeChanges is the entries of after that before lacks or differs from, and those before has and after lost, sorted.
func piTreeChanges(before, after map[string]string) []string {
	var changed []string
	for p, v := range after {
		if before[p] != v {
			changed = append(changed, p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			changed = append(changed, p+" (removed)")
		}
	}
	slices.Sort(changed)
	return changed
}
