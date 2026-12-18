package herdr_test

import (
	"slices"
	"strings"
	"testing"

	"obor/internal/herdr"
)

// The server's command line names the session whose socket it is; a socket of no session is refused.
func TestServerArgs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ path, want string }{
		{"/h/.config/herdr/herdr.sock", "server"},
		{"/h/.config/herdr/sessions/work/herdr.sock", "--session work server"},
		{"/tmp/x/herdr.sock", ""},
		{"/h/.config/herdr/sessions/work/other.sock", ""},
		{"/other/.config/herdr/herdr.sock", ""},
	} {
		args, err := herdr.ServerArgs("/h", c.path)
		if got := strings.Join(args, " "); got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s: %q, %v; want %q", c.path, got, err, c.want)
		}
	}
}

// The server's environment is serve's without any terminal's, obor's or a Claude session's identity; herdr's config
// file name stays.
func TestServerEnv(t *testing.T) {
	t.Parallel()
	got := herdr.ScrubEnv([]string{"PATH=/usr/bin", "HOME=/h", "SSH_AUTH_SOCK=/s", "HERDR_CONFIG_PATH=/c", "HERDR_PANE_ID=w1:p2",
		"HERDR_SOCKET_PATH=/x", "HERDR_SESSION=x", "OBOR_ROLE=lead", "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=s",
		"HC_TERMINAL_ID=t3", "REX_BLOCK=block:1"})
	if want := []string{"PATH=/usr/bin", "HOME=/h", "SSH_AUTH_SOCK=/s", "HERDR_CONFIG_PATH=/c"}; !slices.Equal(got, want) {
		t.Errorf("env %q\nwant %q", got, want)
	}
}
