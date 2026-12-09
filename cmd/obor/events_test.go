package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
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

// collectedRecord is one line a supervisor test was handed, with its project: a record, or a synthetic
// feed line (joined, caught_up or left, as a record at its seq with its step).
type collectedRecord struct {
	project  string
	record   wire.FeedRecord
	joined   bool
	caughtUp bool
	left     bool
}

// TestEventsAllFollowJoinsAtEndAndStopsAtDeparture is the --all supervisor over serve-down stores: the
// initially listed project hands on its joined line (its named cursor), its log and its caught_up line; a
// project the list gains joins at its end whatever the cursor list says (its joined line carries that end
// before its caught_up line, its earlier records are not handed on, one written after the join is); a
// project the list drops stops with a left line at its last printed seq (its later records are not handed
// on while another's still are, and none of its lines follows the left until it rejoins); one that comes
// back resumes after its last printed seq with a new joined line at that seq, the replayed record and its
// own caught_up line. Not parallel: it shortens feedRetry.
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
		collected = append(collected, collectedRecord{project: name, record: r})
		mu.Unlock()
		return nil
	}
	caughtUp := func(name string, seq int64) error {
		r := wire.FeedRecord{}
		r.Seq, r.Kind, r.Step = seq, "feed", "caught_up"
		mu.Lock()
		collected = append(collected, collectedRecord{project: name, record: r, caughtUp: true})
		mu.Unlock()
		return nil
	}
	joinedCb := func(name string, seq int64) error {
		r := wire.FeedRecord{}
		r.Seq, r.Kind, r.Step = seq, "feed", "joined"
		mu.Lock()
		collected = append(collected, collectedRecord{project: name, record: r, joined: true})
		mu.Unlock()
		return nil
	}
	leftCb := func(name string, seq int64) error {
		r := wire.FeedRecord{}
		r.Seq, r.Kind, r.Step = seq, "feed", "left"
		mu.Lock()
		collected = append(collected, collectedRecord{project: name, record: r, left: true})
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
			s := fmt.Sprintf("%s/%d", c.project, c.record.Seq)
			switch {
			case c.joined:
				s += "+"
			case c.caughtUp:
				s += "!"
			case c.left:
				s += "-"
			}
			parts = append(parts, s)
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
			if !c.caughtUp && !c.joined && !c.left && c.project == name && c.record.Seq == seq {
				return true
			}
		}
		return false
	}
	caughtUpSeqs := func(recs []collectedRecord, name string) []int64 {
		var seqs []int64
		for _, c := range recs {
			if c.caughtUp && c.project == name {
				seqs = append(seqs, c.record.Seq)
			}
		}
		return seqs
	}
	joinedSeqs := func(recs []collectedRecord, name string) []int64 {
		var seqs []int64
		for _, c := range recs {
			if c.joined && c.project == name {
				seqs = append(seqs, c.record.Seq)
			}
		}
		return seqs
	}
	leftSeqs := func(recs []collectedRecord, name string) []int64 {
		var seqs []int64
		for _, c := range recs {
			if c.left && c.project == name {
				seqs = append(seqs, c.record.Seq)
			}
		}
		return seqs
	}
	// indexOf is the position of the nth (0-based) collected line matching pred, or -1.
	indexOf := func(recs []collectedRecord, nth int, pred func(collectedRecord) bool) int {
		for i, c := range recs {
			if pred(c) {
				if nth == 0 {
					return i
				}
				nth--
			}
		}
		return -1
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
		done <- eventsAll(ctx, eventsOptions{follow: true, all: true,
			cursors: map[string]int64{"alpha": 0, "gamma": 1}}, list, 20*time.Millisecond, emit, joinedCb, caughtUp, leftCb)
	}()

	recs, ok := wait(15*time.Second, "alpha's two records", func(rs []collectedRecord) bool {
		return has(rs, "alpha", 1) && has(rs, "alpha", 2)
	})
	if !ok {
		t.Fatalf("the initial project handed on %s; want alpha/1 alpha/2", describe(recs))
	}
	var alphaSeqs []int64
	for _, c := range recs {
		if !c.caughtUp && !c.joined && !c.left && c.project == "alpha" {
			alphaSeqs = append(alphaSeqs, c.record.Seq)
		}
	}
	if fmt.Sprint(alphaSeqs) != "[1 2]" {
		t.Fatalf("alpha's records %v, want [1 2] in order", alphaSeqs)
	}
	if recs, ok = wait(15*time.Second, "alpha's caught_up at 2", func(rs []collectedRecord) bool {
		return fmt.Sprint(caughtUpSeqs(rs, "alpha")) == "[2]"
	}); !ok {
		t.Fatalf("alpha's caught_up lines %v, want [2] after its records", caughtUpSeqs(recs, "alpha"))
	}
	// At the start alpha's joined line (seq = its named cursor 0) precedes its records and its caught_up.
	if got := joinedSeqs(recs, "alpha"); fmt.Sprint(got) != "[0]" {
		t.Fatalf("alpha's joined lines %v, want [0] (its named cursor)", got)
	}
	joinedAt := indexOf(recs, 0, func(c collectedRecord) bool { return c.joined && c.project == "alpha" })
	recAt := indexOf(recs, 0, func(c collectedRecord) bool {
		return !c.caughtUp && !c.joined && !c.left && c.project == "alpha"
	})
	upAt := indexOf(recs, 0, func(c collectedRecord) bool { return c.caughtUp && c.project == "alpha" })
	if !(joinedAt < recAt && recAt < upAt) {
		t.Fatalf("alpha at the start: joined at %d, first record at %d, caught_up at %d; want joined before both (%s)",
			joinedAt, recAt, upAt, describe(recs))
	}

	// gamma, named gamma=1 in the cursor list but absent at the start, joins at its end whatever the list
	// says: probe with records written until one written after the join is handed on; its records from
	// before the join (seq 1..3) never are, and its caught_up line carries that end.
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
	var gammaFirst int64
	for _, c := range snapshot() {
		if c.caughtUp || c.joined || c.left || c.project != "gamma" {
			continue
		}
		if gammaFirst == 0 {
			gammaFirst = c.record.Seq
		}
		if c.record.Seq <= 3 {
			t.Fatalf("gamma joined handing on its earlier record %d; want none at or before 3 (%s)",
				c.record.Seq, describe(snapshot()))
		}
	}
	if gammaFirst == 0 {
		t.Fatalf("gamma handed on no record after joining; collected %s", describe(snapshot()))
	}
	if got := caughtUpSeqs(snapshot(), "gamma"); fmt.Sprint(got) != fmt.Sprint([]int64{gammaFirst - 1}) {
		t.Fatalf("gamma's caught_up lines %v, want [%d] (its end at the join, before its first record %d)",
			got, gammaFirst-1, gammaFirst)
	}
	// Gamma's joined line carries that same end, before its first record and its caught_up line.
	if got := joinedSeqs(snapshot(), "gamma"); fmt.Sprint(got) != fmt.Sprint([]int64{gammaFirst - 1}) {
		t.Fatalf("gamma's joined lines %v, want [%d] (its end at the join)", got, gammaFirst-1)
	}
	gJoinedAt := indexOf(snapshot(), 0, func(c collectedRecord) bool { return c.joined && c.project == "gamma" })
	gRecAt := indexOf(snapshot(), 0, func(c collectedRecord) bool {
		return !c.caughtUp && !c.joined && !c.left && c.project == "gamma"
	})
	gUpAt := indexOf(snapshot(), 0, func(c collectedRecord) bool { return c.caughtUp && c.project == "gamma" })
	if !(gJoinedAt < gRecAt && gJoinedAt < gUpAt) {
		t.Fatalf("gamma at its join: joined at %d, first record at %d, caught_up at %d; want joined before both (%s)",
			gJoinedAt, gRecAt, gUpAt, describe(snapshot()))
	}

	if seq := appendFeedRecord(t, alpha.Root, "T-A3"); seq != 3 {
		t.Fatalf("precondition: alpha's third record seq %d, want 3", seq)
	}
	if recs, ok = wait(15*time.Second, "alpha/3", func(rs []collectedRecord) bool {
		return has(rs, "alpha", 3)
	}); !ok {
		t.Fatalf("alpha after gamma joined: %s; want alpha/3 handed on", describe(recs))
	}

	// alpha leaves the list: the supervisor's next reread stops its follower, then prints its left line at
	// its last printed seq (3) — nothing of alpha follows it until it rejoins. A gamma record written then
	// still arrives; an alpha one does not.
	setListed(gammaP)
	if recs, ok = wait(15*time.Second, "alpha's left at 3", func(rs []collectedRecord) bool {
		return fmt.Sprint(leftSeqs(rs, "alpha")) == "[3]"
	}); !ok {
		t.Fatalf("alpha leaving the list: left lines %v, want [3] (%s)", leftSeqs(recs, "alpha"), describe(recs))
	}
	leftAt := indexOf(recs, 0, func(c collectedRecord) bool { return c.left && c.project == "alpha" })
	for _, c := range recs[leftAt+1:] {
		if c.project == "alpha" {
			t.Fatalf("alpha handed on %s after its left line; want nothing of it until its next joined (%s)",
				c.record.Step, describe(recs))
		}
	}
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

	// alpha comes back: it resumes after its last printed seq (3), so its new joined line carries that seq,
	// the record written while it was gone is handed on after it, none of 1..3 repeats, and its new join
	// prints its own caught_up line after the replayed record.
	setListed(gammaP, alphaP)
	if recs, ok = wait(15*time.Second, fmt.Sprintf("alpha/%d after rejoining", alphaSeq), func(rs []collectedRecord) bool {
		return has(rs, "alpha", alphaSeq)
	}); !ok {
		t.Fatalf("alpha after rejoining: %s; want alpha/%d handed on (nothing skipped)", describe(recs), alphaSeq)
	}
	if recs, ok = wait(15*time.Second, "alpha's second caught_up", func(rs []collectedRecord) bool {
		return fmt.Sprint(caughtUpSeqs(rs, "alpha")) == "[2 4]"
	}); !ok {
		t.Fatalf("alpha's caught_up lines %v, want [2 4] (one per join)", caughtUpSeqs(recs, "alpha"))
	}
	alphaSeqs = alphaSeqs[:0]
	for _, c := range snapshot() {
		if !c.caughtUp && !c.joined && !c.left && c.project == "alpha" {
			alphaSeqs = append(alphaSeqs, c.record.Seq)
		}
	}
	if fmt.Sprint(alphaSeqs) != "[1 2 3 4]" {
		t.Fatalf("alpha's records across the rejoin %v, want [1 2 3 4] (none printed twice)", alphaSeqs)
	}
	// The rejoin's joined line (seq = alpha's last printed 3) follows its left line and precedes the
	// replayed record and the new caught_up line; nothing of alpha stands between left and that joined.
	if got := joinedSeqs(snapshot(), "alpha"); fmt.Sprint(got) != "[0 3]" {
		t.Fatalf("alpha's joined lines %v, want [0 3] (its named cursor, then its last printed at the rejoin)", got)
	}
	rejoinedAt := indexOf(snapshot(), 1, func(c collectedRecord) bool { return c.joined && c.project == "alpha" })
	replayedAt := indexOf(snapshot(), 0, func(c collectedRecord) bool {
		return !c.caughtUp && !c.joined && !c.left && c.project == "alpha" && c.record.Seq == alphaSeq
	})
	reUpAt := indexOf(snapshot(), 1, func(c collectedRecord) bool { return c.caughtUp && c.project == "alpha" })
	if !(leftAt < rejoinedAt && rejoinedAt < replayedAt && replayedAt < reUpAt) {
		t.Fatalf("alpha across the rejoin: left at %d, joined at %d, replayed record at %d, caught_up at %d; want that order (%s)",
			leftAt, rejoinedAt, replayedAt, reUpAt, describe(snapshot()))
	}
	for _, c := range snapshot()[leftAt+1 : rejoinedAt] {
		if c.project == "alpha" {
			t.Fatalf("alpha handed on a line between its left and its next joined (%s)", describe(snapshot()))
		}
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
	// The feed's own end prints no left line: alpha's one departure left stands, gamma never left.
	if got := leftSeqs(snapshot(), "alpha"); fmt.Sprint(got) != "[3]" {
		t.Errorf("alpha's left lines after the feed ended %v, want [3] (none at the feed's own end)", got)
	}
	if got := leftSeqs(snapshot(), "gamma"); len(got) != 0 {
		t.Errorf("gamma's left lines %v, want none (it never left the list)", got)
	}
}

