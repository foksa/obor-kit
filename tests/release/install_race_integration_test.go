//go:build release && integration

package release

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
