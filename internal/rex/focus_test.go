package rex

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// focusStub is a rex CLI for Focus: client ls answers clients, target.resolve answers block:b in session:s1, and do
// session.select and focus block:b succeed unless their failure text is set. calls is every call's arguments.
func focusStub(t *testing.T, clients, resolve, doFail, focusFail string) (cl *Client, calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	fail := func(name, content string) string {
		if content == "" {
			return ""
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	answer := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	log := filepath.Join(dir, "calls")
	els := func(path string) string {
		if path == "" {
			return "true"
		}
		return "[ -f " + shq(path) + " ] && { cat " + shq(path) + " >&2; exit 1; }"
	}
	script := `#!/bin/sh
printf '%s\n' "$*" >> ` + shq(log) + `
case "$*" in
*"client ls"*) cat ` + shq(answer("clients.json", clients)) + ` ;;
*"target.resolve"*) cat ` + shq(answer("resolve.json", resolve)) + ` ;;
*"do session.select"*) ` + els(fail("do.fail", doFail)) + ` ;;
*"focus "*) ` + els(fail("focus.fail", focusFail)) + ` ;;
*) printf 'unexpected call %s\n' "$*" >&2; exit 1 ;;
esac
`
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	calls = func() []string {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return &Client{Bin: bin, Env: []string{"PATH=/usr/bin:/bin"}}, calls
}

// A notification click's Focus over Rex's CLI: find the app client (`client ls --json`), resolve the block to its
// session (`target.resolve`), select the session in the app (`-C <client> do session.select session_id=<sid>`) and
// focus the block (`focus <block>`), every call with --autostart=false, returning Rex's bundle id. With several app
// clients the one on this Mac (principal.kind peer) is used; none, or none/many on this Mac, is an error. A refused
// client action is an error naming Remote Control; a gone block leaves the session selected; a gone session is an
// error.
func TestFocus(t *testing.T) {
	const (
		localClient = `{"client_id":"client:app1","info":{"kind":"app","platform":"macos","name":"Rex","version":"1.0.0","label":"studio"},"principal":{"kind":"peer","transport":"unix"},"connection_state":"connected"}`
		cliClient   = `{"client_id":"client:cli1","info":{"kind":"cli","platform":"macos","name":"rex"},"principal":{"kind":"peer","transport":"unix"},"connection_state":"connected"}`
		remoteApp   = `{"client_id":"client:phone","info":{"kind":"app","platform":"ios","name":"Rex","version":"1.0.0","label":"phone"},"principal":{"kind":"tailscale","node":"iphone","login_name":"owner@example.com"},"connection_state":"connected"}`
		otherRemote = `{"client_id":"client:studio","info":{"kind":"app","platform":"macos","name":"Rex","version":"1.0.0","label":"studio"},"principal":{"kind":"paired_device","node":"MacBook"},"connection_state":"connected"}`
		localApp    = `{"clients":[` + localClient + `,` + cliClient + `]}`
		resolve     = `{"results":[{"status":"resolved","target":{"session_id":"session:s1","window_id":"window:w1","label":"w1"}}]}`
		lsCall      = `--autostart=false client ls --json`
		resolveCall = `--autostart=false api call target.resolve {"kinds":["block"],"queries":["block:b"]}`
		selectCall  = `--autostart=false -C client:app1 do session.select session_id=session:s1`
		focusCall   = `--autostart=false focus block:b`
	)
	for _, c := range []struct {
		name       string
		clients    string
		doFail     string
		focusFail  string
		wantCalls  []string
		wantErr    []string
		notErr     []string
		wantBundle string
	}{
		{
			name:       "one app client: the call order and arguments",
			clients:    localApp,
			wantCalls:  []string{lsCall, resolveCall, selectCall, focusCall},
			wantBundle: "com.superlogical.rex",
		},
		{
			name:       "several app clients: the one on this Mac",
			clients:    `{"clients":[` + remoteApp + `,` + localClient + `]}`,
			wantCalls:  []string{lsCall, resolveCall, selectCall, focusCall},
			wantBundle: "com.superlogical.rex",
		},
		{
			name:      "several app clients, none on this Mac: error",
			clients:   `{"clients":[` + remoteApp + `,` + otherRemote + `]}`,
			wantCalls: []string{lsCall},
			wantErr:   []string{"2 Rex app clients", "0 are on this Mac"},
		},
		{
			name:      "no app client: error",
			clients:   `{"clients":[{"client_id":"client:cli1","info":{"kind":"cli"},"principal":{"kind":"peer"}}]}`,
			wantCalls: []string{lsCall},
			wantErr:   []string{"no Rex app client"},
		},
		{
			name:      "a refused action: Remote Control is named",
			clients:   localApp,
			doFail:    "Error: client declined session.select (status=403 code=refused)",
			wantCalls: []string{lsCall, resolveCall, selectCall},
			wantErr:   []string{"Remote Control"},
		},
		{
			name:       "a gone block: the session is selected only",
			clients:    localApp,
			focusFail:  "Error: no block block:b in any window (status=404 code=not_found)",
			wantCalls:  []string{lsCall, resolveCall, selectCall, focusCall},
			wantBundle: "com.superlogical.rex",
		},
		{
			name:      "a gone session: error",
			clients:   localApp,
			doFail:    "Error: no session session:s1 (status=404 code=session_not_found)",
			wantCalls: []string{lsCall, resolveCall, selectCall},
			wantErr:   []string{"session_not_found"},
			notErr:    []string{"Remote Control"},
		},
		{
			name:      "a focus error other than a gone block: error",
			clients:   localApp,
			focusFail: "Error: permission denied (status=403 code=permission_denied)",
			wantCalls: []string{lsCall, resolveCall, selectCall, focusCall},
			wantErr:   []string{"permission denied"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			cl, calls := focusStub(t, c.clients, resolve, c.doFail, c.focusFail)
			bundle, err := cl.Focus(ctx, "block:b")
			if got := calls(); !slices.Equal(got, c.wantCalls) {
				t.Errorf("calls %q,\nwant %q", got, c.wantCalls)
			}
			if len(c.wantErr) == 0 {
				if err != nil {
					t.Errorf("Focus = %v, want no error", err)
				}
			} else {
				if err == nil {
					t.Fatalf("Focus = no error, want one naming %q", c.wantErr)
				}
				for _, want := range c.wantErr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q does not name %q", err, want)
					}
				}
				for _, bad := range c.notErr {
					if strings.Contains(err.Error(), bad) {
						t.Errorf("error %q names %q, want it not to", err, bad)
					}
				}
			}
			if bundle != c.wantBundle {
				t.Errorf("bundle %q, want %q", bundle, c.wantBundle)
			}
		})
	}
}

// Rex's Focused is never focused, with Rex's bundle id, and runs no CLI: Rex does not expose the session its app shows.
func TestFocusedNever(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n: > "+shq(ran)+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cl := &Client{Bin: bin}
	focused, bundle, err := cl.Focused(ctx, "block:b")
	if focused || bundle != BundleID || err != nil {
		t.Errorf("Focused = %v, %q, %v; want false, %s, nil", focused, bundle, err, BundleID)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("the rex CLI ran (%v), want no call", err)
	}
}
