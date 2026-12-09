package view

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/app/wire"
	"obor/internal/store"
	"obor/internal/testkit"
)

// a merged task's lane was freed (its row cleared, the worktree off its branch), yet its page still says where
// it ran: the lane and the agent of its newest dispatch. Its spec's text is on the page too. The load (obor status's,
// from the lane table and the store alone) takes serve down as the view's error, not as an error.
func TestMergedTaskKeepsItsLaneAndAgent(t *testing.T) {
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config()
	p.Spec("T-01", "# T-01 — a task title\n\nDifficulty: simple\n")
	p.Submit("L-01")
	row, ok := p.Row("L-01")
	if !ok || row.Task != "T-01" {
		t.Fatalf("precondition: the dispatch put T-01 on L-01: %+v", row)
	}
	p.MergedAt("T-01", "cafe1234", false, time.Now().Unix())
	p.ClearState("L-01")
	// the lane's worktree is off its branch: detached at main
	v, err := reading{git: laneGit(p, map[string]laneFacts{"L-01": {Merged: true}})}.load(context.Background(), p.Root,
		time.Now(), 5)
	if err != nil {
		t.Fatal(err)
	}
	// serve down is the load's error in the view, not an error; the store's records are worded.
	if v.Serve.Up || v.Serve.Error == "" {
		t.Errorf("serve: up %v, error %q; want down with its error", v.Serve.Up, v.Serve.Error)
	}
	if len(v.Events) == 0 || v.Events[len(v.Events)-1].Line == "" {
		t.Errorf("events %+v, want the store's worded records", v.Events)
	}
	for _, l := range v.Lanes {
		if l.Task == "T-01" {
			t.Fatalf("precondition: the lane is freed, but %s still names T-01", l.Name)
		}
	}
	d, ok := Detail{Root: p.Root, Project: v}.Task("T-01")
	if !ok {
		t.Fatal("the merged task has no page")
	}
	if d.Lane != "L-01" || d.Agent != "pj-l-01" {
		t.Errorf("merged task: lane %q, agent %q; want L-01 and pj-l-01 (its dispatch's)", d.Lane, d.Agent)
	}
	if d.Spec != "# T-01 — a task title\n\nDifficulty: simple\n" || d.Title != "a task title" {
		t.Errorf("spec %q, title %q; want the stored spec's text and title", d.Spec, d.Title)
	}
}

// a task's latest report is the newest submission that carries one (a done file's carries none), with that record's
// attempt and time; a task that never submitted a report has none.
func TestLatestReport(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	recs := []event.Record{
		{Task: "T-1", Attempt: 1, Step: event.StepDispatched, Kind: event.KindFact},
		{Task: "T-1", Attempt: 1, Step: event.StepSubmitted, Kind: event.KindFact,
			Data: json.RawMessage(`{"lane":"L-01","report":"Summary: first."}`)},
		{Task: "T-1", Attempt: 2, Step: event.StepSubmitted, Kind: event.KindFact,
			Data: json.RawMessage(`{"lane":"L-01","report":"Summary: second."}`)},
		{Task: "T-1", Attempt: 3, Step: event.StepSubmitted, Kind: event.KindFact,
			Data: json.RawMessage(`{"lane":"L-01"}`)},
		{Task: "T-2", Attempt: 1, Step: event.StepDispatched, Kind: event.KindFact},
	}
	d := Detail{Root: writeLog(t, recs, at)}
	now := time.Now()
	a, err := d.LatestReport("T-1", now)
	if err != nil || !a.Has || a.Task != "T-1" || a.Text != "Summary: second." || a.Attempt != 2 ||
		a.At != at.Add(2*time.Second).Format(time.RFC3339) {
		t.Errorf("T-1's latest report: %+v, %v; want the second submission's text, attempt 2 and time", a, err)
	}
	if a, err := d.LatestReport("T-2", now); err != nil || a.Has || a.Text != "" || a.Ended != "" {
		t.Errorf("T-2 has no report, got %+v, %v", a, err)
	}
	if a, err := d.LatestReport("T-9", now); err != nil || a.Has || a.Text != "" || a.Ended != "" {
		t.Errorf("T-9 is unknown, got %+v, %v", a, err)
	}
}

