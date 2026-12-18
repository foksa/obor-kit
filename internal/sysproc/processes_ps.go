//go:build unix && !linux

package sysproc

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Processes is every running process, zombies left out, as ps lists them. ps runs in the C locale and UTC, so a
// process's Start reads the same from every caller.
func Processes(ctx context.Context) ([]Process, error) {
	cmd := exec.CommandContext(ctx, "/bin/ps", "-axo", "pid=,pgid=,stat=,lstart=")
	cmd.Env = []string{"LC_ALL=C", "TZ=UTC"}
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	var out []Process
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 4 || strings.HasPrefix(f[2], "Z") {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		pgid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, Process{PID: pid, PGID: pgid, Start: strings.Join(f[3:], " ")})
	}
	return out, nil
}
