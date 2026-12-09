package kind

// ListSessions (agents.SessionLister): pi's session files in its agent dir, and every session file under a probe
// dir (a probe start gives pi its own --session-dir there). A session is the file, named by its first line.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"obor/internal/agents"
)

// ListSessions is agents.SessionLister: every session file in PI_CODING_AGENT_DIR (else $HOME/.pi/agent) and under
// each probe root.
func ListSessions(env func(string) string, known, probes []string) ([]agents.SessionListing, []string) {
	dir := env("PI_CODING_AGENT_DIR")
	if dir == "" {
		if h := env("HOME"); h != "" {
			dir = filepath.Join(h, ".pi", "agent")
		}
	}
	var out []agents.SessionListing
	seen := map[string]bool{}
	add := func(file string) {
		file = agents.CleanPath(file)
		if seen[file] {
			return
		}
		line, ok := agents.FirstLine(file)
		if !ok {
			return
		}
		id, cwd, ok := piSessionLine(line)
		if !ok {
			return
		}
		seen[file] = true
		out = append(out, agents.SessionListing{ID: id, Cwd: cwd, Transcript: file, Bytes: agents.PathBytes(file)})
	}
	if dir != "" {
		files, _ := filepath.Glob(filepath.Join(dir, "sessions", "*", "*.jsonl"))
		for _, f := range files {
			add(f)
		}
	}
	for _, root := range probes {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, ".jsonl") {
				add(p)
			}
			return nil
		})
	}
	return out, nil
}

// piSessionLine is a pi session file's first line: its session id and cwd, for a line that is a session header.
func piSessionLine(line string) (id, cwd string, ok bool) {
	var l struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Cwd  string `json:"cwd"`
	}
	if json.Unmarshal([]byte(line), &l) != nil || l.Type != "session" || l.ID == "" {
		return "", "", false
	}
	return l.ID, l.Cwd, true
}
