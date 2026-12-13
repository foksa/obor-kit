package app

import (
	"fmt"
	"testing"
	"time"

	"obor/internal/osnotify"
)

// TestQuietMember is the morning summary's membership table: a candidate still in force, its kind
// on, the project not muted, no message task, a dialog still observed, and its due time (its wait's
// start plus its delay) inside [start, end) — at the start in, at the end out. Idle is never listed.
func TestQuietMember(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 13, 22, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	base := quietItem{kind: osnotify.KindNeedsYou, began: start.Add(time.Hour), inForce: true, kindOn: true}
	for _, c := range []struct {
		name   string
		mutate func(*quietItem)
		want   bool
	}{
		{name: "due inside, at the start", mutate: func(it *quietItem) { it.began = start }, want: true},
		{name: "due before the start", mutate: func(it *quietItem) { it.began = start.Add(-time.Minute) }},
		{name: "a dialog at 07:59:50 due 08:00:50, after the end", mutate: func(it *quietItem) {
			it.kind = osnotify.KindDialog
			it.began = time.Date(2026, 12, 14, 7, 59, 50, 0, time.UTC)
			it.delay = time.Minute
			it.observed = true
		}},
		{name: "due at the end", mutate: func(it *quietItem) {
			it.began = end.Add(-time.Minute)
			it.delay = time.Minute
		}},
		{name: "ended before the end", mutate: func(it *quietItem) { it.inForce = false }},
		{name: "the project muted now", mutate: func(it *quietItem) { it.muted = true }},
		{name: "its kind off", mutate: func(it *quietItem) { it.kindOn = false }},
		{name: "a message task's needs-you", mutate: func(it *quietItem) { it.message = true }},
		{name: "idle, never listed", mutate: func(it *quietItem) { it.kind = osnotify.KindIdle }},
		{name: "a dialog no longer observed", mutate: func(it *quietItem) {
			it.kind = osnotify.KindDialog
			it.delay = time.Minute
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			it := base
			c.mutate(&it)
			if got := quietMember(it, start, end); got != c.want {
				t.Errorf("quietMember(%+v) = %v, want %v", it, got, c.want)
			}
		})
	}
}

// TestQuietNote is the summary note itself: needs first, the first three short items plus "+n", the
// needs-you title when one is among them, the project target and the period's key, and no settings
// kind of its own.
func TestQuietNote(t *testing.T) {
	t.Parallel()
	p := &proj{name: "proj"}
	end := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	note := quietNote(p, []quietItem{
		{kind: osnotify.KindLeadAsks, text: "pj-lead waits on owner: the API key"},
		{kind: osnotify.KindDialog, text: "pj-rev at a dialog"},
		{kind: osnotify.KindNeedsYou, needs: true, text: "T-1 (L-01): the gate is red"},
		{kind: osnotify.KindDialog, text: "pj-int at a dialog"},
	}, end)
	want := osnotify.Note{
		Key:    fmt.Sprintf("proj/quiet/%d", end.Unix()),
		Group:  "proj",
		Title:  "obor: proj needs you",
		Body:   "T-1 (L-01): the gate is red; pj-lead waits on owner: the API key; pj-rev at a dialog; +1",
		Target: osnotify.Target{Kind: osnotify.TargetProject, Project: "proj"},
	}
	if note != want {
		t.Errorf("quietNote = %+v, want %+v", note, want)
	}
	waits := quietNote(p, []quietItem{{kind: osnotify.KindDialog, text: "pj-lead at a dialog"}}, end)
	if waits.Title != "obor: proj waits on you" {
		t.Errorf("a summary with no needs-you titled %q, want the waits title", waits.Title)
	}
}