// projectCursor's rows: at the start a named project takes its list seq, an unnamed one its end, end takes
// the end and no --after starts at 0; a join that is not at the start takes its end whatever the list says,
// except a rejoin after this feed printed a record for the name, which resumes after that seq.
func TestProjectCursor(t *testing.T) {
	t.Parallel()
	listed := eventsOptions{all: true, hasAfter: true, cursors: map[string]int64{"alpha": 3}}
	for _, c := range []struct {
		name      string
		opts      eventsOptions
		project   string
		initial   bool
		last      int64
		printed   bool
		wantAfter int64
		wantAtEnd bool
	}{
		{"initial named", listed, "alpha", true, 0, false, 3, false},
		{"initial named, printed ignored", listed, "alpha", true, 5, true, 3, false},
		{"initial unnamed in a list", listed, "beta", true, 0, false, 0, true},
		{"initial end", eventsOptions{all: true, afterEnd: true, hasAfter: true}, "alpha", true, 0, false, 0, true},
		{"initial no after", eventsOptions{all: true}, "alpha", true, 0, false, 0, false},
		{"late join named takes its end", listed, "alpha", false, 0, false, 0, true},
		{"late join unnamed takes its end", listed, "beta", false, 0, false, 0, true},
		{"rejoin resumes after the last printed", listed, "alpha", false, 5, true, 5, false},
		{"rejoin that printed none takes its end", listed, "alpha", false, 0, false, 0, true},
	} {
		after, atEnd := projectCursor(c.opts, c.project, c.initial, c.last, c.printed)
		if after != c.wantAfter || atEnd != c.wantAtEnd {
			t.Errorf("%s: projectCursor = %d, %v; want %d, %v", c.name, after, atEnd, c.wantAfter, c.wantAtEnd)
		}
	}
}

