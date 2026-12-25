package kind

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

// claudeTempBase follows the docs' rule: CLAUDE_CODE_TMPDIR overrides the temp dir; else /tmp on macOS and TMPDIR
// (os.tmpdir) on Linux; Claude's /claude-<uid> folder is appended.
func TestClaudeTempBase(t *testing.T) {
	t.Parallel()
	uid := fmt.Sprintf("claude-%d", os.Getuid())
	var cases []struct {
		name string
		env  map[string]string
		want string
	}
	if runtime.GOOS == "darwin" {
		cases = []struct {
			name string
			env  map[string]string
			want string
		}{
			{"default", nil, filepath.Join("/tmp", uid)},
			{"TMPDIR does not move macOS's default", map[string]string{"TMPDIR": "/private/var/tmp"}, filepath.Join("/tmp", uid)},
			{"CLAUDE_CODE_TMPDIR overrides", map[string]string{"CLAUDE_CODE_TMPDIR": "/custom/tmp", "TMPDIR": "/private/var/tmp"},
				filepath.Join("/custom/tmp", uid)},
		}
	} else {
		cases = []struct {
			name string
			env  map[string]string
			want string
		}{
			{"default", nil, filepath.Join("/tmp", uid)},
			{"TMPDIR moves Linux's default", map[string]string{"TMPDIR": "/var/tmp"}, filepath.Join("/var/tmp", uid)},
			{"CLAUDE_CODE_TMPDIR overrides", map[string]string{"CLAUDE_CODE_TMPDIR": "/custom/tmp", "TMPDIR": "/var/tmp"},
				filepath.Join("/custom/tmp", uid)},
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := claudeTempBase(c.env); got != c.want {
				t.Errorf("claudeTempBase(%v) = %q, want %q", c.env, got, c.want)
			}
		})
	}
}

// other is fi with another user's uid.
type otherOwner struct{ os.FileInfo }

func (otherOwner) Sys() any { return &syscall.Stat_t{Uid: uint32(os.Getuid() + 1)} }

// ownedByMe accepts this user's file and refuses another user's.
func TestOwnedByMe(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !ownedByMe(fi) {
		t.Error("this user's own file is not ownedByMe")
	}
	if ownedByMe(otherOwner{fi}) {
		t.Error("another user's file is ownedByMe")
	}
}
