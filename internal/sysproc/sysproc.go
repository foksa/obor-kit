// Package sysproc is the one owner of a child command's process group: Group
// puts a command in its own group and kills the group on cancel or cleanup,
// SignalGroup sends one signal to a group, Alive says whether a process runs,
// and Processes lists the running ones with their start times. Callers keep their deadlines and WaitDelay: grace is the escalation a
// caller passes in, a command's TERM-to-KILL grace or 0 for an immediate KILL.
package sysproc

import "errors"

// ErrUnsupported: this platform has no process groups to own, so Group makes
// no group and its cancel, like SignalGroup, refuses with it.
var ErrUnsupported = errors.New("process groups are not supported on this platform")

// Process is one running process. Its PID and Start together name it: a pid the system gives to another process has
// another Start.
type Process struct {
	PID   int
	PGID  int
	Start string
}
