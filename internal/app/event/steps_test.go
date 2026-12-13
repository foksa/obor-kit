package event

import "testing"

// TestProjectKey: every project key constant is the project's own and a task id is a task's.
func TestProjectKey(t *testing.T) {
	t.Parallel()
	for _, task := range []string{
		DiskTask, NightlyTask, LoopTask, ReviewTask, MsgTask, ServeTask, ConfigTask, PruneTask,
		RuleTask, TrustTask, InterruptTask, LaneTaskPrefix + "L-01",
	} {
		if !ProjectKey(task) {
			t.Errorf("ProjectKey(%q) = false, want true", task)
		}
	}
	for _, task := range []string{"T-2202", ""} {
		if ProjectKey(task) {
			t.Errorf("ProjectKey(%q) = true, want false", task)
		}
	}
}
