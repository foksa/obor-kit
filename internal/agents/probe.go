package agents

// Obor's probe roots: the throwaway dirs the live conformance labs and dialogs start agents in, and the temp dirs
// their CLIs use (docs/research/disposable-sessions.md §5). A session whose cwd is under one is a probe leftover;
// the kinds' session listings read them for the probe stores and session files they hold.

import (
	"os"
	"path/filepath"
	"strings"
)

// ProbePrefixes are the name prefixes obor's probes make under a temp dir (tests/conformance's labs and dialogs).
var ProbePrefixes = []string{"obc-", "obd-", "obdr-", "obt-", "obp-", "obrex-", "obrt-"}

// ProbeBases are the dirs probes are made in: os.TempDir(), /tmp and /Users/Shared, each in both path forms so a
// probe that named /var and one that named /private/var compare equal.
func ProbeBases() []string {
	var out []string
	seen := map[string]bool{}
	for _, b := range []string{os.TempDir(), "/tmp", "/Users/Shared"} {
		for _, form := range PathForms(b) {
			if form != "" && !seen[form] {
				seen[form] = true
				out = append(out, form)
			}
		}
	}
	return out
}

// ProbeName reports name is a probe dir's name under a temp base.
func ProbeName(name string) bool {
	for _, prefix := range ProbePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return strings.HasPrefix(name, "obor-agy-probe-") || strings.HasPrefix(name, "obor-conf-probe-")
}

// ProbeRoots are the machine's probe dirs that still exist under the temp bases (one entry per dir, though a temp
// base has two path forms).
func ProbeRoots() []string {
	var out []string
	seen := map[string]bool{}
	for _, base := range ProbeBases() {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !ProbeName(e.Name()) {
				continue
			}
			key := CleanPath(filepath.Join(base, e.Name()))
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, filepath.Join(base, e.Name()))
		}
	}
	return out
}

// IsProbeCwd reports cwd is under one of obor's temp probe roots: the labs' obc-/obd-/obt- prefixes, the dialogs'
// /tmp roots, agy's /Users/Shared probes, and Claude's scratchpad dirs.
func IsProbeCwd(cwd string) bool {
	if cwd == "" {
		return false
	}
	for _, base := range ProbeBases() {
		for _, b := range PathForms(base) {
			for _, c := range PathForms(cwd) {
				rel, err := filepath.Rel(b, c)
				if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					continue
				}
				first := rel
				if i := strings.IndexRune(rel, filepath.Separator); i >= 0 {
					first = rel[:i]
				}
				if ProbeName(first) {
					return true
				}
				if strings.HasPrefix(first, "claude-") && (strings.Contains(rel,
					string(filepath.Separator)+"scratchpad"+string(filepath.Separator)) ||
					strings.HasSuffix(rel, string(filepath.Separator)+"scratchpad")) {
					return true
				}
			}
		}
	}
	return false
}
