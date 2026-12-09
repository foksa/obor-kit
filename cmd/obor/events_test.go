package main

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
)

// obor events' arguments: --follow, --all, --json and --after <cursor>, each at most once, in any order. The
// cursor is a non-negative integer, end, or (with --all only) a list <name>=<seq>,… with no empty part, no
// negative seq and no name twice; a plain seq with --all and a list without it are usage errors. The binary's
// rows: TestEventsCommand and TestEventsAllCommand.
func TestEventsArguments(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want eventsOptions
	}{
		{nil, eventsOptions{}},
		{[]string{"--json"}, eventsOptions{asJSON: true}},
		{[]string{"--follow", "--after", "7"}, eventsOptions{follow: true, hasAfter: true, after: 7}},
		{[]string{"--after", "0", "--json", "--follow"}, eventsOptions{follow: true, asJSON: true, hasAfter: true}},
		{[]string{"--all"}, eventsOptions{all: true}},
		{[]string{"--after", "end"}, eventsOptions{afterEnd: true, hasAfter: true}},
		{[]string{"--all", "--after", "end"}, eventsOptions{all: true, afterEnd: true, hasAfter: true}},
		{[]string{"--all", "--after", "a=3,b=7"},
			eventsOptions{all: true, hasAfter: true, cursors: map[string]int64{"a": 3, "b": 7}}},
		{[]string{"--after", "b=7", "--all", "--follow", "--json"},
			eventsOptions{all: true, follow: true, asJSON: true, hasAfter: true, cursors: map[string]int64{"b": 7}}},
	} {
		got, ok := eventsArgs(c.args)
		if !ok || got.follow != c.want.follow || got.all != c.want.all || got.asJSON != c.want.asJSON ||
			got.afterEnd != c.want.afterEnd || got.hasAfter != c.want.hasAfter || got.after != c.want.after ||
			!maps.Equal(got.cursors, c.want.cursors) {
			t.Errorf("eventsArgs(%q) = %+v, %v; want %+v, true", c.args, got, ok, c.want)
		}
	}
	for _, bad := range [][]string{
		{"--after"}, {"--after", "-1"}, {"--after", "x"}, {"--json", "--json"}, {"nope"},
		{"--follow", "--follow"}, {"--after", "1", "--after", "2"}, {"--all", "--all"},
		{"--all", "--after", "5"}, {"--after", "5", "--all"}, {"--after", "a=3"},
		{"--all", "--after", "a="}, {"--all", "--after", "=3"}, {"--all", "--after", "a=-1"},
		{"--all", "--after", "a=3,a=4"}, {"--all", "--after", "a=3,"}, {"--all", "--after", ",a=3"},
		{"--all", "--after", ""}, {"--all", "--after", "a=x"}, {"--all", "--after", "a=3,b"},
		{"--all", "--after", "a=3=4"}, {"--after", "end", "--after", "5"},
	} {
		if _, ok := eventsArgs(bad); ok {
			t.Errorf("eventsArgs(%q) is ok, want the usage", bad)
		}
	}
}

