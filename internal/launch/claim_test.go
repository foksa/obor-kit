package launch_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/launch"
	"obor/internal/store"
)

// claimDBAt is the fixture HOME's opencode database (the launcher's env HOME) with session_v2's 2.2.0 columns
// and one claimed row: id, claimed at 42 with 2 resume attempts.
func claimDBAt(t *testing.T, x *fx, id string) string {
	t.Helper()
	path := filepath.Join(x.p.Base, "home", ".local", "share", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT, parent_id TEXT, time_suspended INTEGER, resume_attempts INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO session_v2 (id, title, directory, parent_id, time_suspended, resume_attempts) VALUES (?, ?, ?, NULL, 42, 2)`,
		id, "Obor job T-1/1/work", x.lane); err != nil {
		t.Fatal(err)
	}
	return path
}

// claimedAt is whether id's row in the database at path still carries its claim.
func claimedAt(t *testing.T, path, id string) bool {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var suspended sql.NullInt64
	if err := db.QueryRow(`SELECT time_suspended FROM session_v2 WHERE id = ?`, id).Scan(&suspended); err != nil {
		t.Fatal(err)
	}
	return suspended.Valid
}

// A stop that confirms an opencode agent's process is gone releases the claim of each session obor recorded
// for it (said, in the stop's output); a stop that does not (the quit ignored, no force) releases nothing, and
// a kind with no claim release (claude) is untouched even with a claimed row of its session's id in the db.
func TestStopReleasesOpencodeClaim(t *testing.T) {
	t.Parallel()
	t.Run("stopped: released once the process is gone", func(t *testing.T) {
		t.Parallel()
		x := setup(t)
		path := claimDBAt(t, x, "ses-1")
		recordSessions(t, x.p.Root, store.Session{Agent: "pj-l-01", Kind: "opencode", ID: "ses-1", Started: time.Now().Unix()})
		x.agent("w1:p3", "pj-l-01", "opencode", "idle")
		if !claimedAt(t, path, "ses-1") {
			t.Fatal("precondition: ses-1 is not claimed")
		}
		out, ok := x.stop("pj-l-01", "", false)
		if !ok {
			t.Fatal(out)
		}
		if claimedAt(t, path, "ses-1") {
			t.Errorf("ses-1 still claimed after the stop:\n%s", out)
		}
		contains(t, out, "released the suspended claim of session(s) ses-1", "the release is said")
	})
	t.Run("not stopped: kept", func(t *testing.T) {
		t.Parallel()
		x := setup(t)
		x.wait = shortWait
		path := claimDBAt(t, x, "ses-1")
		recordSessions(t, x.p.Root, store.Session{Agent: "pj-l-01", Kind: "opencode", ID: "ses-1", Started: time.Now().Unix()})
		p := x.agent("w1:p3", "pj-l-01", "opencode", "idle")
		x.f.Set(p.ID, func(p *mpane) { p.OnQuit = "stay" })
		out, ok := x.stop("pj-l-01", "", false)
		if ok {
			t.Fatalf("the stop must fail (the quit ignored):\n%s", out)
		}
		if !claimedAt(t, path, "ses-1") {
			t.Errorf("ses-1 released though the process never went:\n%s", out)
		}
		if strings.Contains(out, "released the suspended claim") {
			t.Errorf("a release was said for a stop that never confirmed the exit:\n%s", out)
		}
	})
	t.Run("a restart's stop half: released before the restart", func(t *testing.T) {
		t.Parallel()
		x := setupRunning(t, "deepseek")
		path := claimDBAt(t, x, "ses-1")
		recordSessions(t, x.p.Root, store.Session{Agent: "pj-l-01", Kind: "opencode", ID: "ses-1", Started: time.Now().Unix()})
		x.agent("w1:p3", "pj-l-01", "opencode", "idle")
		if !claimedAt(t, path, "ses-1") {
			t.Fatal("precondition: ses-1 is not claimed")
		}
		out, ok := x.restart(launch.Request{Agent: "pj-l-01"})
		if !ok {
			t.Fatal(out)
		}
		if claimedAt(t, path, "ses-1") {
			t.Errorf("ses-1 still claimed after the restart's stop half:\n%s", out)
		}
		contains(t, out, "released the suspended claim of session(s) ses-1", "the release is said")
		contains(t, x.startCall(), "--session ses-1", "the restart resumes the kept session")
	})
	t.Run("only the stopped agent's recorded ids: another agent's and an unrecorded claim are kept", func(t *testing.T) {
		t.Parallel()
		x := setup(t)
		path := claimDBAt(t, x, "ses-1")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range []struct{ id, title, dir string }{
			{"ses-2", "Obor job T-2/1/work", x.lane},
			{"ses-b", "Obor job T-3/1/work", "/other-proj-wt/L-01"},
		} {
			if _, err := db.Exec(`INSERT INTO session_v2 (id, title, directory, parent_id, time_suspended, resume_attempts) VALUES (?, ?, ?, NULL, 42, 1)`,
				row.id, row.title, row.dir); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		recordSessions(t, x.p.Root,
			store.Session{Agent: "pj-l-01", Kind: "opencode", ID: "ses-1", Started: time.Now().Unix()},
			store.Session{Agent: "pj-l-02", Kind: "opencode", ID: "ses-2", Started: time.Now().Unix()})
		x.agent("w1:p3", "pj-l-01", "opencode", "idle")
		for _, id := range []string{"ses-1", "ses-2", "ses-b"} {
			if !claimedAt(t, path, id) {
				t.Fatalf("precondition: %s is not claimed", id)
			}
		}
		out, ok := x.stop("pj-l-01", "", false)
		if !ok {
			t.Fatal(out)
		}
		if claimedAt(t, path, "ses-1") {
			t.Errorf("ses-1 (the stopped agent's recorded session) still claimed after the stop:\n%s", out)
		}
		if !claimedAt(t, path, "ses-2") {
			t.Errorf("ses-2 (another agent's recorded session) released by pj-l-01's stop:\n%s", out)
		}
		if !claimedAt(t, path, "ses-b") {
			t.Errorf("ses-b (no recorded id) released by pj-l-01's stop:\n%s", out)
		}
		contains(t, out, "released the suspended claim of session(s) ses-1", "the release is said")
		if strings.Contains(out, "ses-2") || strings.Contains(out, "ses-b") {
			t.Errorf("a release was said for ses-2 or ses-b:\n%s", out)
		}
	})
	t.Run("a kind with no claim release: untouched", func(t *testing.T) {
		t.Parallel()
		x := setup(t)
		path := claimDBAt(t, x, "ses-c")
		recordSessions(t, x.p.Root, store.Session{Agent: "pj-l-01", Kind: "claude", ID: "ses-c", Started: time.Now().Unix()})
		x.agent("w1:p3", "pj-l-01", "claude", "idle")
		out, ok := x.stop("pj-l-01", "", false)
		if !ok {
			t.Fatal(out)
		}
		if !claimedAt(t, path, "ses-c") {
			t.Errorf("ses-c released by a claude stop (no such call):\n%s", out)
		}
		if strings.Contains(out, "released the suspended claim") {
			t.Errorf("a release was said for a kind with none:\n%s", out)
		}
	})
}
