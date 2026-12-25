package kind_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// delete-session removes the session's Claude files and then its scratch folder: the <digits> folder under
// <CLAUDE_CODE_TMPDIR>/claude-<uid>/s/, after the transcript, and leaves other sessions' folders and the s folder alone.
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
	if err != nil || !strings.HasPrefix(said, "removed ") {
		t.Fatalf("delete-session = %q, %v; want removed", said, err)
	}
	if _, err := os.Lstat(tr); !os.IsNotExist(err) {
		t.Errorf("transcript still there: %v", err)
	}
	digitsDir := filepath.Join(fx.base, "s", "1001")
	if _, err := os.Lstat(digitsDir); !os.IsNotExist(err) {
		t.Errorf("the <digits> folder is still there: %v", err)
	}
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
		if err != nil || !strings.Contains(said, "; removed ") {
			t.Fatalf("delete-session = %q, %v; want removed", said, err)
		}
		if _, err := os.Lstat(filepath.Join(fx.base, "s", "555")); !os.IsNotExist(err) {
			t.Errorf("the <digits> folder is still there: %v", err)
		}
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("the link target's file removed: %v", err)
		}
	})
}

// A folder already gone is a success and the transcript is still removed; a failed scratch removal is an error and the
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
	t.Run("removal fails", func(t *testing.T) {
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
			t.Errorf("transcript still there after the scratch removal failed: %v", lerr)
		}
	})
}
