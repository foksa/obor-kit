package sessions

import (
	"sort"

	"obor/internal/agents"
	"obor/internal/project"
)

// Discover lists every saved session of the kinds listers name, by kind name, with the environment env names (HOME,
// XDG_DATA_HOME, CODEX_HOME, CLAUDE_CONFIG_DIR, PI_CODING_AGENT_DIR); warnings are stores a kind could not read (the
// rest is still read). known are the paths a Claude transcript's encoded project dir is decoded against: each
// project's lanes and role worktrees and every existing directory under its lanes dir. probes are the probe dirs
// whose scratch stores and session files are read too (nil: none). Discovery only reads: nothing is deleted.
func Discover(env project.Env, known, probes []string, listers map[string]agents.SessionLister) ([]Found, []string) {
	names := make([]string, 0, len(listers))
	for name := range listers {
		names = append(names, name)
	}
	sort.Strings(names)
	var found []Found
	var warns []string
	for _, name := range names {
		ls, ws := listers[name](env.Get, known, probes)
		for _, l := range ls {
			found = append(found, Found{Kind: name, ID: l.ID, Cwd: l.Cwd, Ambiguous: l.Ambiguous, Transcript: l.Transcript,
				Bytes: l.Bytes, Env: l.Env, Probe: IsProbeCwd(l.Cwd)})
		}
		warns = append(warns, ws...)
	}
	found = dedupe(found)
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].Kind != found[j].Kind {
			return found[i].Kind < found[j].Kind
		}
		return found[i].ID < found[j].ID
	})
	return found, warns
}

// dedupe is found without the same kind, id and transcript twice (the user's store and a probe's may name one).
func dedupe(found []Found) []Found {
	seen := map[string]bool{}
	var out []Found
	for _, f := range found {
		key := f.Kind + "\x00" + f.ID + "\x00" + agents.CleanPath(f.Transcript)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}

// ProbeSessions are found's sessions under root: by a cwd under it or a transcript under it (a probe's Claude
// transcript is placed under the probe root by its kind's listing, so its cwd is enough). The probe teardown
// (tests/conformance) uses it to take exactly the sessions under its throwaway dir.
func ProbeSessions(found []Found, root string) []Found {
	var out []Found
	for _, f := range found {
		if agents.UnderDir(root, f.Cwd) || agents.UnderDir(root, f.Transcript) {
			out = append(out, f)
		}
	}
	return out
}

// probeRoots are the machine's probe dirs that still exist (agents.ProbeRoots).
func probeRoots() []string { return agents.ProbeRoots() }

// IsProbeCwd reports cwd is under one of obor's temp probe roots (agents.IsProbeCwd).
func IsProbeCwd(cwd string) bool { return agents.IsProbeCwd(cwd) }
