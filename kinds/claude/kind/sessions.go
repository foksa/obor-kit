package kind

// ListSessions (agents.SessionLister): Claude's saved sessions, one transcript per cwd under projects/<encoded>.
// Claude encodes a cwd's path into its project dir name (docs/research/disposable-sessions.md §1), so a listing
// decodes it against the caller's known paths and probe roots: a cwd under a project's lanes dir is a synthetic path
// under it, and a probe's under the probe root, which is all the prune's and the teardown's cwd rules read. A session
// takes its transcript, its tool results under <id>/ and its file history under file-history/<id>/.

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
		out = append(out, agents.SessionListing{ID: id, Transcript: f, Cwd: claudeCwd(filepath.Base(dir), known, probes),
			Bytes: agents.PathBytes(f) + agents.PathBytes(filepath.Join(dir, id)) +
				agents.PathBytes(filepath.Join(conf, "file-history", id))})
	}
	return out, nil
}

// claudeCwd is an encoded project dir's cwd: the longest of known and probes whose encoding is its prefix, else "".
// The suffix's own dashes stay one path segment, which is enough for an under-dir check.
func claudeCwd(dirName string, known, probes []string) string {
	paths := make([]string, 0, len(known)+len(probes))
	for _, p := range append(append([]string(nil), known...), probes...) {
		if p != "" {
			paths = append(paths, p)
		}
	}
	sort.SliceStable(paths, func(i, j int) bool { return len(claudeEnc(paths[i])) > len(claudeEnc(paths[j])) })
	for _, p := range paths {
		for _, form := range agents.PathForms(p) {
			enc := claudeEnc(form)
			if dirName == enc {
				return p
			}
			if strings.HasPrefix(dirName, enc+"-") {
				return filepath.Join(p, strings.TrimPrefix(dirName, enc+"-"))
			}
		}
	}
	// A probe root that is gone left its sessions in Claude's store: the encoded dir still says which one.
	for _, base := range agents.ProbeBases() {
		enc := claudeEnc(base)
		for _, prefix := range append(append([]string(nil), agents.ProbePrefixes...), "obor-agy-probe-", "obor-conf-probe-") {
			if strings.HasPrefix(dirName, enc+"-"+prefix) {
				return filepath.Join(base, strings.TrimPrefix(dirName, enc+"-"))
			}
		}
		if strings.HasPrefix(dirName, enc+"-claude-") && strings.Contains(dirName, "-scratchpad-") {
			return filepath.Join(base, strings.TrimPrefix(dirName, enc+"-"))
		}
	}
	return ""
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
