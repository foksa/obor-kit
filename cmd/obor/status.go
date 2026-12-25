package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"obor/internal/app"
	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/checks"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/view"
	"obor/internal/web"
)

// status is `obor status [--facts] [--json] [--short]`. Serve down (no listener) is a line, never a non-zero exit: the
// lanes are read from the store alone; a dial refused for permission (EPERM/EACCES) exits 1 with the socket error.
// --facts adds the facts in force; --short prints only the serve line, the open review's line, the at-work line, the
// running line and needs-you. --all is no flag (a serve holds one project, this one).
func status(args []string) int {
	asJSON, facts, short := false, false, false
	for _, a := range args {
		switch a {
		case "--json":
			asJSON = true
		case "--facts":
			facts = true
		case "--short":
			short = true
		default:
			errf("%s", help.Usage("status"))
			return 2
		}
	}
	cfg, warn, rc := loadReader()
	if rc == 3 {
		errf("obor status: not an obor project")
		return 3
	}
	if rc != 0 {
		return rc
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	st, err := statusView(ctx, context.Background(), cfg, warn, project.OSEnv)
	if err != nil {
		errf("obor status: %v", err)
		return 1
	}
	if !asJSON {
		switch {
		case short:
			writeStatusShort(out, st, time.Now())
		default:
			writeStatus(out, st, time.Now())
			if facts {
				writeFacts(out, "", st.Facts)
			}
		}
		return 0
	}
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(st); err != nil {
		errf("obor status: %v", err)
		return 1
	}
	return 0
}

// statusView is cfg's view as `obor status` reads it: serve asked under ctx (a permission refusal is returned; any
// other failure is serve's down line in the view), the lane table under laneCtx, the store, the background processes,
// serve's and web's service lines. laneCtx is separate from ctx so a serve that spends ctx's deadline leaves the
// lane reads their own budget. It changes nothing.
func statusView(ctx, laneCtx context.Context, cfg *config.Config, warn string, env project.Env) (view.Project, error) {
	ss, err := wire.Ask(ctx, wire.SocketPath(cfg.Root))
	if wire.Permission(err) {
		return view.Project{}, err
	}
	// A terminal obor cannot build (an unknown kind in .obor/state/terminal-kind) shows no background processes: the rest of the
	// read is the config's and serve's, which say what is wrong.
	var info func(context.Context, string) (port.ProcessInfo, error)
	if t, terr := terminal(cfg, env); terr == nil {
		info = t.Control.ProcessInfo
	}
	db := openStore(cfg.Root)
	if db != nil {
		defer db.Close()
	}
	st := view.Build(view.Input{Status: ss, Err: err, Lanes: checks.NewLaneTable(laneCtx, cfg), DB: db, Now: time.Now(),
		Events: statusEvents, Notes: view.Notes(cfg.Root, warn),
		Background: view.ScanBackground(ctx, cfg.Root, ss, err, info)})
	st.Serve.PID, st.Serve.Backend, st.Serve.State, st.Serve.Launchd = serveProcess(ctx, cfg, st.Serve.Up)
	st.Web = webStatus(ctx, env)
	return st, nil
}

// statusAt is `obor mcp --desktop`'s project_status: `obor status`'s text for the project at root. A read that fails
// (a config that does not load, a permission refusal of serve's socket) is the CLI's FAIL line as the error.
func statusAt(ctx context.Context, root string) (string, error) {
	cfg, warn, err := config.LoadReader(root)
	if err != nil {
		if errors.Is(err, config.ErrNoConfig) {
			return "", fmt.Errorf("FAIL obor status: %s", strings.TrimSuffix(err.Error(), ": "+config.ErrNoConfig.Error()))
		}
		return "", fmt.Errorf("FAIL obor status: %v", err)
	}
	laneCtx := ctx
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	st, err := statusView(ctx, laneCtx, cfg, warn, projectEnv(cfg, project.OSEnv))
	if err != nil {
		return "", fmt.Errorf("FAIL obor status: %v", err)
	}
	var b strings.Builder
	writeStatus(&b, st, time.Now())
	return b.String(), nil
}

// statusShortAt is `obor mcp --desktop`'s projects line for the project at root: what `obor status --short` prints of
// it, then the lead's owner wait when one is in force. Its errors are statusAt's FAIL lines.
func statusShortAt(ctx context.Context, root string) (string, error) {
	cfg, warn, err := config.LoadReader(root)
	if err != nil {
		if errors.Is(err, config.ErrNoConfig) {
			return "", fmt.Errorf("FAIL obor status: %s", strings.TrimSuffix(err.Error(), ": "+config.ErrNoConfig.Error()))
		}
		return "", fmt.Errorf("FAIL obor status: %v", err)
	}
	laneCtx := ctx
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	st, err := statusView(ctx, laneCtx, cfg, warn, projectEnv(cfg, project.OSEnv))
	if err != nil {
		return "", fmt.Errorf("FAIL obor status: %v", err)
	}
	var b strings.Builder
	writeStatusShort(&b, st, time.Now())
	if w := st.OwnerWait; w != nil {
		fmt.Fprintln(&b, ownerWaitLine(w))
	}
	return b.String(), nil
}

// statusEvents is how many worded events obor status --json carries (the text prints none).
const statusEvents = 20

// openStore is the project's store at root, read-only (nil: none yet, or it cannot be opened: the view reads no
// specs and no events then).
func openStore(root string) *sql.DB {
	db, _ := store.OpenAt(root)
	return db
}

// serveProcess is the serve that answered (up: its pid) and the project's service job in neutral terms
// (backend, state) with its launchd reading (view.Serve).
func serveProcess(ctx context.Context, cfg *config.Config, up bool) (pid int, backend, state, launchd string) {
	if up {
		pid = servePID(cfg.Root)
	}
	s := serviceOf(cfg, project.OSEnv)
	backend = backendOf(s.Manager())
	st := s.Inspect(ctx)
	switch {
	case backend == "none":
		return pid, backend, "none", ""
	case st.CouldNotAsk:
		return pid, backend, "could not ask", launchdOf(backend, "none")
	case !st.Loaded:
		return pid, backend, "none", launchdOf(backend, "none")
	case pid != 0 && st.PID == pid:
		return pid, backend, "running", launchdOf(backend, "running")
	}
	return pid, backend, "loaded", launchdOf(backend, "loaded")
}

// backendOf is a manager name as the neutral backend field carries it: "none" where there is no manager.
func backendOf(manager string) string {
	if manager == "" {
		return "none"
	}
	return manager
}

// launchdOf is v in the launchd field: v where launchd is the backend, "" elsewhere.
func launchdOf(backend, v string) string {
	if backend == "launchd" {
		return v
	}
	return ""
}

// webStatus is the machine's obor web job as obor status shows it: running (its manager's pid and the page's
// address) when the manager has it loaded with a process; none (no definition file, or the manager has the job
// without a process); "could not ask" when the manager cannot be asked; nil where there is no manager.
func webStatus(ctx context.Context, env project.Env) *view.Web {
	w := webOf(nil, env)
	if !w.Supported() {
		return nil
	}
	backend := backendOf(w.Manager())
	if !w.Installed() {
		return &view.Web{Backend: backend, State: "none", Launchd: launchdOf(backend, "none")}
	}
	st := w.Inspect(ctx)
	switch {
	case st.CouldNotAsk:
		return &view.Web{Backend: backend, State: "could not ask", Launchd: launchdOf(backend, "none")}
	case !st.Loaded || st.PID == 0:
		return &view.Web{Backend: backend, State: "none", Launchd: launchdOf(backend, "none")}
	}
	return &view.Web{Backend: backend, State: "running", Launchd: launchdOf(backend, "running"),
		PID: st.PID, URL: "http://" + web.DefaultListen}
}

// writeStatus is the text of st at now: serve's line, the running line (what serve does without an agent), one line per
// lane, serve's open tasks on no lane (not dropped), the agents on no lane, each needs-you with its answer, the queue
// and the full check.
func writeStatus(w io.Writer, st view.Project, now time.Time) {
	for _, s := range statusSections(st, now) {
		writeLines(w, s)
	}
}

// statusSections is writeStatus' text as sections, in its order: serve's line and the running line, the lanes (with
// serve's tasks on no lane and the agents on no lane), needs-you, the queue, then the full check.
func statusSections(st view.Project, now time.Time) [][]string {
	return [][]string{serveSection(st, now), laneSection(st, now), needsYouSection(st), queueSection(st, now),
		fullCheckSection(st, now)}
}

// serveSection is the project's notes, then serve's line with the open review's line, the running line, the
// pending line and the untested line under it.
func serveSection(st view.Project, now time.Time) []string {
	var b strings.Builder
	for _, n := range st.Notes { // the project's own lines first: an unknown config key, a stopped project
		fmt.Fprintln(&b, n)
	}
	writeServe(&b, st.Serve, now)
	writeWeb(&b, st.Web)
	writeReviewOpen(&b, st.ReviewOpen, now)
	writeRunning(&b, st, now)
	writePending(&b, st, now)
	writeUntested(&b, st.Untested)
	return textLines(b.String())
}

// laneSection is one line per lane, serve's open tasks on no lane (not dropped, not waiting: the queue lists those)
// and the agents on no lane (a role agent stopped, by serve or by the lead: "agent <name>: stopped").
func laneSection(st view.Project, now time.Time) []string {
	var b strings.Builder
	shown := map[string]bool{}
	for _, l := range st.Lanes {
		t := st.TaskOn(l)
		fmt.Fprintln(&b, laneLine(l, t))
		writeBackground(&b, l.Background)
		if t.TaskState != "" {
			shown[t.Task] = true
		}
	}
	for _, id := range st.TaskIDs() {
		t := st.Tasks[id]
		// serve's open tasks alone; a waiting one is the queue's, whatever state serve shows for it
		if !shown[id] && t.Open && !t.Waiting {
			state := "" // serve's state when it says more than the phase
			if t.TaskState != t.Phase {
				state = t.TaskState + ", "
			}
			fmt.Fprintf(&b, "task %s (%s): %s (%sattempt %d)%s\n", id, app.Dash(t.Lane), t.Phase, state, t.Attempt,
				running(t.Running))
		}
	}
	for _, a := range st.Agents {
		if a.Lane == "" {
			line := fmt.Sprintf("agent %s: %s%s %s", app.Dash(a.Name), a.Status, paneNote(a.Note),
				describe.Age(time.Duration(a.Age)*time.Second))
			if a.Hint != "" { // a role agent done with no open work: how the lead stops it
				line += " → " + a.Hint
			}
			fmt.Fprintln(&b, line)
			writeBackground(&b, st.AgentBackground(a.Name))
		}
	}
	for _, r := range st.Roles {
		if r.Status == view.RoleStopped { // serve or the lead stopped it: its next use starts it fresh
			fmt.Fprintf(&b, "agent %s: stopped\n", r.Agent)
		}
	}
	return textLines(b.String())
}

// writeBackground is one line per long-running process of an agent, under its line: `  bg:
// <description or command> · 15m` for a recorded background call, `  running <command> · 15m` for another.
func writeBackground(w io.Writer, bs []view.Background) {
	for _, bg := range bs {
		fmt.Fprintf(w, "  %s\n", oneLine(bg.Line(describe.Age(time.Duration(bg.Age)*time.Second))))
	}
}

// paneNote is " (<note>)" after an agent's status word for its pane's note (wire.AgentStatus.Note), "" without one.
func paneNote(note string) string {
	if note == "" {
		return ""
	}
	return " (" + note + ")"
}

// laneLine is l's line: its lane, the model its dispatch runs ("-": none), branch (a free lane's is "-"), the state
// column, the task's age and id (a free lane's last task reads "last <id>"), then serve's state of t (the task serve
// has on l, Project.TaskOn), the effort its dispatch named, a dirty or warned worktree and the agent (its status and
// its pane's note).
func laneLine(l view.Lane, t view.Task) string {
	ago := "-"
	if l.DoneAge != nil {
		ago = describe.Age(time.Duration(*l.DoneAge) * time.Second)
	}
	model := l.Type
	if model == "" {
		model = "-"
	}
	branch, task := cmp.Or(l.Branch, "-"), cmp.Or(l.Task, "-")
	if l.Free { // no task holds it: no branch, and the id in the parenthesis is its last task's
		branch = "-"
		if l.Task != "" {
			task = "last " + l.Task
		}
	}
	line := fmt.Sprintf("%-6s  %-7s  %-14s  %-10s  %4s  (%s)", l.Name, model, branch, l.Column, ago, task)
	if t.TaskState != "" {
		line += fmt.Sprintf("  serve: %s (attempt %d)%s", t.TaskState, t.Attempt, running(t.Running))
	}
	if t.Effort != "" {
		line += "  effort: " + t.Effort
	}
	if l.Dirty() && l.State != port.LaneDirtyFree {
		line += "  dirty"
	}
	if l.Reason != "" {
		line += "  reason: " + l.Reason
	}
	if l.Warning != "" {
		line += "  warning: " + l.Warning
	}
	if l.Agent != "" {
		line += "  agent: " + l.Agent
		if l.AgentStatus != "" {
			status := l.AgentStatus
			if l.AgentNote != "" {
				status += ", " + l.AgentNote
			}
			line += " (" + status + ")"
		}
	}
	return line
}

// needsYouSection is one line per needs-you with the commands that answer it.
func needsYouSection(st view.Project) []string {
	var b strings.Builder
	writeNeedsYou(&b, st)
	return textLines(b.String())
}

// fullCheckSection is the last full check and its age, or that there is none yet.
func fullCheckSection(st view.Project, now time.Time) []string {
	fc := st.FullCheck
	if fc == nil {
		return []string{"full check: none yet"}
	}
	return []string{fmt.Sprintf("full check: %s %s, %s ago (%s)", fc.Verdict, fc.SHA[:min(7, len(fc.SHA))],
		describe.Age(max(now.Sub(time.Unix(fc.At, 0)), 0)), fc.Summary)}
}

// ownerWaitLine is the owner-wait in force as obor status words it: what the lead waits on and since when.
func ownerWaitLine(w *wire.OwnerWaitStatus) string {
	return "waiting on owner: " + w.Why + " (since " + time.Unix(w.Since, 0).Local().Format("Jan 2 15:04") + ")"
}

// queueSection is what waits, one line per item, in the order of urgency: a merge open in serve's worktree
// (a gate or publish there is on the running line), the merge loop's tasks in its order with their stage and
// what each waits for, where serve's scheduler knows of one (it names no task as next), the dispatches waiting
// and on what (--after tasks, a lane of their level, a spec never dispatched; a high one before the ordinary ones),
// the review request (or "review due"), the lead's watches, the lines not typed yet and the briefs in
// progress, the pause and the next nightly check (or that it is off).
func queueSection(st view.Project, now time.Time) []string {
	var out []string
	q := st.Queue
	if i := st.Idle; i != nil { // the pipeline is empty: acknowledged, or still waiting for the lead's word
		if i.Acked {
			out = append(out, "idle: "+i.Why)
		} else {
			out = append(out, "idle, not acknowledged since "+time.Unix(i.Since, 0).Local().Format("Jan 2 15:04"))
		}
	}
	if w := st.OwnerWait; w != nil { // in force whatever the pipeline does, beside the idle line when both apply
		out = append(out, ownerWaitLine(w))
	}
	if s := q.Scratch; s != nil && s.Why != wire.ScratchGating && s.Why != wire.ScratchPublishing {
		out = append(out, "scratch "+s.Task+": "+s.Why)
	}
	for _, m := range q.Merge {
		out = append(out, mergeLine(m, st.Tasks[m.Task]))
	}
	for _, w := range q.Waiting {
		out = append(out, "queued "+w.Task+runsOn(w)+": "+waitLine(w, st.Tasks[w.Task], now))
	}
	if st.Review != "" {
		out = append(out, st.Review)
	}
	for _, w := range st.Watches {
		line := "watch " + w.Task + " since " + describe.Age(now.Sub(time.Unix(w.Since, 0)))
		if w.By != "" {
			line += " (by " + w.By + ")"
		}
		if w.Note != "" {
			line += " — " + w.Note
		}
		out = append(out, line)
	}
	for _, o := range q.Outbox {
		age := describe.Age(max(now.Sub(time.Unix(o.Since, 0)), 0))
		if o.Kind == view.OutLine {
			wait := ""
			if o.Held != "" { // why serve holds it (C7: "held" is the integrator's verdict alone)
				wait = "; undelivered: " + o.Held
			}
			out = append(out, fmt.Sprintf("undelivered to %s (from %s, %s%s): %s", o.To, app.Dash(o.From), age, wait,
				o.Line))
			continue
		}
		state := "not delivered"
		switch {
		case o.Worked:
			state = "delivered, worked on"
		case o.Delivered:
			state = "delivered"
		}
		out = append(out, fmt.Sprintf("brief to %s: %s, since %s", o.To, state, age))
	}
	if q.Pause != nil {
		out = append(out, strings.TrimSuffix(pauseLine(q.Pause), "\n"))
	}
	for _, m := range slices.Sorted(maps.Keys(st.ModelPauses)) { // a paused model, beside the project's pause
		out = append(out, modelPauseLine(m, st.ModelPauses[m]))
	}
	if n := q.Nightly; n != nil {
		out = append(out, fmt.Sprintf("nightly check at %s (in %s)", n.At, describe.Age(time.Unix(n.Next, 0).Sub(now))))
	} else {
		out = append(out, "nightly: off (obor nightly on HH:MM)") // nightly.at unset
	}
	return out
}

// mergeLine is a merge-loop task's queue line (t: its task): its lane, its phase (the lane line's; serve's state
// when it says more), what it waits for and why (serve's scheduler; no task is named next), an
// integrator job out (its review stage's) and whether it was fetched.
func mergeLine(m view.MergeItem, t view.Task) string {
	line := "merge " + m.Task
	if t.Lane != "" {
		line += " (" + t.Lane + ")"
	}
	line += ": " + t.Phase
	if t.TaskState != t.Phase {
		line += " (" + t.TaskState + ")"
	}
	if m.WaitsOn != "" {
		line += ", waits for " + m.WaitsOn + " (" + m.Why + ")"
	}
	if j := t.Job; j != nil && m.Stage == wire.StageReview {
		fetched := "not fetched"
		if j.Delivered {
			fetched = "fetched"
		}
		line += ", job " + j.ID + " " + fetched
	}
	return line
}

// runsOn is a queued line's " (<difficulty>, <model>)": the waiting task's Difficulty and the model it will run on
// (serve's, either "" left out; "": serve sent neither), "high" first when its dispatch goes first for the next
// free lane.
func runsOn(w view.WaitItem) string {
	var parts []string
	if w.High {
		parts = append(parts, "high")
	}
	for _, s := range []string{w.Difficulty, w.Model} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

// waitLine is a waiting dispatch's queue line after "queued <T-xx>: ": its --after tasks and its last refusal, the lane
// it waits for (its level and models; the reason when it is not a free lane: "opus paused: …"), or its spec
// stored and never dispatched (t: its task, with the spec's rev and title).
func waitLine(w view.WaitItem, t view.Task, now time.Time) string {
	switch w.WaitsOn {
	case view.WaitsAfter:
		return "waiting (after " + strings.Join(w.After, ", ") + ")" + why(w.Why)
	case view.WaitsNever:
		line := fmt.Sprintf("spec r%d stored", t.SpecRev)
		if w.Since != 0 {
			line += " " + describe.Age(max(now.Sub(time.Unix(w.Since, 0)), 0)) + " ago"
		}
		line += ", never dispatched"
		if t.Title != "" {
			line += ": " + t.Title
		}
		return line
	}
	if w.Level == "" {
		return "waiting for a lane" + why(w.Why)
	}
	level := fmt.Sprintf(" (%s: %s)", w.Level, strings.Join(w.Types, ", "))
	if note, ok := strings.CutPrefix(w.Why, app.LaneWaitFree); ok {
		return app.LaneWaitFree + level + note
	}
	if w.Why == "" {
		return app.LaneWaitFree + level
	}
	return "waiting" + level + why(w.Why)
}

// pauseLine is the pause in force as the queue section words it.
func pauseLine(p *view.Pause) string {
	until := "cleared"
	if p.Until != nil {
		until = time.Unix(*p.Until, 0).Format("15:04")
	}
	return fmt.Sprintf("paused: %s, until %s (obor pause --clear ends it; no dispatch meanwhile)\n", p.Reason, until)
}

// modelPauseLine is a model's pause in force as the queue section words it: "paused sonnet until 18:00 (quota)".
func modelPauseLine(model string, p *view.Pause) string {
	until := "cleared"
	if p.Until != nil {
		until = time.Unix(*p.Until, 0).Format("15:04")
	}
	return fmt.Sprintf("paused %s until %s (%s)", model, until, p.Reason)
}

// oneLine is s on one line: control characters (newlines, tabs, escapes) become spaces.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
}

// textLines is text split into its lines (a trailing newline ends the last, it does not add one).
func textLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// writeLines writes each line of s with its newline.
func writeLines(w io.Writer, s []string) {
	for _, l := range s {
		fmt.Fprintln(w, l)
	}
}

// writeStatusShort is `obor status --short`: serve's line, the open review's line, the at-work line, the running line
// (and the pending line under it) and each needs-you, nothing else (a status bar or a quick glance). It is the head of
// writeStatus' text, so both read the same.
func writeStatusShort(w io.Writer, st view.Project, now time.Time) {
	writeServe(w, st.Serve, now)
	writeReviewOpen(w, st.ReviewOpen, now)
	writeAtWork(w, st)
	writeRunning(w, st, now)
	writePending(w, st, now)
	writeNeedsYou(w, st)
}

// writeAtWork is the at-work line right after serve's and the open review's lines: every lane that is not free (its
// task, its state column and its model), then every role agent and the lead whose pane works; `at work: nobody` when
// there is none.
func writeAtWork(w io.Writer, st view.Project) {
	fmt.Fprintln(w, atWorkLine(st))
}

// atWorkLine is writeAtWork's line: the lane line's words (the lane's column and model, "-" for no model) and an agent
// line's status ("working" alone), each role agent and the lead with its role.
func atWorkLine(st view.Project) string {
	var parts []string
	for _, l := range st.Lanes {
		if l.Free || l.Column == port.LaneFree || l.Column == port.LaneDirtyFree {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s (%s, %s)", l.Name, cmp.Or(l.Task, "-"), l.Column, cmp.Or(l.Type, "-")))
	}
	for _, r := range st.Roles {
		if r.Status == "working" {
			parts = append(parts, fmt.Sprintf("%s (%s)", app.Dash(r.Agent), r.Role))
		}
	}
	if st.Lead != nil && st.Lead.Status == "working" {
		parts = append(parts, fmt.Sprintf("%s (%s)", app.Dash(st.Lead.Agent), st.Lead.Role))
	}
	if len(parts) == 0 {
		return "at work: nobody"
	}
	return "at work: " + strings.Join(parts, ", ")
}

// writeServe is serve's line at now: up (its manager, a pane, since when), down and why, and a broken event log under it.
func writeServe(w io.Writer, s view.Serve, now time.Time) {
	switch {
	case !s.Up && s.State == "could not ask":
		fmt.Fprintf(w, "serve: down (could not ask %s)\n", s.Backend)
	case !s.Up && s.Backend != "none" && s.Backend != "" && s.State == "none":
		fmt.Fprintln(w, "serve: down (obor serve install)")
	case !s.Up:
		fmt.Fprintf(w, "serve: down (%s)\n", s.Error)
	default:
		line := "serve: up"
		switch {
		case s.PID != 0 && s.State == "running":
			line = fmt.Sprintf("serve: %s pid %d", s.Backend, s.PID)
		case s.PID != 0:
			line = fmt.Sprintf("serve: pane pid %d", s.PID)
		}
		if !s.SinceTime.IsZero() {
			line += fmt.Sprintf(" since %s (%s)", s.SinceTime.Local().Format("Jan 2 15:04"),
				describe.Age(now.Sub(s.SinceTime)))
		}
		switch {
		case !s.Project:
			line += "; this project is not loaded (obor serve's output says why)"
		case !s.Merging:
			line += "; merge loop off (no integrator role)"
		}
		if !s.Terminal {
			line += "; terminal: " + terminalDown(s.Outage, now)
		}
		fmt.Fprintln(w, line)
		if s.Skew != "" {
			fmt.Fprintf(w, "serve: another obor release: %s; restart them (obor restart <agent>)\n", s.Skew)
		}
		if s.LogError != "" {
			fmt.Fprintf(w, "serve: event log broken: %s\n", s.LogError)
		}
	}
}

// terminalDown is the state of a terminal serve is not connected to, with its outage (nil: none) and how long it has
// lasted at now.
func terminalDown(o *wire.OutageStatus, now time.Time) string {
	if o == nil {
		return "not connected"
	}
	state := "not connected"
	if o.Down {
		state = "not running"
	}
	since := time.Unix(o.Since, 0)
	return fmt.Sprintf("%s %s since %s (%s)", o.Terminal, state, since.Local().Format("Jan 2 15:04"),
		describe.Age(now.Sub(since)))
}

// writeWeb is the machine's web job's line under serve's: its manager runs it (its pid and the page's address),
// the manager could not be asked, or it is not running — no job, or the manager does not have it loaded with a
// process — and obor serve install brings it.
func writeWeb(w io.Writer, web *view.Web) {
	if web == nil {
		return
	}
	switch {
	case web.State == "could not ask":
		fmt.Fprintf(w, "web: could not ask %s\n", web.Backend)
	case web.State == "running" && web.PID != 0:
		fmt.Fprintf(w, "web: %s pid %d · %s\n", web.Backend, web.PID, web.URL)
	default:
		fmt.Fprintln(w, "web: not running (obor serve install)")
	}
}

// writeReviewOpen is the open review's line under serve's, nothing when none is open: its id, its stage with what the
// stage is about, its newest review file once written, the reviewer with its pane's status and the stage's age, e.g.
// `review RV-190: reviewing T-1254, T-1255 (ob-rev working, 6m)` or `review RV-190: fixes T-1260 merged · T-1261 open ·
// reviews/RV-190.md (ob-rev idle, 12m)`.
func writeReviewOpen(w io.Writer, ro *wire.ReviewOpenStatus, now time.Time) {
	if ro == nil {
		return
	}
	var fixes, merged []string
	for _, f := range ro.Fixes {
		fixes = append(fixes, f.Task+" "+f.State)
		if f.State == "merged" {
			merged = append(merged, f.Task)
		}
	}
	line := "review " + ro.ID + ": "
	switch ro.Stage {
	case wire.ReviewReviewing:
		line += "reviewing " + cmp.Or(strings.Join(ro.Tasks, ", "), "no merges")
	case wire.ReviewWritten:
		line += "written: the lead's turn"
	case wire.ReviewFixes:
		line += "fixes " + strings.Join(fixes, " · ")
	case wire.ReviewVerifying:
		line += "verifying " + cmp.Or(strings.Join(merged, ", "), strings.Join(fixes, " · "))
	case wire.ReviewApproved:
		line += "approved: close it"
	default:
		line += ro.Stage
	}
	if ro.File != "" {
		line += " · " + ro.File
	}
	var who []string
	if ro.Agent != "" {
		who = append(who, strings.TrimSpace(ro.Agent+" "+ro.AgentStatus))
	}
	if ro.Since > 0 {
		who = append(who, describe.Age(max(now.Sub(time.Unix(ro.Since, 0)), 0)))
	}
	if len(who) > 0 {
		line += " (" + strings.Join(who, ", ") + ")"
	}
	fmt.Fprintln(w, line)
}

// writeRunning is the running line right under serve's: what serve does without an agent, each step with the
// command it runs and its elapsed time (`running: gate T-656 (make -s check, 2m14s) · after_merge T-655 (make build,
// 12s)`), or `running: nothing`. A pending self-restart reads "restarting serve (waits for <what holds it>)" beside
// the steps it waits for (it goes at the first idle pass, at the latest half an hour after serve saw the new binary;
// past that, "(cuts <work>)"); a step without a command (publish, a gate of git alone) its elapsed time only.
func writeRunning(w io.Writer, st view.Project, now time.Time) {
	if len(st.Running) == 0 {
		fmt.Fprintln(w, "running: nothing")
		return
	}
	items := make([]string, 0, len(st.Running))
	for _, r := range st.Running {
		item := runningName(r.Step)
		if r.Task != "" {
			item += " " + r.Task
		}
		switch {
		case r.Step == event.StepServeRestart: // "restarting serve" says what it is and what holds it: no command, no elapsed time
			if r.Waits != "" {
				item += " (waits for " + r.Waits + ")"
			} else if r.Cuts != "" {
				item += " (cuts " + r.Cuts + ")"
			}
		case r.Command != "":
			item += fmt.Sprintf(" (%s, %s)", r.Command, elapsed(now.Sub(time.Unix(r.Since, 0))))
		default:
			item += fmt.Sprintf(" (%s)", elapsed(now.Sub(time.Unix(r.Since, 0))))
		}
		items = append(items, item)
	}
	fmt.Fprintln(w, "running: "+strings.Join(items, " · "))
}

// writePending is the pending line under the running one: the merge loop's command steps whose intent has no
// result and whose effect does not run now (`pending: after_merge T-655 (failed 3m ago: <err>) · gate T-656 (queued)`),
// nothing when none waits. A step that failed names its last failure's age and reason (its first line, short: the
// needs-you or the log has the rest); one that never failed reads "queued": the next pass or a replay runs it.
func writePending(w io.Writer, st view.Project, now time.Time) {
	if len(st.Pending) == 0 {
		return
	}
	items := make([]string, 0, len(st.Pending))
	for _, p := range st.Pending {
		item := runningName(p.Step)
		if p.Task != "" {
			item += " " + p.Task
		}
		if p.FailedAt != 0 {
			item += fmt.Sprintf(" (failed %s ago: %s)", describe.Age(now.Sub(time.Unix(p.FailedAt, 0))), shortErr(p.Error))
		} else {
			item += " (queued)"
		}
		items = append(items, item)
	}
	fmt.Fprintln(w, "pending: "+strings.Join(items, " · "))
}

// writeUntested is the untested line: the agent kinds whose version differs from their last green live conformance
// record, as view.Untested lists them (`untested: claude 2.1.355 (was 2.1.352), pi 1.11.0 (was 1.10.0)`); nothing
// when every kind matches.
func writeUntested(w io.Writer, untested string) {
	if untested != "" {
		fmt.Fprintln(w, "untested: "+untested)
	}
}

// shortErr is a failed step's reason in the pending line: its first line, cut at pendingErrMax characters.
func shortErr(s string) string {
	s = project.FirstLine(s)
	if r := []rune(s); len(r) > pendingErrMax {
		s = string(r[:pendingErrMax]) + "…"
	}
	return s
}

// pendingErrMax is how much of a failed step's reason the pending line keeps.
const pendingErrMax = 80

// runningName is a running step's name in the line: the log's own step, but the nightly run (a day's key) and the
// self-restart, which say what they are.
func runningName(step string) string {
	switch step {
	case event.StepNightly:
		return "nightly check"
	case event.StepServeRestart:
		return "restarting serve"
	}
	return step
}

// writeNeedsYou is one line per needs-you of st, its task's lane and the commands that answer it.
func writeNeedsYou(w io.Writer, st view.Project) {
	for _, n := range st.NeedsYou {
		line := "needs-you " + n.Task
		if l := st.Tasks[n.Task].Lane; l != "" {
			line += " (" + l + ")"
		}
		line += ": " + n.Reason
		if n.Answer != "" {
			line += " → " + n.Answer
		}
		fmt.Fprintln(w, line)
	}
}

// elapsed is a running step's age as the running line shows it: 12s, 2m14s, 1h02m, 3d04h.
func elapsed(d time.Duration) string {
	s := max(int64(d/time.Second), 0)
	switch {
	case s < 60:
		return strconv.FormatInt(s, 10) + "s"
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	case s < 86400:
		return fmt.Sprintf("%dh%02dm", s/3600, s%3600/60)
	}
	return fmt.Sprintf("%dd%02dh", s/86400, s%86400/3600)
}

// orDash is *s, "-" for nil.
// why is a waiting task's last refused dispatch as the queue appends it ("": none).
func why(line string) string {
	if line == "" {
		return ""
	}
	return ": " + line
}

// running is a task's running step as its status line ends ("": none).
func running(step string) string {
	if step == "" {
		return ""
	}
	return ", running " + step
}

// writeFacts is one line per fact in force: its seq, time, task, step{reason} and lane.
func writeFacts(w io.Writer, indent string, recs []event.Record) {
	for _, f := range recs {
		fmt.Fprintf(w, "%sfact #%d %s %s %s (%s)\n", indent, f.Seq, f.TS, f.Task, f, f.Fact().Lane)
	}
}
