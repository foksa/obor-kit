package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// an agent's current session is its newest by start (of two at one second, the later recorded); none: ok
// false; no database: no sessions.
func TestCurrentSession(t *testing.T) {
	ss := []Session{{Agent: "a", ID: "1", Started: 10}, {Agent: "b", ID: "2", Started: 30}, {Agent: "a", ID: "3", Started: 20},
		{Agent: "a", ID: "4", Started: 5}, {Agent: "b", ID: "5", Started: 30}}
	if s, ok := FoldSessions(ss).Current("a"); !ok || s.ID != "3" {
		t.Errorf("a: %+v %v, want 3 (the newest, not the last recorded)", s, ok)
	}
	if s, _ := FoldSessions(ss).Current("b"); s.ID != "5" {
		t.Errorf("b: %+v, want 5 (a tie: the later)", s)
	}
	if _, ok := FoldSessions(ss).Current("c"); ok {
		t.Error("c: none")
	}
	if ss, err := ReadSessionsAt(t.TempDir()); err != nil || len(ss) != 0 {
		t.Errorf("no database: %v %v", ss, err)
	}
}

// Owned keeps a fact only when the fold admits it: a repeat of (agent, id) and an id that is another
// agent's current session are dropped; an id its holder has moved on from is free again.
func TestOwnedSessions(t *testing.T) {
	ss := []Session{{Agent: "a", ID: "x", Started: 10}, {Agent: "b", ID: "x", Started: 20}, {Agent: "a", ID: "x", Started: 30},
		{Agent: "a", ID: "y", Started: 40}, {Agent: "b", ID: "x", Started: 50}, {Agent: "", ID: "z"}}
	var got []string
	for _, s := range Owned(ss) {
		got = append(got, s.Agent+":"+s.ID)
	}
	if want := "a:x a:y b:x"; strings.Join(got, " ") != want {
		t.Errorf("owned %q, want %q", strings.Join(got, " "), want)
	}
	if h := FoldSessions(ss[:1]).Holder("b", "x"); h != "a" {
		t.Errorf("holder of x %q, want a", h)
	}
}

// the confirmation of the id a launch recorded before its start — the same (agent, id), now with the
// transcript the session reports — is that record, not a second one; a repeat that names no new transcript records
// nothing.
func TestOwnedConfirmation(t *testing.T) {
	ss := []Session{{Agent: "a", ID: "x", Started: 10}, {Agent: "a", ID: "x", Transcript: "/t/x.jsonl", Started: 20}}
	got := Owned(ss)
	if len(got) != 1 || got[0].ID != "x" || got[0].Transcript != "/t/x.jsonl" || got[0].Started != 20 {
		t.Fatalf("owned %+v, want x with the confirmation's transcript and start", got)
	}
	f := FoldSessions(got)
	if f.Add(Session{Agent: "a", ID: "x", Started: 30}) {
		t.Error("a later repeat with no transcript is admitted")
	}
	if f.Add(Session{Agent: "a", ID: "x", Transcript: "/t/x.jsonl", Started: 30}) {
		t.Error("a repeat of the confirmed record is admitted")
	}
}

