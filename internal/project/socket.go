package project

import (
	"fmt"
	"runtime"
)

// MaxSocketPath is the longest unix socket path obor accepts: a sun_path holds 104 bytes with its NUL on macOS (103
// for the path) and 108 on Linux (107).
var MaxSocketPath = maxSocketPath(runtime.GOOS)

// maxSocketPath is goos's longest socket path: Linux's sun_path is 108 bytes, macOS's 104 (a BSD system's too).
func maxSocketPath(goos string) int {
	if goos == "linux" {
		return 107
	}
	return 103
}

// CheckSocketPath fails when path is too long to be a unix socket address.
func CheckSocketPath(path string) error { return checkSocketPath(path, MaxSocketPath) }

// checkSocketPath is CheckSocketPath against bound, the platform's longest path.
func checkSocketPath(path string, bound int) error {
	if len(path) > bound {
		return fmt.Errorf("socket path is %d bytes, longer than the %d a unix socket allows: %s", len(path), bound, path)
	}
	return nil
}
