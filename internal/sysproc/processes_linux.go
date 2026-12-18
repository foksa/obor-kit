//go:build linux

package sysproc

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"strings"
)

// Processes is every running process, zombies left out, read from /proc. Start is the boot id and the start in clock
// ticks since that boot: a wall-clock start moves when the clock is set, and ticks alone repeat after a reboot.
func Processes(ctx context.Context) ([]Process, error) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return nil, err
	}
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []Process
	for _, d := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue // ended since the listing
		}
		// "pid (comm) state ppid pgrp …": comm may hold spaces and parentheses, so the fields follow the last ")".
		f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
		if len(f) < 20 || f[0] == "Z" {
			continue
		}
		pgid, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		out = append(out, Process{PID: pid, PGID: pgid, Start: strings.TrimSpace(string(boot)) + ":" + f[19]})
	}
	return out, nil
}
