package app

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"obor/internal/app/event"
	"obor/internal/app/port"
)

// A log an older serve wrote on a kept-agent lane — dispatch and waiting facts carrying "keep": a merged task whose
// agent it kept (after_merge done, no agent.stop), a dispatch queued behind it on the lane, and a dispatch whose work
// job went to the kept agent with no start of its own — replays to the same tasks as the same log without the key:
// the merged task's agent.stop is next, the queued one waits for its lane, the unstarted one starts its agent.
func TestKeepFactsFromAnOlderServeReplayAsAnyLanes(t *testing.T) {
	t.Parallel()
	disp := func(lane, agent string) event.Dispatch {
		return event.Dispatch{Dispatch: port.Dispatch{Lane: lane, Agent: agent}, Type: "sonnet", Reply: "DISPATCHED"}
	}
	rec := func(task string, attempt int, step, kind string, data any) event.Record {
		r := event.Record{Task: task, Attempt: attempt, Step: step, Kind: kind}
		if data != nil {
			r.Data, _ = json.Marshal(data)
		}
		return r
	}
	plain := []event.Record{
		rec("T-1", 1, event.StepDispatched, event.KindFact, disp("L-01", "pj-l-01")),
		rec("T-1", 1, event.StepPrepare, event.KindIntent, nil),
		rec("T-1", 1, event.StepPrepare, event.KindResult, event.PrepareOut{Base: "base"}),
		rec("T-1", 1, event.StepStartWork, event.KindIntent, nil),
		rec("T-1", 1, event.StepStartWork, event.KindResult, event.StartOut{Agent: "pj-l-01", Pane: "w1:p1"}),
		rec("T-1", 1, event.StepWork, event.KindIntent, nil),
		rec("T-1", 1, event.StepMerged, event.KindFact, event.MergedData{Head: "hT-1"}),
		rec("T-1", 1, event.StepAfterMerge, event.KindIntent, nil),
		rec("T-1", 1, event.StepAfterMerge, event.KindResult, nil),
		rec("T-2", 1, event.StepWaiting, event.KindFact, event.Dispatch{Dispatch: port.Dispatch{Lane: "L-01"},
			Types: []string{"sonnet"}, Reply: "WAITING T-2 (queued)"}),
		rec("T-3", 1, event.StepDispatched, event.KindFact, disp("L-02", "pj-l-02")),
		rec("T-3", 1, event.StepPrepare, event.KindIntent, nil),
		rec("T-3", 1, event.StepPrepare, event.KindResult, event.PrepareOut{Base: "base"}),
		rec("T-3", 1, event.StepWork, event.KindIntent, nil),
		rec("T-3", 1, event.StepWork, event.KindResult, map[string]string{"line": "sent"}),
	}
	old := make([]event.Record, len(plain))
	kept := 0
	for i, r := range plain {
		old[i] = r
		if r.Step != event.StepDispatched && r.Step != event.StepWaiting {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(r.Data, &m); err != nil {
			t.Fatal(err)
		}
		m["keep"] = true
		old[i].Data, _ = json.Marshal(m)
		if bytes.Contains(old[i].Data, []byte(`"keep":true`)) {
			kept++
		}
	}
	if kept != 3 {
		t.Fatalf("precondition: %d records carry keep, want the 3 dispatch and waiting facts", kept)
	}
	_, withKeep := blockProj(t, old)
	_, without := blockProj(t, plain)
	for _, task := range []string{"T-1", "T-2", "T-3"} {
		a, b := withKeep.folded.loop[task], without.folded.loop[task]
		if a == nil || b == nil || !reflect.DeepEqual(*a, *b) {
			t.Errorf("%s replayed with keep %+v, without %+v; want the same", task, a, b)
		}
	}
	if m := withKeep.folded.loop["T-1"]; m == nil || m.state != stMerged || m.after != 1 || afterSteps[m.after] != event.StepStop {
		t.Errorf("T-1 %+v; want merged, its agent.stop next", m)
	}
	if m := withKeep.folded.loop["T-2"]; m == nil || m.state != stWaiting || m.disp.Lane != "L-01" {
		t.Errorf("T-2 %+v; want waiting for L-01", m)
	}
	if m := withKeep.folded.loop["T-3"]; m == nil || m.state != stDispatched || m.foldStage() != dsStartAgain {
		t.Errorf("T-3 %+v; want dispatched, its agent started (dsStartAgain)", m)
	}
}
