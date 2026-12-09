package kind_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"obor/kinds/opencode/kind"
)

// claimsDB is a temp opencode database at path with session_v2's 2.2.0 columns (id, title, directory,
// parent_id, time_suspended, resume_attempts), claimed rows as given (id, title, dir, parent, attempts;
// a claim of 0 leaves time_suspended NULL).
func claimsDB(t *testing.T, path string, rows ...struct {
	id, title, dir, parent string
	claim, attempts        int
}) string {
	t.Helper()
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT, directory TEXT, parent_id TEXT, time_suspended INTEGER, resume_attempts INTEGER)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		var claim any
		if r.claim != 0 {
			claim = r.claim
		}
		var parent any
		if r.parent != "" {
			parent = r.parent
		}
		if _, err := db.Exec(`INSERT INTO session_v2 (id, title, directory, parent_id, time_suspended, resume_attempts) VALUES (?, ?, ?, ?, ?, ?)`,
			r.id, r.title, r.dir, parent, claim, r.attempts); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// claimOf is id's (time_suspended is set, resume_attempts) in the database at path.
func claimOf(t *testing.T, path, id string) (claimed bool, attempts int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var suspended, att sql.NullInt64
	if err := db.QueryRow(`SELECT time_suspended, resume_attempts FROM session_v2 WHERE id = ?`, id).Scan(&suspended, &att); err != nil {
		t.Fatal(err)
	}
	return suspended.Valid, int(att.Int64)
}

// Release clears a claimed session's claim (its attempts too), leaves an unclaimed session and another id
// alone, and keeps every row.
func TestReleaseClaims(t *testing.T) {
	path := claimsDB(t, filepath.Join(t.TempDir(), "opencode.db"),
		struct {
			id, title, dir, parent string
			claim, attempts        int
		}{"ses-1", "Obor job T-1/1/work", "/wt/L-01", "", 42, 3},
		struct {
			id, title, dir, parent string
			claim, attempts        int
		}{"ses-2", "Obor job T-1/1/work", "/wt/L-01", "", 0, 0},
		struct {
			id, title, dir, parent string
			claim, attempts        int
		}{"ses-3", "mine", "/elsewhere", "", 42, 1},
	)
	released, warning := kind.ReleaseClaimsAt(path, []string{"ses-1", "ses-2", "ses-gone"})
	if warning != "" || !slices.Equal(released, []string{"ses-1"}) {
		t.Fatalf("ReleaseClaimsAt = %q, %q; want ses-1 released, no warning", released, warning)
	}
	if claimed, attempts := claimOf(t, path, "ses-1"); claimed || attempts != 0 {
		t.Errorf("ses-1 after: claimed %v attempts %d, want released with attempts 0", claimed, attempts)
	}
	if claimed, _ := claimOf(t, path, "ses-2"); claimed {
		t.Error("ses-2 (unclaimed) gained a claim")
	}
	if claimed, attempts := claimOf(t, path, "ses-3"); !claimed || attempts != 1 {
		t.Errorf("ses-3 (another id) = claimed %v attempts %d, want untouched", claimed, attempts)
	}
}

// A missing database and a database of another schema (no time_suspended column) release nothing and say so
// once, with no error up; the missing database is not created.
func TestReleaseClaimsFailSoft(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "opencode", "opencode.db")
	released, warning := kind.ReleaseClaimsAt(missing, []string{"ses-1"})
	if len(released) != 0 || !strings.Contains(warning, "no opencode db") {
		t.Errorf("missing db: released %q warning %q; want none released and the missing db said", released, warning)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Errorf("the missing db was created (%v): a release creates nothing", err)
	}
	// The orphan sweep on a machine with no database has nothing to sweep and says nothing (serve's start).
	if released, left, warning := kind.ReleaseOrphanClaimsAt(missing, nil, nil); len(released) != 0 || left != 0 || warning != "" {
		t.Errorf("orphans with no db: released %q left %d warning %q; want none, 0 left and silence", released, left, warning)
	}

	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, title TEXT)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	released, warning = kind.ReleaseClaimsAt(path, []string{"ses-1"})
	if len(released) != 0 || !strings.Contains(warning, "cannot release") {
		t.Errorf("missing column: released %q warning %q; want none released and the failure said", released, warning)
	}
	released, left, warning := kind.ReleaseOrphanClaimsAt(path, nil, nil)
	if len(released) != 0 || left != 0 || !strings.Contains(warning, "cannot read the claimed") {
		t.Errorf("orphans in a db of another schema: released %q left %d warning %q; want none released, 0 left and the failure said", released, left, warning)
	}
}

