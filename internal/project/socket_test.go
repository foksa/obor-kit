package project

import (
	"strings"
	"testing"
)

// CheckSocketPath: a path a sun_path holds is accepted; one byte over is refused, naming both lengths.
func TestCheckSocketPath(t *testing.T) {
	t.Parallel()
	if err := CheckSocketPath("/" + strings.Repeat("a", 102)); err != nil {
		t.Errorf("103-byte path: %v, want ok", err)
	}
	long := "/" + strings.Repeat("a", 103)
	if err := CheckSocketPath(long); err == nil || !strings.Contains(err.Error(), "104 bytes, longer than the 103") {
		t.Errorf("104-byte path: %v, want a clear error", err)
	}
}