// A task with no submission answers with its end, from its own records: merged names the commit (7 characters) and the
// date, dropped its date; a dispatch after the end or a spec.set of a later rev (foldSpecSet) makes it open again, and
// a merge outside obor serve has no sha. Only an end older than event.Retention is pruned: inside the log's keep the
// answer is "none".
func TestLatestReportEnded(t *testing.T) {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	recs := []event.Record{
		{Task: "T-1", Attempt: 1, Step: event.StepDispatched, Kind: event.KindFact},
		{Task: "T-1", Attempt: 1, Step: event.StepMerged, Kind: event.KindFact,
			Data: json.RawMessage(`{"head":"cafe1234abcd"}`)},
		{Task: "T-2", Attempt: 1, Step: event.StepDispatched, Kind: event.KindFact},
		{Task: "T-2", Attempt: 1, Step: event.StepDropped, Kind: event.KindFact,
			Data: json.RawMessage(`{"rev":1,"reason":"not needed"}`)},
		{Task: "T-3", Attempt: 1, Step: event.StepDropped, Kind: event.KindFact,
			Data: json.RawMessage(`{"rev":1,"reason":"wrong"}`)},
		{Task: "T-3", Step: event.StepSpecSet, Kind: event.KindFact,
			Data: json.RawMessage(`{"call":"c1","reply":"SET T-3 rev 2"}`)},
		{Task: "T-4", Attempt: 1, Step: event.StepMerged, Kind: event.KindFact,
			Data: json.RawMessage(`{"head":"cafe1234"}`)},
		{Task: "T-4", Attempt: 2, Step: event.StepDispatched, Kind: event.KindFact},
		{Task: "T-5", Attempt: 1, Step: event.StepMerged, Kind: event.KindFact,
			Data: json.RawMessage(`{"outside":true}`)},
	}
	d := Detail{Root: writeLog(t, recs, at)}
	for _, c := range []struct {
		task, ended, merged, on string
	}{
		{"T-1", event.StepMerged, "cafe123", "2026-11-20"},
		{"T-2", event.StepDropped, "", "2026-11-20"},
		{"T-3", "", "", ""},
		{"T-4", "", "", ""},
		{"T-5", event.StepMerged, "", "2026-11-20"},
	} {
		for _, tc := range []struct {
			name   string
			now    time.Time
			pruned bool
		}{
			{"inside the keep", at.Add(7 * 24 * time.Hour), false},
			{"past the keep", at.Add(31 * 24 * time.Hour), true},
		} {
			a, err := d.LatestReport(c.task, tc.now)
			if err != nil || a.Has || a.Ended != c.ended || a.Merged != c.merged || a.EndedOn != c.on ||
				a.Pruned != (c.ended != "" && tc.pruned) {
				t.Errorf("%s %s: %+v, %v; want ended %q, sha %q, on %q, pruned %v",
					c.task, tc.name, a, err, c.ended, c.merged, c.on, c.ended != "" && tc.pruned)
			}
		}
	}
}

