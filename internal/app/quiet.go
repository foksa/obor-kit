// quiet.go: the quiet hours' morning summary. Notes are held all night; at the first pass at or
// after a period's end, one note lists what the night held that is still in force. It is derived from
// the current state and the remembered end of the period the last pass was in (notes.quietEnd), so a
// serve restarted in the night still sends it, and one started after the end sends none.
package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/settings"
)

// ruleQuiet is the quiet hours' summary rule: its key in the rule pass.
const ruleQuiet = "quiet.summary"

// quietItem is one candidate for the morning summary, as the note rules see it now: its kind (the
// source note's kind), a short body text with no question text, whether it is a needs-you (listed
// first, and it titles the note), when its wait began and the delay its note waits, and its
// eligibility now (settings.Eligible: kind on, project not muted, and not a needs-you the lead
// handles while the lead runs). Its sources are in force now by construction (needs-you facts in
// force, a blocked pane observed now, a lead wait still waiting), so an ended wait is never a
// candidate. observed is a dialog still observed now (a pane's blocked status in the last
// observation of a connected terminal, a trust pane's screen at the dialog); it gates the dialog
// kind alone. message is a needs-you of the message task (the project's own lines).
type quietItem struct {
	kind     osnotify.Kind
	text     string
	needs    bool
	began    time.Time
	delay    time.Duration
	observed bool
	message  bool
	eligible bool
}

// quietMember is the summary's membership rule, a pure function of one candidate and the period
// [start, end) that just ended: the candidate is eligible now (settings.Eligible, the same
// decision notify takes apart from quiet hours), it is no message task, a dialog candidate's
// dialog is still observed, and its due time (its wait's start plus its delay) fell inside the
// period. Idle is never listed, and no other kind is a summary source. A dialog that began at
// 07:59:50 with a minute's delay is due at 08:00:50: outside a period ending at 08:00, so it goes
// as its own note, not in the summary.
func quietMember(it quietItem, start, end time.Time) bool {
	switch it.kind {
	case osnotify.KindNeedsYou, osnotify.KindLeadAsks:
	case osnotify.KindDialog:
		if !it.observed {
			return false
		}
	default: // idle, restart_failed, terminal_gone, internet_open, plugin and no kind: never a summary item
		return false
	}
	if !it.eligible || it.message {
		return false
	}
	due := it.began.Add(it.delay)
	return !due.Before(start) && due.Before(end)
}

// quietNote is the summary note for members (already the period's members, in any order): needs-you
// items first, the body its first three short texts plus "+n" for the rest, the title naming a
// needs-you when one is among them. Its target is the project page and its key is
// "<project>/quiet/<end unix>". Its own kind is none of the settings kinds, so its delivery
// skips the settings decision (showQuiet): each item already passed settings.Eligible, the one
// eligibility notify takes apart from quiet hours.
func quietNote(p *proj, members []quietItem, end time.Time) osnotify.Note {
	sorted := append([]quietItem(nil), members...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].needs && !sorted[j].needs })
	title := "obor: " + p.name + " waits on you"
	for _, it := range sorted {
		if it.needs {
			title = "obor: " + p.name + " needs you"
			break
		}
	}
	shown := min(len(sorted), 3)
	texts := make([]string, 0, shown)
	for _, it := range sorted[:shown] {
		texts = append(texts, it.text)
	}
	body := strings.Join(texts, "; ")
	if len(sorted) > shown {
		body += fmt.Sprintf("; +%d", len(sorted)-shown)
	}
	return osnotify.Note{
		Key:    fmt.Sprintf("%s/quiet/%d", p.name, end.Unix()),
		Group:  p.name,
		Title:  title,
		Body:   body,
		Target: osnotify.Target{Kind: osnotify.TargetProject, Project: p.name},
	}
}