// appendFeedRecord appends one fact record of task to root's store (its seq returned): a serve-down project's
// log, written as serve writes it.
func appendFeedRecord(t *testing.T, root, task string) int64 {
	t.Helper()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO events (seq, ts, task, attempt, step, kind, class, data)
		VALUES ((SELECT COALESCE(MAX(seq), 0) + 1 FROM events), ?, ?, 1, 'merged', 'fact', '', ?)`,
		time.Now().UTC().Format(time.RFC3339), task, `{"head":"abc"}`); err != nil {
		t.Fatal(err)
	}
	var seq int64
	if err := db.QueryRow("SELECT COALESCE(MAX(seq), 0) FROM events").Scan(&seq); err != nil {
		t.Fatal(err)
	}
	return seq
}

// collectedRecord is one record a supervisor test's emit was handed, with its project.
type collectedRecord struct {
	project string
	record  wire.FeedRecord
}

// TestEventsAllFollowJoinsAtEndAndStopsAtDeparture is the --all supervisor over serve-down stores: the
// initially listed project hands on its log from 0; a project the list gains joins at its end (its earlier
// records are not handed on, one written after the join is); a project the list drops stops (its later
// records are not handed on while another's still are). Not parallel: it shortens feedRetry.
func TestEventsAllFollowJoinsAtEndAndStopsAtDeparture(t *testing.T) {
	prev := feedRetry
	feedRetry = 10 * time.Millisecond
	defer func() { feedRetry = prev }()

	alpha := testkit.NewDir(t)
	gamma := testkit.NewDir(t)
	if seq := appendFeedRecord(t, alpha.Root, "T-A1"); seq != 1 {
		t.Fatalf("precondition: alpha's first record seq %d, want 1", seq)
	}
	if seq := appendFeedRecord(t, alpha.Root, "T-A2"); seq != 2 {
		t.Fatalf("precondition: alpha's second record seq %d, want 2", seq)
	}
	for i, task := range []string{"T-G1", "T-G2", "T-G3"} {
		if seq := appendFeedRecord(t, gamma.Root, task); seq != int64(i+1) {
			t.Fatalf("precondition: gamma's record %s seq %d, want %d", task, seq, i+1)
		}
	}

	var mu sync.Mutex
	var collected []collectedRecord
	emit := func(name string, r wire.FeedRecord) error {
		mu.Lock()
		collected = append(collected, collectedRecord{name, r})
		mu.Unlock()
		return nil
	}
	snapshot := func() []collectedRecord {
		mu.Lock()
		defer mu.Unlock()
		return append([]collectedRecord(nil), collected...)
	}
	describe := func(recs []collectedRecord) string {
		var parts []string
		for _, c := range recs {
			parts = append(parts, fmt.Sprintf("%s/%d", c.project, c.record.Seq))
		}
		return strings.Join(parts, " ")
	}
	wait := func(timeout time.Duration, what string, cond func([]collectedRecord) bool) ([]collectedRecord, bool) {
		for deadline := time.Now().Add(timeout); ; {
			recs := snapshot()
			if cond(recs) {
				return recs, true
			}
			if time.Now().After(deadline) {
				t.Logf("timed out waiting for %s; collected %s", what, describe(recs))
				return recs, false
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	has := func(recs []collectedRecord, name string, seq int64) bool {
		for _, c := range recs {
			if c.project == name && c.record.Seq == seq {
				return true
			}
		}
		return false
	}

	alphaP := project.Project{Name: "alpha", Root: alpha.Root}
	gammaP := project.Project{Name: "gamma", Root: gamma.Root}
	var listMu sync.Mutex
	listed := []project.Project{alphaP}
	setListed := func(ps ...project.Project) {
		listMu.Lock()
		listed = append([]project.Project(nil), ps...)
		listMu.Unlock()
	}
	list := func() []project.Project {
		listMu.Lock()
		defer listMu.Unlock()
		return append([]project.Project(nil), listed...)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- eventsAll(ctx, eventsOptions{follow: true, all: true}, list, 20*time.Millisecond, emit)
	}()

	recs, ok := wait(15*time.Second, "alpha's two records", func(rs []collectedRecord) bool {
		return has(rs, "alpha", 1) && has(rs, "alpha", 2)
	})
	if !ok {
		t.Fatalf("the initial project handed on %s; want alpha/1 alpha/2", describe(recs))
	}
	var alphaSeqs []int64
	for _, c := range recs {
		if c.project == "alpha" {
			alphaSeqs = append(alphaSeqs, c.record.Seq)
		}
	}
	if fmt.Sprint(alphaSeqs) != "[1 2]" {
		t.Fatalf("alpha's records %v, want [1 2] in order", alphaSeqs)
	}

	// gamma joins at its end: probe with records written until one written after the join is handed on; its
	// records from before the join (seq 1..3) never are.
	setListed(alphaP, gammaP)
	joined := false
	for attempt := 0; attempt < 50 && !joined; attempt++ {
		seq := appendFeedRecord(t, gamma.Root, "T-Gprobe")
		_, joined = wait(300*time.Millisecond, fmt.Sprintf("gamma/%d", seq), func(rs []collectedRecord) bool {
			return has(rs, "gamma", seq)
		})
	}
	if !joined {
		t.Fatalf("gamma never joined at its end; collected %s", describe(snapshot()))
	}
	for _, c := range snapshot() {
		if c.project == "gamma" && c.record.Seq <= 3 {
			t.Fatalf("gamma joined handing on its earlier record %d; want none at or before 3 (%s)",
				c.record.Seq, describe(snapshot()))
		}
	}

	if seq := appendFeedRecord(t, alpha.Root, "T-A3"); seq != 3 {
		t.Fatalf("precondition: alpha's third record seq %d, want 3", seq)
	}
	if recs, ok = wait(15*time.Second, "alpha/3", func(rs []collectedRecord) bool {
		return has(rs, "alpha", 3)
	}); !ok {
		t.Fatalf("alpha after gamma joined: %s; want alpha/3 handed on", describe(recs))
	}

	// alpha leaves the list: the supervisor's next reread stops it. A gamma record written then still arrives;
	// an alpha one does not.
	setListed(gammaP)
	time.Sleep(250 * time.Millisecond)
	alphaSeq := appendFeedRecord(t, alpha.Root, "T-A4")
	gammaSeq := appendFeedRecord(t, gamma.Root, "T-Gafter")
	if recs, ok = wait(15*time.Second, fmt.Sprintf("gamma/%d", gammaSeq), func(rs []collectedRecord) bool {
		return has(rs, "gamma", gammaSeq)
	}); !ok {
		t.Fatalf("gamma after alpha left: %s; want gamma/%d handed on", describe(recs), gammaSeq)
	}
	time.Sleep(300 * time.Millisecond)
	if has(snapshot(), "alpha", alphaSeq) {
		t.Fatalf("alpha handed on %d after leaving the list; want it stopped (%s)", alphaSeq, describe(snapshot()))
	}

	cancel()
	select {
	case rc := <-done:
		if rc != 0 {
			t.Errorf("the supervisor on ctx end: exit %d, want 0", rc)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the supervisor did not end on ctx cancel")
	}
}
