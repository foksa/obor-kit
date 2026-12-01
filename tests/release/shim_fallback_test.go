//go:build release && integration

package release

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/testkit"
)

// fallbackFixture: a kit tree at ~/.obor/kits/v<version> holding the tree's shim, its VERSION and a catalog the test
// fills, ~/.obor/bin for the cached releases, and an obor project at f.Root for a hook's cwd.
type fallbackFixture struct {
	*testkit.Project
	home, kit, bin string
}

func newFallbackFixture(t *testing.T, version string) *fallbackFixture {
	t.Helper()
	p := testkit.New(t)
	f := &fallbackFixture{Project: p, home: filepath.Join(p.Base, "home")}
	f.kit = filepath.Join(f.home, ".obor", "kits", "v"+version)
	f.bin = filepath.Join(f.home, ".obor", "bin")
	writeExec(t, filepath.Join(f.kit, "bin", "obor"), string(treeFile(t, "bin/obor")))
	writeFile(t, filepath.Join(f.kit, "VERSION"), version+"\n")
	writeFile(t, filepath.Join(f.kit, "bin", "checksums.txt"), "")
	writeFile(t, filepath.Join(p.Root, ".obor", "config.json"), "{}\n")
	return f
}

// release writes a release binary of version v into ~/.obor/bin with body and mtime at, and its line into the kit's
// catalog: the tree lists every release it may fall back to, as `make release` leaves the catalog.
func (f *fallbackFixture) release(t *testing.T, v, body string, at time.Time) string {
	t.Helper()
	asset := shimAsset(v)
	path := filepath.Join(f.bin, asset)
	writeExec(t, path, body)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(body))
	catalog := filepath.Join(f.kit, "bin", "checksums.txt")
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(readFile(t, catalog)), "\n") {
		if line != "" && !strings.HasSuffix(line, "  "+asset) {
			lines = append(lines, line)
		}
	}
	lines = append(lines, hex.EncodeToString(sum[:])+"  "+asset)
	writeFile(t, catalog, strings.Join(lines, "\n")+"\n")
	return path
}

// answers is a release binary that answers `has` and reports itself for any other call.
func answers(name string) string {
	return "#!/bin/bash\n[ \"$1\" = has ] && exit 0\necho \"ran " + name + "\"\n"
}

// refuses is a release binary whose `has` fails: its file is not that build.
func refuses(name string) string {
	return "#!/bin/bash\n[ \"$1\" = has ] && exit 1\necho \"ran " + name + "\"\n"
}

// hangs is a release binary whose `has` never returns by itself.
func hangs(name string) string {
	return "#!/bin/bash\n[ \"$1\" = has ] && exec sleep 5\necho \"ran " + name + "\"\n"
}

// A hook whose kit has no usable binary of its own runs the highest verified release below the kit's VERSION, whatever
// its fetch time, and never one above it; a candidate whose `has` fails or hangs is skipped for the next; with none
// usable the pre-tool-use deny stands.
func TestShimFallbackRunsTheHighestReleaseBelowTheKits(t *testing.T) {
	t.Parallel()
	f := newFallbackFixture(t, "0.2.0")
	now := time.Now()
	// v0.1.0 is the newest file (a pick by fetch time would take it), v0.1.5 is the highest below the kit's VERSION,
	// and v0.3.0 is above it.
	lowest := f.release(t, "0.1.0", answers("0.1.0"), now)
	highest := f.release(t, "0.1.5", answers("0.1.5"), now.Add(-2*time.Hour))
	newer := f.release(t, "0.3.0", answers("0.3.0"), now.Add(-time.Hour))
	shim := filepath.Join(f.kit, "bin", "obor")
	event := `{"session_id":"fallback","cwd":"` + f.Root + `","hook_event_name":"SessionStart","source":"startup"}`
	env := []string{"HOME=" + f.home, "OBOR_NO_SELF_HOST=1"}
	hint := func(path string) string {
		return "obor: no usable " + shimAsset("0.2.0") + " — running the verified release binary at " + path + "\n"
	}
	run := func(t *testing.T, env []string) (int, string, string) {
		return runShim(t, f.Base, env, event, shim, "hook", "session-start")
	}

	if rc, stdout, stderr := run(t, env); rc != 0 || stdout != "ran 0.1.5\n" || stderr != hint(highest) {
		t.Errorf("highest below the kit: exit %d, stdout %q, stderr %q; want 0, %q, %q", rc, stdout, stderr, "ran 0.1.5\n",
			hint(highest))
	}

	// Its `has` fails: the next candidate runs. The refused file is the newest too, so a pick by fetch time would take it.
	f.release(t, "0.1.5", refuses("0.1.5"), now.Add(time.Hour))
	if rc, stdout, stderr := run(t, env); rc != 0 || stdout != "ran 0.1.0\n" || stderr != hint(lowest) {
		t.Errorf("first candidate's has fails: exit %d, stdout %q, stderr %q; want 0, %q, %q", rc, stdout, stderr,
			"ran 0.1.0\n", hint(lowest))
	}

	// Its `has` hangs: the watchdog ends it within the has bound and the next candidate runs.
	f.release(t, "0.1.5", hangs("0.1.5"), now.Add(time.Hour))
	if rc, stdout, stderr := run(t, append(env, "OBOR_HOOK_TIMEOUT=1")); rc != 0 || stdout != "ran 0.1.0\n" ||
		stderr != hint(lowest) {
		t.Errorf("first candidate's has hangs: exit %d, stdout %q, stderr %q; want 0, %q, %q", rc, stdout, stderr,
			"ran 0.1.0\n", hint(lowest))
	}

	// Only the above-version release is left: it is no candidate, and pre-tool-use denies with the repair hint.
	if err := os.Remove(lowest); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(highest); err != nil {
		t.Fatal(err)
	}
	if !f.Exists(newer) {
		t.Fatal("precondition: the above-version release is still cached and verified")
	}
	deny := `{"tool_name":"Edit","cwd":"` + f.Root + `","tool_input":{"command":"ls","file_path":"x"}}`
	repair := "obor: no usable Go binary in " + f.kit + " — run: make -C " + f.kit + " build\n"
	if rc, stdout, stderr := runShim(t, f.Base, env, deny, shim, "hook", "pre-tool-use"); rc != 2 || stdout != "" ||
		stderr != repair {
		t.Errorf("no usable candidate: exit %d, stdout %q, stderr %q; want 2, %q, %q", rc, stdout, stderr, "", repair)
	}
}
