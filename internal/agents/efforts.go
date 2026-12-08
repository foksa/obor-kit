package agents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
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
	ctx, cancel := context.WithTimeout(context.Background(), effortsLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--help")
	cmd.Dir = h.Dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	killGroup(cmd) // a group that outlived the command: the read is done with it
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, errors.New("no reply within " + effortsLimit.String())
	case errors.As(err, &ee):
		why := LastLine(stderr.String())
		if why == "" {
			why = "no stderr"
		}
		return nil, fmt.Errorf("exit %d: %s", ee.ExitCode(), why)
	case err != nil:
		return nil, err
	}
	if h.Stderr {
		return HelpText(stdout.Bytes(), stderr.Bytes()), nil
	}
	return stdout.Bytes(), nil
}

// killGroup kills cmd's process group (nothing: cmd did not start); a group already gone is cmd's own completion.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return nil
}