// a confirmed session's later start with another transcript (a resumed session in a new file) moves its record's
// transcript: the fold ends on the new path, live and on a replay of the stored log (CurrentAt, TranscriptAt,
// ReadSessionsAt); its place, start and the agent's current session stay; a later report with no path keeps it;
// another agent's report of the id changes nothing.
func TestSessionTranscriptMoves(t *testing.T) {
	t.Parallel()
	a1 := Session{Agent: "a", ID: "x", Transcript: "/t/A.jsonl", Pane: "w1:p1", Started: 10}
	y := Session{Agent: "a", ID: "y", Transcript: "/t/y.jsonl", Started: 20}
	b2 := Session{Agent: "a", ID: "x", Transcript: "/t/B.jsonl", Pane: "w1:p9", Started: 30}
	f := FoldSessions([]Session{a1})
	if s, ok := f.SessionOf("a", "x"); !ok || s.Transcript != "/t/A.jsonl" {
		t.Fatalf("precondition: x's record %+v %v, want transcript A", s, ok)
	}
	if !f.Add(b2) {
		t.Fatal("start(x, B) after start(x, A) is not admitted")
	}
	if got := f.All(); len(got) != 1 || got[0].Transcript != "/t/B.jsonl" || got[0].Started != 10 || got[0].Pane != "w1:p1" {
		t.Errorf("records %+v, want x alone with B, its start and pane as recorded", got)
	}
	if s, ok := f.Current("a"); !ok || s.ID != "x" || s.Transcript != "/t/B.jsonl" {
		t.Errorf("a's current %+v %v, want x at B", s, ok)
	}
	if f.Add(Session{Agent: "a", ID: "x", Started: 40}) {
		t.Error("a report with no path is admitted")
	}
	if s, ok := f.SessionOf("a", "x"); !ok || s.Transcript != "/t/B.jsonl" {
		t.Errorf("a report with no path: record %+v %v, want B kept", s, ok)
	}
	if f.Add(b2) {
		t.Error("a repeat of B is admitted")
	}

	t.Run("the current session stays", func(t *testing.T) {
		t.Parallel()
		f := FoldSessions([]Session{a1, y})
		if s, _ := f.Current("a"); s.ID != "y" {
			t.Fatalf("precondition: a's current %q, want y", s.ID)
		}
		if !f.Add(b2) {
			t.Fatal("start(x, B) is not admitted")
		}
		if s, _ := f.Current("a"); s.ID != "y" {
			t.Errorf("a's current %q after x's later start, want y (a path report does not reorder)", s.ID)
		}
		if s, ok := f.SessionOf("a", "x"); !ok || s.Transcript != "/t/B.jsonl" {
			t.Errorf("x's record %+v %v, want B", s, ok)
		}
		if got := Owned([]Session{a1, y, b2}); len(got) != 2 || got[0].ID != "x" || got[0].Transcript != "/t/B.jsonl" {
			t.Errorf("owned %+v, want x (at B) then y", got)
		}
	})

	t.Run("another agent's report changes nothing", func(t *testing.T) {
		t.Parallel()
		f := FoldSessions([]Session{a1})
		if f.Add(Session{Agent: "b", ID: "x", Transcript: "/t/B.jsonl", Started: 30}) {
			t.Error("b's report of a's current session x is admitted")
		}
		if s, ok := f.SessionOf("a", "x"); !ok || s.Transcript != "/t/A.jsonl" {
			t.Errorf("a's record of x %+v %v after b's report, want A", s, ok)
		}
		if s, _ := f.Current("a"); s.Transcript != "/t/A.jsonl" {
			t.Errorf("a's current %+v, want x at A", s)
		}
	})

	t.Run("a replay of the stored log ends on the latest path", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Dir(File(root)), 0o755); err != nil {
			t.Fatal(err)
		}
		db, err := OpenRW(File(root))
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		putSessions(t, db, []Session{a1, b2, {Agent: "a", ID: "x", Started: 40},
			{Agent: "b", ID: "x", Transcript: "/t/C.jsonl", Started: 50}}, []time.Time{at, at, at, at})
		db.Close()
		if s, ok := CurrentAt(root, "a"); !ok || s.ID != "x" || s.Transcript != "/t/B.jsonl" {
			t.Errorf("CurrentAt(a) %+v %v, want x at B", s, ok)
		}
		if got := TranscriptAt(root, "x"); got != "/t/B.jsonl" {
			t.Errorf("TranscriptAt(x) %q, want B", got)
		}
		if ss, err := ReadSessionsAt(root); err != nil || len(ss) != 1 || ss[0].Transcript != "/t/B.jsonl" {
			t.Errorf("ReadSessionsAt %+v (%v), want x alone at B", ss, err)
		}
		if _, ok := CurrentAt(root, "b"); ok {
			t.Error("b has a session: its report of a's x was admitted")
		}
	})
}

