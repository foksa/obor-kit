package kind

// ListSessions (agents.SessionLister): agy's conversations from its summaries database, with the conversation db and
// brain dir each takes; a brain dir the summaries do not name is a conversation too (its cwd is not known then).

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // the summaries database, cgo-free as in internal/store

	"obor/internal/agents"
)

// ListSessions is agents.SessionLister: every conversation under $HOME/.gemini/antigravity-cli.
func ListSessions(env func(string) string, known, probes []string) ([]agents.SessionListing, []string) {
	home := env("HOME")
	if home == "" {
		return nil, nil
	}
	base := filepath.Join(home, ".gemini", "antigravity-cli")
	dirs, _ := filepath.Glob(filepath.Join(base, "brain", "*"))
	byID := map[string]string{} // id → cwd
	for _, d := range dirs {
		byID[filepath.Base(d)] = ""
	}
	var warns []string
	summaries := filepath.Join(base, "conversation_summaries.db")
	if _, err := os.Stat(summaries); err == nil {
		db, err := sql.Open("sqlite", "file:"+summaries+"?mode=ro&_pragma=busy_timeout(500)")
		if err != nil {
			warns = append(warns, "agy: "+summaries+": "+err.Error())
		} else {
			rows, err := db.Query("SELECT conversation_id, workspace_uris FROM conversation_summaries")
			if err != nil {
				warns = append(warns, "agy: "+summaries+": "+err.Error())
			} else {
				for rows.Next() {
					var id, uris string
					if rows.Scan(&id, &uris) != nil || id == "" {
						continue
					}
					byID[id] = agyCwd(uris)
				}
				rows.Close()
			}
			db.Close()
		}
	}
	out := make([]agents.SessionListing, 0, len(byID))
	for id, cwd := range byID {
		if id == "" {
			continue
		}
		out = append(out, agents.SessionListing{ID: id, Cwd: cwd,
			Bytes: agents.PathBytes(filepath.Join(base, "conversations", id+".db")) +
				agents.PathBytes(filepath.Join(base, "brain", id))})
	}
	return out, warns
}

// agyCwd is the first workspace URI in a conversation summary as a path.
func agyCwd(uris string) string {
	var list []string
	if json.Unmarshal([]byte(uris), &list) != nil {
		return ""
	}
	for _, u := range list {
		p := strings.TrimPrefix(u, "file://")
		if un, err := url.PathUnescape(p); err == nil {
			p = un
		}
		if p != "" {
			return p
		}
	}
	return ""
}
