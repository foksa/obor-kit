package app_test

import (
	"database/sql"
	"strings"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/store"
)

// A brief is a row of its briefed fact (the line it types); a start's first prompt is one too (kind start).
func TestPromptsOfABriefAndAStart(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := lineRig(t, "idle", "idle")
		r.start()

		if reply, err := r.line("b1", &wire.BriefReq{To: "pj-rev", Text: "verify finding 3"}); err != nil ||
			!strings.HasPrefix(reply, "BRIEFED pj-rev") {
			t.Fatalf("brief: %q, %v", reply, err)
		}
		rows := r.promptRows(t, store.PromptQuery{Agent: "pj-rev"})
		if len(rows) != 1 || rows[0].Kind != store.PromptBrief || rows[0].Text != "[obor pj-lead] verify finding 3" ||
			rows[0].Job != "" || rows[0].Task != "" || rows[0].Rev != 0 {
			t.Fatalf("the brief's prompt rows: %+v, want its line", rows)
		}
		if seq := r.briefedSeq(t, 1); rows[0].Seq != seq {
			t.Errorf("the brief's row seq %d, want its briefed fact %d", rows[0].Seq, seq)
		}

		if reply, err := r.line("s1", &wire.BriefReq{To: "pj-rev", Prompt: "Review the module map"}); err != nil ||
			!strings.HasPrefix(reply, "BRIEF RECORDED for pj-rev") {
			t.Fatalf("--prompt start: %q, %v", reply, err)
		}
		rows = r.promptRows(t, store.PromptQuery{Agent: "pj-rev"})
		if len(rows) != 2 || rows[0].Kind != store.PromptStart || rows[0].Text != "Review the module map" ||
			rows[1].Kind != store.PromptBrief {
			t.Fatalf("after the start: %+v, want the start newest and the brief before it", rows)
		}
		if seq := r.briefedSeq(t, 2); rows[0].Seq != seq {
			t.Errorf("the start's row seq %d, want its briefed fact %d", rows[0].Seq, seq)
		}
	})
}

// dropPrompts drops the prompts table of the serving app's store: the next prompt write fails as one to a broken
// store would.
func (r *loopRig) dropPrompts() {
	r.t.Helper()
	if err := r.withStore(func(db *sql.DB) error {
		_, err := db.Exec("DROP TABLE prompts")
		return err
	}); err != nil {
		r.t.Fatalf("drop prompts: %v", err)
	}
}

// A failed prompt write is logged and never fails the job: the agent still gets its job and the delivery is recorded.
func TestPromptWriteFailureKeepsTheJob(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := fetchRig(t)
		r.start()
		r.mustDispatch("d1")
		r.waitStep("1 result work")
		r.dropPrompts()

		jr := r.workerNext("n1")
		if jr.State != "job" || !strings.Contains(jr.Text, "implement the spec of T-1 exactly") {
			t.Fatalf("job_next after a failed prompt write: %+v", jr)
		}
		r.waitFor("the delivered fact", func() bool { return len(r.deliveries()) == 1 })
		eq(t, r.deliveries(), []string{"T-1/1/work mcp"}, "delivered facts")
		r.waitFor("the logged failure", func() bool {
			return strings.Contains(r.out.String(), "FAIL prompts of ") && strings.Contains(r.out.String(), "no such table: prompts")
		})
	})
}

// A work job fetched again after the lead set a new spec rev has a new text: the table keeps both rows, the newest the
// new text and the rev it was built from; a third, identical refetch adds none, and neither does one after a serve
// restart.
func TestPromptsWorkJobRefetchedAfterASpecRev(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := fetchRig(t)
		r.start()
		r.mustDispatch("d1")
		r.waitStep("1 result work")

		first := r.workerNext("n1")
		r.waitFor("the delivered fact", func() bool { return len(r.deliveries()) == 1 })
		if reply := r.spec("sp1", specOne); specSetLine(reply) != "SET T-1 rev 1" {
			t.Fatalf("spec set: %q, want SET T-1 rev 1", reply)
		}
		second := r.workerNext("n2")
		if second.Job != "T-1/1/work" || second.Text == first.Text || !strings.Contains(second.Text, "Do the thing.") {
			t.Fatalf("the refetch: %+v; want the work job with the new spec rev", second)
		}
		seq := r.deliveredSeq(t, "T-1/1/work")
		rows := r.promptRows(t, store.PromptQuery{Job: "T-1/1/work"})
		if len(rows) != 2 {
			t.Fatalf("the job's prompt rows: %+v, want two", rows)
		}
		if row := rows[0]; row.Text != second.Text || row.Rev != 1 || row.Seq != seq || row.Agent != "pj-l-01" ||
			row.Task != "T-1" || row.Job != "T-1/1/work" || row.Kind != store.PromptJob || row.TS == "" {
			t.Errorf("the newest row: %+v; want the refetch's text, rev 1, under the delivered fact %d", row, seq)
		}
		if row := rows[1]; row.Text != first.Text || row.Rev != 0 || row.Seq != seq {
			t.Errorf("the first row: %+v; want the first fetch's text, rev 0", row)
		}

		if third := r.workerNext("n3"); third.Text != second.Text {
			t.Fatalf("an identical refetch: %+v, want the same text", third)
		}
		if rows := r.promptRows(t, store.PromptQuery{Job: "T-1/1/work"}); len(rows) != 2 {
			t.Errorf("an identical refetch added a prompt row: %+v", rows)
		}
		eq(t, r.deliveries(), []string{"T-1/1/work mcp"}, "delivered facts")

		r.stop()
		r.start() // the newest row is read from the store, not kept in the process
		again := r.workerNext("n4")
		if again.Job != "T-1/1/work" || again.Text != second.Text {
			t.Fatalf("the refetch after the restart: %+v, want the same text", again)
		}
		if rows := r.promptRows(t, store.PromptQuery{Job: "T-1/1/work"}); len(rows) != 2 {
			t.Errorf("the refetch after the restart added a prompt row: %+v", rows)
		}
		eq(t, r.deliveries(), []string{"T-1/1/work mcp"}, "delivered facts after the restart")
	})
}
