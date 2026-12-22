package view

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/store"
	"obor/internal/testkit"
)

// The status untested line lists each agent kind whose newest version fact differs from its last green live record
// (.obor/state/<kind>-live-version): the fact's extracted version and its Was; a matching record leaves it out, and a
// terminal fact (herdr) has no record and is left out too. With no live-record file for any kit kind the line is empty;
// once one exists, a kind with no record is listed.
func TestStatusUntested(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	db, err := store.OpenRW(store.File(p.Root))
	if err != nil {
		t.Fatal(err)
	}
	for i, fact := range []event.Version{
		{What: "claude", Version: "2.1.355 (Claude Code)", Was: "2.1.352 (Claude Code)"},
		{What: "pi", Version: "1.11.0", Was: "1.10.0"},
		{What: "codex", Version: "codex-cli 0.168.0", Was: "codex-cli 0.167.0"},
		{What: "herdr", Version: "0.9.6", Was: "0.9.5"},
	} {
		addFact(t, db, now.Add(time.Duration(i)*time.Second), event.VersionTask, event.StepVersion, fact)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// No live-record file for any kit kind: no untested line (a project that runs no live tier has nothing to compare).
	if got := queueOf(t, p, wire.Status{}, nil, now).Untested; got != "" {
		t.Fatalf("no records: untested = %q, want none", got)
	}
	// One record present (claude matches): the kinds without a record are listed.
	p.Write(".obor/state/claude-live-version", "2.1.355\n")
	if got, want := queueOf(t, p, wire.Status{}, nil, now).Untested,
		"codex 0.168.0 (was 0.167.0), pi 1.11.0 (was 1.10.0)"; got != want {
		t.Fatalf("one record present: untested = %q, want %q", got, want)
	}
	p.Write(".obor/state/claude-live-version", "2.1.352\n")
	p.Write(".obor/state/pi-live-version", "1.10.0\n")
	p.Write(".obor/state/codex-live-version", "0.168.0\n") // matches the fact: not listed
	want := "claude 2.1.355 (was 2.1.352), pi 1.11.0 (was 1.10.0)"
	st := queueOf(t, p, wire.Status{}, nil, now)
	if st.Untested != want {
		t.Fatalf("untested = %q, want %q", st.Untested, want)
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"untested":`+string(mustJSON(t, want))) {
		t.Errorf("status JSON lacks the untested line: %s", raw)
	}

	// The records now match the facts: no untested line.
	p.Write(".obor/state/claude-live-version", "2.1.355\n")
	p.Write(".obor/state/pi-live-version", "1.11.0\n")
	if got := queueOf(t, p, wire.Status{}, nil, now).Untested; got != "" {
		t.Errorf("with matching records untested = %q, want none", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
