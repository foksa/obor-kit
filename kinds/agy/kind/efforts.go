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

// EffortsFile is the cached `agy --help` effort list, relative to HOME: one file for every project and lane.
const EffortsFile = ".obor/agy/efforts"

// effortsLimit bounds `agy --help` (under half a second with the CLI on PATH), well under the effort call's 10 s.
const effortsLimit = 4 * time.Second

// efforts is the effort values `agy --help` lists, from the cache under HOME: a hit costs a stat and a small read, a
// miss runs the CLI once per binary.
func efforts() agents.EffortList {
	file := ""
	if home := os.Getenv("HOME"); home != "" {
		file = filepath.Join(home, filepath.FromSlash(EffortsFile))
	}
	return agents.EffortsCache{File: file, Program: Name, Read: readEfforts}.List()
}

// readEfforts is `agy --help`'s effort values (HelpValues) and where obor read them.
func readEfforts(bin string) ([]string, string, error) {
	out, err := helpOutput(bin)
	if err != nil {
		return nil, "", err
	}
	list := agents.HelpValues(string(out), "--effort")
	if len(list) == 0 {
		return nil, "", errors.New("--help names no --effort list")
	}
	return list, Name + " --help", nil
}

// helpOutput is bin --help in its own process group, under effortsLimit: its stdout and stderr together (agy 1.5.23
// prints its listing on stderr), or an error naming the failure (a non-zero exit with its stderr's last line, a
// timeout, no bin). The group is killed with it.
func helpOutput(bin string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), effortsLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--help")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return signalGroup(cmd, syscall.SIGTERM, groupGrace) }
	cmd.WaitDelay = groupGrace + 100*time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	signalGroup(cmd, syscall.SIGKILL, 0)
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
