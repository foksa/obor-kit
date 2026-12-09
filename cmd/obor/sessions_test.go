package main

import (
	"bufio"
	"bytes"
	"slices"
	"strings"
	"testing"
)

// TestSessionsUsage is the one row proving `obor sessions prune`'s wiring: the subcommand and flags parse, and a bad
// line is the usage without a store read (the success path is internal/sessions' tests).
func TestSessionsUsage(t *testing.T) {
	if got := commands["sessions"]; !slices.Equal(got, []string{"prune"}) {
		t.Fatalf("obor has sessions %v, want [prune]", got)
	}
	old := out
	defer func() { out = old }()
	for _, args := range [][]string{
		nil,
		{"prune", "--yes", "--dry-run"},
		{"prune", "--bad"},
		{"close"},
		{},
	} {
		var buf bytes.Buffer
		out = bufio.NewWriter(&buf)
		code := sessionsCmd(args)
		out.Flush()
		out = old
		if code != 1 || !strings.Contains(buf.String(), "usage: obor sessions prune") {
			t.Errorf("sessionsCmd(%q) = %d, %q; want 1 with the usage", args, code, buf.String())
		}
	}
}
