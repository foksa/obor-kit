package kind

// ListSessions (agents.SessionLister): Codex's saved threads from its newest state database, with the bytes each
// thread's history holds, and a Codex with no state database's recent rollouts. A guardian helper thread is Codex's
// own, not obor's, and is left out. A probe lab keeps its own CODEX_HOME under the probe root: that store is read
// with the variable its delete needs.

import (
	"database/sql"
	"encoding/json"
	"path/filepath"

	_ "modernc.org/sqlite" // the state and thread-history databases, cgo-free as in internal/store

	"obor/internal/agents"
)

// ListSessions is agents.SessionLister: every thread in CODEX_HOME (else $HOME/.codex) and in each probe's scratch
// home.
func ListSessions(env func(string) string, known, probes []string) ([]agents.SessionListing, []string) {
	home := env("CODEX_HOME")
	if home == "" {
		if h := env("HOME"); h != "" {
			home = filepath.Join(h, ".codex")
		}
	}
	found, warns := listCodexHome(home, nil)
	for _, root := range probes {
		if dir := filepath.Join(root, "codex-home"); agents.IsDir(dir) {
			fs, ws := listCodexHome(dir, map[string]string{"CODEX_HOME": dir})
			found, warns = append(found, fs...), append(warns, ws...)
		}
	}
	return found, warns
}

// listCodexHome is one Codex home's threads, with storeEnv as the variables a delete of them needs (nil: the user's).
func listCodexHome(home string, storeEnv map[string]string) ([]agents.SessionListing, []string) {
	if home == "" {
		return nil, nil
	}
	history, warns := codexHistory(home)
	state := agents.NewestVersioned(home, "state_", ".sqlite")
	if state == "" {
		return codexRollouts(home, storeEnv), warns
	}
	db, err := openRO(state)
	if err != nil {
		return codexRollouts(home, storeEnv), append(warns, "codex: "+state+": "+err.Error())
	}
	defer db.Close()
	rows, err := db.Query("SELECT id, cwd, source, rollout_path FROM threads")
	if err != nil {
		return codexRollouts(home, storeEnv), append(warns, "codex: "+state+": "+err.Error())
	}
	defer rows.Close()
	var out []agents.SessionListing
	for rows.Next() {
		var id, cwd, source, rollout string
		if err := rows.Scan(&id, &cwd, &source, &rollout); err != nil {
			return codexRollouts(home, storeEnv), append(warns, "codex: "+state+": "+err.Error())
		}
		if id == "" || codexGuardian(source) {
			continue
		}
		out = append(out, agents.SessionListing{ID: id, Cwd: cwd, Transcript: rollout,
			Bytes: agents.PathBytes(rollout) + history[id], Env: storeEnv})
	}
	if err := rows.Err(); err != nil {
		return codexRollouts(home, storeEnv), append(warns, "codex: "+state+": "+err.Error())
	}
	return out, warns
}

// codexGuardian reports source names Codex's own guardian helper thread (source {"subagent":{"other":"guardian"}}).
func codexGuardian(source string) bool {
	var s struct {
		Subagent *struct {
			Other string `json:"other"`
		} `json:"subagent"`
	}
	return json.Unmarshal([]byte(source), &s) == nil && s.Subagent != nil && s.Subagent.Other == "guardian"
}

// codexHistory is the bytes each thread's items hold in Codex's newest thread-history database.
func codexHistory(home string) (map[string]int64, []string) {
	out := map[string]int64{}
	path := agents.NewestVersioned(home, "thread_history_", ".sqlite")
	if path == "" {
		return out, nil
	}
	db, err := openRO(path)
	if err != nil {
		return out, []string{"codex: " + path + ": " + err.Error()}
	}
	defer db.Close()
	rows, err := db.Query("SELECT thread_id, SUM(length(cast(item_json as blob))) FROM thread_items GROUP BY thread_id")
	if err != nil {
		return out, []string{"codex: " + path + ": " + err.Error()}
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return out, []string{"codex: " + path + ": " + err.Error()}
		}
		out[id] = n
	}
	if err := rows.Err(); err != nil {
		return out, []string{"codex: " + path + ": " + err.Error()}
	}
	return out, nil
}

// codexRollouts is the fallback for a Codex with no state database: its rollout files, each an agent's own session
// when its first line says source cli with no parent thread.
func codexRollouts(home string, storeEnv map[string]string) []agents.SessionListing {
	files, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	var out []agents.SessionListing
	for _, f := range files {
		line, ok := agents.FirstLine(f)
		if !ok {
			continue
		}
		id, cwd, ok := codexMeta(line)
		if !ok {
			continue
		}
		out = append(out, agents.SessionListing{ID: id, Cwd: cwd, Transcript: f, Bytes: agents.PathBytes(f),
			Env: storeEnv})
	}
	return out
}

// codexMeta is a rollout first line's session id and cwd for an agent's own session only.
func codexMeta(line string) (id, cwd string, ok bool) {
	var l struct {
		Type    string `json:"type"`
		Payload struct {
			ID             string          `json:"id"`
			Cwd            string          `json:"cwd"`
			Source         json.RawMessage `json:"source"`
			ParentThreadID string          `json:"parent_thread_id"`
		} `json:"payload"`
	}
	if json.Unmarshal([]byte(line), &l) != nil || l.Type != "session_meta" || l.Payload.ID == "" ||
		l.Payload.ParentThreadID != "" {
		return "", "", false
	}
	var source string
	if json.Unmarshal(l.Payload.Source, &source) != nil || source != "cli" {
		return "", "", false
	}
	return l.Payload.ID, l.Payload.Cwd, true
}

// openRO opens a sqlite database read-only, with a short busy timeout: a CLI may hold it for a moment.
func openRO(path string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(500)")
}
