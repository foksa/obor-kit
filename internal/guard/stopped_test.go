package guard

import (
	"encoding/json"
	"io"
	"testing"
	"time"

	"obor/internal/project"
)

// in a stopped project (obor stop) every hook stands down: the PreToolUse guard allows what it denies in a
// running project, the Stop hook lets a worker without its task_done stop, the wrong-tab guard and SessionStart add
// nothing, and Turn/StopFailure tell serve nothing. Each is checked denying/acting first (the precondition).
func TestHooksStandDownInAStoppedProject(t *testing.T) {
	t.Parallel()
	f := newHfx(t)
	o1 := f.PlainLane("L-01", "task/T-05")
	f.Config()
	f.state(ago(100))
	f.Dispatched("L-01")
	f.State("L-01", `{"lane":"L-01","task":"T-05","branch":"task/T-05","base":"main","agent":"pj-l1"}`)

	commit := tc{who: "worker pj-l1", cwd: o1, tool: "Bash", arg: "git commit -m x"}.input(nil)
	turn, _ := json.Marshal(map[string]any{"cwd": o1})
	failure, _ := json.Marshal(map[string]any{"cwd": o1, "error": "rate_limit"})
	waits := func() bool {
		_, ok := Wait([]byte(`{"cwd":"`+o1+`","session_id":"s1"}`), f.Env())
		return ok
	}
	acts := func() (deny bool, stop, prompt, session string, turned, failed bool) {
		code, _ := Run(commit, f.Env("OBOR_ROLE=worker", "OBOR_AGENT=pj-l1"), io.Discard)
		r := f.stop(t, "-", o1, "")
		_, turned = Turn(turn, f.Env("OBOR_AGENT=pj-l1"))
		_, failed, _ = StopFailure(failure, f.Env("OBOR_AGENT=pj-l1"), time.Now())
		return code == 2, r.out, f.prompt(t, o1, "hello", ""), f.session(t, o1, "s1"),
			turned, failed
	}
	deny, stop, prompt, session, turned, failed := acts()
	if !waits() {
		t.Fatal("precondition (running project): Wait names no agent")
	}
	if !deny || stop == "" || prompt == "" || session == "" || !turned || !failed {
		t.Fatalf("precondition (running project): deny %v, stop %q, prompt %q, session %q, turn %v, stop-failure %v",
			deny, stop, prompt, session, turned, failed)
	}

	if err := project.WriteStopMarker(f.Root, project.StopMarker{At: time.Now(), Why: "test"}); err != nil {
		t.Fatal(err)
	}
	deny, stop, prompt, session, turned, failed = acts()
	if waits() {
		t.Error("stopped project: Wait names an agent; want it to stand down")
	}
	if deny || stop != "" || prompt != "" || session != "" || turned || failed {
		t.Errorf("stopped project: deny %v, stop %q, prompt %q, session %q, turn %v, stop-failure %v; want all to stand down",
			deny, stop, prompt, session, turned, failed)
	}
}
