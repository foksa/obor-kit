//go:build release && integration

package release

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestInstallSwitchesTheKitAtomically: `bin/obor --version` and a hook, run in a loop while an install replaces the
// kit, never see a kit without a usable binary ("obor: no usable Go binary in …"): the new tree and its pinned
// binary are in place before the kit link moves to it.
func TestInstallSwitchesTheKitAtomically(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("first install: exit %d\n%s", rc, stderr)
	}
	// An obor project for the hook's event: the no-binary rule is in force there, and not elsewhere.
	proj := filepath.Join(f.Base, "hookproj")
	if err := os.MkdirAll(filepath.Join(proj, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(proj, ".obor", "config.json"), "{}\n")
	f.Git(f.Base, "-c", "init.defaultBranch=main", "init", "-q", proj)

	// The install's fetch waits a second per download, so the loop runs many times while the new binary is being
	// placed.
	real, err := exec.LookPath("curl")
	if err != nil {
		t.Fatal(err)
	}
	slow := filepath.Join(f.Base, "slowbin")
	writeExec(t, filepath.Join(slow, "curl"), "#!/bin/sh\nsleep 1\nexec \""+real+"\" \"$@\"\n")

	f.commitVersion(t, "0.3.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.3.0")

	var stdout, stderr bytes.Buffer
	cmd := f.installCommand(t, slow+string(os.PathListSeparator)+os.Getenv("PATH"), &stdout, &stderr)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	finished := false
	t.Cleanup(func() {
		if finished {
			return
		}
		_ = cmd.Process.Kill()
		<-done
	})

	shim, kit := filepath.Join(f.kitDir(), "bin", "obor"), f.kitDir()
	event := `{"session_id":"race","cwd":"` + proj + `","hook_event_name":"SessionStart","source":"startup"}`
	// OBOR_NO_FETCH: no run of the loop fetches a binary, as a hook never does. A loop that fetched would race the
	// install for the same download and close the very window this test is about.
	env := []string{"HOME=" + f.home, "OBOR_NO_SELF_HOST=1", "OBOR_NO_FETCH=1"}
	runs, during := 0, 0
	var installErr error
	for {
		if !finished {
			select {
			case installErr = <-done:
				finished = true
			default:
			}
		}
		if finished && runs >= 10 {
			break
		}
		if !finished {
			during++
		}
		// The hook first: a hook never fetches, so the failure the field saw is this one.
		rc, out, errText := runShim(t, f.Base, env, event, shim, "hook", "session-start")
		if strings.Contains(errText, "no usable Go binary") || !strings.Contains(out, "release binary hook session-start") {
			t.Fatalf("during the install, a hook saw no usable binary: exit %d, stdout %q, stderr %q\nkit %s",
				rc, out, errText, kit)
		}
		rc, out, errText = runShim(t, f.Base, env, "", shim, "--version")
		if rc != 0 || !strings.Contains(out, "release binary version") || strings.Contains(errText, "no usable Go binary") {
			t.Fatalf("during the install, `obor --version` failed: exit %d, stdout %q, stderr %q", rc, out, errText)
		}
		runs++
	}
	if installErr != nil {
		t.Fatalf("install: %v\nstdout: %s\nstderr: %s", installErr, stdout.String(), stderr.String())
	}
	if during < 5 {
		t.Fatalf("precondition: the loop ran %d times while the install ran, too few to have raced it", during)
	}
	if !f.Exists(filepath.Join(f.home, ".obor", "bin", shimAsset("0.3.0"))) {
		t.Fatal("precondition: the v0.3.0 binary is installed")
	}
}

