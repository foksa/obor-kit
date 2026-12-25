package kind_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/kinds/claude/kind"
)

// scratchFx is one test's isolated Claude home and temp base: CLAUDE_CODE_TMPDIR is fx.tmp, so Claude's temp base is
// fx.tmp/claude-<uid> and never the real /private/tmp/claude-<uid>.
type scratchFx struct {
	t    *testing.T
	root string
	home string
	tmp  string
	base string
}

func newScratchFx(t *testing.T) *scratchFx {
	t.Helper()
	root := t.TempDir()
	home, tmp := filepath.Join(root, "home"), filepath.Join(root, "tmp")
	return &scratchFx{t: t, root: root, home: home, tmp: tmp,
		base: filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))}
}

func (x *scratchFx) env() map[string]string {
	return map[string]string{"HOME": x.home, "CLAUDE_CODE_TMPDIR": x.tmp}
}

// transcript is id's transcript path under the project's Claude config dir.
func (x *scratchFx) transcript(id string) string {
	return filepath.Join(x.home, ".claude", "projects", "-scratch-test", id+".jsonl")
}

// scratch is the scratchpad path of the <digits> folder.
func (x *scratchFx) scratch(digits string) string {
	return filepath.Join(x.base, "s", digits, "scratchpad")
}

func (x *scratchFx) file(path string) {
	x.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		x.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		x.t.Fatal(err)
	}
}

