package shown

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// place is a test's own folders, resolved: base stands for the temp folder, out for a folder outside it.
type place struct{ root, base, out string }

func newPlace(t *testing.T) place {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := place{filepath.Join(top, "root"), filepath.Join(top, "tmp"), filepath.Join(top, "out")}
	for _, dir := range []string{p.root, p.base, p.out} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func (p place) bases() []string { return []string{p.base} }

// put shows the files as one page at at.
func (p place) put(t *testing.T, task string, at time.Time, files ...string) Shown {
	t.Helper()
	sh, err := Put(p.root, Show{File: files[0], More: files[1:], Agent: "ag", Task: task}, at)
	if err != nil {
		t.Fatal(err)
	}
	return sh
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A delete removes a temporary original and leaves every other one, the page goes either way, and staying says before
// it which: a file goes only under a temp base, outside every git checkout and obor project, at the path it was shown.
func TestDeleteOriginals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		file func(p place) string                       // the file to show
		then func(t *testing.T, p place, file string)   // what happens to it after the show
		mark func(p place) string                       // a file that makes a folder a checkout or a project
		left func(p place, file string) (kept []string) // the files that stay (none: the original goes)
	}{
		{name: "a file in a temp base goes", file: func(p place) string { return filepath.Join(p.base, "s", "a.txt") }},
		{name: "one changed since it was shown goes", file: func(p place) string { return filepath.Join(p.base, "a.txt") },
			then: func(t *testing.T, _ place, file string) { write(t, file, []byte("changed")) }},
		{name: "a file outside every temp base stays", file: func(p place) string { return filepath.Join(p.out, "a.txt") },
			left: func(_ place, file string) []string { return []string{file} }},
		{name: "a sibling whose name starts with the base's stays", file: func(p place) string { return filepath.Join(p.base+"foo", "a.txt") },
			left: func(_ place, file string) []string { return []string{file} }},
		{name: "a file in a git checkout in a temp base stays", file: func(p place) string { return filepath.Join(p.base, "co", "sub", "a.txt") },
			mark: func(p place) string { return filepath.Join(p.base, "co", ".git", "HEAD") },
			left: func(_ place, file string) []string { return []string{file} }},
		{name: "one in a git worktree stays", file: func(p place) string { return filepath.Join(p.base, "wt", "sub", "a.txt") },
			mark: func(p place) string { return filepath.Join(p.base, "wt", ".git") },
			left: func(_ place, file string) []string { return []string{file} }},
		{name: "one in an obor project there stays", file: func(p place) string { return filepath.Join(p.base, "pj", "sub", "a.txt") },
			mark: func(p place) string { return filepath.Join(p.base, "pj", ".obor", "config.json") },
			left: func(_ place, file string) []string { return []string{file} }},
		{name: "a temp base inside a git checkout: its files stay", file: func(p place) string { return filepath.Join(p.base, "a.txt") },
			mark: func(p place) string { return filepath.Join(filepath.Dir(p.base), ".git") },
			left: func(_ place, file string) []string { return []string{file} }},
		{name: "a path with a folder that became a symlink to a project's folder stays", file: func(p place) string { return filepath.Join(p.base, "s", "a.txt") },
			mark: func(p place) string { return filepath.Join(p.base, "pj", ".git") },
			then: func(t *testing.T, p place, file string) {
				write(t, filepath.Join(p.base, "pj", "sub", "a.txt"), []byte("the project's"))
				must(t, os.RemoveAll(filepath.Dir(file)))
				must(t, os.Symlink(filepath.Join(p.base, "pj", "sub"), filepath.Dir(file)))
			},
			left: func(p place, file string) []string {
				return []string{file, filepath.Join(p.base, "pj", "sub", "a.txt")}
			}},
		{name: "a symlink now at the path stays, and what it names", file: func(p place) string { return filepath.Join(p.base, "a.txt") },
			then: func(t *testing.T, p place, file string) {
				must(t, os.Remove(file))
				must(t, os.Symlink(write(t, filepath.Join(p.base, "b.txt"), []byte("b")), file))
			},
			left: func(p place, file string) []string { return []string{file, filepath.Join(p.base, "b.txt")} }},
		{name: "a folder now at the path stays", file: func(p place) string { return filepath.Join(p.base, "a.txt") },
			then: func(t *testing.T, _ place, file string) {
				must(t, os.Remove(file))
				must(t, os.Mkdir(file, 0o755)) // empty: os.Remove would take it
			},
			left: func(_ place, file string) []string { return []string{file} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newPlace(t)
			if c.mark != nil {
				write(t, c.mark(p), nil)
			}
			file := write(t, c.file(p), []byte("hello"))
			sh := p.put(t, "T-01", time.Now(), file)
			if sh.Path != file {
				t.Fatalf("precondition: shown at %s, want %s", sh.Path, file)
			}
			if c.then != nil {
				c.then(t, p, file)
			}
			var left []string
			if c.left != nil {
				left = c.left(p, file)
			}
			for _, path := range append([]string{file}, left...) {
				if _, err := os.Lstat(path); err != nil {
					t.Fatalf("precondition: %v", err)
				}
			}
			if got, want := sh.staying(p.bases()) == 1, len(left) > 0; got != want {
				t.Errorf("staying says it stays: %v, want %v", got, want)
			}
			if err := deletePages(p.root, []string{sh.ID}, p.bases()); err != nil {
				t.Fatal(err)
			}
			if got := files(t, p.root); len(got) != 0 {
				t.Errorf("the page's files stay: %v", got)
			}
			if len(left) == 0 {
				sweepGone(t, file)
				sweepThere(t, filepath.Dir(file)) // folders stay, also empty ones
			}
			for _, path := range left {
				sweepThere(t, path)
			}
		})
	}
}

