package kind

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

	"obor/internal/agents"
)

// EffortsFile is the cached `pi --help` effort list, relative to HOME: one file for every project and lane.
const EffortsFile = ".obor/pi/efforts"

// effortsLimit bounds `pi --help` (about 165 ms), well under the effort call's 10 s.
const effortsLimit = 4 * time.Second

// efforts is the effort values `pi --help` lists, from the cache under HOME: a hit costs a stat and a small read, a
// miss runs the CLI once per binary. The list is read outside the start's project and without --approve, so no
// project extension loads.
func efforts() agents.EffortList {
	file := ""
	if home := os.Getenv("HOME"); home != "" {
		file = filepath.Join(home, filepath.FromSlash(EffortsFile))
	}
	return agents.EffortsCache{File: file, Program: Name, Read: readEfforts}.List()
}

// readEfforts is `pi --help`'s thinking levels (HelpValues) and where obor read them.
func readEfforts(bin string) ([]string, string, error) {
	out, err := helpOutput(bin)
	if err != nil {
		return nil, "", err
	}
	list := agents.HelpValues(string(out), "--thinking")
	if len(list) == 0 {
		return nil, "", errors.New("--help names no --thinking list")
	}
	return list, Name + " --help", nil
}

// helpOutput is bin --help in a temp dir (outside the start's project) and without --approve, in its own process
// group, under effortsLimit: its stdout and stderr together (pi's stream is unverified), or an error naming the
// failure (a non-zero exit with its stderr's last line, a timeout, no bin). The group is killed with it.
func helpOutput(bin string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), effortsLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--help")
	cmd.Dir = os.TempDir()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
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
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, errors.New("no reply within " + effortsLimit.String())
	case errors.As(err, &ee):
		why := agents.LastLine(stderr.String())
		if why == "" {
			why = "no stderr"
		}
		return nil, fmt.Errorf("exit %d: %s", ee.ExitCode(), why)
	case err != nil:
		return nil, err
	}
	return agents.HelpText(stdout.Bytes(), stderr.Bytes()), nil
}
