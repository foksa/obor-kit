//go:build integration

package guard

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/testkit"
)

// newGitHfx is a project in a real git repository (testkit.New): for a test of a git read (the stop hook's lane
// change time, project.NewestChange).
func newGitHfx(t *testing.T) hfx { return hfx{testkit.New(t)} }

// A worker's stop before its task_done.
// One block per stop loop (stop_hook_active true allows, its look-alikes are a new loop); a running background task
// allows, a finished one does not; at 900k context the block is still the task_done one (a worker gets no handoff
// block); its task_done allows the stop, and a new dispatch blocks again.
func TestStopWorkerBlockRows(t *testing.T) {
	t.Parallel()
	f := newGitHfx(t) // one case runs with a background task: the hook reads the lane's newest change (git)
	o1 := f.Lane("L-01", "task/T-01")
	f.Config()
	f.state(ago(100))
	f.Dispatched("L-01")
	for _, c := range []struct {
		name  string
		extra string
		block bool
	}{
		{"a new loop", `{"stop_hook_active": false}`, true},
		{"the same loop: the worker asked", `{"stop_hook_active": true}`, false},
		{"stop_hook_active null is a new loop", `{"stop_hook_active": null}`, true},
		{`stop_hook_active "true" is not active`, `{"stop_hook_active": "true"}`, true},
		{"a finished background task", `{"background_tasks":[{"id":"b1","type":"shell","status":"completed","command":"x"}]}`, true},
		{"a running background task", `{"background_tasks":[{"id":"b2","type":"shell","status":"running","command":"make check"}]}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := f.stop(t, "-", o1, c.extra)
			if c.block {
				r.block(c.name)
				return
			}
			r.allow(c.name)
		})
	}
	tr := transcript(f, f.Base+"/projects/p/w1.jsonl", 900000)
	f.stop(t, "-", o1, session("w1", tr)).block("a worker at 900k without its task_done").
		hasNot("the worker's own block", "context is")
	f.Submit("L-01")
	f.stop(t, "-", o1, session("w1", tr)).allow("a worker at 900k with its task_done")
	f.Dispatched("L-01")
	f.stop(t, "-", o1, "").block("a new attempt awaits its task_done")
}

// A worker that waits for its subagents, by the entries OpenCode's plugin sends (opencode/obor.js, subagents): with one
// running each stop is allowed and none is unreported, in a stop loop too; once none runs it is nudged once, then
// unreported.
func TestStopWorkerWaitsForSubagents(t *testing.T) {
	t.Parallel()
	f := newGitHfx(t) // a running entry reads the lane's newest change (git)
	o1 := f.Lane("L-01", "task/T-01")
	f.Config()
	f.state(ago(100))
	f.Dispatched("L-01")
	stop := func(active bool, tasks string) string {
		return `{"stop_hook_active":` + strconv.FormatBool(active) + `,"background_tasks":[` + tasks + `]}`
	}
	const child = `{"id":"ses_c1","type":"subagent","status":"running"}`
	f.stop(t, "-", o1, stop(false, child)).allow("a subagent runs").told("a subagent runs", false)
	f.stop(t, "-", o1, stop(true, child)).allow("a subagent runs, in a stop loop").told("a subagent runs, in a stop loop", false)
	f.stop(t, "-", o1, stop(false, "")).block("none runs").told("none runs", false)
	f.stop(t, "-", o1, stop(true, "")).allow("none runs, in the stop loop").told("none runs, in the stop loop", true)
}

// Once per stop loop, no ledger.
func TestStopWorkerStaleBackgroundTasks(t *testing.T) {
	t.Parallel()
	f := newGitHfx(t) // the stale read is project.NewestChange: git log and ls-files
	o1 := f.Lane("L-01", "task/T-01")
	f.Config()
	f.state(ago(100))
	f.Dispatched("L-01")
	bg := `{"background_tasks":[{"id":"b1","type":"shell","status":"running","command":"cat <<EOF"}]}`
	old := "@" + strconv.FormatInt(ago(4000), 10)
	f.Write(o1+"/work.txt", "work\n")
	f.Git(o1, "add", "work.txt")
	f.GitEnv([]string{"GIT_COMMITTER_DATE=" + old, "GIT_AUTHOR_DATE=" + old}, o1, "commit", "-q", "-m", "old")
	// One mtime for all: a second ticking between two ages would make the marker the newest change.
	aged := time.Unix(ago(4000), 0)
	for _, file := range strings.Fields(f.Git(o1, "ls-files", "-co", "--exclude-standard")) {
		os.Chtimes(filepath.Join(o1, file), aged, aged)
	}
	// The lane-root run marker (internal/run; gitignored in a real project, aged here so it is no lane change).
	mark := o1 + "/.task-run"
	run, stopRun := testkit.Sleeper(t)
	f.Write(mark, strconv.Itoa(run)+"\n")
	os.Chtimes(mark, aged, aged)
	f.stop(t, "-", o1, bg).allow("stale lane + live obor run marker")
	stopRun()
	f.stop(t, "-", o1, bg).block("stale lane + a marker whose pid is gone").
		has("reason", "Your background tasks look stale: check them (/ps)", "no task_done for T-01 yet")
	os.Remove(mark)
	if f.Exists(f.nudges()) {
		t.Errorf("a stale block wrote the ledger: %s", f.Read(f.nudges()))
	}
	f.stop(t, "-", o1, strings.TrimSuffix(bg, "}")+`,"stop_hook_active":true}`).allow("the same loop again")
	// The stale lane's entries with their own activity (active_at): which times count is TestLastActive's.
	child := func(at int64) string {
		return `{"background_tasks":[{"id":"ses_c1","type":"subagent","status":"running","active_at":` + strconv.FormatInt(at, 10) + `}]}`
	}
	f.stop(t, "-", o1, child(ago(5))).allow("stale lane + a subagent active now").told("stale lane + a subagent active now", false)
	f.stop(t, "-", o1, child(ago(3000))).block("stale lane + a subagent last active longer ago than staleBg").
		has("reason", "Your background tasks look stale: check them (/ps)")
	testkit.Age(t, o1+"/work.txt", 0)
	f.stop(t, "-", o1, bg).allow("a fresh lane change")
}
