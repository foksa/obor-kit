package kind

// ListSessions (agents.SessionLister): OpenCode's saved sessions from its database, with the bytes of their messages
// and parts. A probe lab keeps its own XDG data dir under the probe root: that store is read with the variables its
// delete needs.

import (
	"database/sql"
	"os"
	"path/filepath"

	"obor/internal/agents"
)

// ListSessions is agents.SessionLister: every session in XDG_DATA_HOME (else $HOME/.local/share) and in each probe's
// scratch XDG data dir.
func ListSessions(env func(string) string, known, probes []string) ([]agents.SessionListing, []string) {
	data := env("XDG_DATA_HOME")
	if data == "" {
		if h := env("HOME"); h != "" {
			data = filepath.Join(h, ".local", "share")
		}
	}
	found, warns := listOpencodeData(data, nil)
	for _, root := range probes {
		if dir := filepath.Join(root, "xdg", "data"); agents.IsDir(dir) {
			fs, ws := listOpencodeData(dir, scratchXDG(dir))
			found, warns = append(found, fs...), append(warns, ws...)
		}
	}
	return found, warns
}

// listOpencodeData is one XDG data dir's sessions, with storeEnv as the variables a delete of them needs.
func listOpencodeData(data string, storeEnv map[string]string) ([]agents.SessionListing, []string) {
	if data == "" {
		return nil, nil
	}
	path := filepath.Join(data, "opencode", "opencode.db")
	if _, err := os.Stat(path); err != nil {
		return nil, nil
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(500)")
	if err != nil {
		return nil, []string{"opencode: " + path + ": " + err.Error()}
	}
	defer db.Close()
	bytes := opencodeBytes(db)
	rows, err := db.Query("SELECT id, directory FROM session_v2")
	if err != nil {
		rows, err = db.Query("SELECT id, directory FROM session")
	}
	if err != nil {
		return nil, []string{"opencode: " + path + ": " + err.Error()}
	}
	defer rows.Close()
	var out []agents.SessionListing
	for rows.Next() {
		var id, dir string
		if err := rows.Scan(&id, &dir); err != nil {
			return nil, []string{"opencode: " + path + ": " + err.Error()}
		}
		if id == "" {
			continue
		}
		out = append(out, agents.SessionListing{ID: id, Cwd: dir, Bytes: bytes[id], Env: storeEnv})
	}
	if err := rows.Err(); err != nil {
		return nil, []string{"opencode: " + path + ": " + err.Error()}
	}
	return out, nil
}

// opencodeBytes is each session's merged messages, parts and session parts, the database's payload per session.
func opencodeBytes(db *sql.DB) map[string]int64 {
	out := map[string]int64{}
	for _, q := range []string{
		"SELECT session_id, SUM(length(cast(data as blob))) FROM session_message GROUP BY session_id",
		"SELECT session_id, SUM(length(cast(data as blob))) FROM part GROUP BY session_id",
		"SELECT session_id, SUM(length(cast(data as blob))) FROM session_part GROUP BY session_id",
	} {
		rows, err := db.Query(q)
		if err != nil {
			continue // a store at another schema: no bytes from this table
		}
		for rows.Next() {
			var id string
			var n int64
			if rows.Scan(&id, &n) == nil {
				out[id] += n
			}
		}
		rows.Close()
	}
	return out
}

// scratchXDG is a probe lab's XDG variables: its data dir is <root>/xdg/data and the other three are beside it.
func scratchXDG(data string) map[string]string {
	base := filepath.Dir(data)
	return map[string]string{
		"XDG_DATA_HOME":   data,
		"XDG_CONFIG_HOME": filepath.Join(base, "config"),
		"XDG_STATE_HOME":  filepath.Join(base, "state"),
		"XDG_CACHE_HOME":  filepath.Join(base, "cache"),
	}
}