// Each original of a page of several is decided for itself; the ones that stay are counted in the list's answer.
func TestDeleteOriginalsOfSeveral(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	svg := func(path string) string { return write(t, path, []byte("<svg/>")) }
	a, b := svg(filepath.Join(p.base, "a.svg")), svg(filepath.Join(p.base, "s", "b.svg"))
	c, d := svg(filepath.Join(p.out, "c.svg")), svg(filepath.Join(p.base, "d.svg"))
	all, some := p.put(t, "", time.Now(), a, b), p.put(t, "", time.Now(), c, d)
	if got := []int{all.staying(p.bases()), some.staying(p.bases())}; !slices.Equal(got, []int{0, 1}) {
		t.Errorf("staying = %v, want 0 and 1", got)
	}
	must(t, deletePages(p.root, []string{all.ID, some.ID}, p.bases()))
	for _, path := range []string{a, b, d} {
		sweepGone(t, path)
	}
	sweepThere(t, c)
}

// A missing original is no error and counts as none that stays; one that cannot be removed keeps its page, which the
// error names, and the other pages go; the sweep does the same.
func TestOriginalsThatCannotGo(t *testing.T) {
	t.Parallel()
	old := time.Now().Add(-31 * 24 * time.Hour)
	for _, c := range []struct {
		name   string
		remove func(p place, ids []string) string
	}{
		{"delete", func(p place, ids []string) string { return fmt.Sprint(deletePages(p.root, ids, p.bases())) }},
		{"sweep", func(p place, _ []string) string {
			return strings.Join(sweepDir(Dir(p.root), time.Now(), p.bases()), "\n")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newPlace(t)
			missing := write(t, filepath.Join(p.base, "missing.txt"), []byte("m"))
			stuck := write(t, filepath.Join(p.base, "locked", "stuck.txt"), []byte("s"))
			free := write(t, filepath.Join(p.base, "free.txt"), []byte("f"))
			var pages []Shown
			for _, file := range []string{missing, stuck, free} {
				pages = append(pages, p.put(t, "T-01", old, file))
			}
			must(t, os.Remove(missing))
			if n := pages[0].staying(p.bases()); n != 0 {
				t.Errorf("staying of a missing one = %d, want 0", n)
			}
			must(t, os.Chmod(filepath.Dir(stuck), 0o555))
			t.Cleanup(func() { _ = os.Chmod(filepath.Dir(stuck), 0o755) })

			said := c.remove(p, []string{pages[0].ID, pages[1].ID, pages[2].ID})
			if want := fmt.Sprintf("page %s %q stays: remove %s: ", pages[1].ID, "stuck.txt", stuck); !strings.Contains(said, want) {
				t.Errorf("said %q, want %q in it", said, want)
			}
			if strings.Contains(said, pages[0].ID) || strings.Contains(said, pages[2].ID) {
				t.Errorf("said %q, want no other page named", said)
			}
			if got, want := files(t, p.root), []string{pages[1].ID + ".1", pages[1].ID + ".json"}; !slices.Equal(got, want) {
				t.Errorf("left %v, want the stuck page's %v", got, want)
			}
			sweepThere(t, stuck)
			sweepGone(t, free)
		})
	}
}

