package checks

import (
	"testing"

	"obor/internal/background"
)

// runsGit tells a git process from the rest of the table: by its executable's name, and by a git path in its command
// (a path with a space leaves only its first word in Comm).
func TestRunsGit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		p    background.Proc
		want bool
	}{
		{"plain git", background.Proc{Comm: "git", Command: "git cat-file --batch"}, true},
		{"a git by path", background.Proc{Comm: "/usr/bin/git", Command: "/usr/bin/git status"}, true},
		{"a git under a path with a space", background.Proc{Comm: "/tmp/Git",
			Command: "/tmp/Git Tools/git cat-file --batch"}, true},
		{"a renamed argv[0]", background.Proc{Comm: "gtool", Command: "gtool cat-file --batch"}, false},
		{"a non-git path with git as a directory", background.Proc{Comm: "/opt/gitx/tool",
			Command: "/opt/gitx/tool --serve"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := runsGit(c.p); got != c.want {
				t.Errorf("runsGit(%+v) = %v, want %v", c.p, got, c.want)
			}
		})
	}
}
