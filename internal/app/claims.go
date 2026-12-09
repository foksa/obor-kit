// claims.go: the backstop sweep at serve's start (the kind protocol's claim release, agents.ClaimReleaser).
package app

import (
	"context"
	"sort"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/port"
)

// releaseOrphanClaims is the backstop of launch's release at a stop (internal/launch's releaseClaims): at
// serve's first connect, each kind that keeps a resumable claim in its own database (agents.ClaimReleaser:
// opencode, whose background service resumes every claimed session at its boot) clears the claims of the
// session ids this project recorded for it (its session facts) whose agent has no live pane in this project.
// One rule with the stop path: only a recorded id is ever released, so another project's worker sharing the
// kind's database and the owner's own TUI in this project's checkout are never touched — a claimed session no
// recorded id names is left alone and counted in the log (one line, no ids), so an orphan from before the
// facts stays visible. The sessions stay. Said in serve's log, once per serve start; a kind's failure there
// is said once and never fails serve. No Env (Options.Env nil): no sweep. It reports whether it swept
// (false: the project is not loaded yet, so serve tries again at the next connect).
func (a *App) releaseOrphanClaims(ctx context.Context, snap port.Snapshot) bool {
	if a.opt.Env == nil {
		return true
	}
	a.mu.Lock()
	p := a.p
	if p == nil {
		a.mu.Unlock()
		return false
	}
	kinds := p.kinds()
	live := map[string]bool{} // the agents with a live pane in this project
	keep := map[string]bool{} // ids never released: a live pane's reported session, each live agent's recorded ids
	for _, pane := range snap.Panes {
		if a.projectOf(pane) != p {
			continue
		}
		if pane.Session != "" {
			keep[pane.Session] = true
		}
		// A pane at its shell runs no agent, so its label puts no agent in live. Otherwise the pane's
		// agent (by the identity table, else its label).
		if pane.Agent != "" {
			agent := pane.Label
			if who, ok := p.reg.WhoIs(pane); ok {
				agent = who
			}
			if agent != "" {
				live[agent] = true
			}
		}
	}
	// This project's recorded session ids by kind, and the ones a live pane's agent owns (kept).
	recorded := map[string][]string{}
	seen := map[string]map[string]bool{}
	for _, s := range p.folded.sessions.All() {
		if seen[s.Kind] == nil {
			seen[s.Kind] = map[string]bool{}
		}
		if !seen[s.Kind][s.ID] {
			seen[s.Kind][s.ID] = true
			recorded[s.Kind] = append(recorded[s.Kind], s.ID)
		}
		if live[s.Agent] {
			keep[s.ID] = true
		}
	}
	a.mu.Unlock()
	var kept []string
	for id := range keep {
		kept = append(kept, id)
	}
	sort.Strings(kept)
	for _, name := range kinds.Names() {
		k, _ := kinds.Lookup(name)
		rel, ok := k.(agents.ClaimReleaser)
		if !ok {
			continue
		}
		released, left, warning := rel.ReleaseOrphanClaims(a.opt.Env, recorded[name], kept)
		switch {
		case warning != "":
			a.logf("%s claims: %s", name, warning)
			continue
		case len(released) > 0:
			a.logf("%s: released the suspended claim of session(s) %s (no live pane owns it; its background service cannot resume it)",
				name, strings.Join(released, ", "))
		}
		if left > 0 {
			a.logf("%s: left %d claimed session(s) with no session fact of this project (not released)", name, left)
		}
	}
	return true
}