// Two pages of one file: deleting one takes the file and leaves the other's copy readable.
func TestDeleteOneOfTwoPagesOfAFile(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	file := write(t, filepath.Join(p.base, "a.txt"), []byte("hello"))
	one, two := p.put(t, "T-01", time.Now(), file), p.put(t, "T-02", time.Now(), file)
	if one.ID == two.ID {
		t.Fatal("precondition: one page, want two")
	}
	must(t, deletePages(p.root, []string{one.ID}, p.bases()))
	sweepGone(t, file)
	f, _, err := Open(p.root, two.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b := make([]byte, 5)
	if _, err := f.Read(b); err != nil || string(b) != "hello" {
		t.Errorf("the other page reads %q (err %v), want hello", b, err)
	}
}

// The sweep removes an expired page's temporary original and leaves one in a project, and a live page's.
func TestSweepOriginals(t *testing.T) {
	t.Parallel()
	p := newPlace(t)
	now := time.Now()
	write(t, filepath.Join(p.base, "co", ".git"), nil)
	temp, checkout := write(t, filepath.Join(p.base, "a.txt"), []byte("a")), write(t, filepath.Join(p.base, "co", "b.txt"), []byte("b"))
	live := write(t, filepath.Join(p.base, "live.txt"), []byte("l"))
	p.put(t, "", now.Add(-31*24*time.Hour), temp)
	p.put(t, "", now.Add(-31*24*time.Hour), checkout)
	p.put(t, "", now.Add(-24*time.Hour), live)
	if lines, want := sweepDir(Dir(p.root), now, p.bases()), []string{"sweep shown: 5 removed"}; !slices.Equal(lines, want) {
		t.Errorf("sweep = %q, want %q", lines, want)
	}
	sweepGone(t, temp)
	sweepThere(t, checkout)
	sweepThere(t, live)
}

// The temp bases are resolved and hold /tmp, the process's temp folder and, on macOS, the user's with no TMPDIR set; a
// TMPDIR that names the file system's root is none.
func TestTempBases(t *testing.T) {
	real := func(dir string) string {
		t.Helper()
		out, err := filepath.EvalSymlinks(dir)
		must(t, err)
		return out
	}
	own := t.TempDir()
	mac := os.TempDir()
	t.Setenv("TMPDIR", own)
	if got := tempBases(); !slices.Contains(got, real("/tmp")) || !slices.Contains(got, real(own)) {
		t.Errorf("tempBases = %v, want %s and %s in it", got, real("/tmp"), real(own))
	}
	t.Setenv("TMPDIR", "/")
	if got := tempBases(); slices.Contains(got, "/") {
		t.Errorf("tempBases = %v, want no /", got)
	}
	t.Setenv("TMPDIR", "")
	if got := tempBases(); runtime.GOOS == "darwin" && strings.HasPrefix(mac, "/var/folders/") && !slices.Contains(got, real(mac)) {
		t.Errorf("tempBases with no TMPDIR = %v, want the user's %s in it", got, real(mac))
	}
}
