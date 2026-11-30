package project

import "fmt"

// MaxSocketPath is the longest unix socket path obor accepts: macOS's sun_path holds 103 bytes plus its NUL (Linux
// allows 108).
const MaxSocketPath = 103

// CheckSocketPath fails when path is too long to be a unix socket address.
func CheckSocketPath(path string) error {
	if len(path) > MaxSocketPath {
		return fmt.Errorf("socket path is %d bytes, longer than the %d a unix socket allows: %s", len(path), MaxSocketPath, path)
	}
	return nil
}