// TestInstallKeepsEveryKitsBinary: the prune keeps the binary of every version a kit tree names: the active kit's
// binary is still there when the next install moves the link off its tree, and a release whose tree is gone loses its
// binary at the next prune.
func TestInstallKeepsEveryKitsBinary(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t)
	// v0.1.0 first: the fixture's v0.2.0 tag waits until that install has made the v0.1.0 tree and its binary.
	f.Git(f.bare, "tag", "-d", "v0.2.0")
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("install v0.1.0: exit %d\n%s", rc, stderr)
	}
	f.Git(f.src, "push", "-q", f.bare, "v0.2.0")
	if rc, _, stderr := f.install(t, os.Getenv("PATH")); rc != 0 {
		t.Fatalf("install v0.2.0: exit %d\n%s", rc, stderr)
	}
	active := filepath.Join(f.home, ".obor", "bin", shimAsset("0.2.0"))
	stale := filepath.Join(f.home, ".obor", "bin", shimAsset("0.1.0"))
	if !f.Exists(active) || !f.Exists(stale) {
		t.Fatalf("precondition: v0.2.0 and v0.1.0 binaries are installed (v0.2.0 %v, v0.1.0 %v)",
			f.Exists(active), f.Exists(stale))
	}
	// The active kit's binary is not the newest file: v0.1.0's one was fetched after it, so a prune ranking by fetch
	// time keeps v0.1.0 and drops the active v0.2.0.
	info, err := os.Stat(active)
	if err != nil {
		t.Fatal(err)
	}
	newer := info.ModTime().Add(time.Second)
	if err := os.Chtimes(stale, newer, newer); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Stat(stale); err != nil || !got.ModTime().After(info.ModTime()) {
		t.Fatalf("precondition: the v0.1.0 binary is newer than the active v0.2.0 one (%v)", err)
	}

	// The third install fetches v0.3.0 and prunes before the link moves; the wrapper records whether the active
	// binary is still there at that move.
	real, err := exec.LookPath("ln")
	if err != nil {
		t.Fatal(err)
	}
	wrap := filepath.Join(f.Base, "lnwrap")
	marker := filepath.Join(f.Base, "at-link")
	writeExec(t, filepath.Join(wrap, "ln"), "#!/bin/sh\nlast=\nfor a in \"$@\"; do last=$a; done\n"+
		"case \"$last\" in\n*/.kit-link.*) if [ -x \""+active+"\" ]; then echo present > \""+marker+"\"; "+
		"else echo gone > \""+marker+"\"; fi ;;\nesac\n"+
		"exec \""+real+"\" \"$@\"\n")
	f.commitVersion(t, "0.3.0")
	f.Git(f.src, "push", "-q", f.bare, "v0.3.0")
	if rc, stdout, stderr := f.install(t, wrap+string(os.PathListSeparator)+os.Getenv("PATH")); rc != 0 {
		t.Fatalf("install v0.3.0: exit %d\nstdout: %s\nstderr: %s", rc, stdout, stderr)
	}
	if b, err := os.ReadFile(marker); err != nil || strings.TrimSpace(string(b)) != "present" {
		t.Errorf("at the link move the active v0.2.0 binary is %q (%v), want present", b, err)
	}
	if target, err := os.Readlink(f.kitDir()); err != nil || target != filepath.Join(f.home, ".obor", "kits", "v0.3.0") {
		t.Errorf("~/.obor/kit -> %q (%v), want the v0.3.0 tree", target, err)
	}
	if !f.Exists(active) {
		t.Errorf("the active v0.2.0 binary, whose tree the install keeps, was pruned")
	}

	// A release whose tree is gone loses its binary at the next prune: remove the v0.1.0 tree as an install does once
	// it is old, then make the shim fetch (the v0.3.0 binary removed) so the prune runs.
	tree := filepath.Join(f.home, ".obor", "kits", "v0.1.0")
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	if f.Exists(tree) {
		t.Fatalf("precondition: the v0.1.0 tree is gone")
	}
	if err := os.Remove(filepath.Join(f.home, ".obor", "bin", shimAsset("0.3.0"))); err != nil {
		t.Fatal(err)
	}
	if rc, out, errText := runShim(t, f.Base, []string{"HOME=" + f.home, "OBOR_NO_SELF_HOST=1"}, "",
		filepath.Join(f.kitDir(), "bin", "obor"), "version"); rc != 0 {
		t.Fatalf("the fetch after the install: exit %d, stdout %q, stderr %q", rc, out, errText)
	}
	if f.Exists(stale) {
		t.Errorf("the v0.1.0 binary survives its tree")
	}
	if !f.Exists(active) {
		t.Errorf("the v0.2.0 binary was pruned though its tree is kept")
	}
}

// runShim runs shim with args in dir with stdin ("" is /dev/null) and env added: exit code, stdout, stderr.
func runShim(t *testing.T, dir string, env []string, stdin, shim string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("bash", append([]string{shim}, args...)...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, &stderr
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Env = append(os.Environ(), env...)
	err := cmd.Run()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return rc, stdout.String(), stderr.String()
}