// quietRule is the quiet hours' summary rule. In a period it remembers the period's end and notes
// it for the wake timer (noteDue), so the loop is woken at the end with no tick. At the first pass
// at or after that end (notifyDue against serve's start: a period that fell due while serve was
// down is stale) it consumes the remembered end, derives the ended period from the settings as
// they are now (QuietAt in the second before the end, which must bound that same end: a schedule
// changed mid-period either leaves no such period, or puts now in a new one whose end replaces the
// remembered one above, so the old period gets no summary and none flushes into the next period),
// and sends one note when the period's members are not empty. The remembered end is cleared before
// the note goes, so the summary is attempted once, even on a failed delivery; it has no lead line
// and no fact of its own. Key: the period end's Unix time.
// A pass with no terminal remembers a period's end too, but leaves an end that is due for the first connected pass:
// the summary lists the dialogs observed now, and consumed without an observation it would drop them.
func quietRule(ctx context.Context, a *App, p *proj, fx *Loop, now time.Time) (int64, action, bool) {
	if a.opt.Settings == nil {
		return 0, action{}, false
	}
	s := a.settingsNow()
	if on, _, end := settings.QuietAt(s, now); on {
		a.mu.Lock()
		a.notes.quietEnd = end
		a.mu.Unlock()
		a.noteDue(end)
		return 0, action{}, false
	}
	a.mu.Lock()
	if !a.connected {
		a.mu.Unlock()
		return 0, action{}, false
	}
	prev := a.notes.quietEnd
	a.notes.quietEnd = time.Time{}
	a.mu.Unlock()
	switch {
	case prev.IsZero(), now.Before(prev), !notifyDue(prev, a.since):
		return 0, action{}, false
	}
	on, start, prevEnd := settings.QuietAt(s, prev.Add(-time.Second))
	if !on || !prevEnd.Equal(prev) {
		return 0, action{}, false
	}
	var cfg *config.Config
	if fx != nil {
		cfg = fx.Cfg
	}
	var members []quietItem
	for _, it := range a.quietItems(ctx, p, s, cfg, now) {
		if quietMember(it, start, prev) {
			members = append(members, it)
		}
	}
	if len(members) == 0 {
		return 0, action{}, false
	}
	note := quietNote(p, members, prev)
	return prev.Unix(), action{after: func(ctx context.Context) { a.showQuiet(ctx, p, note) }}, true
}

// showQuiet delivers the summary note against noteWait, skipping the settings decision (its kind
// is none; each item passed settings.Eligible in quietItems): a failed delivery is logged by
// showNote and dropped, and the rule already consumed its period, so it is not tried again.
func (a *App) showQuiet(ctx context.Context, p *proj, n osnotify.Note) {
	ctx, cancel := context.WithTimeout(ctx, noteWait)
	defer cancel()
	_, _ = a.showNote(ctx, p, n)
}

