package kind

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // claims.go's driver: the sqlite database below, cgo-free as in internal/store
)

// OpenCode's background service (serve --service, started by any opencode command without --standalone) resumes
// at its boot every root session whose time_suspended is set: the claim a turn takes at its start and only a
// terminal event releases, so a process that ends mid-turn (a stop, a kill) leaves one behind and the service
// replays the dead worker in its directory (docs/research/opencode-service-resume.md). ReleaseClaimsAt and
// ReleaseOrphanClaimsAt clear such claims in OpenCode's database with the one UPDATE opencode's own
// store.release runs (packages/core/src/session/store.ts:233 at v2.2.0: time_suspended NULL, resume_attempts 0,
// only a claimed row), keeping the session: a later obor start may still resume it with --session. The write is
// into OpenCode's private schema (time_suspended and resume_attempts are the 2.2.0 columns), so it fails soft:
// a missing database, a missing column (another OpenCode version) or a busy database comes back as the caller's
// one warning and releases nothing past it.

// claimBusyTimeout is the sqlite busy timeout of a claim write: the database is WAL and a live OpenCode process
// may hold it briefly; 5 s is the research doc's bound (docs/research/opencode-service-resume.md §3).
const claimBusyTimeout = 5 * time.Second

// claimTimeout bounds one claim write or read: past it the release is said and given up, never a hang in a stop.
const claimTimeout = 10 * time.Second

// claimReleaseSQL clears one session's claim, opencode's store.release as SQL.
const claimReleaseSQL = `UPDATE session_v2 SET time_suspended = NULL, resume_attempts = 0 WHERE id = ? AND time_suspended IS NOT NULL`

// DBPath is OpenCode's database under env: $XDG_DATA_HOME/opencode/opencode.db, else
// $HOME/.local/share/opencode/opencode.db (its global data dir); "" when env names neither.
func DBPath(env func(string) string) string {
	if env == nil {
		env = os.Getenv
	}
	if d := env("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "opencode", "opencode.db")
	}
	if h := env("HOME"); h != "" {
		return filepath.Join(h, ".local", "share", "opencode", "opencode.db")
	}
	return ""
}

// ReleaseClaimsAt clears the claim of each id in the database at path (a session id as recorded, or a path
// naming one: its base name without extension), in order, and names those it released. A failure (no database,
// another schema, a busy database) is the one warning and stops the batch: released holds what was cleared
// before it. No id, or an unclaimed or unknown one, releases nothing and warns nothing.
func ReleaseClaimsAt(path string, ids []string) (released []string, warning string) {
	db, warn := openClaimsDB(path, false)
	if db == nil {
		return nil, warn
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), claimTimeout)
	defer cancel()
	return releaseByIDs(ctx, db, path, ids)
}

// releaseByIDs is the one claim release both paths share (a stop's ReleaseClaimsAt and the startup sweep's
// ReleaseOrphanClaimsAt): it clears the claim of each id in ids, in order, and names those it released. A
// failure is the one warning and stops the batch: released holds what was cleared before it.
func releaseByIDs(ctx context.Context, db *sql.DB, path string, ids []string) (released []string, warning string) {
	for _, id := range ids {
		id = claimSessionID(id)
		if id == "" {
			continue
		}
		res, err := db.ExecContext(ctx, claimReleaseSQL, id)
		if err != nil {
			return released, fmt.Sprintf("cannot release the opencode claim of session %s in %s: %v (the background service may resume it)", id, path, err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			released = append(released, id)
		}
	}
	return released, ""
}

// ReleaseOrphanClaimsAt is the startup sweep, under the one rule both release paths share: a claim is
// released only for a session id recorded (by this project, for this kind) that keep (the sessions of live
// panes' agents) does not name. A claimed root session whose id recorded does not name is never released —
// another project's worker shares this database, and the owner's own TUI in this project's checkout has a
// claim too — and is counted in left, so the caller can say how many it left (no ids needed). Title and
// directory never decide. A failure is the one warning, as ReleaseClaimsAt's. No database is no failure
// here: with no database there is no claimed session to sweep, and serve starts on machines that never ran
// OpenCode say nothing.
func ReleaseOrphanClaimsAt(path string, recorded, keep []string) (released []string, left int, warning string) {
	db, warn := openClaimsDB(path, true)
	if db == nil {
		return nil, 0, warn
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), claimTimeout)
	defer cancel()
	rows, err := db.QueryContext(ctx, `SELECT id FROM session_v2 WHERE time_suspended IS NOT NULL AND parent_id IS NULL`)
	if err != nil {
		return nil, 0, fmt.Sprintf("cannot read the claimed opencode sessions in %s: %v (the background service may resume a dead worker)", path, err)
	}
	var found []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, fmt.Sprintf("cannot read the claimed opencode sessions in %s: %v (the background service may resume a dead worker)", path, err)
		}
		found = append(found, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, 0, fmt.Sprintf("cannot read the claimed opencode sessions in %s: %v (the background service may resume a dead worker)", path, err)
	}
	rows.Close()
	rec := map[string]bool{}
	for _, id := range recorded {
		if id = claimSessionID(id); id != "" {
			rec[id] = true
		}
	}
	kept := map[string]bool{}
	for _, id := range keep {
		kept[claimSessionID(id)] = true
	}
	var ids []string
	for _, id := range found {
		switch {
		case !rec[id]:
			left++
		case !kept[id]:
			ids = append(ids, id)
		}
	}
	released, warning = releaseByIDs(ctx, db, path, ids)
	return released, left, warning
}

