//go:build integration

package web

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/sysproc"
)

// TestTailscaleExecBoundsAWrapper: a shell wrapper on PATH (Tailscale's Mac install CLI) starts the real CLI as its
// child without exec; when the timeout kills the wrapper, the child still holds stdout. tailscaleExec bounds Output
// and leaves no child running.
func TestTailscaleExecBoundsAWrapper(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	script := filepath.Join(dir, "tailscale")
	body := fmt.Sprintf("#!/bin/sh\nsleep 3 &\necho $! > %q\nwait\n", pidFile)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := tailscaleExec(ctx, script)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("tailscaleExec of a script that outlives its deadline returned no error")
	}
	if elapsed > 1500*time.Millisecond {
		t.Errorf("tailscaleExec returned after %v, want the deadline plus WaitDelay, not the child's 3s", elapsed)
	}
	pidText, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the wrapper wrote no child pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidText)))
	if err != nil {
		t.Fatalf("child pid %q: %v", pidText, err)
	}
	deadline := time.Now().Add(time.Second)
	for sysproc.Alive(pid) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if sysproc.Alive(pid) {
		t.Errorf("child pid %d still runs after tailscaleExec returned", pid)
	}
}

// TestTailscaleExecErrorHasStderrFirstLine: a failed real command's error keeps stderr from *exec.ExitError, and the
// reach reason includes its first line only.
func TestTailscaleExecErrorHasStderrFirstLine(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = tailscaleExec(ctx, sh, "-c", "echo 'failed to connect to local tailscaled' >&2; echo 'second line' >&2; exit 1")
	if err == nil {
		t.Fatal("a command exiting 1 returned no error")
	}
	got := tailscaleCmdErr(context.Background(), "tailscale status --json", err)
	if !strings.Contains(got, "failed to connect to local tailscaled") {
		t.Errorf("reason = %q, want stderr's first line", got)
	}
	if strings.Contains(got, "second line") {
		t.Errorf("reason = %q, want only stderr's first line", got)
	}
}
