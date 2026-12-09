package view

import (
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/testkit"
)

// An owner wait's waiting fact (step waiting on task msg) is the feed's, not a task's: the tasks page lists no
// msg row for it and the queue's dispatched tasks do not take it, while a real dispatch's waiting fact still
// lists its task.
func TestOwnerWaitingIgnored(t *testing.T) {
	p := testkit.NewPlain(t)
	now := time.Now()
	dispatchRecord(t, p.Root, "T-01", event.StepDispatched, dispatchData{Lane: "L-01"}, now.Add(-time.Hour))
	dispatchRecord(t, p.Root, "T-02", event.StepWaiting, dispatchData{After: []string{"T-01"}}, now.Add(-30*time.Minute))
	dispatchRecord(t, p.Root, event.MsgTask, event.StepWaiting, event.Waiting{
		Agent: "pj-rev", Pane: "w1:p4", Dialog: "permission", Since: now.Add(-10 * time.Minute).UTC().Format(time.RFC3339Nano),
	}, now)
	dispatchRecord(t, p.Root, event.MsgTask, event.StepWaitingEnded, event.Waiting{
		Agent: "pj-rev", Since: now.Add(-10 * time.Minute).UTC().Format(time.RFC3339Nano),
	}, now)

	for _, r := range (Detail{Root: p.Root}).TaskList() {
		if r.Task == event.MsgTask {
			t.Fatalf("tasks list %+v, want no msg row for an owner wait", r)
		}
	}
	db, closeDB := storeAt(p.Root)
	defer closeDB()
	if db == nil {
		t.Fatal("precondition: the project's store opens")
	}
	got := dispatchedTasks(db)
	if got[event.MsgTask] {
		t.Error("dispatched tasks take msg, want no task for an owner wait")
	}
	if !got["T-01"] || !got["T-02"] {
		t.Errorf("dispatched tasks %v, want T-01 dispatched and T-02 waiting (a dispatch's waiting still counts)", got)
	}
}
