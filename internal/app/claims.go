// claims.go: the backstop sweep at serve's start (the kind protocol's claim release, agents.ClaimReleaser).
package app

import (
	"context"
	"sort"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/project"
)

// releaseOrphanClaims is the backstop of launch's release at a stop (internal/launch's releaseClaims): at
// serve's first connect, each kind that keeps a resumable claim in its own database (agents.ClaimReleaser:
// opencode, whose background service resumes every claimed session at its boot) clears the claims of its own
// orphaned sessions under this project's worktrees (its root and its lanes dir) that no live pane of this
// project owns. A claim a live pane owns is kept, and so is every other claim (the owner's own TUI mid-turn has
// one too). The sessions stay. Said in serve's log, once per serve start; a kind's failure there is said once
// and never fails serve. No Env (Options.Env nil): no sweep. It reports whether it swept (false: the project
// is not loaded yet, so serve tries again at the next connect).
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
	keep := map[string]bool{}
	for _, pane := range snap.Panes {
		if a.projectOf(pane) != p {
			continue
		}
		if pane.Session != "" {
			keep[pane.Session] = true
		}
		// The pane's agent's recorded session (by the identity table, else its label): the session it runs,
		// whatever the terminal reports for it.
		agent := pane.Label
		if who, ok := p.reg.WhoIs(pane); ok {
			agent = who
		}
		if s, ok := p.session(agent); ok {
			keep[s.ID] = true
		}
	}
	dirs := []string{project.Physical(p.root)}
	if p.lanesDir != "" {
		dirs = append(dirs, p.lanesDir)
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
		released, warning := rel.ReleaseOrphanClaims(a.opt.Env, dirs, kept)
		switch {
		case warning != "":
			a.logf("%s claims: %s", name, warning)
		case len(released) > 0:
			a.logf("%s: released the suspended claim of session(s) %s (no live pane owns it; its background service cannot resume it)",
				name, strings.Join(released, ", "))
		}
	}
	return true
}
