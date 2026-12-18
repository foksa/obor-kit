//go:build integration && unix

package sysproc_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"obor/internal/sysproc"
)

// aliveWithin polls Alive(pid) to want within 5 s: a killed grandchild is
// reaped by init, not at once.
func aliveWithin(t *testing.T, pid int, want bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for sysproc.Alive(pid) != want {
		if time.Now().After(deadline) {
			t.Fatalf("pid %d alive = %v after 5 s, want %v", pid, sysproc.Alive(pid), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Group puts the leader and its grandchild in the leader's own process group,
// and Alive tells the three apart from a refused or absent pid.
func TestGroupSetup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 & echo $!; wait")
	cmd.WaitDelay = time.Second
	cleanup := sysproc.Group(cmd, time.Second)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		cleanup()
		if !waited {
			_ = cmd.Wait()
		}
	}()
	var grandchild int
	if _, err := fmt.Fscan(stdout, &grandchild); err != nil || grandchild <= 0 {
		t.Fatalf("grandchild pid: %d %v", grandchild, err)
	}
	leader := cmd.Process.Pid
	if grandchild == leader {
		t.Fatalf("precondition: grandchild %d is the leader", grandchild)
	}
	aliveWithin(t, leader, true)
	aliveWithin(t, grandchild, true)
	if pgid, err := syscall.Getpgid(leader); err != nil || pgid != leader {
		t.Errorf("leader pgid = %d, %v; want its own pid %d", pgid, err, leader)
	}
	if pgid, err := syscall.Getpgid(grandchild); err != nil || pgid != leader {
		t.Errorf("grandchild pgid = %d, %v; want the leader's %d", pgid, err, leader)
	}
	if syscall.Getpgrp() == leader {
		t.Errorf("precondition: the test shares the leader's group %d", leader)
	}
	if sysproc.Alive(0) || sysproc.Alive(-1) {
		t.Error("Alive(0) or Alive(-1) = true, want false")
	}
	if err := sysproc.SignalGroup(0, syscall.SIGTERM); err == nil {
		t.Error("SignalGroup(0, SIGTERM) = nil, want an error (and no signal to this group)")
	}
	cleanup()
	err = cmd.Wait()
	waited = true
	if err == nil {
		t.Error("the leader survived the cleanup kill")
	}
	aliveWithin(t, leader, false)
	aliveWithin(t, grandchild, false)
	// An ended grandchild can still be an unreaped zombie in the group (Linux): the group is gone once init reaps it.
	deadline := time.Now().Add(5 * time.Second)
	for err := sysproc.SignalGroup(leader, syscall.SIGKILL); !errors.Is(err, os.ErrProcessDone); err = sysproc.SignalGroup(leader, syscall.SIGKILL) {
		if time.Now().After(deadline) {
			t.Fatalf("SignalGroup on the gone group = %v after 5 s, want os.ErrProcessDone", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The cleanup kills a grandchild its leader left in the group by exiting
// normally.
func TestGroupKillsGrandchild(t *testing.T) {
	dir := t.TempDir()
	pidfile := filepath.Join(dir, "pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 >/dev/null 2>&1 & echo $! > "+pidfile+"; echo done")
	cmd.WaitDelay = time.Second
	cleanup := sysproc.Group(cmd, time.Second)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil || out.String() != "done\n" {
		t.Fatalf("the leader: %v %q, want a normal exit printing done", err, out.String())
	}
	defer cleanup()
	b, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || grandchild <= 1 {
		t.Fatalf("grandchild pid file = %q, %v", b, err)
	}
	aliveWithin(t, grandchild, true) // the survivor, left in the group
	cleanup()
	cleanup() // a second cleanup on a gone group is nothing
	aliveWithin(t, grandchild, false)
}

// A cancel with grace 0 KILLs the whole group at once: the leader and the
// grandchild it waits on.
func TestGroupCancelImmediate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30 & echo $!; wait")
	cmd.WaitDelay = time.Second
	cleanup := sysproc.Group(cmd, 0)
	defer cleanup()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Wait()
		}
	}()
	var grandchild int
	if _, err := fmt.Fscan(stdout, &grandchild); err != nil || grandchild <= 0 {
		t.Fatalf("grandchild pid: %d %v", grandchild, err)
	}
	leader := cmd.Process.Pid
	aliveWithin(t, leader, true)
	aliveWithin(t, grandchild, true)
	cancel()
	err = cmd.Wait()
	waited = true
	if err == nil {
		t.Error("the leader survived the cancel")
	}
	aliveWithin(t, leader, false)
	aliveWithin(t, grandchild, false)
}

// Processes lists a running process with its group and a start time that stays the same, and not one that has ended.
func TestProcesses(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	find := func() (sysproc.Process, bool) {
		t.Helper()
		all, err := sysproc.Processes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all {
			if p.PID == pid {
				return p, true
			}
		}
		return sysproc.Process{}, false
	}
	first, ok := find()
	if !ok || first.PGID != pid || first.Start == "" {
		t.Errorf("a running process: %+v, %v; want group %d and a start time", first, ok, pid)
	}
	if again, _ := find(); again != first {
		t.Errorf("read again: %+v, want %+v", again, first)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if p, ok := find(); ok {
		t.Errorf("an ended process is listed: %+v", p)
	}
}
