package plugins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"obor/internal/sysproc"
)

// groupPoll is how often a group that was told to end is looked at.
const groupPoll = 50 * time.Millisecond

// killWait bounds the wait for a group's end after KILL.
const killWait = time.Second

// process is one run of a plugin.
type process struct {
	pid  int         // its leader's pid, which is its process group too
	stop func()      // tells the group to end; a second call does nothing
	done <-chan Exit // one value, once the whole group has ended and its output is read
}

// launch starts spec as the leader of its own process group: stdin empty, stdout and stderr to out. stop sends the
// group TERM, and KILL once grace is over. When the leader ends by itself, what is left of its group is killed.
func launch(spec startSpec, out io.Writer, grace time.Duration) (*process, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(context.Background(), spec.program, spec.command[1:]...)
	cmd.Args[0] = spec.command[0]
	cmd.Dir, cmd.Env = spec.dir, spec.env
	cmd.Stdout, cmd.Stderr = w, w
	cleanup := sysproc.Group(cmd, grace)
	err = cmd.Start()
	_ = w.Close()
	if err != nil {
		_ = r.Close()
		return nil, err
	}
	pid := cmd.Process.Pid
	read := make(chan struct{})
	go func() {
		defer close(read)
		_, _ = io.Copy(out, r)
	}()
	waited := make(chan struct{})
	go func() {
		defer close(waited)
		_ = cmd.Wait() // its end is read from ProcessState
	}()
	stopped := make(chan struct{})
	done := make(chan Exit, 1)
	go func() {
		select {
		case <-waited:
		case <-stopped:
			_ = sysproc.SignalGroup(pid, syscall.SIGTERM)
			awaitGroup(pid, waited, grace)
		}
		cleanup()
		awaitGroup(pid, waited, killWait)
		<-waited
		// A process that left the group can hold the pipe open: its output is not waited for.
		_ = r.SetReadDeadline(time.Now().Add(time.Second))
		<-read
		_ = r.Close()
		done <- exitOf(cmd.ProcessState)
	}()
	return &process{pid: pid, stop: sync.OnceFunc(func() { close(stopped) }), done: done}, nil
}

// awaitGroup waits until the leader is reaped and its group is empty, at most d, and reports whether that is so.
func awaitGroup(pgid int, waited <-chan struct{}, d time.Duration) bool {
	end := time.NewTimer(d)
	defer end.Stop()
	select {
	case <-waited:
	case <-end.C:
		return false
	}
	for !errors.Is(sysproc.SignalGroup(pgid, 0), os.ErrProcessDone) {
		select {
		case <-end.C:
			return false
		case <-time.After(groupPoll):
		}
	}
	return true
}

// exitOf is how a process ended; when is the supervisor's to say.
func exitOf(ps *os.ProcessState) Exit {
	e := Exit{Code: ps.ExitCode()}
	if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		e.Signal = signalName(ws.Signal())
	}
	return e
}

// signalName is a signal's name, "9" for one with no name here.
func signalName(s syscall.Signal) string {
	switch s {
	case syscall.SIGHUP:
		return "SIGHUP"
	case syscall.SIGINT:
		return "SIGINT"
	case syscall.SIGQUIT:
		return "SIGQUIT"
	case syscall.SIGILL:
		return "SIGILL"
	case syscall.SIGTRAP:
		return "SIGTRAP"
	case syscall.SIGABRT:
		return "SIGABRT"
	case syscall.SIGBUS:
		return "SIGBUS"
	case syscall.SIGFPE:
		return "SIGFPE"
	case syscall.SIGKILL:
		return "SIGKILL"
	case syscall.SIGSEGV:
		return "SIGSEGV"
	case syscall.SIGPIPE:
		return "SIGPIPE"
	case syscall.SIGTERM:
		return "SIGTERM"
	}
	return fmt.Sprint(int(s))
}

// ownGroup reports whether the group p recorded is still the plugin's: one process recorded in it, by pid and start
// time together, still runs in it. The system gives no new process the number of a group that has members, so that one
// process proves the whole group.
func ownGroup(p PluginState, running []sysproc.Process) bool {
	if p.PGID <= 0 {
		return false
	}
	recorded := append([]Member{{PID: p.PID, Start: p.PIDStart}}, p.Members...)
	for _, r := range running {
		for _, m := range recorded {
			if r.PGID == p.PGID && m.Start != "" && r.PID == m.PID && r.Start == m.Start {
				return true
			}
		}
	}
	return false
}

// groupMembers is the processes of group pgid besides its leader, at most maxMembers.
func groupMembers(pgid int, running []sysproc.Process) []Member {
	var out []Member
	for _, r := range running {
		if r.PGID == pgid && r.PID != pgid && len(out) < maxMembers {
			out = append(out, Member{PID: r.PID, Start: r.Start})
		}
	}
	return out
}

// endGroup ends the group pgid, which is no child of this process: TERM, and KILL once grace is over. It reports whether
// the group has ended.
func endGroup(pgid int, grace time.Duration) bool {
	reaped := make(chan struct{})
	close(reaped)
	_ = sysproc.SignalGroup(pgid, syscall.SIGTERM)
	if awaitGroup(pgid, reaped, grace) {
		return true
	}
	_ = sysproc.SignalGroup(pgid, syscall.SIGKILL)
	return awaitGroup(pgid, reaped, killWait)
}