// a session's scratch path follows its transcript's terms: a launch record has none, the confirmation fills it in,
// a later report with another path moves it, one that names none keeps it, and a record without the field reads as
// none; the folded value replays and folds like the scan.
func TestSessionScratchPath(t *testing.T) {
	t.Parallel()
	launch := Session{Agent: "a", ID: "x", Pane: "w1:p1", Started: 10}
	conf := Session{Agent: "a", ID: "x", Transcript: "/t/A.jsonl", Scratch: "/tmp/claude-501/s/1/scratchpad",
		Pane: "w1:p1", Started: 20}
	f := FoldSessions([]Session{launch})
	if s, ok := f.SessionOf("a", "x"); !ok || s.Scratch != "" {
		t.Fatalf("precondition: launch record %+v %v, want no scratch", s, ok)
	}
	if !f.Add(conf) {
		t.Fatal("the hook's confirmation is not admitted")
	}
	if s, _ := f.SessionOf("a", "x"); s.Transcript != "/t/A.jsonl" || s.Scratch != conf.Scratch || s.Started != 20 {
		t.Errorf("after confirmation %+v, want transcript and scratch filled in", s)
	}
	move := Session{Agent: "a", ID: "x", Transcript: "/t/A.jsonl", Scratch: "/tmp/claude-501/s/2/scratchpad", Started: 30}
	if !f.Add(move) {
		t.Fatal("a later report with another scratch path is not admitted")
	}
	if s, _ := f.SessionOf("a", "x"); s.Transcript != "/t/A.jsonl" || s.Scratch != move.Scratch || s.Pane != "w1:p1" || s.Started != 20 {
		t.Errorf("after moving scratch %+v, want new path and old place and start", s)
	}
	if f.Add(Session{Agent: "a", ID: "x", Transcript: "/t/A.jsonl", Started: 40}) {
		t.Error("a report naming no scratch path was admitted")
	}
	if s, _ := f.SessionOf("a", "x"); s.Scratch != move.Scratch {
		t.Errorf("an empty scratch path replaced %q", s.Scratch)
	}
	if !f.Add(Session{Agent: "a", ID: "x", Transcript: "/t/B.jsonl", Started: 50}) {
		t.Fatal("a new transcript without a scratch path is not admitted")
	}
	if s, ok := f.SessionOf("a", "x"); !ok || s.Transcript != "/t/B.jsonl" || s.Scratch != move.Scratch {
		t.Errorf("a new transcript without a scratch path moved %+v %v, want the transcript alone", s, ok)
	}
	if f.Add(Session{Agent: "b", ID: "x", Scratch: "/tmp/claude-501/s/3/scratchpad", Started: 60}) {
		t.Error("another agent's report of a's current session was admitted")
	}
	// An old record without the field reads as no scratch.
	if s, ok := FoldSessions([]Session{{Agent: "a", ID: "x", Transcript: "/t/A.jsonl", Started: 10}}).SessionOf("a", "x"); !ok || s.Scratch != "" {
		t.Errorf("old record reads %+v %v, want no scratch", s, ok)
	}
	// The store's readers replay the move.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(File(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := OpenRW(File(root))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	putSessions(t, db, []Session{conf, move, {Agent: "a", ID: "x", Started: 60}}, []time.Time{at, at, at})
	db.Close()
	if s, ok := CurrentAt(root, "a"); !ok || s.ID != "x" || s.Scratch != move.Scratch {
		t.Errorf("CurrentAt(a) %+v %v, want x at %s", s, ok, move.Scratch)
	}
}

