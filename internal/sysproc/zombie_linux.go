//go:build linux

package sysproc

import (
	"bytes"
	"os"
	"strconv"
)

// zombie: pid has exited and waits for its parent to reap it (state Z in /proc/<pid>/stat), so a signal 0 still
// reaches it though nothing runs. A pid with no readable stat is no zombie.
func zombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	// "pid (comm) state …": comm may hold spaces and parentheses, so the state follows the last ")".
	i := bytes.LastIndexByte(b, ')')
	return i >= 0 && i+2 < len(b) && b[i+2] == 'Z'
}
