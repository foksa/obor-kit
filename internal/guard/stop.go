package guard

// The Stop, SessionStart and UserPromptSubmit hooks (`obor hook stop|session-start|user-prompt-submit`, run through
// bin/obor): the worker's task_done, the session's obor context, the handoff reminder, the lead's lines when no
// live inbox takes them, and the wrong-tab guard. The lead and the integrator stop when they like (no nudges, no ledger) —
// except for a background run they started, which blocks every agent's stop (background), and lines queued for a
// lead with no live inbox (leadLines).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"obor/internal/background"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// Stop is the Stop hook on the event JSON in input: a block verdict ({"decision":"block","reason":…}) on out, or
// nothing (allow). lines asks for the lead's lines (nil: none asked). Any internal error allows the stop with one
// line on errw. unreported: the stop it allowed is a worker's unreported stop (workerDone), which the hook's turn
// request tells serve (wire.TurnReq's Unreported).
func Stop(input []byte, env project.Env, out, errw io.Writer, lines LeadLines) (unreported bool) {
	h := &stopHook{env: env, lines: lines}
	reason, err := h.run(input)
	if err != nil {
		fmt.Fprintln(errw, "obor stop hook: internal error; allowing the stop:", err)
		return false
	}
	if reason != "" {
		b := config.Compact(map[string]string{"decision": "block", "reason": reason})
		fmt.Fprintln(out, b)
		return false
	}
	return h.unreported
}

// stopEvent is the part of the Stop event the hook reads.
type stopEvent struct {
	Cwd             string          `json:"cwd"`
	SessionID       string          `json:"session_id"`
	TranscriptPath  string          `json:"transcript_path"`
	StopHookActive  any             `json:"stop_hook_active"` // only true counts (not "true")
	BackgroundTasks backgroundTasks `json:"background_tasks"`
}

// backgroundTasks is a Stop event's background_tasks: the agent's background work as its turn ended (Claude's own;
// agy's transport fills one running entry when its Stop is not fullyIdle, OpenCode's one per running subagent).
type backgroundTasks []bgTask

// bgTask is one entry: its friendly type (Claude's: shell, subagent, monitor, …), whether it still runs, its
// description, and when it last did something (epoch seconds; optional: OpenCode's entries carry it). ActiveAt is raw,
// so a value that is no number fails no decode of the event.
type bgTask struct {
	Type        string          `json:"type"`
	Status      string          `json:"status"`
	Description string          `json:"description"`
	ActiveAt    json.RawMessage `json:"active_at"`
}

// artifactWatch: t is Claude's own watch on an artifact in this session (a monitor entry described "live updates
// for artifact <url> (...)" or "presence on artifact <url>"): a subscription that lasts the session, never work.
func (t bgTask) artifactWatch() bool {
	return strings.EqualFold(t.Type, "monitor") &&
		(strings.HasPrefix(t.Description, "live updates for artifact ") ||
			strings.HasPrefix(t.Description, "presence on artifact "))
}

// works: t is running work: a running artifact watch is none; every other running entry is, its type known or not
// (agy's transport entry names no type).
func (t bgTask) works() bool { return t.Status == "running" && !t.artifactWatch() }

// running is how many of them still run (works).
func (ts backgroundTasks) running() int64 {
	var n int64
	for _, t := range ts {
		if t.works() {
			n++
		}
	}
	return n
}

// lastActive is the newest active_at of the running ones, in epoch seconds: 0 when none carries a time, and a value
// that is no number or lies after now counts as none.
func (ts backgroundTasks) lastActive(now int64) int64 {
	var newest int64
	for _, t := range ts {
		at, err := strconv.ParseFloat(string(t.ActiveAt), 64)
		if t.works() && err == nil && at > 0 && at <= float64(now) {
			newest = max(newest, int64(at))
		}
	}
	return newest
}

type stopHook struct {
	ev    stopEvent
	env   project.Env
	cfg   *config.Config
	root  string
	now   int64 // epoch seconds
	role  project.Role
	lines LeadLines

	bgRunning  int64 // running background tasks
	unreported bool  // a worker's stop allowed on stop_hook_active while its task awaits its task_done (workerDone)
}

// staleBg is how long a worker's lane may go unchanged, and its running background tasks show no activity (active_at),
// before those tasks look stale.
const staleBg = 1200

// stopProcs is the process table the background check reads (a test's fake; internal/background's one ps), stopSelf
// the hook's own pid in it (a test's fake: the walk up to the agent starts there).
var (
	stopProcs = background.ReadProcs
	stopSelf  = os.Getpid
)

func (h *stopHook) run(input []byte) (reason string, err error) {
	if json.Unmarshal(input, &h.ev) != nil {
		return "", nil // no event to act on
	}
	if h.ev.Cwd == "" {
		h.ev.Cwd, _ = os.Getwd()
	}
	repo, cfg, _, err := loadAt(h.ev.Cwd)
	if repo == nil || errors.Is(err, config.ErrNoConfig) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	h.cfg = cfg
	h.root = repo.Root
	h.role = project.DetectRole(repo, cfg, h.env)
	h.now = time.Now().Unix()
	h.bgRunning = h.ev.BackgroundTasks.running()

	// A background run this session started and that still runs blocks any agent's stop: the turn it ended is
	// not over, and obor would read the silence as finished work. First, so the reason is the run, not the task.
	if reason := h.background(); reason != "" {
		return reason, nil
	}

	// The role's verdict: a block reason, or "" (allow). A worker's (its task_done), and the lead's lines when no
	// live inbox takes them; no block for context size: the handoff reminder rides on each prompt (handoffReminder).
	switch h.role.Role {
	case "worker":
		return h.workerDone()
	case "lead":
		return h.leadLines(), nil
	}
	return "", nil
}