// the scratch path's fold matches the scan on every log of three over agents × ids × transcripts × scratch paths.
func TestSessionScratchMatchesTheScan(t *testing.T) {
	t.Parallel()
	var kinds []Session
	for _, agent := range []string{"a", "b"} {
		for _, id := range []string{"x", "y"} {
			for _, transcript := range []string{"", "/t"} {
				for _, scratch := range []string{"", "/s"} {
					kinds = append(kinds, Session{Agent: agent, ID: id, Started: 10, Transcript: transcript, Scratch: scratch})
				}
			}
		}
	}
	var log []Session
	var walk func(n int)
	walk = func(n int) {
		if n == 0 {
			got, want := Owned(log), ownedSlow(log)
			if !slices.Equal(got, want) {
				t.Fatalf("Owned(%+v) = %+v, want %+v", log, got, want)
			}
			return
		}
		for _, s := range kinds {
			log = append(log, s)
			walk(n - 1)
			log = log[:len(log)-1]
		}
	}
	walk(3)
}

// the fold keeps every rule of the scans it replaces, one case each: the timestamp tie (of two at one second,
// the later), the earlier owner's precedence (an id another agent's current session holds is refused, and free again
// once it moved on), the confirmation, and an older record kept without ever being its agent's current session.
func TestOwnedRules(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		log     []Session
		want    string            // the owned records, "agent:id …", in log order
		current map[string]string // agent → its current session's id, as the fold keeps it
	}{
		{
			name:    "the later of two at one second is current, and holds its id",
			log:     []Session{{Agent: "a", ID: "x", Started: 10}, {Agent: "a", ID: "y", Started: 10}, {Agent: "b", ID: "y", Started: 20}},
			want:    "a:x a:y",
			current: map[string]string{"a": "y"},
		},
		{
			name:    "the earlier owner keeps an id a later agent reports",
			log:     []Session{{Agent: "a", ID: "x", Started: 10}, {Agent: "b", ID: "x", Started: 20}},
			want:    "a:x",
			current: map[string]string{"a": "x"},
		},
		{
			name: "an id its holder moved on from is free again",
			log: []Session{{Agent: "a", ID: "x", Started: 10}, {Agent: "b", ID: "x", Started: 20},
				{Agent: "a", ID: "y", Started: 30}, {Agent: "b", ID: "x", Started: 40}},
			want:    "a:x a:y b:x",
			current: map[string]string{"a": "y", "b": "x"},
		},
		{
			name: "an older record is kept but is no one's current session",
			log: []Session{{Agent: "a", ID: "x", Started: 30}, {Agent: "a", ID: "y", Started: 10},
				{Agent: "b", ID: "y", Started: 20}},
			want:    "a:x a:y b:y",
			current: map[string]string{"a": "x", "b": "y"},
		},
		{
			name: "the confirmation takes its record's place",
			log: []Session{{Agent: "a", ID: "x", Started: 10}, {Agent: "a", ID: "y", Started: 20},
				{Agent: "a", ID: "x", Transcript: "/t/x", Started: 15}},
			want:    "a:x a:y",
			current: map[string]string{"a": "y"},
		},
		{
			// A stored log's own history: the confirmation starts earlier than the record it replaces, so the agent's
			// current session is its newest again — the id another agent took since stays that agent's too, as the scan
			// this replaces leaves it (the rule decides joins, not the history).
			name: "a confirmation that starts earlier hands the current session back",
			log: []Session{{Agent: "a", ID: "x", Started: 10}, {Agent: "a", ID: "y", Started: 20},
				{Agent: "b", ID: "x", Started: 30}, {Agent: "a", ID: "y", Transcript: "/t/y", Started: 5}},
			want:    "a:x a:y b:x",
			current: map[string]string{"a": "x", "b": "x"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := Owned(c.log)
			var ids []string
			for _, s := range got {
				ids = append(ids, s.Agent+":"+s.ID)
			}
			if joined := strings.Join(ids, " "); joined != c.want {
				t.Errorf("owned %q, want %q", joined, c.want)
			}
			var f SessionFold
			for _, s := range c.log {
				f.Add(s)
			}
			for agent, id := range c.current {
				if s, ok := f.Current(agent); !ok || s.ID != id {
					t.Errorf("%s's current session %+v %v, want %q", agent, s, ok, id)
				}
				if s, ok := currentSlow(got, agent); !ok || s.ID != id {
					t.Errorf("Current(%s) %+v %v, want %q", agent, s, ok, id)
				}
			}
		})
	}
}

