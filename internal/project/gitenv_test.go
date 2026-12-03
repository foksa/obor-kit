package project

import (
	"os"
	"slices"
	"testing"
)

// GitEnv is the environment of every git command obor runs: GIT_OPTIONAL_LOCKS=0 (a read takes no index.lock) over
// env, this process's environment when nil, an entry env has for it replaced, its argument untouched.
func TestGitEnv(t *testing.T) {
	t.Parallel()
	env := []string{"A=B", "GIT_OPTIONAL_LOCKS=1", "C=D"}
	if got, want := GitEnv(env), []string{"A=B", "C=D", GitOptionalLocksOff}; !slices.Equal(got, want) {
		t.Errorf("GitEnv(%q) = %q, want %q", env, got, want)
	}
	if want := []string{"A=B", "GIT_OPTIONAL_LOCKS=1", "C=D"}; !slices.Equal(env, want) {
		t.Errorf("GitEnv changed its argument: %q, want %q", env, want)
	}
	got := GitEnv(nil)
	if n := len(slices.DeleteFunc(slices.Clone(got), func(kv string) bool { return kv != GitOptionalLocksOff })); n != 1 {
		t.Errorf("GitEnv(nil) carries %s %d times, want once: %q", GitOptionalLocksOff, n, got)
	}
	if !slices.Contains(got, "PATH="+os.Getenv("PATH")) {
		t.Errorf("GitEnv(nil) drops this process's environment: %q", got)
	}
}
