package launch

import (
	"context"
	"fmt"
	"strings"
	"syscall"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// StopBound is the most a Stop may take: its idle wait, its quit wait and the terminate together. It is
// port.StopBound: the one number of the stop's waits.
const StopBound = port.StopBound

// Stop quits agent in its pane (Locate's: the pane it runs in, else its home; pane the caller's target) and leaves the
// pane labelled, at its shell:
// idle/done → the kind's quit (agents.Kind.Stop), the exit dialog closed, wait for the shell; a kind with no quit is
// terminated. A dialog on the screen (its kind's rule, whatever the terminal's status) or a working agent → the
// interrupt phase first (interrupt: the kind's interrupt keys until the dialog is gone, up to dialogRounds; a working
// agent's interrupt and its wait, ≤ Idle, port.StopIdle, to go idle), then the same exit (no "left running"): the quit
// is never typed into a dialog. A dialog still shown after the rounds, an agent still working after its wait, or an
// agent whose quit opens its kind's dialog (background tasks) → FAIL unless force; force → terminated at the dialog,
// exits anyway after the working wait (the kind's Stop.Dialog option when the dialog asks); an agent that ignores the
// exit is terminated (terminate). The whole stop keeps to StopBound, whatever OBOR_RESTART_WAIT says.
// A stopped agent's probe dir is emptied (project.ClearProbeDir; a failure is said, never the stop's), and a
// kind whose CLI keeps a resumable claim on a session in its own database has that claim released for each
// session id obor recorded for the agent (releaseClaims, once its process is confirmed gone; a failure there
// is said, never the stop's).
// No session check, no start. Returns the STOPPED line. A failure of the scheduled run (ScheduledEnv) reaches the
// owner through scheduledFailed.
func (l *Launcher) Stop(ctx context.Context, agent, pane string, force bool) (string, error) {
	line, err := l.stopRun(ctx, agent, pane, force)
	if err != nil {
		l.scheduledFailed(ctx, agent, err)
	}
	return line, err
}

// stopRun is Stop, before the scheduled run's failure is told.
func (l *Launcher) stopRun(ctx context.Context, agent, pane string, force bool) (string, error) {
	if !config.AgentNameRE.MatchString(agent) {
		return "", project.Failf("%s", config.BadAgentName(l.Cfg, agent))
	}
	waited, err := l.waitScheduled(ctx, agent, pane)
	if err != nil {
		return "", err
	}
	// The same decision as a start's, before anything is touched: the pane the agent is proven in.
	loc, end, err := l.Locate(ctx, agent, pane, false)
	if err != nil {
		return "", err
	}
	defer end()
	t, err := l.resolve(ctx, agent, pane, loc.Pane, "", false)
	if err != nil {
		return "", err
	}
	if waited {
		if err := l.sameAgent(ctx, t); err != nil {
			return "", err
		}
	}
	if l.ownPane(t) && !waited {
		return l.schedule(t, Request{Force: force}, true)
	}
	running := t.entry.Agent != "" && !l.atShell(ctx, t.pane)
	if err := l.stop(ctx, t, force, interruptAlways, ""); err != nil {
		return "", err
	}
	l.clearProbes(t.agent)
	l.releaseClaims(t)
	if !running {
		return fmt.Sprintf("STOPPED %s (pane %s, already at a shell)", t.agent, t.pane), nil
	}
	return fmt.Sprintf("STOPPED %s (pane %s)", t.agent, t.pane), nil
}

// clearProbes empties the stopped agent's probe dir (project.ClearProbeDir): the reviewer's and the deep dive's
// probes are the disks' cost, and a fresh start probes again. The failure is said on Diag (serve's log; the CLI's
// progress output), never the stop's: a stale probe costs disk, not the agent's stop.
func (l *Launcher) clearProbes(agent string) {
	err := project.ClearProbeDir(l.Cfg, agent)
	if err == nil {
		return
	}
	w := l.Diag
	if w == nil {
		w = l.Out
	}
	fmt.Fprintf(w, "warning: cannot empty the probe dir of %s: %v\n", agent, err)
}

// releaseClaims releases, for a kind that keeps one (agents.ClaimReleaser), the resumable claim of each session
// id obor recorded for t's agent: called only once the agent's process is confirmed gone (a stop's success, a
// restart's stop half), never before, so a live owner's claim is never cleared under it. The session itself is
// kept (a later start may resume it). A kind with no such call, or an agent with no recorded session, is
// untouched. A failure is said once on Diag (serve's log; the CLI's progress output), never the stop's: the
// claim is released in the kind, and the release is said there too.
func (l *Launcher) releaseClaims(t *target) {
	if l.Cfg == nil {
		return
	}
	kind := t.entry.Agent
	if kind == "" {
		kind = t.sidKind
	}
	if kind == "" {
		kind = t.kind
	}
	k, ok := l.Cfg.Kind(kind)
	if !ok {
		return
	}
	rel, ok := k.(agents.ClaimReleaser)
	if !ok {
		return
	}
	ids := l.claimIDs(t, kind)
	if len(ids) == 0 {
		return
	}
	released, warning := rel.ReleaseClaims(l.envOrOS().Get, ids)
	w := l.Diag
	if w == nil {
		w = l.Out
	}
	switch {
	case warning != "":
		fmt.Fprintf(w, "warning: %s\n", warning)
	case len(released) > 0:
		fmt.Fprintf(w, "released the suspended claim of session(s) %s: its background service cannot resume it\n",
			strings.Join(released, ", "))
	}
}

// claimIDs are t.agent's recorded session ids of kind: the store's history for the agent, its current recorded
// session, the target's own record and the session the terminal reports for its pane (the kind normalizes a
// path naming a session to its id). A record of another kind is not this kind's to release.
func (l *Launcher) claimIDs(t *target, kind string) []string {
	var ids []string
	seen := map[string]bool{}
	add := func(id, k string) {
		if id = strings.TrimSpace(id); id == "" || seen[id] || k != "" && k != kind {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if ss, err := store.ReadSessionsAt(l.Cfg.Root); err == nil {
		for _, s := range ss {
			if s.Agent == t.agent {
				add(s.ID, s.Kind)
			}
		}
	}
	if rec, ok := l.session(t.agent); ok {
		add(rec.ID, rec.Kind)
	}
	add(t.sid, t.sidKind)
	add(t.entry.Session, "")
	return ids
}

// interrupts is whether a stop may interrupt a busy agent without force: never (a restart), at a dialog (a fresh
// brief's start: the agent reads blocked), always (Stop).
type interrupts int

const (
	interruptNever interrupts = iota
	interruptBlocked
	interruptAlways
)

// allows: a busy agent of status may be interrupted without force.
func (i interrupts) allows(status string) bool {
	return i == interruptAlways || i == interruptBlocked && status == "blocked"
}

// stop quits the agent running in t's pane, if any. One at a dialog or working (observe): escape says which a stop
// interrupts without force (Stop: always), else FAIL unless force (hint: what that refusal says to do); the interrupt
// phase (interrupt) ends at an idle agent, then the quit. force: the interrupt phase, then the exit even when it is
// still working; an agent whose dialog is still on the screen after the rounds is terminated, never typed the quit.
func (l *Launcher) stop(ctx context.Context, t *target, force bool, escape interrupts, hint string) error {
	running := t.entry.Agent
	if running == "" || l.atShell(ctx, t.pane) {
		return nil
	}
	// One bound for the whole stop: the idle wait, the quit wait (however long OBOR_RESTART_WAIT asks for) and
	// the terminate after a quit that was not obeyed. kill is the share of the bound the terminate may need and each
	// wait leaves for it: StopTerminate, or half of a shorter bound (a test's), which no ladder waits out.
	bound := l.bound()
	deadline := time.Now().Add(bound)
	kill := min(port.StopTerminate, bound/2)
	left := func() time.Duration { return max(time.Until(deadline)-kill, 0) }
	recipe := l.recipeOf(running)
	restored := false // AfterEscape ran: the interrupted prompt is already cleared
	dialogUp := false // the last observation shows a dialog: no key of the quit's is typed into it
	if obs := l.observe(ctx, t, observation{status: t.entry.Status}); obs.busy() {
		if !force && !escape.allows(obs.said()) {
			return project.Failf("%s is %s (%s)", t.agent, obs.said(), hint)
		}
		last, err := l.interrupt(ctx, t, recipe, force, obs, min(l.idle(), left()))
		if err != nil {
			return err
		}
		dialogUp = last.dialog
		if !dialogUp {
			for _, k := range recipe.AfterEscape { // the kind's interrupted prompt, put back into the input, cleared
				_ = l.H.SendKeys(ctx, t.pane, k)
				restored = true
			}
		}
	}
	// The agent leads the pane's foreground group: its exit is that pid gone, even when the MCP servers it
	// started stay in the group and keep the shell from getting the foreground back.
	var before group
	if g, err := l.group(ctx, t.pane); err == nil && g.shell != 0 && !g.atShell() && g.pgid > 1 {
		before = g
	}
	// Background tasks: the kind's exit dialog decides (Claude's Bash tool shells lead their own sessions, outside the
	// group process info lists; live 2026-10-17).
	bgFail := needsForce("%s has background tasks (finish them, or --force to stop them)", t.agent)
	quit := recipe.Quit
	if quit == "" || dialogUp {
		// No clean quit to wait for, or a dialog that would take it: the proven SIGTERM/SIGKILL path at once.
		why := "has no clean quit"
		if dialogUp {
			why = "still shows its dialog after the interrupts"
		}
		if err := l.terminate(ctx, t, before, running, why); err != nil {
			return err
		}
		return l.finish(ctx, t, before, running)
	}
	if !restored {
		// A person may have typed into the input: the quit typed after it would be sent as part of that text.
		for _, k := range recipe.ClearInput {
			_ = l.H.SendKeys(ctx, t.pane, k)
		}
	}
	if err := l.H.Write(ctx, t.pane, quit, true); err != nil {
		return project.Failf("terminal pane run %s %s failed", t.pane, quit)
	}
	chose, polls := false, 0
	var dialogErr error
	// The quit's wait, capped so the terminate still has its part of the bound (OBOR_RESTART_WAIT may ask for
	// longer, never past it).
	wait := min(l.wait(), left())
	exited := l.until(ctx, wait, func() bool {
		if l.exited(ctx, t.pane, before.pgid) {
			return true
		}
		n, open := l.exitDialog(ctx, t.pane, recipe.Dialog)
		// The second Enter submits a quit a completion menu took the first Enter for; never into the kind's exit
		// dialog, where a bare Enter would pick its default option.
		if polls++; polls == 2 && recipe.SecondEnter && !open {
			_ = l.H.SendKeys(ctx, t.pane, port.KeyEnter)
		}
		if !open {
			return false
		}
		// Never leave the dialog open: force picks the dialog's option by its key, else Escape closes it.
		if !force || n == "" {
			_ = l.H.SendKeys(ctx, t.pane, port.KeyEsc)
			dialogErr = bgFail
			if force {
				dialogErr = project.Failf("%s: exit dialog without a numbered %q option (closed it)", t.agent, recipe.Dialog.Option)
			}
			return true
		}
		if !chose {
			_ = l.H.SendKeys(ctx, t.pane, n)
			l.say("exit dialog: chose %s. %s (--force)", n, recipe.Dialog.Option)
			chose = true
		}
		return false
	})
	if dialogErr != nil {
		return dialogErr
	}
	if !exited {
		_, open := l.exitDialog(ctx, t.pane, recipe.Dialog)
		if open {
			_ = l.H.SendKeys(ctx, t.pane, port.KeyEsc)
		}
		if !open && recipe.SecondEnter && polls < 2 {
			// The wait ended before the second poll: send the quit's second Enter anyway, so a popup that took the
			// first one never leaves a stop that "did not exit" without it (a wait shorter than two polls).
			_ = l.H.SendKeys(ctx, t.pane, port.KeyEnter)
		}
		if !force {
			cleared := ""
			if keys := recipe.ClearInput; len(keys) > 0 {
				for _, k := range keys {
					_ = l.H.SendKeys(ctx, t.pane, k)
				}
				cleared = "; the input was cleared"
			}
			return l.giveUp(ctx, t, "%s did not exit in %s (pane %s%s; --force terminates it)", t.agent, wait, t.pane, cleared)
		}
		if err := l.terminate(ctx, t, before, running, fmt.Sprintf("did not exit in %s", wait)); err != nil {
			return err
		}
	}
	return l.finish(ctx, t, before, running)
}

// forceFail is a stop's FAIL that only force gets past (port.NeedsForce): serve's drop refuses then.
type forceFail struct{ project.Fail }

func (forceFail) NeedsForce() bool { return true }
func (f forceFail) Unwrap() error  { return f.Fail }
func needsForce(format string, a ...any) error {
	return forceFail{project.Fail(fmt.Sprintf(format, a...))}
}

// recipeOf is kind's quit recipe (agents.Kind.Stop, the project's kind); none (no quit: terminated, proven, without
// the wait) for a kind herdr runs that obor has no bridge for.
func (l *Launcher) recipeOf(kind string) agents.Stop {
	if k, ok := l.Cfg.Kind(kind); ok {
		return k.Stop()
	}
	return agents.Stop{}
}

// Interrupt ends agent's turn without quitting it: the kind's interrupt keys to the agent of kind running in pane (the
// identity table's; the callers resolve it, so nothing is located or started here). It is stop's first half
// (sendInterrupt): no wait, no quit, and what the input holds after it is the kind's (Claude puts the interrupted prompt
// back; nothing clears it).
func (l *Launcher) Interrupt(ctx context.Context, agent, pane, kind string) (string, error) {
	if !config.AgentNameRE.MatchString(agent) {
		return "", project.Failf("%s", config.BadAgentName(l.Cfg, agent))
	}
	if pane == "" || kind == "" {
		return "", project.Failf("no agent runs in pane %s to interrupt", pane)
	}
	if err := l.sendInterrupt(ctx, pane, l.recipeOf(kind)); err != nil {
		return "", project.Failf("cannot interrupt %s in pane %s: %v", agent, pane, err)
	}
	return fmt.Sprintf("INTERRUPTED %s (pane %s)", agent, pane), nil
}

// sendInterrupt sends the working agent in pane its kind's interrupt keys: the kind's Stop.Interrupt keys, each on its
// own send (OpenCode's TUI interrupts on a second Escape within its window, and two in one write may read as one
// Alt+Escape), or one Escape for a kind that names none. The first send's error, if any: Stop ignores it (it goes on to
// quit), Interrupt returns it.
func (l *Launcher) sendInterrupt(ctx context.Context, pane string, recipe agents.Stop) error {
	keys := recipe.Interrupt
	if len(keys) == 0 {
		keys = []string{port.KeyEsc}
	}
	for _, k := range keys {
		if err := l.H.SendKeys(ctx, pane, k); err != nil {
			return err
		}
	}
	return nil
}

// leads: leader (herdr's canonical executable) is the program an agent of kind leads its process group as: the
// kind's Stop.Program or its Name() (a kind with no bridge: its name).
func (l *Launcher) leads(kind, leader string) bool {
	r := l.recipeOf(kind)
	return leader != "" && (leader == kind || leader == r.Program)
}

// programs names what leads accepts for kind, for a refusal: the kind, or the kind and its Stop.Program when one is set.
func (l *Launcher) programs(kind string) string {
	if r := l.recipeOf(kind); r.Program != "" && r.Program != kind {
		return r.Program + " or " + kind
	}
	return kind
}

// awaitIdle: the agent in pane went idle (or done, or left) within d, as the terminal's own wait says: one
// server-owned wait instead of a poll of the pane. Only the terminal's timeout (TimedOut) says it is still busy; an
// agent that left and any other error are done, as a poll's error would be.
func (l *Launcher) awaitIdle(ctx context.Context, pane string, d time.Duration) bool {
	return !port.TimedOut(l.H.WaitStatus(ctx, pane, []string{"idle", "done"}, d))
}

// dialogRounds is how many interrupts a stop sends an agent while its dialog stays on the screen: an agy write-in box
// takes one back to its question, the question another (docs/research/question-hooks.md).
const dialogRounds = 3

// observation is one look at the stop's agent: the terminal's status and, on the screen read with it, the dialog its
// kind's rule finds there (agents.DialogOnScreen), whatever that status says (a terminal may read an agent at a dialog
// working, idle or done).
type observation struct {
	status string // the terminal's word (through the launcher's control: idle or done at a dialog may read blocked)
	dialog bool   // a dialog is up: the terminal reads blocked, or the screen shows the kind's dialog
	typ    string // the dialog's type as the kind's rule reads it ("": none read, or the terminal's blocked alone)
	screen string // the screen the dialog was read on
}

// busy: the agent waits at a dialog or works, so the interrupt phase runs before the quit.
func (o observation) busy() bool { return o.dialog || o.status == "working" }

// said is the status the stop names: blocked at a dialog, else the terminal's.
func (o observation) said() string {
	if o.dialog {
		return "blocked"
	}
	return o.status
}

// what names the dialog for a line: its type when the kind's rule read one.
func (o observation) what() string {
	if o.typ != "" {
		return o.typ + " dialog"
	}
	return "dialog"
}

// observe is one observation of t's agent: the pane's status, then its screen through the agent's kind's dialog rule
// (agents.DialogShown). A read of the pane that failed keeps prev's status (the list's entry on the first look); a
// screen read that failed shows no dialog unless the terminal reads blocked.
func (l *Launcher) observe(ctx context.Context, t *target, prev observation) observation {
	o := observation{status: prev.status}
	if p, err := l.H.Pane(ctx, t.pane); err == nil && (p.Agent == t.entry.Agent || p.Agent == "") {
		o.status = p.Status
	}
	o.dialog = o.status == "blocked"
	screen, err := l.H.Screen(ctx, t.pane, port.AnswerScreen)
	if err != nil {
		return o
	}
	o.screen = screen
	if k, ok := l.Cfg.Kind(t.entry.Agent); ok && agents.DialogShown(l.Cfg.Kinds(), t.entry.Agent, screen) {
		o.dialog, o.typ = true, agents.DialogOnScreen(k, screen).Type
	}
	return o
}

// interrupt is the stop's interrupt phase, one bounded loop over observations (obs: the first), within d:
//   - a dialog on the screen (any status) → the kind's interrupt, then the next observation (settle), again, up to
//     dialogRounds; still a dialog after them → FAIL naming it unless force (force: the caller terminates);
//   - no dialog, working → the interrupt once and the terminal's wait for idle (awaitIdle, the rest of d), then the
//     next observation; still working → FAIL unless force (force: the caller quits anyway);
//   - no dialog, any other status → done.
//
// It returns the last observation: the caller types no key of its quit while it shows a dialog.
func (l *Launcher) interrupt(ctx context.Context, t *target, recipe agents.Stop, force bool, obs observation, d time.Duration) (observation, error) {
	by := time.Now().Add(d)
	round := d / dialogRounds // a round's share: the dialog that keeps its screen waits it out
	rounds, worked := 0, false
	for {
		switch {
		case obs.dialog && rounds < dialogRounds:
			_ = l.sendInterrupt(ctx, t.pane, recipe)
			rounds++
			obs = l.settle(ctx, t, obs, min(round, max(time.Until(by), 0)))
		case obs.dialog:
			msg := fmt.Sprintf("%s still shows its %s after %d interrupts", t.agent, obs.what(), rounds)
			if !force {
				return obs, needsForce("%s (--force terminates it)", msg)
			}
			l.say("warning: %s: terminating it", msg)
			l.logEvidence(t, msg, l.evidence(ctx, t))
			return obs, nil
		case obs.status == "working" && !worked:
			_ = l.sendInterrupt(ctx, t.pane, recipe)
			worked = true
			wait := d // the whole of it, unless dialog rounds spent some
			if rounds > 0 {
				wait = max(time.Until(by), 0)
			}
			l.awaitIdle(ctx, t.pane, wait)
			obs = l.observe(ctx, t, obs)
		case obs.status == "working":
			msg := fmt.Sprintf("%s still working %s after Escape", t.agent, d)
			if !force {
				return obs, needsForce("%s (--force stops it)", msg)
			}
			l.say("warning: %s: exiting anyway", msg)
			l.logEvidence(t, msg, l.evidence(ctx, t))
			return obs, nil
		default:
			return obs, nil
		}
	}
}

// settle is the observation after an interrupt sent at a dialog (at: the observation it was sent at), within d: the
// first that shows no dialog and an agent no longer working, or a dialog on another screen than at's (the interrupt
// took a step: a write-in box back to its question); else the last one at d (the same dialog, or a working agent).
func (l *Launcher) settle(ctx context.Context, t *target, at observation, d time.Duration) observation {
	obs := at
	l.until(ctx, d, func() bool {
		obs = l.observe(ctx, t, obs)
		if obs.dialog {
			return obs.screen != at.screen
		}
		return obs.status != "working"
	})
	return obs
}

// finish ends the exited agent's leftovers, if they keep the foreground.
func (l *Launcher) finish(ctx context.Context, t *target, before group, running string) error {
	if !l.atShell(ctx, t.pane) {
		if err := l.stopLeftovers(ctx, t, before); err != nil {
			return err
		}
	}
	l.say("stopped %s in pane %s", running, t.pane)
	return nil
}

// group is a snapshot of a pane's foreground process group (herdr process-info): the pane's shell, the group in the
// foreground (the shell's own when it has it), its leader's program (pid pgid; "" when not listed) and its members.
type group struct {
	shell, pgid int
	leader      string
	members     []port.Process
}

func (l *Launcher) group(ctx context.Context, pane string) (group, error) {
	pi, err := l.H.ProcessInfo(ctx, pane)
	if err != nil {
		return group{}, err
	}
	g := group{shell: pi.ShellPID, pgid: pi.FgPGID, members: pi.Processes}
	for _, pr := range pi.Processes {
		if pr.PID == pi.FgPGID {
			g.leader = pr.Program()
		}
	}
	return g, nil
}

func (g group) atShell() bool { return g.shell != 0 && g.pgid == g.shell }

func (g group) listed(pid int) bool {
	for _, pr := range g.members {
		if pr.PID == pid {
			return true
		}
	}
	return false
}

func (l *Launcher) alive(pid int) bool {
	if l.Alive != nil {
		return l.Alive(pid)
	}
	return project.PIDAlive(pid)
}

// exited: the agent that led group pgid (0: none recorded) has left the pane's foreground: the shell has it back, or
// the leader is gone: not alive, or no longer listed in its group, still in the foreground (an empty list proves
// nothing: herdr did not read the group). herdr gives no process info: herdr sees no agent in the pane, or the pid is
// not alive. A zombie leader is alive and listed until the pane's shell reaps it, at once: it runs until then.
func (l *Launcher) exited(ctx context.Context, pane string, pgid int) bool {
	now, err := l.group(ctx, pane)
	if err != nil || now.shell == 0 {
		return l.noAgent(ctx, pane) || (pgid > 1 && !l.alive(pgid))
	}
	unlisted := now.pgid == pgid && len(now.members) > 0 && !now.listed(pgid)
	return now.atShell() || (pgid > 1 && (unlisted || !l.alive(pgid)))
}

// same: why ("" when proven) group now is not before's to signal. before was recorded before the exit (pgid > 1, not
// the shell's); now has the same shell and the same group in the foreground; leaderGone: its leader is no longer listed
// (only the agent's leftovers are), else it is still listed, alive, as before's leader program, and that program is
// one an agent of kind leads as (leads: herdr's kind for the pane and a matching leader are the evidence, not the
// configured kind). With exited, the only authority to signal a group.
func (l *Launcher) same(before, now group, leaderGone bool, kind string) string {
	switch {
	case before.pgid <= 1 || before.shell == 0 || before.pgid == before.shell:
		return "no agent process group recorded before the exit"
	case now.shell != before.shell:
		return fmt.Sprintf("the pane's shell is pid %d, not %d", now.shell, before.shell)
	case now.pgid != before.pgid:
		return fmt.Sprintf("the foreground is group %d, not %d", now.pgid, before.pgid)
	case leaderGone && now.listed(before.pgid):
		return fmt.Sprintf("the agent (pid %d) is still in the group", before.pgid)
	case leaderGone:
		return ""
	case !l.leads(kind, now.leader):
		return fmt.Sprintf("the group's leader (pid %d) is %q, not %s", before.pgid, now.leader, l.programs(kind))
	case now.leader != before.leader || !now.listed(before.pgid):
		return fmt.Sprintf("the group's leader (pid %d) is %q, not %s", before.pgid, now.leader, before.leader)
	case !l.alive(before.pgid):
		return fmt.Sprintf("pid %d is gone", before.pgid)
	}
	return ""
}

// ladder ends process group pgid, never without proof: proven, SIGTERM, ≤ TermGrace for it to be done; then, proven
// again, SIGKILL once, ≤ KillGrace more. proof reads the pane now: done (nothing left to end), else why ("" = proven)
// the group is not the one to signal. sent: the last signal sent ("": none); why: the proof that stopped the next
// one; ok: done.
func (l *Launcher) ladder(ctx context.Context, pgid int, proof func() (done bool, why string)) (sent, why string, ok bool) {
	done := func() bool { d, _ := proof(); return d }
	if d, why := proof(); d || why != "" {
		return "", why, d
	}
	_ = l.kill(pgid, syscall.SIGTERM)
	if l.until(ctx, l.termGrace(), done) {
		return "SIGTERM", "", true
	}
	if d, why := proof(); d || why != "" {
		return "SIGTERM", why, d
	}
	_ = l.kill(pgid, syscall.SIGKILL)
	return "SIGKILL", "", l.until(ctx, l.killGrace(), done)
}

// terminate ends an agent of kind running (herdr's kind for the pane) that ignored the quit after the wait (force,
// every kind, opencode too) or has none (why: which, e.g. "did not exit in 20s"): the ladder on the group
// recorded before the quit (before), each signal proven by same: still led by the agent as at the start, as running's
// program. nil: the agent is gone (its leftovers are the caller's).
func (l *Launcher) terminate(ctx context.Context, t *target, before group, running, why string) error {
	sent, not, ok := l.ladder(ctx, before.pgid, func() (bool, string) {
		if l.exited(ctx, t.pane, before.pgid) {
			return true, ""
		}
		now, err := l.group(ctx, t.pane)
		if err != nil {
			return false, fmt.Sprintf("process info unavailable: %v", err)
		}
		return false, l.same(before, now, false, running)
	})
	switch {
	case ok && sent != "":
		l.say("terminated %s (%s pid %d, %s): it %s", t.agent, before.leader, before.pgid, sent, why)
		return nil
	case ok:
		return nil
	case sent == "":
		return l.giveUp(ctx, t, "%s %s (pane %s; not terminated: %s)", t.agent, why, t.pane, not)
	case sent == "SIGTERM":
		return l.giveUp(ctx, t, "%s %s, nor on SIGTERM (pane %s; no SIGKILL: %s)", t.agent, why, t.pane, not)
	}
	return l.giveUp(ctx, t, "%s %s, nor on SIGTERM and SIGKILL (pane %s)", t.agent, why, t.pane)
}

// stopLeftovers ends what is left in the exited agent's group (its MCP servers) while that group still holds the
// pane's foreground: the ladder, proven to be only the leftovers (same, leader gone). The leftovers race the checks:
// they may exit by themselves at any time, and the shell takes the foreground back only once it has reaped them. The
// shell back in the foreground, or an empty group, is a clean pane: success, nothing (more) signalled.
func (l *Launcher) stopLeftovers(ctx context.Context, t *target, before group) error {
	var comms []string // the leftovers' programs, as first proven
	sent, why, ok := l.ladder(ctx, before.pgid, func() (bool, string) {
		now, err := l.group(ctx, t.pane)
		switch {
		case err != nil:
			return false, fmt.Sprintf("process info unavailable: %v", err)
		case now.atShell():
			return true, ""
		}
		if why := l.same(before, now, true, ""); why != "" {
			return false, why
		}
		if comms == nil {
			for _, pr := range now.members {
				comms = append(comms, pr.Program())
			}
		}
		return len(now.members) == 0, ""
	})
	left := strings.Join(comms, ", ")
	switch {
	case ok && sent != "":
		l.say("stopped %d leftover process(es) of %s (%s)", len(comms), t.agent, left)
		return nil
	case ok:
		return nil
	case sent == "":
		return l.giveUp(ctx, t, "%s exited, but the pane's shell did not get the foreground back (pane %s; not signalled: %s)",
			t.agent, t.pane, why)
	case sent == "SIGTERM":
		return l.giveUp(ctx, t, "%s exited, but its leftover process(es) (%s) kept the foreground after SIGTERM (pane %s; no SIGKILL: %s)",
			t.agent, left, t.pane, why)
	}
	return l.giveUp(ctx, t, "%s exited, but its leftover process(es) (%s) kept the foreground after SIGTERM and SIGKILL (pane %s)",
		t.agent, left, t.pane)
}

// atShell: the pane's shell has the foreground; herdr gives no process info → herdr sees no agent in the pane.
func (l *Launcher) atShell(ctx context.Context, pane string) bool {
	if pi, err := l.H.ProcessInfo(ctx, pane); err == nil && pi.ShellPID != 0 {
		return pi.AtShell()
	}
	return l.noAgent(ctx, pane)
}

// noAgent: the terminal shows no agent in pane: it runs none there, or the pane cannot be read.
func (l *Launcher) noAgent(ctx context.Context, pane string) bool {
	a, err := l.H.Pane(ctx, pane)
	return err != nil || a.Agent == ""
}

// ShellWait is how long a restart waits after its stop for the pane's shell, and how long it retries a start the
// terminal refused as PaneBusy (Launcher.Shell overrides it; Start.Shell). The terminal keeps the pane no available
// shell until the old agent's exit is reaped, so a start sent at once fails.
const ShellWait = 30 * time.Second

// shellPoll is the most a wait for a pane's shell sleeps between looks (Launcher.Poll when shorter): a new pane's
// shell is up in moments (obor setup), and a look is one herdr call.
const shellPoll = 100 * time.Millisecond

// waitShell waits until pane is a shell (atShell), no longer than by: one poll first (the terminal's PaneBusy answer
// is newer than its process info), then a look each poll. false: the bound passed.
func (l *Launcher) waitShell(ctx context.Context, pane string, by time.Time) bool {
	for {
		left := time.Until(by)
		if left <= 0 {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(min(l.poll(), shellPoll, left)):
		}
		if l.atShell(ctx, pane) {
			return true
		}
	}
}

// exitDialog: the kind's quit dialog d (nil: the kind has none) is on the pane's screen; n is the key of its option
// ("" when the screen shows none).
func (l *Launcher) exitDialog(ctx context.Context, pane string, d *agents.Dialog) (n string, open bool) {
	if d == nil {
		return "", false
	}
	screen, err := l.H.Screen(ctx, pane, 30)
	if err != nil || !strings.Contains(screen, d.Option) {
		return "", false
	}
	if m := d.Key.FindStringSubmatch(screen); m != nil {
		return m[1], true
	}
	return "", true
}