// admitsSlow is admission applied as a scan of the records so far: a scan of the records, and one per agent of
// them for the holder (Current's rule, scanned).
func admitsSlow(ss []Session, s Session) bool {
	if s.Agent == "" || s.ID == "" {
		return false
	}
	for _, r := range ss {
		if r.Agent == s.Agent && r.ID == s.ID &&
			(s.Transcript == "" || s.Transcript == r.Transcript) && (s.Scratch == "" || s.Scratch == r.Scratch) {
			return false
		}
	}
	seen := map[string]bool{s.Agent: true}
	for _, r := range ss {
		if seen[r.Agent] {
			continue
		}
		seen[r.Agent] = true
		if cur, _ := currentSlow(ss, r.Agent); cur.ID == s.ID {
			return false
		}
	}
	return true
}

// currentSlow is Current's rule as a scan of ss.
func currentSlow(ss []Session, agent string) (Session, bool) {
	var cur Session
	ok := false
	for _, s := range ss {
		if s.Agent == agent && (!ok || s.Started >= cur.Started) {
			cur, ok = s, true
		}
	}
	return cur, ok
}

// ownedSlow is the record-by-record reference over admitsSlow: TestOwnedMatchesTheScan
// holds the fold to it.
func ownedSlow(ss []Session) []Session {
	var out []Session
	for _, s := range ss {
		if !admitsSlow(out, s) {
			continue
		}
		placed := false
		for i := range out {
			if out[i].Agent == s.Agent && out[i].ID == s.ID {
				if out[i].Transcript == "" && s.Transcript != "" { // a confirmation replaces the record
					if s.Scratch == "" {
						s.Scratch = out[i].Scratch
					}
					out[i] = s
				} else { // a confirmed session's new transcript or scratch: the record's paths alone
					if s.Transcript != "" {
						out[i].Transcript = s.Transcript
					}
					if s.Scratch != "" {
						out[i].Scratch = s.Scratch
					}
				}
				placed = true
				break
			}
		}
		if !placed {
			out = append(out, s)
		}
	}
	return out
}

// the fold's one pass is the scans it replaces, on every log of four records over a small alphabet (agent ×
// session × start × transcript: 24 kinds of record): the same owned records in the same order, and the current
// session it keeps each agent's newest by Current's rule. One Add held to its scan on every log of three, the size
// a per-call fold can afford.
func TestOwnedMatchesTheScan(t *testing.T) {
	t.Parallel()
	var kinds []Session
	for _, agent := range []string{"a", "b"} {
		for _, id := range []string{"x", "y"} {
			for _, started := range []int64{10, 20} {
				for _, transcript := range []string{"", "/t", "/u"} {
					kinds = append(kinds, Session{Agent: agent, ID: id, Started: started, Transcript: transcript})
				}
			}
		}
	}
	var log []Session
	var walk func(n int, check func() error)
	walk = func(n int, check func() error) {
		if n == 0 {
			if err := check(); err != nil {
				t.Fatal(err)
			}
			return
		}
		for _, s := range kinds {
			log = append(log, s)
			walk(n-1, check)
			log = log[:len(log)-1]
		}
	}
	walk(4, func() error {
		got, want := Owned(log), ownedSlow(log)
		if !slices.Equal(got, want) {
			return fmt.Errorf("Owned(%+v) = %+v, want %+v", log, got, want)
		}
		var f SessionFold
		for _, s := range log {
			f.Add(s)
		}
		for _, agent := range []string{"a", "b"} {
			cur, ok := f.Current(agent)
			if want, wantOK := currentSlow(got, agent); ok != wantOK || cur != want {
				return fmt.Errorf("current(%s) of %+v = %+v %v, want %+v %v", agent, log, cur, ok, want, wantOK)
			}
		}
		return nil
	})
	walk(3, func() error {
		want := ownedSlow(log)
		for _, s := range kinds {
			f := FoldSessions(want)
			if got, wantAdmits := f.Add(s), admitsSlow(want, s); got != wantAdmits {
				return fmt.Errorf("log %+v: the fold admits %+v of %+v = %v, want %v", log, s, want, got, wantAdmits)
			}
		}
		return nil
	})
}

