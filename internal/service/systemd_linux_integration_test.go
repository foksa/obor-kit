//go:build linux && integration

package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A real user manager: install, pid, restart and uninstall of a serve unit whose kit shim runs sleep. The unit
// goes in the user's own unit directory (the manager reads no other); a host where no user manager answers skips.
func TestSystemdUserUnitLive(t *testing.T) {
	was := ExecSystemctl
	ExecSystemctl = runSystemctl
	t.Cleanup(func() { ExecSystemctl = was })
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	kit := t.TempDir()
	if err := os.MkdirAll(filepath.Join(kit, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kit, "bin", "obor"), []byte("#!/bin/sh\nexec sleep 600\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := Service{Name: fmt.Sprintf("oborit%d", os.Getpid()), Root: t.TempDir(), Kit: kit, Home: home,
		GOOS: "linux", XDG: os.Getenv("XDG_CONFIG_HOME"), Path: "/usr/bin:/bin"}
	if !s.Supported() {
		t.Skip("no systemd user manager answers here with " + home + "'s unit directory (systemctl --user show -p UnitPath)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), Deadline)
	defer cancel()
	t.Cleanup(func() { _, _ = s.Uninstall(context.Background()) })

	if line, err := s.Install(ctx); err != nil {
		t.Fatalf("install: %v", err)
	} else {
		t.Log(line)
	}
	st := s.Inspect(ctx)
	if !st.Installed || !st.Loaded || !st.Current || st.PID == 0 || st.Err != nil {
		t.Fatalf("after the install: %+v", st)
	}
	if line, err := s.Restart(ctx); err != nil {
		t.Fatalf("restart: %v", err)
	} else {
		t.Log(line)
	}
	after := s.Inspect(ctx)
	for deadline := time.Now().Add(5 * time.Second); after.PID == 0 && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		after = s.Inspect(ctx)
	}
	if !after.Loaded || after.PID == 0 || after.PID == st.PID {
		t.Fatalf("after the restart: pid %d (before %d), %+v", after.PID, st.PID, after)
	}
	if line, err := s.Uninstall(ctx); err != nil || line != "UNINSTALLED "+s.Label() {
		t.Fatalf("uninstall: %q, %v", line, err)
	}
	if gone := s.Inspect(ctx); gone.Installed || gone.Loaded || gone.CouldNotAsk {
		t.Fatalf("after the uninstall: %+v", gone)
	}
	if _, err := os.Stat(s.File()); !os.IsNotExist(err) {
		t.Errorf("the unit file after the uninstall: %v", err)
	}
}
