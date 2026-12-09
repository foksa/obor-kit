package app_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// Serve's start sweeps the claimed sessions of a kind whose background service resumes them (opencode): an
// obor claimed session no live pane owns is released (said in serve's log), one a live pane owns is kept, and a
// non-obor claimed session is never touched.
func TestServeStartReleasesOrphanClaims(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		home := t.TempDir()
		r.env = func(k string) string {
			if k == "HOME" {
				return home
			}
			return ""
		}
		path := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT, parent_id TEXT, time_suspended INTEGER, resume_attempts INTEGER)`); err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct{ id, title, dir string }{
			{"ses-orphan", "Obor job T-9/1/work", r.lane},
			{"ses-live", "Obor job T-8/1/work", r.lane},
			{"ses-other", "mine", "/elsewhere"},
		} {
			if _, err := db.Exec(`INSERT INTO session_v2 (id, title, directory, parent_id, time_suspended, resume_attempts) VALUES (?, ?, ?, NULL, 42, 1)`,
				row.id, row.title, row.dir); err != nil {
				t.Fatal(err)
			}
		}
		db.Close()
		live := agentPane("w1:p9", "pj-l-09", r.lane)
		live.Agent, live.Session, live.Group = "opencode", "ses-live", "proj"
		r.addPane(live)

		r.start()
		r.waitFor("the release line", func() bool {
			return strings.Contains(r.out.String(), "released the suspended claim of session(s) ses-orphan")
		})

		db, err = sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		claimed := func(id string) bool {
			var suspended sql.NullInt64
			if err := db.QueryRow(`SELECT time_suspended FROM session_v2 WHERE id = ?`, id).Scan(&suspended); err != nil {
				t.Fatal(err)
			}
			return suspended.Valid
		}
		if claimed("ses-orphan") {
			t.Error("ses-orphan (obor's, no live pane) still claimed after serve's start")
		}
		if !claimed("ses-live") {
			t.Error("ses-live (a live pane's session) was released at serve's start")
		}
		if !claimed("ses-other") {
			t.Error("ses-other (not obor's) was released at serve's start")
		}
	})
}