// a task the nightly prune left with its merged fact alone: its page shows its outcome (serve's state) and its
// spec, with the one record and no error.
func TestPrunedTaskPage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	spec := "# T-01 — a task title\n\nDifficulty: simple\n"
	if _, _, err := store.SetSpec(db, "T-01", spec, "", "lead", time.Now()); err != nil {
		t.Fatal(err)
	}
	l, _, err := event.OpenLog(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(event.Record{Task: "T-01", Attempt: 1, Step: event.StepMerged, Kind: event.KindFact,
		Data: []byte(`{"head":"cafe1234"}`)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	l.Close()
	v := Project{Tasks: map[string]Task{"T-01": {Task: "T-01", Title: "a task title", TaskState: "merged", Phase: wire.PhaseMerged}}}
	d, ok := Detail{Root: root, Project: v}.Task("T-01")
	if !ok {
		t.Fatal("the pruned task has no page")
	}
	if d.TaskState != "merged" || d.Spec != spec {
		t.Errorf("state %q, spec %q; want merged and the stored spec", d.TaskState, d.Spec)
	}
	if len(d.Records) != 1 || d.Records[0].Step != event.StepMerged {
		t.Errorf("records %+v, want the merged fact alone", d.Records)
	}
}

// The page lists the owner's sends to one agent and no other's: its prompt, the interrupt of its turn and the resume
// served to it, newest first, each with its time, verb, length, source, call id, reply and (the prompt's) text. A lead's
// or another agent's resume and interrupt of the same agent are not the owner's sends.
func TestAgentSentPerAgent(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	recs := []event.Record{
		{Task: event.PromptTask, Step: event.StepOwnerPrompt, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","to":"pj-a","pane":"w1:p1","len":5,"source":"web","call":"p1","reply":"PROMPTED pj-a"}`)},
		{Task: event.PromptTask, Step: event.StepOwnerPrompt, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","to":"pj-b","pane":"w1:p2","len":7,"source":"cli","call":"p2","reply":"PROMPTED pj-b"}`)},
		{Task: event.InterruptTask, Step: event.StepInterrupted, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","agent":"pj-a","source":"web","call":"i1","reply":"INTERRUPTED pj-a"}`)},
		{Task: event.InterruptTask, Step: event.StepInterrupted, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"lead","agent":"pj-a","source":"cli","call":"i2","reply":"INTERRUPTED pj-a"}`)},
		{Task: event.MsgTask, Step: event.StepAnswered, Kind: event.KindFact,
			Data: json.RawMessage(`{"to":"pj-a","from":"owner","line":"[obor answer] go on","source":"web","call":"r1","reply":"RESUMED T-1: the line"}`)},
		{Task: event.MsgTask, Step: event.StepAnswered, Kind: event.KindFact,
			Data: json.RawMessage(`{"to":"pj-a","from":"pj-lead","line":"[obor answer] lead","source":"web","call":"r2","reply":"RESUMED T-1: the lead's"}`)},
		{Task: event.MsgTask, Step: event.StepAnswered, Kind: event.KindFact,
			Data: json.RawMessage(`{"to":"pj-a","from":"pj-x","line":"[obor answer] other","source":"cli","call":"r3","reply":"RESUMED T-1: another"}`)},
	}
	root := writeLog(t, recs, at)
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WritePrompt(db, store.PromptRow{Seq: 1, Agent: "pj-a", Kind: store.PromptOwner,
		TS: at.Format(time.RFC3339), Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	a, ok := Detail{Root: root}.Agent("pj-a")
	if !ok {
		t.Fatal("precondition: pj-a's page exists")
	}
	want := []Sent{
		{TS: at.Add(4 * time.Second).Format(time.RFC3339), Verb: SentResume, Len: len("[obor answer] go on"),
			Source: "web", Call: "r1", Reply: "RESUMED T-1: the line"},
		{TS: at.Add(2 * time.Second).Format(time.RFC3339), Verb: SentInterrupt, Source: "web", Call: "i1",
			Reply: "INTERRUPTED pj-a"},
		{TS: at.Format(time.RFC3339), Verb: SentPrompt, Len: 5, Source: "web", Call: "p1", Reply: "PROMPTED pj-a",
			Text: "hello"},
	}
	if !reflect.DeepEqual(a.Sent, want) {
		t.Errorf("pj-a's sends:\n%+v\nwant:\n%+v", a.Sent, want)
	}
	b, ok := Detail{Root: root}.Agent("pj-b")
	if !ok {
		t.Fatal("pj-b's page exists (its own prompt fact)")
	}
	if len(b.Sent) != 1 || b.Sent[0].Verb != SentPrompt || b.Sent[0].Call != "p2" || b.Sent[0].Source != "cli" {
		t.Errorf("pj-b's sends %+v, want its own prompt alone", b.Sent)
	}
}

// The page lists the owner's answers at an agent's dialog and its starts beside its other sends, newest first: an
// answer with its keys in order and its text's length (never the text), a start with whether it was fresh. Another
// agent's answer and start are not its own.
func TestAgentSentAnswerAndStart(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	recs := []event.Record{
		{Task: event.PromptTask, Step: event.StepOwnerStart, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","agent":"pj-a","pane":"w1:p1","source":"cli","call":"s1","reply":"started pj-a"}`)},
		{Task: event.PromptTask, Step: event.StepOwnerAnswer, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","agent":"pj-a","pane":"w1:p1","keys":["down","enter"],"len":4,"source":"web","call":"a1","reply":"ANSWERED pj-a (down, enter)"}`)},
		{Task: event.PromptTask, Step: event.StepOwnerStart, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","agent":"pj-a","pane":"w1:p3","fresh":true,"source":"web","call":"s2","reply":"started pj-a fresh"}`)},
		{Task: event.PromptTask, Step: event.StepOwnerAnswer, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","agent":"pj-b","pane":"w1:p2","keys":["1"],"source":"web","call":"a2","reply":"ANSWERED pj-b (1)"}`)},
		{Task: event.PromptTask, Step: event.StepOwnerStart, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","agent":"pj-b","pane":"w1:p2","source":"cli","call":"s3","reply":"started pj-b"}`)},
	}
	root := writeLog(t, recs, at)
	a, ok := Detail{Root: root}.Agent("pj-a")
	if !ok {
		t.Fatal("precondition: pj-a's page exists")
	}
	want := []Sent{
		{TS: at.Add(2 * time.Second).Format(time.RFC3339), Verb: SentStart, Fresh: true, Source: "web", Call: "s2",
			Reply: "started pj-a fresh"},
		{TS: at.Add(time.Second).Format(time.RFC3339), Verb: SentAnswer, Len: 4, Keys: []string{"down", "enter"},
			Source: "web", Call: "a1", Reply: "ANSWERED pj-a (down, enter)"},
		{TS: at.Format(time.RFC3339), Verb: SentStart, Source: "cli", Call: "s1", Reply: "started pj-a"},
	}
	if !reflect.DeepEqual(a.Sent, want) {
		t.Errorf("pj-a's sends:\n%+v\nwant:\n%+v", a.Sent, want)
	}
	b, ok := Detail{Root: root}.Agent("pj-b")
	if !ok {
		t.Fatal("pj-b's page exists (its own answer and start facts)")
	}
	if len(b.Sent) != 2 || b.Sent[0].Call != "s3" || b.Sent[1].Call != "a2" || !slices.Equal(b.Sent[1].Keys, []string{"1"}) {
		t.Errorf("pj-b's sends %+v, want its own start and answer alone", b.Sent)
	}
}

// The owner filter runs before the page's send limit: 60 newer sends that are not the owner's (a lead's resumes) push
// no owner send off the page.
func TestAgentSentLimitAfterOwnerFilter(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	recs := []event.Record{
		{Task: event.PromptTask, Step: event.StepOwnerPrompt, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","to":"pj-a","pane":"w1:p1","len":5,"source":"cli","call":"p0","reply":"PROMPTED pj-a"}`)},
		{Task: event.MsgTask, Step: event.StepAnswered, Kind: event.KindFact,
			Data: json.RawMessage(`{"from":"owner","to":"pj-a","line":"[obor answer] mine","source":"cli","call":"r0","reply":"RESUMED T-0"}`)},
	}
	for i := 0; i < detailSends+10; i++ {
		recs = append(recs, event.Record{Task: event.MsgTask, Step: event.StepAnswered, Kind: event.KindFact,
			Data: json.RawMessage(fmt.Sprintf(`{"from":"pj-lead","to":"pj-a","line":"[obor answer] lead %d",`+
				`"source":"cli","call":"l%d","reply":"RESUMED T-1"}`, i, i))})
	}
	a, ok := Detail{Root: writeLog(t, recs, at)}.Agent("pj-a")
	if !ok {
		t.Fatal("precondition: pj-a's page exists")
	}
	if len(a.Sent) != 2 || a.Sent[0].Call != "r0" || a.Sent[1].Call != "p0" {
		t.Errorf("pj-a's sends %+v, want the owner's answer and prompt under the lead's %d newer sends", a.Sent, detailSends+10)
	}
}

// An owner prompt's text is read for its send fact's seq, not from the newest mixed prompt rows: 60 newer job and brief
// prompts push it out of the agent's newest-50 read and its send still has the text.
func TestAgentSentTextBehindNewerPrompts(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	recs := []event.Record{{Task: event.PromptTask, Step: event.StepOwnerPrompt, Kind: event.KindFact,
		Data: json.RawMessage(`{"from":"owner","to":"pj-a","pane":"w1:p1","len":5,"source":"cli","call":"p1","reply":"PROMPTED pj-a"}`)}}
	for i := 0; i < detailPrompts+10; i++ {
		recs = append(recs, event.Record{Task: event.MsgTask, Step: event.StepBriefed, Kind: event.KindFact})
	}
	root := writeLog(t, recs, at)
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WritePrompt(db, store.PromptRow{Seq: 1, Agent: "pj-a", Kind: store.PromptOwner,
		TS: at.Format(time.RFC3339), Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < detailPrompts+10; i++ {
		kind := store.PromptJob
		if i%2 == 0 {
			kind = store.PromptBrief
		}
		if err := store.WritePrompt(db, store.PromptRow{Seq: int64(i + 2), Agent: "pj-a", Kind: kind,
			TS: at.Format(time.RFC3339), Text: "newer"}); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	a, ok := Detail{Root: root}.Agent("pj-a")
	if !ok {
		t.Fatal("precondition: pj-a's page exists")
	}
	if len(a.Sent) != 1 || a.Sent[0].Verb != SentPrompt || a.Sent[0].Text != "hello" || a.Sent[0].Len != 5 {
		t.Errorf("an owner send behind %d newer prompts: %+v, want its prompt with its text", detailPrompts+10, a.Sent)
	}
}

// A prompt's text is on its send while the prompts table keeps the row (3 days): a row older than the prune's cutoff
// is gone.
func TestAgentSentTextWithinKeep(t *testing.T) {
	t.Parallel()
	now := time.Now()
	root := sentRoot(t, now.Add(-2*24*time.Hour))
	prunePrompts(t, root, now)
	a, ok := Detail{Root: root}.Agent("pj-a")
	if !ok {
		t.Fatal("precondition: pj-a's page exists")
	}
	if len(a.Sent) != 1 || a.Sent[0].Verb != SentPrompt || a.Sent[0].Text != "hello" || a.Sent[0].Len != 5 {
		t.Errorf("a send inside the 3-day keep %+v, want its prompt with its text", a.Sent)
	}
}

// After the prune the send stays (its fact lives 30 days) and its text is gone.
func TestAgentSentTextAfterPrune(t *testing.T) {
	t.Parallel()
	now := time.Now()
	root := sentRoot(t, now.Add(-4*24*time.Hour))
	prunePrompts(t, root, now)
	a, ok := Detail{Root: root}.Agent("pj-a")
	if !ok {
		t.Fatal("precondition: pj-a's page exists")
	}
	if len(a.Sent) != 1 || a.Sent[0].Verb != SentPrompt || a.Sent[0].Text != "" || a.Sent[0].Len != 5 {
		t.Errorf("a pruned send %+v, want its fact with no text and its length", a.Sent)
	}
}

// sentRoot is a store with pj-a's owner prompt fact and its prompts row, both recorded at ts.
func sentRoot(t *testing.T, ts time.Time) string {
	t.Helper()
	root := writeLog(t, []event.Record{{Task: event.PromptTask, Step: event.StepOwnerPrompt, Kind: event.KindFact,
		Data: json.RawMessage(`{"from":"owner","to":"pj-a","pane":"w1:p1","len":5,"source":"web","call":"p1","reply":"PROMPTED pj-a"}`)}}, ts)
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.WritePrompt(db, store.PromptRow{Seq: 1, Agent: "pj-a", Kind: store.PromptOwner,
		TS: ts.Format(time.RFC3339), Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	return root
}

// prunePrompts is serve's nightly prune at now: the rows older than 3 days go.
func prunePrompts(t *testing.T, root string, now time.Time) {
	t.Helper()
	db, err := store.OpenRW(store.File(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := store.PrunePrompts(db, now.Add(-3*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// An agent's page lists its sessions newest first, but those serve deleted (obor was done with them): a deleted
// session is no row, the others stay.
func TestAgentSessionsSkipDeleted(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	session := func(id string, started int64) event.Record {
		return event.Record{Task: store.SessionTask, Step: store.StepSession, Kind: event.KindFact,
			Data: json.RawMessage(`{"agent":"pj-int","kind":"claude","id":"` + id + `","started":` + fmt.Sprint(started) + `}`)}
	}
	root := writeLog(t, []event.Record{session("s-old", 10), session("s-new", 20),
		{Task: store.SessionTask, Step: store.DeleteStep("pj-int", "s-old"), Kind: event.KindIntent,
			Data: json.RawMessage(`{"agent":"pj-int","kind":"claude","id":"s-old","started":10}`)}}, at)
	a, ok := Detail{Root: root}.Agent("pj-int")
	if !ok {
		t.Fatal("precondition: pj-int's page exists")
	}
	var ids []string
	for _, s := range a.Sessions {
		ids = append(ids, s.ID)
	}
	if !reflect.DeepEqual(ids, []string{"s-new"}) {
		t.Errorf("pj-int's sessions %q, want s-new alone (s-old deleted)", ids)
	}
}