// del runs the kind's delete-session for id, transcript and scratch with this fixture's env.
func (x *scratchFx) del(id, transcript, scratch string) (string, error) {
	req, _ := json.Marshal(map[string]any{"version": 1, "env": x.env(), "id": id, "transcript": transcript,
		"scratch": scratch})
	b, err := kind.Handle("delete-session", req)
	if err != nil {
		return "", err
	}
	var r struct {
		Said string `json:"said"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	return r.Said, nil
}

// waitGone waits for path to be gone: the detached remover finishes soon after a successful call.
func waitGone(t *testing.T, path, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s %s still there after 5s: %v", what, path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// delete-session removes the session's Claude files and then its scratch folder: the <digits> folder under
// <CLAUDE_CODE_TMPDIR>/claude-<uid>/s/ is renamed for a detached removal, after the transcript, and other sessions'
// folders and the s folder are left alone.
func TestDeleteSessionScratchRemovesDigitsFolder(t *testing.T) {
	t.Parallel()
	fx := newScratchFx(t)
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	tr := fx.transcript(id)
	fx.file(tr)
	scratch := fx.scratch("1001")
	fx.file(filepath.Join(scratch, "file.txt"))
	other := fx.scratch("2002")
	fx.file(filepath.Join(other, "keep.txt"))
	sentinel := filepath.Join(fx.base, "s", "keep.txt")
	fx.file(sentinel)

	said, err := fx.del(id, tr, scratch)
	if err != nil || !strings.HasPrefix(said, "removed ") || !strings.Contains(said, "its scratch folder is being removed") {
		t.Fatalf("delete-session = %q, %v; want removed and the scratch folder being removed", said, err)
	}
	if _, err := os.Lstat(tr); !os.IsNotExist(err) {
		t.Errorf("transcript still there: %v", err)
	}
	digitsDir := filepath.Join(fx.base, "s", "1001")
	if _, err := os.Lstat(digitsDir); !os.IsNotExist(err) {
		t.Errorf("the <digits> folder is still there after the call: %v", err)
	}
	waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1001"), "the renamed <digits> folder")
	for _, keep := range []string{filepath.Join(other, "keep.txt"), sentinel} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s removed: %v", keep, err)
		}
	}
}

// Every path that is not <temp base>/s/<digits>/scratchpad (a .., outside the base, wrong depth, non-digit name, the
// base itself, s itself, empty) removes nothing and the reply says so.
func TestDeleteSessionScratchRefusesInvalidPaths(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	for _, c := range []struct {
		name  string
		why   string
		setup func(t *testing.T, fx *scratchFx) (scratch, victim string)
	}{
		{"empty", "no scratch path", func(t *testing.T, fx *scratchFx) (string, string) { return "", "" }},
		{".. in the path", "not a Claude scratchpad path", func(t *testing.T, fx *scratchFx) (string, string) {
			victim := filepath.Join(fx.scratch("123"), "keep.txt")
			fx.file(victim)
			return fx.base + "/s/123/../123/scratchpad", victim
		}},
		{"outside the base", "not in the Claude temp directory", func(t *testing.T, fx *scratchFx) (string, string) {
			p := filepath.Join(fx.root, "elsewhere", "s", "123", "scratchpad")
			victim := filepath.Join(p, "keep.txt")
			fx.file(victim)
			return p, victim
		}},
		{"wrong depth", "not a Claude scratchpad path", func(t *testing.T, fx *scratchFx) (string, string) {
			p := filepath.Join(fx.base, "s", "123", "extra", "scratchpad")
			victim := filepath.Join(p, "keep.txt")
			fx.file(victim)
			return p, victim
		}},
		{"non-digit name", "not a Claude scratchpad path", func(t *testing.T, fx *scratchFx) (string, string) {
			p := filepath.Join(fx.base, "s", "12a", "scratchpad")
			victim := filepath.Join(p, "keep.txt")
			fx.file(victim)
			return p, victim
		}},
		{"the base itself", "not a Claude scratchpad path", func(t *testing.T, fx *scratchFx) (string, string) {
			victim := filepath.Join(fx.base, "keep.txt")
			fx.file(victim)
			return fx.base, victim
		}},
		{"s itself", "not a Claude scratchpad path", func(t *testing.T, fx *scratchFx) (string, string) {
			victim := filepath.Join(fx.base, "s", "keep.txt")
			fx.file(victim)
			return filepath.Join(fx.base, "s"), victim
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fx := newScratchFx(t)
			scratch, victim := c.setup(t, fx)
			said, err := fx.del(id, "", scratch)
			if err != nil {
				t.Fatalf("delete-session: %v", err)
			}
			if !strings.Contains(said, "its scratch folder not removed: "+c.why) {
				t.Errorf("said = %q, want its scratch folder not removed: %s", said, c.why)
			}
			if victim != "" {
				if _, err := os.Stat(victim); err != nil {
					t.Errorf("%s removed: %v", victim, err)
				}
			}
		})
	}
}

// A symlink in place of the <digits> folder or the scratchpad folder removes nothing (the link and its target stay);
// a symlink inside the folder is removed with the folder and its target is untouched.
func TestDeleteSessionScratchSymlinks(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	t.Run("the <digits> folder is a symlink", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		target := filepath.Join(fx.root, "target")
		keep := filepath.Join(target, "scratchpad", "keep.txt")
		fx.file(keep)
		link := filepath.Join(fx.base, "s", "999")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		said, err := fx.del(id, "", filepath.Join(link, "scratchpad"))
		if err != nil || !strings.Contains(said, "its scratch folder not removed: the 999 folder is a symlink") {
			t.Fatalf("delete-session = %q, %v; want refused symlink", said, err)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("the link target's file removed: %v", err)
		}
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the <digits> symlink removed: %v %v", fi, err)
		}
	})
	t.Run("the scratchpad folder is a symlink", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		target := filepath.Join(fx.root, "target")
		keep := filepath.Join(target, "keep.txt")
		fx.file(keep)
		digitsDir := filepath.Join(fx.base, "s", "777")
		if err := os.MkdirAll(digitsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(digitsDir, "scratchpad")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		said, err := fx.del(id, "", link)
		if err != nil || !strings.Contains(said, "its scratch folder not removed: the scratchpad folder is a symlink") {
			t.Fatalf("delete-session = %q, %v; want refused symlink", said, err)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("the link target's file removed: %v", err)
		}
		if _, err := os.Lstat(digitsDir); err != nil {
			t.Errorf("the <digits> folder removed: %v", err)
		}
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the scratchpad symlink removed: %v %v", fi, err)
		}
	})
	t.Run("a symlink inside the folder", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		target := filepath.Join(fx.root, "target")
		keep := filepath.Join(target, "keep.txt")
		fx.file(keep)
		scratch := fx.scratch("555")
		fx.file(filepath.Join(scratch, "file.txt"))
		if err := os.Symlink(target, filepath.Join(scratch, "link")); err != nil {
			t.Fatal(err)
		}
		said, err := fx.del(id, "", scratch)
		if err != nil || !strings.Contains(said, "; its scratch folder is being removed") {
			t.Fatalf("delete-session = %q, %v; want the scratch folder being removed", said, err)
		}
		if _, err := os.Lstat(filepath.Join(fx.base, "s", "555")); !os.IsNotExist(err) {
			t.Errorf("the <digits> folder is still there: %v", err)
		}
		waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-555"), "the renamed <digits> folder")
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("the link target's file removed: %v", err)
		}
	})
}

// A folder already gone is a success and the transcript is still removed; a failed rename is an error and the
// transcript was already removed.
func TestDeleteSessionScratchGoneAndFailure(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	t.Run("already gone", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		tr := fx.transcript(id)
		fx.file(tr)
		said, err := fx.del(id, tr, fx.scratch("333"))
		if err != nil || !strings.Contains(said, "nothing of its scratch folder left") {
			t.Fatalf("delete-session = %q, %v; want nothing of its scratch folder left", said, err)
		}
		if _, err := os.Lstat(tr); !os.IsNotExist(err) {
			t.Errorf("transcript still there: %v", err)
		}
	})
	t.Run("rename fails", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		tr := fx.transcript(id)
		fx.file(tr)
		scratch := fx.scratch("444")
		fx.file(filepath.Join(scratch, "file.txt"))
		sDir := filepath.Join(fx.base, "s")
		if err := os.Chmod(sDir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(sDir, 0o755) }()
		_, err := fx.del(id, tr, scratch)
		if err == nil {
			t.Fatal("delete-session succeeded with an unwritable scratch base")
		}
		if _, lerr := os.Lstat(tr); !os.IsNotExist(lerr) {
			t.Errorf("transcript still there after the scratch rename failed: %v", lerr)
		}
		if _, lerr := os.Lstat(filepath.Join(sDir, "444")); lerr != nil {
			t.Errorf("the <digits> folder is gone after the failed rename: %v", lerr)
		}
	})
}

// A leftover from before (obor-deleted-<digits>, a plain folder of this user) is removed with the next delete; a
// symlink or file of that name, a name of another shape, and any other entry in s/ are left untouched (a symlink's
// target too).
func TestDeleteSessionScratchLeftovers(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	t.Run("a leftover from before", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		old := filepath.Join(fx.base, "s", "obor-deleted-999")
		fx.file(filepath.Join(old, "old.txt"))
		scratch := fx.scratch("1001")
		fx.file(filepath.Join(scratch, "file.txt"))
		said, err := fx.del(id, "", scratch)
		if err != nil || !strings.Contains(said, "its scratch folder is being removed") {
			t.Fatalf("delete-session = %q, %v; want the scratch folder being removed", said, err)
		}
		if _, err := os.Lstat(filepath.Join(fx.base, "s", "1001")); !os.IsNotExist(err) {
			t.Errorf("the <digits> folder is still there: %v", err)
		}
		waitGone(t, old, "the old leftover")
		waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1001"), "the renamed <digits> folder")
	})
	t.Run("not leftovers", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		target := filepath.Join(fx.root, "target")
		fx.file(filepath.Join(target, "keep.txt"))
		link := filepath.Join(fx.base, "s", "obor-deleted-12")
		fx.file(filepath.Join(fx.base, "s", "obor-deleted-11")) // a plain file
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		otherName := filepath.Join(fx.base, "s", "obor-deleted-x")
		fx.file(filepath.Join(otherName, "keep.txt"))
		other := filepath.Join(fx.base, "s", "keep")
		fx.file(filepath.Join(other, "keep.txt"))
		scratch := fx.scratch("1001")
		fx.file(filepath.Join(scratch, "file.txt"))
		if _, err := fx.del(id, "", scratch); err != nil {
			t.Fatal(err)
		}
		waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1001"), "the renamed <digits> folder")
		for _, keep := range []string{filepath.Join(target, "keep.txt"), filepath.Join(otherName, "keep.txt"),
			filepath.Join(other, "keep.txt"), filepath.Join(fx.base, "s", "obor-deleted-11")} {
			if _, err := os.Stat(keep); err != nil {
				t.Errorf("%s removed: %v", keep, err)
			}
		}
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the leftover-shaped symlink removed: %v %v", fi, err)
		}
	})
	t.Run("a target name that exists", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		target := filepath.Join(fx.base, "s", "obor-deleted-123")
		fx.file(filepath.Join(target, "old.txt"))
		scratch := fx.scratch("123")
		fx.file(filepath.Join(scratch, "new.txt"))
		if _, err := fx.del(id, "", scratch); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(fx.base, "s", "123")); !os.IsNotExist(err) {
			t.Errorf("the <digits> folder is still there: %v", err)
		}
		waitGone(t, target, "the old leftover")
		waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1231"), "the renamed <digits> folder")
	})
	t.Run("a non-folder target name stays", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		file := filepath.Join(fx.base, "s", "obor-deleted-12")
		fx.file(file)
		scratch := fx.scratch("12")
		fx.file(filepath.Join(scratch, "new.txt"))
		if _, err := fx.del(id, "", scratch); err != nil {
			t.Fatal(err)
		}
		waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-121"), "the renamed <digits> folder")
		if _, err := os.Stat(file); err != nil {
			t.Errorf("the file at the target name removed: %v", err)
		}
	})
	t.Run("a symlink target name stays", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		target := filepath.Join(fx.root, "target")
		fx.file(filepath.Join(target, "keep.txt"))
		link := filepath.Join(fx.base, "s", "obor-deleted-12")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		scratch := fx.scratch("12")
		fx.file(filepath.Join(scratch, "new.txt"))
		if _, err := fx.del(id, "", scratch); err != nil {
			t.Fatal(err)
		}
		waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-121"), "the renamed <digits> folder")
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("the symlink at the target name removed: %v %v", fi, err)
		}
		if _, err := os.Stat(filepath.Join(target, "keep.txt")); err != nil {
			t.Errorf("the symlink target's file removed: %v", err)
		}
	})
}

// Replay after a crash: neither folder is there, or only the renamed one: a success (the leftover renamed folder is
// passed to the remover).
func TestDeleteSessionScratchReplay(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	t.Run("only the renamed folder", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		leftover := filepath.Join(fx.base, "s", "obor-deleted-456")
		fx.file(filepath.Join(leftover, "file.txt"))
		said, err := fx.del(id, "", fx.scratch("456"))
		if err != nil || !strings.Contains(said, "its scratch folder is being removed") {
			t.Fatalf("delete-session = %q, %v; want success with the folder being removed", said, err)
		}
		waitGone(t, leftover, "the renamed leftover")
	})
	t.Run("neither folder", func(t *testing.T) {
		t.Parallel()
		fx := newScratchFx(t)
		said, err := fx.del(id, "", fx.scratch("457"))
		if err != nil || !strings.Contains(said, "nothing of its scratch folder left") {
			t.Fatalf("delete-session = %q, %v; want success with nothing left", said, err)
		}
	})
}

// The detached remover gives the owner u+rwx to each directory that lacks it, top down, before removing the paths:
// a file in a 0500 directory, nested 0500 directories and content of a 0000 directory are all removed.
func TestDeleteSessionScratchReadOnlyDirectories(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, fx *scratchFx, scratch string)
	}{
		{"a file in a 0500 directory", func(t *testing.T, fx *scratchFx, scratch string) {
			fx.file(filepath.Join(scratch, "file.txt"))
			if err := os.Chmod(scratch, 0o500); err != nil {
				t.Fatal(err)
			}
		}},
		{"nested 0500 in 0500", func(t *testing.T, fx *scratchFx, scratch string) {
			inner := filepath.Join(scratch, "inner")
			fx.file(filepath.Join(inner, "file.txt"))
			if err := os.Chmod(inner, 0o500); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(scratch, 0o500); err != nil {
				t.Fatal(err)
			}
		}},
		{"a 0000 directory with content", func(t *testing.T, fx *scratchFx, scratch string) {
			fx.file(filepath.Join(scratch, "content", "file.txt"))
			if err := os.Chmod(scratch, 0o000); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fx := newScratchFx(t)
			scratch := fx.scratch("1001")
			if err := os.MkdirAll(scratch, 0o755); err != nil {
				t.Fatal(err)
			}
			c.setup(t, fx, scratch)
			defer func() {
				_ = filepath.Walk(filepath.Join(fx.base, "s"), func(p string, fi os.FileInfo, err error) error {
					if err == nil && fi.IsDir() {
						_ = os.Chmod(p, 0o755)
					}
					return nil
				})
			}()
			said, err := fx.del(id, "", scratch)
			if err != nil || !strings.Contains(said, "its scratch folder is being removed") {
				t.Fatalf("delete-session = %q, %v; want the scratch folder being removed", said, err)
			}
			waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1001"), "the renamed <digits> folder")
		})
	}
}

// A symlink inside the folder to a 0500 directory outside is removed without following it: the target and its mode
// stay.
func TestDeleteSessionScratchSymlinkToReadOnlyDirectory(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	fx := newScratchFx(t)
	outside := filepath.Join(fx.root, "outside")
	fx.file(filepath.Join(outside, "keep.txt"))
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(outside, 0o755) }()
	scratch := fx.scratch("1001")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(scratch, "link")); err != nil {
		t.Fatal(err)
	}
	said, err := fx.del(id, "", scratch)
	if err != nil || !strings.Contains(said, "its scratch folder is being removed") {
		t.Fatalf("delete-session = %q, %v; want the scratch folder being removed", said, err)
	}
	waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1001"), "the renamed <digits> folder")
	fi, err := os.Stat(outside)
	if err != nil {
		t.Fatalf("the symlink's target removed: %v", err)
	}
	if fi.Mode().Perm() != 0o500 {
		t.Errorf("the symlink's target mode = %o, want 500", fi.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(outside, "keep.txt")); err != nil {
		t.Errorf("the symlink target's file removed: %v", err)
	}
}

// A file inside hard-linked to one outside with mode 0444 is not chmodded: the outside file stays with mode 0444.
func TestDeleteSessionScratchHardLinkMode(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	fx := newScratchFx(t)
	outside := filepath.Join(fx.root, "outside.txt")
	fx.file(outside)
	if err := os.Chmod(outside, 0o444); err != nil {
		t.Fatal(err)
	}
	scratch := fx.scratch("1001")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(outside, filepath.Join(scratch, "link.txt")); err != nil {
		t.Fatal(err)
	}
	said, err := fx.del(id, "", scratch)
	if err != nil || !strings.Contains(said, "its scratch folder is being removed") {
		t.Fatalf("delete-session = %q, %v; want the scratch folder being removed", said, err)
	}
	waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1001"), "the renamed <digits> folder")
	fi, err := os.Stat(outside)
	if err != nil {
		t.Fatalf("the hard link's outside file removed: %v", err)
	}
	if fi.Mode().Perm() != 0o444 {
		t.Errorf("the outside file's mode = %o, want 444", fi.Mode().Perm())
	}
}

// A folder path with a space, a quote and a leading dash inside it is removed, the paths arriving as arguments and
// never spliced into the script's text.
func TestDeleteSessionScratchNamesNeedQuoting(t *testing.T) {
	t.Parallel()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	fx := newScratchFx(t)
	scratch := fx.scratch("1001")
	fx.file(filepath.Join(scratch, `-rf dir with space and 'quote'`, `-file with space and "quote"`))
	said, err := fx.del(id, "", scratch)
	if err != nil || !strings.Contains(said, "its scratch folder is being removed") {
		t.Fatalf("delete-session = %q, %v; want the scratch folder being removed", said, err)
	}
	waitGone(t, filepath.Join(fx.base, "s", "obor-deleted-1001"), "the renamed <digits> folder")
}
