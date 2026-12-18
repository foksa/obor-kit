//go:build !unix

package sysproc

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// Group makes no process group: the cancel it installs refuses with
// ErrUnsupported, and the cleanup has no group to kill.
func Group(cmd *exec.Cmd, grace time.Duration) (cleanup func()) {
	cmd.Cancel = func() error { return ErrUnsupported }
	return func() {}
}

// SignalGroup refuses with ErrUnsupported.
func SignalGroup(pgid int, sig syscall.Signal) error { return ErrUnsupported }

// Alive refuses to claim any process runs.
func Alive(pid int) bool { return false }

// Processes refuses with ErrUnsupported.
func Processes(ctx context.Context) ([]Process, error) { return nil, ErrUnsupported }