// leadLines: lines queued for a lead with no live inbox (hookLines) block its stop, so a lead that just finished goes on with
// them (hookLines: asked only then, and recorded as delivered by serve). Once per stop loop: within an active loop
// (stop_hook_active) nothing is asked and the stop is allowed; lines queued meanwhile come with the next prompt or
// turn end.
func (h *stopHook) leadLines() string {
	if h.ev.StopHookActive == true {
		return ""
	}
	l := hookLines(h.cfg, project.SelfAgent(h.cfg, h.role), h.ev.Cwd, h.lines)
	if l == "" {
		return ""
	}
	return "obor (lead): lines for you arrived as your turn ended (no live inbox of your session takes them: they come with your " +
		"next prompt or at a turn's end); act on them, one per row:\n" + l
}

// background: a background Bash call recorded for this hook's session (the PreToolUse record, project.BackgroundCalls)
// whose process still runs blocks the stop, the call's description and age named. Only the agent's own
// processes count: the agent is the CLI that ran this hook (background.AgentOf, up from the hook's pid) and
// the call's process one of its descendants (background.Live), so another agent running the same command blocks
// nothing. Every agent's, the lead's too; stop_hook_active allows nothing here — a repeated block means the agent is
// waiting, and the block ends with the call's process. Best-effort: no session, no record, an unreadable file, no
// process table or no agent process found allows the stop.
func (h *stopHook) background() string {
	if h.ev.SessionID == "" || h.root == "" {
		return ""
	}
	pane, _ := project.PaneOf(h.cfg, h.env) // "" when this session has none: a call that names no agent is then not its own
	calls := background.Mine(project.BackgroundCalls(h.root), project.SelfAgent(h.cfg, h.role), h.ev.SessionID, pane)
	if len(calls) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	procs, err := stopProcs(ctx)
	if err != nil {
		return ""
	}
	self := stopSelf()
	agent := background.AgentOf(procs, self)
	if agent == 0 {
		return ""
	}
	others := procs[:0:0] // the hook itself is none of the agent's runs
	for _, p := range procs {
		if p.PID != self {
			others = append(others, p)
		}
	}
	c, ok := background.Live(calls, others, agent, time.Unix(h.now, 0))
	if !ok {
		return ""
	}
	return fmt.Sprintf("a background run you started is still running: %s (started %s ago); wait for it in this turn "+
		"(e.g. an until-loop on its output), or stop it; a turn that ends now looks finished to obor and its result "+
		"reaches nobody", background.Text(c), time.Duration(h.now-c.At)*time.Second)
}

// --- worker -----------------------------------------------------------------------------------------------------------

// workerDone: block while the lane's task awaits its task_done (its row's finished, read-only: serve may be down),
// once per stop loop: a stop within an active loop (stop_hook_active) is allowed, so a worker that asks instead
// can stop; while the row still awaits the task_done and the event reports no running background work (running: an
// artifact watch is none) that stop is an unreported stop (h.unreported: serve records the worker's question, a row
// it cannot read is none). A row whose blocked is set (the worker's Blocked: report, as
// serve's fold sees it) allows the stop. Nothing is written. Running background tasks allow the stop unless they look
// stale.
func (h *stopHook) workerDone() (string, error) {
	lane := h.role.Lane
	if lane == "" {
		return "", nil
	}
	row, ok, err := store.ReadLaneAt(h.cfg.Root, lane)
	awaits := err == nil && ok && row.Task != "" && row.Finished == 0 && !row.Blocked
	if h.ev.StopHookActive == true {
		h.unreported = awaits && h.bgRunning == 0 // running background work: its own paths (background, the watchdog)
		return "", nil
	}
	if err != nil || !ok || row.Task == "" {
		return "", err // no row, or submitted
	}
	if !awaits {
		return "", nil // submitted, or the task's Blocked: report awaits the owner's answer
	}

	// Background tasks running: the worker may wait on them, unless they look stale — for staleBg seconds nothing in
	// the lane changed and none of them showed activity, and no `obor run` is alive.
	stale := ""
	if h.bgRunning > 0 {
		dir := filepath.Join(h.cfg.LanesDir(), lane)
		newest := max(project.NewestChange(dir), h.ev.BackgroundTasks.lastActive(h.now))
		if h.now-newest <= staleBg || runAlive(dir) {
			return "", nil
		}
		stale = fmt.Sprintf("Your background tasks look stale: check them (/ps). (%d running, nothing in the lane "+
			"changed for %ds and no obor run is alive.)\n", h.bgRunning, h.now-newest)
	}
	return "obor (worker " + lane + "): not done yet — no task_done for " + row.Task + " yet.\n" + stale +
		"Before stopping, call the obor task_done tool with your final report as its report argument (" +
		strings.Join(config.ReportSections, ", ") + ": a `Name:` label each).\n" +
		"If you cannot finish, call task_done with a Blocked: report naming what you need, then stop and wait. Already sent one? Stop again.\n" +
		"A stop without a report is shown to the lead and the owner as your question.", nil
}

// runAlive: an `obor run` in the lane dir is alive (its marker <dir>/.task-run, internal/run.MarkerName, holds a live
// pid).
func runAlive(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".task-run"))
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(b), "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(first))
	return err == nil && pid > 0 && project.PIDAlive(pid)
}