// TestEventsAllCaughtUp is --all without follow over serve-down stores: a project's joined line at its
// starting cursor, its records after that cursor, then its caught_up line at the last seq printed; a
// project the list does not name prints no records and its joined and caught_up lines at its end; a project
// whose store is unreadable prints neither and the command exits 1 while the healthy projects' lines still
// come; no project prints a left line. The lines are the text consumer's (each project filtered, in its own
// order): a joined line reads "+<seq>", a caught_up line "!<seq>".
func TestEventsAllCaughtUp(t *testing.T) {
	alpha := testkit.NewDir(t)
	for i := 1; i <= 6; i++ {
		if seq := appendFeedRecord(t, alpha.Root, fmt.Sprintf("T-A%d", i)); seq != int64(i) {
			t.Fatalf("precondition: alpha's record %d has seq %d", i, seq)
		}
	}
	beta := testkit.NewDir(t)
	for i := 1; i <= 2; i++ {
		if seq := appendFeedRecord(t, beta.Root, fmt.Sprintf("T-B%d", i)); seq != int64(i) {
			t.Fatalf("precondition: beta's record %d has seq %d", i, seq)
		}
	}
	gamma := testkit.NewDir(t)
	stateDir := filepath.Join(gamma.Root, ".obor", "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "obor.db"), []byte("not a database\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var collected []collectedRecord
	emit := func(name string, r wire.FeedRecord) error {
		mu.Lock()
		collected = append(collected, collectedRecord{project: name, record: r})
		mu.Unlock()
		return nil
	}
	caughtUp := func(name string, seq int64) error {
		r := wire.FeedRecord{}
		r.Seq, r.Kind, r.Step = seq, "feed", "caught_up"
		mu.Lock()
		collected = append(collected, collectedRecord{project: name, record: r, caughtUp: true})
		mu.Unlock()
		return nil
	}
	joinedCb := func(name string, seq int64) error {
		r := wire.FeedRecord{}
		r.Seq, r.Kind, r.Step = seq, "feed", "joined"
		mu.Lock()
		collected = append(collected, collectedRecord{project: name, record: r, joined: true})
		mu.Unlock()
		return nil
	}
	leftCb := func(name string, seq int64) error {
		r := wire.FeedRecord{}
		r.Seq, r.Kind, r.Step = seq, "feed", "left"
		mu.Lock()
		collected = append(collected, collectedRecord{project: name, record: r, left: true})
		mu.Unlock()
		return nil
	}
	list := func() []project.Project {
		return []project.Project{
			{Name: "alpha", Root: alpha.Root},
			{Name: "beta", Root: beta.Root},
			{Name: "gamma", Root: gamma.Root},
		}
	}
	opts := eventsOptions{all: true, hasAfter: true, cursors: map[string]int64{"alpha": 3}}
	if rc := eventsAll(context.Background(), opts, list, time.Second, emit, joinedCb, caughtUp, leftCb); rc != 1 {
		t.Fatalf("eventsAll without follow with gamma unreadable: exit %d, want 1", rc)
	}
	linesOf := func(name string) []string {
		mu.Lock()
		defer mu.Unlock()
		var out []string
		for _, c := range collected {
			if c.project != name {
				continue
			}
			s := fmt.Sprint(c.record.Seq)
			switch {
			case c.joined:
				s = "+" + s
			case c.caughtUp:
				s = "!" + s
			case c.left:
				s = "-" + s
			}
			out = append(out, s)
		}
		return out
	}
	if got := fmt.Sprint(linesOf("alpha")); got != "[+3 4 5 6 !6]" {
		t.Errorf("alpha's lines %s, want [+3 4 5 6 !6] (joined at its named cursor 3, records 4..6, then caught_up at 6)", got)
	}
	if got := fmt.Sprint(linesOf("beta")); got != "[+2 !2]" {
		t.Errorf("beta's lines %s, want [+2 !2] (unnamed: no records, joined and caught_up at its end)", got)
	}
	if got := fmt.Sprint(linesOf("gamma")); got != "[]" {
		t.Errorf("gamma's lines %s, want none (its store is unreadable)", got)
	}
}