// a log folds in one pass — the index Add builds is the one the fold keeps, so the work per fact does not grow
// with the log. The quadratic build this replaces rebuilt the whole index for every fact: allocations per fact were the
// log's length (2,046 at 2,000 facts; 5,060 at 5,000), against a handful here. A bound on allocations, not wall clock.
func TestFoldKeepsItsIndex(t *testing.T) {
	const n = 2000
	ss := make([]Session, n)
	for i := range ss {
		ss[i] = Session{Agent: fmt.Sprintf("a%d", i%16), ID: fmt.Sprintf("s%d", i), Started: int64(i)}
	}
	allocs := testing.AllocsPerRun(5, func() {
		var f SessionFold
		for _, s := range ss {
			f.Add(s)
		}
	})
	if per := allocs / n; per > 20 {
		t.Errorf("folding %d facts allocated %.1f objects per fact, want under 20: the index is not built once", n, per)
	} else {
		t.Logf("folding %d facts: %.1f objects per fact", n, per)
	}
}

// putSessions writes ss as session facts, seq 1… in order, the i-th at ts[i] (for the prune tests).
func putSessions(t *testing.T, db *sql.DB, ss []Session, ts []time.Time) {
	t.Helper()
	for i, s := range ss {
		b, _ := json.Marshal(s)
		if _, err := db.Exec("INSERT INTO events (seq, ts, task, attempt, step, kind, class, data) VALUES (?, ?, ?, 0, ?, 'fact', '', ?)",
			i+1, ts[i].UTC().Format(time.RFC3339), SessionTask, StepSession, string(b)); err != nil {
			t.Fatal(err)
		}
	}
}

// sessionSeqs is the seqs of db's session facts, in order.
func sessionSeqs(t *testing.T, db *sql.DB) []int64 {
	t.Helper()
	rows, err := db.Query("SELECT seq FROM events WHERE task = ? ORDER BY seq", SessionTask)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var seq int64
		if err := rows.Scan(&seq); err != nil {
			t.Fatal(err)
		}
		out = append(out, seq)
	}
	return out
}