// quietItems is the summary's candidates now, from the note rules' own sources: the needs-you facts
// in force (an at-a-dialog one's wait counted as needsNoteRule counts it: the fact's time, or the
// pane observation's since when the pane left the dialog and came back), the agents at a dialog
// blockedRule would toast (a lane worker of an open task and a trust pane are their needs-you's, not
// a second item), and the lead's wait on the owner in force. Idle is no candidate. Each candidate's
// eligibility is settings.Eligible read now, with the lead running taken as decideSettings takes
// it (leadRunning) and no candidate eligible when the root has no project name; a message task's
// needs-you carries its mark for quietMember to refuse. A trust
// needs-you's dialog is its pane's screen, read here outside mu; none available is not observed.
func (a *App) quietItems(ctx context.Context, p *proj, s settings.Settings, cfg *config.Config, now time.Time) []quietItem {
	delay := settings.Delay(s)
	name, named := settingsName(p)
	kinds := map[osnotify.Kind]bool{}
	leadRuns := false
	elig := func(kind osnotify.Kind) bool {
		if !named { // no project name at the root: nothing is eligible (decideSettings fails closed alike)
			return false
		}
		if got, ok := kinds[kind]; ok {
			return got
		}
		got := settings.Eligible(s, name, kind, now, leadRuns)
		kinds[kind] = got
		return got
	}
	a.mu.Lock()
	leadRuns = a.leadRunning(p)
	fs := p.needsYou()
	sort.Slice(fs, func(i, j int) bool { return fs[i].Seq < fs[j].Seq })
	roleAgents := map[string]bool{} // by fact agent: a role agent's dialog takes dialogFloor here too
	for _, r := range fs {
		if agent := r.Fact().Agent; agent != "" {
			roleAgents[agent] = p.roleAgent(cfg, agent)
		}
	}
	waits := map[int64]dialogWait{}
	for _, d := range a.dialogWaits(p) {
		waits[d.r.Seq] = d
	}
	dialogs := map[string]quietItem{}
	if a.connected {
		for _, b := range a.blockedWaits(p) {
			if p.blockedSkipped(b) {
				continue
			}
			it := quietItem{kind: osnotify.KindDialog, text: b.agent + " at a dialog", began: b.pane.since,
				delay: dialogDelay(cfg, b.agent, delay), observed: true, eligible: elig(osnotify.KindDialog)}
			if cur, dup := dialogs[b.agent]; !dup || it.began.Before(cur.began) {
				dialogs[b.agent] = it
			}
		}
	}
	w, waiting := p.ownerWaitAt()
	lead := p.out.Lead()
	a.mu.Unlock()

	var items []quietItem
	for _, r := range fs {
		it := quietItem{kind: osnotify.KindNeedsYou, needs: true, text: needsQuietText(r), began: event.RecordTime(r),
			message: r.Task == event.MsgTask}
		if d, ok := waits[r.Seq]; ok {
			it.kind = osnotify.KindDialog
			it.delay = delay
			if roleAgents[r.Fact().Agent] {
				it.delay = dialogDelay(cfg, r.Fact().Agent, delay)
			}
			it.began = d.w.began
			switch {
			case r.Task == event.TrustTask:
				it.observed = a.trustObserved(ctx, r)
			case factWait(r): // an unreported stop: at its question while in force
				it.observed = true
			default:
				it.observed = d.observed && d.blocked
			}
		}
		it.eligible = elig(it.kind)
		items = append(items, it)
	}
	names := make([]string, 0, len(dialogs))
	for agent := range dialogs {
		names = append(names, agent)
	}
	sort.Strings(names)
	for _, agent := range names {
		items = append(items, dialogs[agent])
	}
	if waiting {
		label := "lead"
		if lead != "" {
			label = lead
		}
		text := label + " waits on owner"
		if why := oneLine(w.why); why != "" {
			text += ": " + why
		}
		items = append(items, quietItem{kind: osnotify.KindLeadAsks, text: text, began: w.at, delay: delay,
			eligible: elig(osnotify.KindLeadAsks)})
	}
	return items
}

// trustObserved is whether the trust needs-you r's pane still shows the trust dialog (its screen
// read, as needsNoteRule reads it for the delayed note): no screen reader, an unreadable screen or
// a screen past the dialog is not observed.
func (a *App) trustObserved(ctx context.Context, r event.Record) bool {
	if a.opt.Screen == nil {
		return false
	}
	screen, err := a.opt.Screen(ctx, r.Fact().Pane, trustScreen)
	return err == nil && agents.TrustDialog(screen)
}

// needsQuietText is a needs-you fact r as one short summary item: its subject (the agent of a trust
// needs-you, else its task) with its lane and its one-line reason. No question text: the reason and
// the lane only, never the fact's question or pane note.
func needsQuietText(r event.Record) string {
	d := r.Fact()
	label := r.Task
	if r.Task == event.TrustTask && d.Agent != "" {
		label = d.Agent
	}
	text := label
	if d.Lane != "" {
		text += " (" + d.Lane + ")"
	}
	if reason := oneLine(d.Reason); reason != "" {
		text += ": " + reason
	}
	return text
}
