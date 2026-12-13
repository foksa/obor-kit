package hc

import "testing"

// socketPath finds the core's socket as hc does, /run/user/<uid> included: HC_SOCKET first, then
// $XDG_RUNTIME_DIR, then the user's runtime dir when it exists, else the session's state dir.
func TestSocketPathRuntimeFallback(t *testing.T) {
	for _, c := range []struct {
		name    string
		env     map[string]string
		uid     int
		runtime bool // /run/user/<uid> exists
		want    string
	}{
		{"HC_SOCKET wins over the runtime dir", map[string]string{"HC_SOCKET": "/s.sock"}, 1000, true, "/s.sock"},
		{"XDG_RUNTIME_DIR wins over the runtime dir", map[string]string{"XDG_RUNTIME_DIR": "/run"}, 1000, true, "/run/herdr-core/default.sock"},
		{"no XDG_RUNTIME_DIR: the runtime dir when it exists", map[string]string{"HOME": "/h"}, 1000, true, "/run/user/1000/herdr-core/default.sock"},
		{"no XDG_RUNTIME_DIR, the runtime dir named: the session's socket there", map[string]string{"HOME": "/h", "HC_SESSION": "p1"}, 1000, true, "/run/user/1000/herdr-core/p1.sock"},
		{"no runtime dir: the session's state dir", map[string]string{"HOME": "/h"}, 1000, false, "/h/.local/state/herdr-core/default/default.sock"},
		{"no uid: the session's state dir", map[string]string{"HOME": "/h"}, -1, true, "/h/.local/state/herdr-core/default/default.sock"},
	} {
		env := func(k string) (string, bool) { v, ok := c.env[k]; return v, ok }
		if got := socketPath(env, c.uid, func(int) bool { return c.runtime }); got != c.want {
			t.Errorf("%s: socketPath = %s, want %s", c.name, got, c.want)
		}
	}
}