// The backstop's rule: only a claimed root session whose id this project recorded (recorded) and no live
// pane's agent owns (keep) is released. Title and directory never decide: another project's claimed
// "Obor job" session and a claimed session under this project's own worktrees with no fact are kept and
// counted in left; a recorded live session and a child session's claim are kept (not counted left).
func TestReleaseOrphanClaims(t *testing.T) {
	wt := filepath.Join(t.TempDir(), "proj-wt")
	row := func(id, title, dir, parent string, claim int) struct {
		id, title, dir, parent string
		claim, attempts        int
	} {
		return struct {
			id, title, dir, parent string
			claim, attempts        int
		}{id, title, dir, parent, claim, 2}
	}
	path := claimsDB(t, filepath.Join(t.TempDir(), "opencode.db"),
		row("ses-orphan", "Obor job T-9/1/work", filepath.Join(wt, "L-01"), "", 42),
		row("ses-by-dir", "a title of its own", filepath.Join(wt, "L-02"), "", 42),
		row("ses-b", "Obor job T-10/1/work", "/other-proj-wt/L-01", "", 42),
		row("ses-live", "Obor job T-8/1/work", filepath.Join(wt, "L-01"), "", 42),
		row("ses-other", "mine", "/elsewhere", "", 42),
		row("ses-child", "Obor job T-9/1/work", filepath.Join(wt, "L-01"), "ses-orphan", 42),
		row("ses-free", "Obor job T-7/1/work", filepath.Join(wt, "L-01"), "", 0),
	)
	recorded := []string{"ses-orphan", "ses-live", "ses-child", "ses-free"}
	released, left, warning := kind.ReleaseOrphanClaimsAt(path, recorded, []string{"ses-live"})
	if warning != "" || !slices.Equal(released, []string{"ses-orphan"}) {
		t.Fatalf("ReleaseOrphanClaimsAt = %q, %d, %q; want only ses-orphan released", released, left, warning)
	}
	if left != 3 {
		t.Errorf("left = %d, want 3 (ses-by-dir, ses-b, ses-other: claimed, no recorded id)", left)
	}
	for id, want := range map[string]bool{"ses-orphan": false, "ses-by-dir": true, "ses-b": true, "ses-live": true, "ses-other": true, "ses-child": true, "ses-free": false} {
		if claimed, _ := claimOf(t, path, id); claimed != want {
			t.Errorf("%s claimed %v, want %v", id, claimed, want)
		}
	}
}

// DBPath is the XDG data dir's opencode database, else HOME's .local/share one; neither named: none.
func TestDBPath(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := kind.DBPath(env(map[string]string{"HOME": "/h", "XDG_DATA_HOME": "/x"})); got != "/x/opencode/opencode.db" {
		t.Errorf("DBPath with XDG_DATA_HOME = %q, want /x/opencode/opencode.db", got)
	}
	if got := kind.DBPath(env(map[string]string{"HOME": "/h"})); got != "/h/.local/share/opencode/opencode.db" {
		t.Errorf("DBPath with HOME alone = %q, want the .local/share path", got)
	}
	if got := kind.DBPath(env(map[string]string{})); got != "" {
		t.Errorf("DBPath with neither = %q, want none", got)
	}
}
