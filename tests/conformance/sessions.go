package main

// The live probes' session teardown: every session a probe starts is disposable, so a probe deletes the sessions it
// started when its throwaway dir closes, whatever the outcome was. The discovery and the deletes are
// internal/sessions' (the same package `obor sessions prune` reads): this file only names the probe's root, so a
// session delete verb lives in one place (the kinds' DeleteSession, T-2051).
//
// A failure is a deleteWarning for the caller to print as WARN, never a probe failure; a kind whose CLI is not
// installed, or whose store does not exist, is skipped silently.

import (
	"obor/internal/agents"
	"obor/internal/project"
	"obor/internal/sessions"
)

// probeListers are the kit kinds' session listings (sessions_list.go, behind the conformance tag): an untagged build
// runs no lab, so it needs none.
var probeListers map[string]agents.SessionLister

// deleteWarning is one teardown delete that failed: kind's session id, and why.
type deleteWarning struct {
	Kind, ID, Why string
}

// deleteProbeSessions deletes every session a probe under root started: the sessions discovery finds whose cwd,
// transcript or Claude project dir is under root. It never fails the caller: each failure comes back as a
// deleteWarning.
func deleteProbeSessions(root string) []deleteWarning {
	found, warns := sessions.Discover(project.OSEnv, nil, []string{root}, probeListers)
	out := make([]deleteWarning, 0, len(warns))
	for _, w := range warns {
		out = append(out, deleteWarning{Kind: "store", ID: root, Why: w})
	}
	var items []sessions.Item
	for _, f := range sessions.ProbeSessions(found, root) {
		items = append(items, sessions.Item{Found: f})
	}
	for _, w := range sessions.Delete(project.OSEnv, items, sessions.KitDeleters()) {
		out = append(out, deleteWarning{Kind: w.Kind, ID: w.ID, Why: w.Why})
	}
	return out
}