// claimSessionID is a session id as recorded (a bare id), or a path naming one (its base name without its
// extension: a terminal may report a session by its transcript's path).
func claimSessionID(id string) string {
	id = strings.TrimSpace(id)
	if strings.Contains(id, "/") {
		base := filepath.Base(id)
		return strings.TrimSuffix(base, filepath.Ext(base))
	}
	return id
}

// claimURIPath escapes what a file: URI's path cannot hold as is (a '#' or '?' in it ends the path early).
var claimURIPath = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")

// openClaimsDB is path's database, read-write (never created: mode=rw) under the busy timeout, on one
// connection. A missing path, or one env names none of, is the warning (nil, warn): nothing is created.
// silentMissing: that absence is no warning (nil, ""): the orphan sweep on a machine with no database.
func openClaimsDB(path string, silentMissing bool) (*sql.DB, string) {
	if path == "" {
		if silentMissing {
			return nil, ""
		}
		return nil, "no opencode db path (no HOME or XDG_DATA_HOME): claims not released"
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			if silentMissing {
				return nil, ""
			}
			return nil, fmt.Sprintf("no opencode db at %s: claims not released", path)
		}
		return nil, fmt.Sprintf("opencode db %s: %v: claims not released", path, err)
	}
	dsn := "file:" + claimURIPath.Replace(path) + fmt.Sprintf("?mode=rw&_pragma=busy_timeout(%d)", claimBusyTimeout.Milliseconds())
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Sprintf("opencode db %s: %v: claims not released", path, err)
	}
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), claimTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Sprintf("opencode db %s: %v: claims not released", path, err)
	}
	return db, ""
}

// claimEnv is in.Env as a lookup (a request's env snapshot).
func claimEnv(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

// releaseClaimsReply is a claim release's reply: the released ids, and the one warning when nothing (more)
// could be released.
func releaseClaimsReply(released []string, warning string) map[string]any {
	if released == nil {
		released = []string{}
	}
	return map[string]any{"released": released, "warning": warning}
}

// releaseClaims answers release-claims: ReleaseClaimsAt on the database env names, for in.IDs.
func releaseClaims(in request) map[string]any {
	released, warning := ReleaseClaimsAt(DBPath(claimEnv(in.Env)), in.IDs)
	return releaseClaimsReply(released, warning)
}

// releaseOrphanClaims answers release-orphan-claims: ReleaseOrphanClaimsAt on the database env names, for
// in.Recorded (this project's recorded session ids for the kind) keeping in.Keep (the sessions live panes'
// agents own). The reply also counts left: the claimed sessions no recorded id named, left alone.
func releaseOrphanClaims(in request) map[string]any {
	released, left, warning := ReleaseOrphanClaimsAt(DBPath(claimEnv(in.Env)), in.Recorded, in.Keep)
	reply := releaseClaimsReply(released, warning)
	reply["left"] = left
	return reply
}
