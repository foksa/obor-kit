package agents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"obor/internal/sysproc"
)

// effortsLimit bounds a kind's --help run (well under the effort call's 10 s).
const effortsLimit = 4 * time.Second

// HelpEfforts is the efforts a kind's CLI states: the values of Flag in its --help listing (HelpValues), cached in File
// under HOME. Stderr reads the listing from stdout and stderr together (a CLI may print it on either stream); Dir runs
// the CLI there ("" : the caller's directory) when the project must not load into it.
type HelpEfforts struct {
	File    string // the cache, relative to HOME: one file for every project and lane ("" or no HOME: no cache)
	Program string // the kind's CLI on PATH
	Flag    string // the option whose listed values are the efforts
	Stderr  bool   // read the listing from stdout and stderr together
	Dir     string // where the CLI runs ("" : inherited)
}

// List is the efforts the CLI states, from the cache under HOME: a hit costs a stat and a small read, a miss runs the
// CLI once per binary.
func (h HelpEfforts) List() EffortList {
	return EffortsCache{File: homeFile(h.File), Program: h.Program, Read: h.read}.List()
}

// homeFile is rel under HOME ("" : no HOME, so no cache).
func homeFile(rel string) string {
	home := os.Getenv("HOME")
	if home == "" {
		return ""
	}
	return filepath.Join(home, filepath.FromSlash(rel))
}

// read is Program --help's values for Flag and where obor read them.
func (h HelpEfforts) read(bin string) ([]string, string, error) {
	out, err := h.help(bin)
	if err != nil {
		return nil, "", err
	}
	list := HelpValues(string(out), h.Flag)
	if len(list) == 0 {
		return nil, "", fmt.Errorf("--help names no %s list", h.Flag)
	}
	return list, h.Program + " --help", nil
}

// help is Program --help in Dir, in its own process group, under effortsLimit: its listing, or an error naming the
// failure (a non-zero exit with its stderr's last line, a timeout, no Program). The group is killed with it, so a
// wrapper's child that held the pipes does not outlive the read.
func (h HelpEfforts) help(bin string) ([]byte, error) {
	stdout, stderr, err := RunGroup(effortsLimit, 0, h.Dir, nil, bin, "--help")
	if err != nil {
		return nil, err
	}
	if h.Stderr {
		return HelpText(stdout, stderr), nil
	}
	return stdout, nil
}

// ErrNoReply is RunGroup's run cut off at its limit: its error reads "no reply within <limit>".
var ErrNoReply = errors.New("no reply")

// RunGroup runs argv (its program looked up on PATH as exec does) in dir ("": the caller's), its env the process's
// own with env's entries ("NAME=value") over it and no stdin, as its own process group under limit: its stdout and
// stderr, or an error naming the failure (ErrNoReply at the limit, a non-zero exit with its stderr's last line, else
// its stdout's, no program). At the limit the group gets TERM and, after grace, KILL (grace 0: KILL at once). The
// group is killed once it returns, so a wrapper's child that held the pipes does not outlive it: the kinds' one runner
// of their CLI's own commands (a --help read, a model list, a session's delete, a message send).
func RunGroup(limit, grace time.Duration, dir string, env []string, argv ...string) (stdout, stderr []byte, err error) {
	if len(argv) == 0 {
		return nil, nil, errors.New("no program to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.WaitDelay = time.Second // a group KILLed at the limit: a second for its pipes to close
	if grace > 0 {
		cmd.WaitDelay = grace + 100*time.Millisecond // a group KILLed after its grace: its pipes close just past it
	}
	cleanup := sysproc.Group(cmd, grace)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	cleanup() // a group that outlived the command: the run is done with it
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return out.Bytes(), errOut.Bytes(), fmt.Errorf("%w within %s", ErrNoReply, limit)
	case errors.As(err, &ee):
		why := LastLine(errOut.String())
		if why == "" {
			why = LastLine(out.String())
		}
		if why == "" {
			why = "no output"
		}
		return out.Bytes(), errOut.Bytes(), fmt.Errorf("exit %d: %s", ee.ExitCode(), why)
	case err != nil:
		return out.Bytes(), errOut.Bytes(), err
	}
	return out.Bytes(), errOut.Bytes(), nil
}
