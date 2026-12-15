package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/store"
)

// OpenTasks is the log's fold of the tasks no merged or dropped fact has ended: a dispatch or a wait opens a task,
// a new dispatch reopens an ended one, a late submission does not; a project with no log has none and an unreadable
// log is an error.
func TestOpenTasks(t *testing.T) {
	type fact struct{ task, step, data string }
	cases := []struct {
		name  string
		facts []fact
		want  []string
	}{
		{"nothing dispatched", nil, nil},
		{"a dispatch with no lane row yet is open", []fact{{"T-2", "dispatch", `{"lane":"L-01"}`}}, []string{"T-2"}},
		{"a waiting dispatch is open", []fact{{"T-1", "waiting", `{"after":["T-0"]}`}}, []string{"T-1"}},
		{"merged and dropped tasks are ended", []fact{
			{"T-1", "dispatch", `{"lane":"L-01"}`}, {"T-1", "merged", `{"head":"a"}`},
			{"T-2", "dispatch", `{"lane":"L-02"}`}, {"T-2", "dropped", `{}`},
		}, nil},
		{"a submitted task is open until merged", []fact{
			{"T-1", "dispatch", `{"lane":"L-01"}`}, {"T-1", "submitted", `{"lane":"L-01"}`},
		}, []string{"T-1"}},
		{"a new dispatch reopens a merged task", []fact{
			{"T-1", "dispatch", `{"lane":"L-01"}`}, {"T-1", "merged", `{"head":"a"}`}, {"T-1", "dispatch", `{"lane":"L-01"}`},
		}, []string{"T-1"}},
		{"a late submission does not reopen a dropped task", []fact{
			{"T-1", "dispatch", `{"lane":"L-01"}`}, {"T-1", "dropped", `{}`}, {"T-1", "submitted", `{"lane":"L-01"}`},
		}, nil},
		{"open tasks come in task order", []fact{
			{"T-9", "dispatch", `{"lane":"L-01"}`}, {"T-3", "dispatch", `{"lane":"L-02"}`},
		}, []string{"T-3", "T-9"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if len(c.facts) > 0 {
				db, err := store.OpenRW(event.DBFile(root))
				if err != nil {
					t.Fatal(err)
				}
				log, _, err := event.OpenLog(db)
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range c.facts {
					if _, err := log.Append(event.Record{Task: f.task, Attempt: 1, Step: f.step, Kind: event.KindFact,
						Data: []byte(f.data)}, time.Now()); err != nil {
						t.Fatal(err)
					}
				}
				db.Close()
			}
			got, err := OpenTasks(root)
			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("OpenTasks = %q, %v; want %q", got, err, c.want)
			}
		})
	}
	t.Run("an unreadable log is an error", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Dir(event.DBFile(root)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(event.DBFile(root), []byte("not a sqlite database\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := OpenTasks(root); err == nil {
			t.Errorf("OpenTasks = %q, nil; want an error", got)
		}
	})
}
