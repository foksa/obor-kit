//go:build conformance

// The kit kinds' session listings for the probes' teardown: the conformance package names each kind's own listing,
// which internal/sessions' Discover reads (sessions.go). The file is behind the conformance tag because a tool may
// not import a kind, and an untagged build runs no lab.
package main

import (
	"obor/internal/agents"
	agykind "obor/kinds/agy/kind"
	clkind "obor/kinds/claude/kind"
	cxkind "obor/kinds/codex/kind"
	ockind "obor/kinds/opencode/kind"
	pikind "obor/kinds/pi/kind"
)

func init() {
	probeListers = map[string]agents.SessionLister{
		agykind.Name: agykind.ListSessions,
		clkind.Name:  clkind.ListSessions,
		cxkind.Name:  cxkind.ListSessions,
		ockind.Name:  ockind.ListSessions,
		pikind.Name:  pikind.ListSessions,
	}
}
