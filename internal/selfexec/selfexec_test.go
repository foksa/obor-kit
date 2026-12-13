package selfexec

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// kit is a temp kit with VERSION 1.2.3 and a home; bin writes an executable file at path.
type kit struct {
	t          *testing.T
	root, home string
}

func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, root: t.TempDir(), home: t.TempDir()}
	if err := os.WriteFile(filepath.Join(k.root, "VERSION"), []byte("1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return k
}

// dev is the kit's dist/obor; fetched the shim's binary for VERSION.
func (k *kit) dev() string { return filepath.Join(k.root, "dist", "obor") }
func (k *kit) fetched() string {
	return filepath.Join(k.home, ".obor", "bin", "obor-1.2.3-"+runtime.GOOS+"-"+runtime.GOARCH)
}

// bin writes an executable binary at path, its mtime a minute ago (past the quiet period). A test's Probe answers for
// it: no process runs the file.
func (k *kit) bin(path string) {
	k.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		k.t.Fatal(err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte("a binary\n"), 0o755); err != nil {
		k.t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil { // a new inode, as the shim's fetch and go build -o write it
		k.t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		k.t.Fatal(err)
	}
}

// changed: Next sees a new binary.
func (w *Watch) changed() bool {
	_, ok := w.Next()
	return ok
}

// passing is the probe of a candidate whose `version` exits 0: it counts the probes.
func passing(n *int) func(string) (string, bool) {
	return func(string) (string, bool) { *n++; return "obor v1.2.3", true }
}

// The candidate is the shim's rule: dist/obor when executable, else the fetched binary of the kit's VERSION; no
// VERSION, none.
func TestCandidate(t *testing.T) {
	k := newKit(t)
	if got := Candidate(k.root, k.home); got != k.fetched() {
		t.Errorf("no dist/obor: candidate %q, want the fetched binary %q", got, k.fetched())
	}
	if err := os.MkdirAll(filepath.Dir(k.dev()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(k.dev(), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Candidate(k.root, k.home); got != k.fetched() {
		t.Errorf("dist/obor not executable: candidate %q, want the fetched binary", got)
	}
	k.bin(k.dev())
	if got := Candidate(k.root, k.home); got != k.dev() {
		t.Errorf("dist/obor executable: candidate %q, want %q", got, k.dev())
	}
	if got := Candidate(t.TempDir(), k.home); got != "" {
		t.Errorf("a kit without VERSION or dist/obor: candidate %q, want none", got)
	}
}

// The watch follows only a process running the kit's candidate; it fires on a new inode at the candidate's path (a
// rebuild) and on another candidate (dist/obor removed: the fetched binary), not on the same file.
func TestChangedOnNewInode(t *testing.T) {
	k := newKit(t)
	k.bin(k.dev())
	w := watchOf(k.root, k.home, k.dev())
	probes := 0
	w.Probe = passing(&probes)
	if !w.On() {
		t.Fatal("precondition: the watch of the kit's candidate is on")
	}
	if w.changed() {
		t.Fatal("the running binary is the candidate: changed, want not")
	}
	if probes != 0 {
		t.Fatal("the running binary was probed")
	}
	k.bin(k.dev()) // a rebuild: a new inode at the same path
	if !w.changed() {
		t.Error("dist/obor rebuilt: not changed, want changed")
	}
	k.bin(k.fetched())
	if err := os.Remove(k.dev()); err != nil {
		t.Fatal(err)
	}
	if !w.changed() {
		t.Error("dist/obor gone, the fetched binary there: not changed, want changed")
	}
	if probes != 2 {
		t.Errorf("2 new candidates: %d probes, want 2", probes)
	}
	other := filepath.Join(t.TempDir(), "obor")
	k.bin(other)
	off := watchOf(k.root, k.home, other)
	off.Probe = passing(&probes)
	if off.On() || off.changed() {
		t.Error("a binary that is not the kit's candidate (a lane or test build): the watch is on, want off")
	}
}

// A candidate that is missing (a kit checked out at a new tag before its binary is fetched) is no change.
func TestChangedMissingBinary(t *testing.T) {
	k := newKit(t)
	k.bin(k.fetched())
	w := watchOf(k.root, k.home, k.fetched())
	probes := 0
	w.Probe = passing(&probes)
	if !w.On() {
		t.Fatal("precondition: the watch of the fetched binary is on")
	}
	if err := os.WriteFile(filepath.Join(k.root, "VERSION"), []byte("1.2.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := Candidate(k.root, k.home); c == k.fetched() {
		t.Fatal("precondition: the new VERSION names another binary")
	}
	if w.changed() {
		t.Error("the new VERSION's binary is not fetched: changed, want not")
	}
	if probes != 0 {
		t.Fatal("a missing candidate was probed")
	}
	k.bin(Candidate(k.root, k.home))
	if !w.changed() {
		t.Error("the new VERSION's binary fetched: not changed, want changed")
	}
}

// A candidate whose `version` fails is no change, and it is not probed again until it changes.
func TestChangedFailingProbe(t *testing.T) {
	k := newKit(t)
	k.bin(k.dev())
	w := watchOf(k.root, k.home, k.dev())
	// The running binary keeps its inode alive while it runs (serve execs from it); hold it open here, or the
	// next bin()'s rename frees its number and Linux hands it to that bin()'s .tmp, so the new candidate stats
	// as the running file itself (macOS does not reuse inode numbers promptly).
	running, err := os.Open(k.dev())
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	passes := false
	probes := 0
	w.Probe = func(string) (string, bool) { probes++; return "obor v1.2.3", passes }
	k.bin(k.dev())
	if w.changed() {
		t.Fatal("a candidate whose probe fails: changed, want not")
	}
	if w.bad == nil {
		t.Fatal("the failed candidate is not remembered")
	}
	if probes != 1 {
		t.Fatalf("%d probes of a failing candidate, want 1", probes)
	}
	// Made to pass in place (same inode, same mtime): still the remembered failure, not probed again.
	old, _ := os.Stat(k.dev())
	if err := os.WriteFile(k.dev(), []byte("a better binary\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(k.dev(), old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	passes = true
	if w.changed() {
		t.Error("the failed candidate unchanged: probed again")
	}
	if probes != 1 {
		t.Errorf("the remembered candidate: %d probes, want 1", probes)
	}
	k.bin(k.dev())
	if !w.changed() {
		t.Error("a new candidate after a failed one: not changed, want changed")
	}
	if probes != 2 {
		t.Errorf("%d probes, want 2", probes)
	}
}

// A candidate younger than the quiet period may still be written: no change until it is Quiet old.
func TestChangedQuietPeriod(t *testing.T) {
	k := newKit(t)
	k.bin(k.dev())
	w := watchOf(k.root, k.home, k.dev())
	probes := 0
	w.Probe = passing(&probes)
	k.bin(k.dev())
	fi, err := os.Stat(k.dev())
	if err != nil {
		t.Fatal(err)
	}
	w.Now = func() time.Time { return fi.ModTime().Add(Quiet - time.Second) }
	if w.changed() {
		t.Error("a candidate written 4 s ago: changed, want not")
	}
	if probes != 0 {
		t.Error("a candidate inside the quiet period was probed")
	}
	w.Now = func() time.Time { return fi.ModTime().Add(Quiet) }
	if !w.changed() {
		t.Error("a candidate written 5 s ago: not changed, want changed")
	}
	if probes != 1 {
		t.Errorf("a candidate past the quiet period: %d probes, want 1", probes)
	}
}

// probe runs the binary's `version` and passes on exit 0, its first output line the version: the system's echo (prints
// its argument), true (0, no output) and false (1), signed, so no first-run check of a fresh executable is paid.
func TestProbe(t *testing.T) {
	for _, c := range []struct {
		bin, ver string
		want     bool
	}{{"/bin/echo", "version", true}, {"/usr/bin/true", "", true}, {"/usr/bin/false", "", false}} {
		if _, err := os.Stat(c.bin); err != nil {
			t.Fatalf("precondition: %s: %v", c.bin, err)
		}
		if ver, got := probe(c.bin); got != c.want || ver != c.ver {
			t.Errorf("%s version: probe (%q, %v), want (%q, %v)", c.bin, ver, got, c.ver, c.want)
		}
	}
}

// foksa-dev's case (RV-260): a launchd serve runs the fetched binary of the installed kit's VERSION (0.46.0); the kit
// is checked out at the next tag (VERSION 0.46.1) and the shim fetches its binary. The watch sees that binary, with
// its path and the version its probe printed; before the fetch there is nothing to see.
func TestNextSeesTheFetchedRelease(t *testing.T) {
	k := newKit(t)
	setVersion := func(v string) {
		if err := os.WriteFile(filepath.Join(k.root, "VERSION"), []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fetched := func(v string) string {
		return filepath.Join(k.home, ".obor", "bin", "obor-"+v+"-"+runtime.GOOS+"-"+runtime.GOARCH)
	}
	setVersion("0.46.0")
	k.bin(fetched("0.46.0"))
	w := watchOf(k.root, k.home, fetched("0.46.0"))
	w.Probe = func(bin string) (string, bool) { return "obor v" + filepath.Base(bin)[5:11] + " (" + bin + ")", true }
	if !w.On() {
		t.Fatal("precondition: the serve of the installed kit's fetched binary is watched")
	}
	if b, ok := w.Next(); ok {
		t.Fatalf("the running release: seen %+v, want nothing", b)
	}
	setVersion("0.46.1")
	if b, ok := w.Next(); ok {
		t.Fatalf("the kit at 0.46.1, its binary not fetched: seen %+v, want nothing", b)
	}
	k.bin(fetched("0.46.1"))
	b, ok := w.Next()
	if !ok {
		t.Fatal("0.46.1 fetched: not seen, want seen")
	}
	if b.Path != fetched("0.46.1") || b.Version != "obor v0.46.1 ("+fetched("0.46.1")+")" {
		t.Errorf("seen %+v, want path %s and its version line", b, fetched("0.46.1"))
	}
}
