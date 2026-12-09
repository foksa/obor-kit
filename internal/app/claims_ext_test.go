package app_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// claimFixture is serve's start sweep fixture: r's env HOME holds an opencode database whose claimed root
// sessions are rows (id, title, dir), and it returns the database path. claimedAt reads one id's claim back.
func claimFixture(t *testing.T, r *loopRig, rows ...struct{ id, title, dir string }) string {
	t.Helper()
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
	for _, row := range rows {
		if _, err := db.Exec(`INSERT INTO session_v2 (id, title, directory, parent_id, time_suspended, resume_attempts) VALUES (?, ?, ?, NULL, 42, 1)`,
			row.id, row.title, row.dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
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

// Serve's start with another project's claimed "Obor job" session (this project recorded no fact for it —
// the shared opencode database holds every project's sessions): the claim is kept, and the sweep says it
// left 1 claimed session with no fact of this project.
func TestServeStartLeavesOtherProjectsClaimedSession(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		path := claimFixture(t, r, struct{ id, title, dir string }{"ses-b", "Obor job T-2/1/work", "/other-proj-wt/L-01"})
		if !claimedAt(t, path, "ses-b") {
			t.Fatal("precondition: ses-b is not claimed")
		}

		r.start()
		r.waitFor("the left line", func() bool {
			return strings.Contains(r.out.String(), "left 1 claimed session(s) with no session fact of this project")
		})

		if !claimedAt(t, path, "ses-b") {
			t.Error("ses-b (another project's, no fact here) was released at serve's start")
		}
		if strings.Contains(r.out.String(), "released the suspended claim of session(s) ses-b") {
			t.Error("a release of ses-b was said for another project's session")
		}
	})
}

// Serve's start with this project's recorded claimed session whose agent has no live pane: the claim is
// released (said in serve's log).
func TestServeStartReleasesRecordedOrphanClaim(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		path := claimFixture(t, r, struct{ id, title, dir string }{"ses-orphan", "Obor job T-9/1/work", r.lane})
		r.p.SessionOf("pj-old", "opencode", "ses-orphan", "/t/ses-orphan.jsonl")
		if !claimedAt(t, path, "ses-orphan") {
			t.Fatal("precondition: ses-orphan is not claimed")
		}

		r.start()
		r.waitFor("the release line", func() bool {
			return strings.Contains(r.out.String(), "released the suspended claim of session(s) ses-orphan")
		})

		if claimedAt(t, path, "ses-orphan") {
			t.Error("ses-orphan (recorded here, no live pane) still claimed after serve's start")
		}
	})
}

// Serve's start with this project's recorded claimed session whose agent has a live pane (the terminal
// reports no session for the pane: the agent's being live is what keeps it): the claim is kept, and neither
// a release nor a left count is said for it (it matches a recorded id).
func TestServeStartKeepsLivePanesRecordedClaim(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		path := claimFixture(t, r, struct{ id, title, dir string }{"ses-live", "Obor job T-8/1/work", r.lane})
		r.p.SessionOf("pj-l-09", "opencode", "ses-live", "/t/ses-live.jsonl")
		live := agentPane("w1:p9", "pj-l-09", r.lane)
		live.Agent, live.Group = "opencode", "proj"
		r.addPane(live)
		if !claimedAt(t, path, "ses-live") {
			t.Fatal("precondition: ses-live is not claimed")
		}

		r.start()
		r.waitFor("the live agent sampled", func() bool {
			for _, a := range r.app.Status().Project.Agents {
				if a.Name == "pj-l-09" {
					return true
				}
			}
			return false
		})

		if !claimedAt(t, path, "ses-live") {
			t.Error("ses-live (recorded, its agent live) was released at serve's start")
		}
		if strings.Contains(r.out.String(), "released the suspended claim of session(s) ses-live") {
			t.Error("a release of ses-live was said for a live agent's session")
		}
		if strings.Contains(r.out.String(), "left 1 claimed session(s)") {
			t.Errorf("ses-live was counted as left though a fact here records it:\n%s", r.out.String())
		}
	})
}

// Serve's start with a labelled pane at its shell (no agent running in it) and its agent's recorded
// session claimed: the claim is released (a pane at its shell is not a live agent).
func TestServeStartReleasesClaimOfPaneAtShell(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		path := claimFixture(t, r, struct{ id, title, dir string }{"ses-shell", "Obor job T-7/1/work", r.lane})
		r.p.SessionOf("pj-l-09", "opencode", "ses-shell", "/t/ses-shell.jsonl")
		shell := agentPane("w1:p9", "pj-l-09", r.lane)
		shell.Agent, shell.Group = "", "proj"
		r.addPane(shell)
		if !claimedAt(t, path, "ses-shell") {
			t.Fatal("precondition: ses-shell is not claimed")
		}

		r.start()
		r.waitFor("the release line", func() bool {
			return strings.Contains(r.out.String(), "released the suspended claim of session(s) ses-shell")
		})

		if claimedAt(t, path, "ses-shell") {
			t.Error("ses-shell (its agent's pane is at its shell) still claimed after serve's start")
		}
	})
}

// Serve's start with a claimed session under this project's own directory and no fact here (the owner's
// own TUI in this checkout): the claim is kept, said as left.
func TestServeStartLeavesUnrecordedClaimInOwnDir(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := newLoopRig(t)
		path := claimFixture(t, r, struct{ id, title, dir string }{"ses-tui", "my own work", r.lane})
		if !claimedAt(t, path, "ses-tui") {
			t.Fatal("precondition: ses-tui is not claimed")
		}

		r.start()
		r.waitFor("the left line", func() bool {
			return strings.Contains(r.out.String(), "left 1 claimed session(s) with no session fact of this project")
		})

		if !claimedAt(t, path, "ses-tui") {
			t.Error("ses-tui (under this project, no fact here) was released at serve's start")
		}
		if strings.Contains(r.out.String(), "released the suspended claim of session(s) ses-tui") {
			t.Error("a release of ses-tui was said for an unrecorded session")
		}
	})
}
