//go:build unix

package sysproc

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Group makes cmd (from exec.CommandContext, not started) the leader of its
// own process group and installs its cancel: with grace > 0 a cancel sends
// the group TERM, then KILL after grace, and returns nil; with grace <= 0 a
// cancel sends KILL at once and reports SignalGroup's error. The caller keeps
// cmd.WaitDelay. The returned cleanup KILLs what is left of the group: call
// it after Wait (Run, Output) returns, so a descendant of a command that
// exited normally does not outlive it.
func Group(cmd *exec.Cmd, grace time.Duration) (cleanup func()) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		pgid := cmd.Process.Pid
		if grace > 0 {
			_ = SignalGroup(pgid, syscall.SIGTERM)
			time.AfterFunc(grace, func() { _ = SignalGroup(pgid, syscall.SIGKILL) })
			return nil
		}
		return SignalGroup(pgid, syscall.SIGKILL)
	}
	return func() {
		if cmd.Process != nil {
			_ = SignalGroup(cmd.Process.Pid, syscall.SIGKILL)
		}
	}
}

// SignalGroup sends sig to the process group pgid, a leader's positive pid: a
// group already gone is os.ErrProcessDone. A non-positive pgid signals
// nothing: syscall.EINVAL.
func SignalGroup(pgid int, sig syscall.Signal) error {
	if pgid <= 0 {
		return syscall.EINVAL
	}
	if err := syscall.Kill(-pgid, sig); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return nil
}

// Alive: the process runs (signal 0 delivered, or refused for permission) and, on Linux, is no zombie: a killed
// process its parent has not reaped yet has ended.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return (err == nil || errors.Is(err, syscall.EPERM)) && !zombie(pid)
}
