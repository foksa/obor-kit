package kind

// ListSessions (agents.SessionLister): Claude's saved sessions, one transcript per cwd under projects/<encoded>.
// Claude encodes a cwd's path into its project dir name (docs/research/disposable-sessions.md §1), so a listing
// matches the encoded dir against the caller's known worktree paths first: a transcript in a worktree subdirectory
// reads as a path in that worktree, and one matching two or more worktrees reads ambiguous (kept). Matching none,
// it falls back to the probe roots, which is all the prune's and the teardown's cwd rules read. A session takes its
// transcript, its tool results under <id>/ and its file history under file-history/<id>/.

import (
	"path/filepath"
	"sort"
	"strings"

	"obor/internal/agents"
)

// ListSessions is agents.SessionLister: every Claude session in CLAUDE_CONFIG_DIR (else $HOME/.claude), and the
// warnings of a config dir it could not read.
func ListSessions(env func(string) string, known, probes []string) ([]agents.SessionListing, []string) {
	conf := env("CLAUDE_CONFIG_DIR")
	if conf == "" {
		if home := env("HOME"); home != "" {
			conf = filepath.Join(home, ".claude")
		}
	}
	if conf == "" {
		return nil, nil
	}
	files, _ := filepath.Glob(filepath.Join(conf, "projects", "*", "*.jsonl"))
	var out []agents.SessionListing
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if id == "" {
			continue
		}
		dir := filepath.Dir(f)
		cwd, ambiguous := claudeCwd(filepath.Base(dir), known, probes)
		out = append(out, agents.SessionListing{ID: id, Transcript: f, Cwd: cwd, Ambiguous: ambiguous,
			Bytes: agents.PathBytes(f) + agents.PathBytes(filepath.Join(dir, id)) +
				agents.PathBytes(filepath.Join(conf, "file-history", id))})
	}
	return out, nil
}

// claudeCwd is an encoded project dir's cwd, and whether it is ambiguous: the one known worktree whose encoding
// the dir equals or starts with (followed by "-"), else, matching none, the longest probe root on the same terms,
// else a gone probe root's base, else "". Matching two or more distinct known worktrees is ambiguous ("", true):
// kept, never planned. A match's suffix stays one dashed segment, which is enough for an under-worktree check.
func claudeCwd(dirName string, known, probes []string) (string, bool) {
	var match string
	matches := 0
	seen := map[string]bool{}
	for _, p := range known {
		if p == "" {
			continue
		}
		if key := agents.CleanPath(p); seen[key] {
			continue
		} else {
			seen[key] = true
		}
		for _, form := range agents.PathForms(p) {
			enc := claudeEnc(form)
			if dirName == enc {
				match, matches = p, matches+1
				break
			}
			if strings.HasPrefix(dirName, enc+"-") {
				match, matches = filepath.Join(p, strings.TrimPrefix(dirName, enc+"-")), matches+1
				break
			}
		}
		if matches > 1 {
			return "", true
		}
	}
	if matches == 1 {
		return match, false
	}
	paths := make([]string, 0, len(probes))
	for _, p := range probes {
		if p != "" {
			paths = append(paths, p)
		}
	}
	sort.SliceStable(paths, func(i, j int) bool { return len(claudeEnc(paths[i])) > len(claudeEnc(paths[j])) })
	for _, p := range paths {
		for _, form := range agents.PathForms(p) {
			enc := claudeEnc(form)
			if dirName == enc {
				return p, false
			}
			if strings.HasPrefix(dirName, enc+"-") {
				return filepath.Join(p, strings.TrimPrefix(dirName, enc+"-")), false
			}
		}
	}
	// A probe root that is gone left its sessions in Claude's store: the encoded dir still says which one.
	for _, base := range agents.ProbeBases() {
		enc := claudeEnc(base)
		for _, prefix := range append(append([]string(nil), agents.ProbePrefixes...), "obor-agy-probe-", "obor-conf-probe-") {
			if strings.HasPrefix(dirName, enc+"-"+prefix) {
				return filepath.Join(base, strings.TrimPrefix(dirName, enc+"-")), false
			}
		}
		if strings.HasPrefix(dirName, enc+"-claude-") && strings.Contains(dirName, "-scratchpad-") {
			return filepath.Join(base, strings.TrimPrefix(dirName, enc+"-")), false
		}
	}
	return "", false
}

// claudeEnc is Claude's project dir name for cwd: every character that is not a letter or a digit is a dash.
func claudeEnc(cwd string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '-'
	}, cwd)
}
