package project

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// CheckSocketPath: a path a sun_path holds is accepted; one byte over is refused, naming both lengths. The bound is
// the platform's: 103 bytes on macOS, 107 on Linux.
func TestCheckSocketPath(t *testing.T) {
	t.Parallel()
	if MaxSocketPath != maxSocketPath(runtime.GOOS) {
		t.Fatalf("MaxSocketPath %d on %s, want maxSocketPath %d", MaxSocketPath, runtime.GOOS, maxSocketPath(runtime.GOOS))
	}
	for _, c := range []struct {
		goos  string
		bound int
	}{
		{"darwin", 103},
		{"linux", 107},
	} {
		bound := maxSocketPath(c.goos)
		if bound != c.bound {
			t.Errorf("%s: maxSocketPath %d, want %d", c.goos, bound, c.bound)
			continue
		}
		at := "/" + strings.Repeat("a", bound-1)
		if err := checkSocketPath(at, bound); err != nil {
			t.Errorf("%s: %d-byte path (at the bound): %v, want ok", c.goos, bound, err)
		}
		long := "/" + strings.Repeat("a", bound)
		want := strconv.Itoa(bound+1) + " bytes, longer than the " + strconv.Itoa(bound)
		if err := checkSocketPath(long, bound); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %d-byte path (one over): %v, want an error naming %q", c.goos, bound+1, err, want)
		}
	}
}
