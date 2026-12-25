package kind

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// The call returns with the folder renamed while the remover has removed nothing yet: a remover that cannot finish
// never holds it.
func TestRemoveScratchDoesNotWaitForRemover(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	home, tmp := filepath.Join(root, "home"), filepath.Join(root, "tmp")
	env := map[string]string{"HOME": home, "CLAUDE_CODE_TMPDIR": tmp}
	base := filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))
	digitsDir := filepath.Join(base, "s", "1001")
	scratch := filepath.Join(digitsDir, "scratchpad")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scratch, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	said, err := removeScratchUsing(env, scratch, func(paths []string) error { got = paths; return nil })
	if err != nil || !strings.Contains(said, "is being removed") {
		t.Fatalf("removeScratchUsing = %q, %v; want the folder being removed", said, err)
	}
	realBase := base
	if r, rerr := filepath.EvalSymlinks(base); rerr == nil {
		realBase = r
	}
	want := filepath.Join(realBase, "s", "obor-deleted-1001")
	if len(got) != 1 || got[0] != want {
		t.Fatalf("remover paths %q, want [%s]", got, want)
	}
	if _, err := os.Lstat(digitsDir); !os.IsNotExist(err) {
		t.Errorf("the <digits> folder is still there after the call: %v", err)
	}
	if _, err := os.Stat(filepath.Join(want, "scratchpad", "f.txt")); err != nil {
		t.Errorf("the renamed folder's file is not there while the remover has not finished: %v", err)
	}
}

// An existing target name gets a free name of the same shape: the existing folder is passed as a leftover and the
// current one renamed to another name, never merged into it.
func TestRemoveScratchTargetExistsPicksFreeName(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	home, tmp := filepath.Join(root, "home"), filepath.Join(root, "tmp")
	env := map[string]string{"HOME": home, "CLAUDE_CODE_TMPDIR": tmp}
	base := filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))
	leftover := filepath.Join(base, "s", "obor-deleted-123")
	if err := os.MkdirAll(leftover, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leftover, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	digitsDir := filepath.Join(base, "s", "123")
	scratch := filepath.Join(digitsDir, "scratchpad")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scratch, "new.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	if _, err := removeScratchUsing(env, scratch, func(paths []string) error { got = paths; return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("remover paths %q, want the renamed folder and the leftover", got)
	}
	target := got[0]
	if !scratchDeletedRe.MatchString(filepath.Base(target)) || filepath.Base(target) == "obor-deleted-123" {
		t.Errorf("target %q: want a free obor-deleted-<digits> name, not the existing one", target)
	}
	realLeftover := leftover
	if r, err := filepath.EvalSymlinks(leftover); err == nil {
		realLeftover = r
	}
	if got[1] != realLeftover {
		t.Errorf("leftover %q, want %s", got[1], realLeftover)
	}
	if b, err := os.ReadFile(filepath.Join(leftover, "old.txt")); err != nil || string(b) != "old" {
		t.Errorf("leftover file = %q, %v; want old", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(target, "scratchpad", "new.txt")); err != nil || string(b) != "new" {
		t.Errorf("renamed folder's file = %q, %v; want new", b, err)
	}
}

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