// the prune deletes an old session id no agent's current session is, all its records; a current session
// keeps its start and its confirmation however old; a session written since the cutoff stays, and so does an old one
// at the horizon (the table's newest row). A second prune deletes nothing.
func TestPruneSessions(t *testing.T) {
	t.Parallel()
	db, err := OpenRW(newPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cutoff := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	old, recent := cutoff.Add(-24*time.Hour), cutoff.Add(24*time.Hour)
	putSessions(t, db, []Session{
		{Agent: "a", ID: "s1", Started: 10},
		{Agent: "a", ID: "s2", Started: 20},
		{Agent: "a", ID: "s2", Transcript: "/t/s2.jsonl", Started: 20},
		{Agent: "b", ID: "s3", Started: 30},
		{Agent: "c", ID: "s5", Started: 50},
		{Agent: "c", ID: "s4", Started: 40}, // not c's current, old, but the table's newest row
	}, []time.Time{old, old, old, recent, old, old})
	n, err := PruneSessions(db, cutoff, 6)
	if err != nil || n != 1 {
		t.Fatalf("PruneSessions = %d, %v; want s1's record", n, err)
	}
	if got := sessionSeqs(t, db); !slices.Equal(got, []int64{2, 3, 4, 5, 6}) {
		t.Errorf("session facts kept %v, want a's current s2 (both), b's s3, c's s5 and s4 (at the horizon)", got)
	}
	if _, err := db.Exec("INSERT INTO events (seq, ts, task, attempt, step, kind, class) VALUES (7, ?, 'T-1', 1, 'x', 'fact', '')",
		recent.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if n, err := PruneSessions(db, cutoff, 7); err != nil || n != 1 {
		t.Errorf("with a newer row PruneSessions = %d, %v; want s4's record", n, err)
	}
	if n, err := PruneSessions(db, cutoff, 7); err != nil || n != 0 {
		t.Errorf("a second prune = %d, %v; want nothing", n, err)
	}
}

// when the sessions left would fold differently (a's old session y, gone, was its current one when b's w was
// admitted; without it a's w holds w again and b's would be refused), nothing is deleted and that is the error.
func TestPruneSessionsKeepsTheFold(t *testing.T) {
	t.Parallel()
	db, err := OpenRW(newPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cutoff := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	old, recent := cutoff.Add(-24*time.Hour), cutoff.Add(24*time.Hour)
	ss := []Session{{Agent: "a", ID: "w", Started: 100}, {Agent: "a", ID: "y", Started: 200}, {Agent: "b", ID: "w", Started: 250},
		{Agent: "a", ID: "z", Started: 300}}
	putSessions(t, db, ss, []time.Time{old, old, recent, recent})
	if got := Owned(ss); len(got) != 4 {
		t.Fatalf("precondition: owned %+v, want all four", got)
	}
	n, err := PruneSessions(db, cutoff, 10)
	if err == nil || n != 0 || !strings.Contains(err.Error(), "would fold differently") {
		t.Errorf("PruneSessions = %d, %v; want refused", n, err)
	}
	if got := sessionSeqs(t, db); len(got) != 4 {
		t.Errorf("session facts %v, want all four kept", got)
	}
}

// a session obor deleted is skipped by every reader from its delete's intent on: its agent has no current session
// (never the older one), its transcript is none, Live leaves it out while All keeps the history, a later record of
// it does not bring it back, and a newer session of the agent is current again; a replay of the stored log reads the
// same (CurrentAt, DeletedAt, ReadSessionsAt, SessionAt, TranscriptAt, SessionDeletedAt).
func TestDeletedSessionSkipped(t *testing.T) {
	t.Parallel()
	old := Session{Agent: "a", Kind: "claude", ID: "x", Transcript: "/t/x.jsonl", Started: 10}
	cur := Session{Agent: "a", Kind: "claude", ID: "y", Transcript: "/t/y.jsonl", Started: 20}
	f := FoldSessions([]Session{old, cur})
	if s, ok := f.Current("a"); !ok || s.ID != "y" {
		t.Fatalf("precondition: a's current %+v %v, want y", s, ok)
	}
	f.Delete("a", "y")
	if s, ok := f.Current("a"); ok {
		t.Errorf("a's current %+v after y's delete, want none (not the older x)", s)
	}
	if s, ok := f.Newest("a"); !ok || s.ID != "y" || !f.Deleted("a", "y") {
		t.Errorf("Newest %+v %v, want the deleted y", s, ok)
	}
	if s, ok := f.SessionOf("a", "y"); ok || s.Transcript != "" {
		t.Errorf("y's record %+v %v, want none", s, ok)
	}
	if live := f.Live(); len(live) != 1 || live[0].ID != "x" {
		t.Errorf("Live %+v, want x alone", live)
	}
	if len(f.All()) != 2 {
		t.Errorf("All %+v, want both records (the history)", f.All())
	}
	f.Add(Session{Agent: "a", Kind: "claude", ID: "y", Transcript: "/t/y2.jsonl", Started: 30})
	if _, ok := f.Current("a"); ok || !f.Deleted("a", "y") {
		t.Error("a later record of the deleted y brought it back")
	}
	f.Add(Session{Agent: "a", Kind: "claude", ID: "z", Started: 40})
	if s, ok := f.Current("a"); !ok || s.ID != "z" {
		t.Errorf("a's current %+v after a newer session, want z", s)
	}

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(File(root)), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := OpenRW(File(root))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	putSessions(t, db, []Session{old, cur}, []time.Time{at, at})
	b, _ := json.Marshal(cur)
	if _, err := db.Exec("INSERT INTO events (seq, ts, task, attempt, step, kind, class, data) VALUES (3, ?, ?, 0, ?, 'intent', 'D', ?)",
		at.UTC().Format(time.RFC3339), SessionTask, DeleteStep("a", "y"), string(b)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if s, ok := CurrentAt(root, "a"); ok {
		t.Errorf("CurrentAt(a) %+v, want none", s)
	}
	if s, ok := DeletedAt(root, "a"); !ok || s.ID != "y" {
		t.Errorf("DeletedAt(a) %+v %v, want y", s, ok)
	}
	if ss, err := ReadSessionsAt(root); err != nil || len(ss) != 1 || ss[0].ID != "x" {
		t.Errorf("ReadSessionsAt %+v (%v), want x alone", ss, err)
	}
	if fold, err := FoldSessionsAt(root); err != nil || len(fold.All()) != 2 || len(fold.Live()) != 1 || fold.Live()[0].ID != "x" {
		t.Errorf("FoldSessionsAt All %+v Live %+v (%v), want both records with x alone live", fold.All(), fold.Live(), err)
	}
	if s, ok := SessionAt(root, "y"); ok {
		t.Errorf("SessionAt(y) %+v, want none", s)
	}
	if got := TranscriptAt(root, "y"); got != "" {
		t.Errorf("TranscriptAt(y) %q, want none", got)
	}
	if !SessionDeletedAt(root, "y") || SessionDeletedAt(root, "x") {
		t.Error("SessionDeletedAt: want y deleted, x not")
	}
	if _, ok := DeletedAt(root, "b"); ok {
		t.Error("DeletedAt(b): an agent with no session has a deleted one")
	}
}

// the prune takes a deleted session's delete records (its intent and result) with its facts; a delete with no result
// yet keeps its intent (the next pass runs it), and a deleted session the prune keeps keeps its records.
func TestPruneSessionsTakesTheirDeletes(t *testing.T) {
	t.Parallel()
	db, err := OpenRW(newPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cutoff := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	old := cutoff.Add(-24 * time.Hour)
	putSessions(t, db, []Session{
		{Agent: "a", ID: "s1", Started: 10}, // deleted, its result in: pruned with its delete
		{Agent: "a", ID: "s2", Started: 20}, // deleted, no result yet: its intent stays
		{Agent: "a", ID: "s3", Started: 30}, // a's current, deleted: kept with its delete
	}, []time.Time{old, old, old})
	put := func(seq int, step, kind string) {
		t.Helper()
		if _, err := db.Exec("INSERT INTO events (seq, ts, task, attempt, step, kind, class, data) VALUES (?, ?, ?, 0, ?, ?, 'D', '{}')",
			seq, old.UTC().Format(time.RFC3339), SessionTask, step, kind); err != nil {
			t.Fatal(err)
		}
	}
	put(4, DeleteStep("a", "s1"), "intent")
	put(5, DeleteStep("a", "s1"), "result")
	put(6, DeleteStep("a", "s2"), "intent")
	put(7, DeleteStep("a", "s3"), "intent")
	put(8, DeleteStep("a", "s3"), "result")
	if _, err := db.Exec("INSERT INTO events (seq, ts, task, attempt, step, kind, class) VALUES (9, ?, 'T-1', 1, 'x', 'fact', '')",
		old.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	n, err := PruneSessions(db, cutoff, 9)
	if err != nil || n != 4 {
		t.Fatalf("PruneSessions = %d, %v; want s1's fact and delete records, s2's fact", n, err)
	}
	if got := sessionSeqs(t, db); !slices.Equal(got, []int64{3, 6, 7, 8}) {
		t.Errorf("session rows kept %v, want s3's fact and delete, s2's pending intent", got)
	}
}

// Owned is ss, session facts in log order, as recorded: each that the rule admits given the ones before it, a
// confirmation of an earlier record (same agent and id, now with the transcript) in that record's place and a later
// report of its transcript moving it there, so an agent's sessions stay one per id. One fold over ss (the rule's rescans are a lookup in each of the fold's
// maps).
func Owned(ss []Session) []Session { return FoldSessions(ss).All() }
