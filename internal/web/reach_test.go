package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// forgetTailscaleReach clears TailscaleReach's cached answer, so one test's answer is not the next one's.
func forgetTailscaleReach() {
	tailscaleCached.mu.Lock()
	tailscaleCached.known = false
	tailscaleCached.mu.Unlock()
}

// recorded JSON for the reach table: made-up names and addresses, never any machine's.
const (
	rvName = "mac.tailnet-abc.ts.net"

	rvRunning = `{"Version":"1.80.0","BackendState":"Running","Self":{"ID":"node-abc","DNSName":"mac.tailnet-abc.ts.net.","TailscaleIPs":["100.64.0.10","fd7a:115c:a1e0::10"],"Online":true},"Peer":{},"User":{}}`

	rvServeRoot = `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":false}}`

	rvFunnelRoot = `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":true}}`

	rvStopped = `{"BackendState":"Stopped","Self":{"DNSName":"mac.tailnet-abc.ts.net.","TailscaleIPs":["100.64.0.10"]}}`
)

// TestTailscaleReachTable: one table over recorded JSON of both commands covers every state in docs/ui/plugins.md
// "Other devices", the read order, a rule with a path, several rules, another port, Funnel on, unknown fields,
// broken JSON, failures and commands that hang. Made-up names only; no test runs the tailscale CLI.
func TestTailscaleReachTable(t *testing.T) {
	serve443 := ReachAddress{Address: "https://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --https=443 off"}
	funnel443 := ReachAddress{Address: "https://" + rvName, Kind: ReachKindFunnel, Off: "tailscale funnel --https=443 off"}
	servePath := ReachAddress{Address: "https://" + rvName + "/obor", Kind: ReachKindServe,
		Off: "tailscale serve --https=443 --set-path=/obor off"}
	serve8443 := ReachAddress{Address: "https://" + rvName + ":8443", Kind: ReachKindServe,
		Off: "tailscale serve --https=8443 off"}
	serveHTTP8080 := ReachAddress{Address: "http://" + rvName + ":8080", Kind: ReachKindServe,
		Off: "tailscale serve --http=8080 off"}
	quotedWord := "'/Applications/Tailscale.app/Contents/MacOS/Tailscale'"
	for _, c := range []struct {
		name        string
		bin         tailscaleBin
		status      string
		serve       string
		statusErr   error
		serveErr    error
		hangStatus  bool
		hangServe   bool
		wantServe   bool
		wantRules   bool
		port        int
		wantState   ReachState
		wantTitle   string
		wantOnNote  string // a part of it ("": no on command is offered)
		wantName    string
		wantReason  []string
		wantNot     []string
		wantAddrs   []ReachAddress
		wantOther   int
		wantOtherAt string
	}{
		{
			name: "stopped no rule", status: rvStopped, serve: `{}`, wantServe: true, wantRules: true,
			wantTitle: "Only this machine can open obor web", wantOnNote: "Tailscale then forwards https://" + rvName + "/ to obor web", wantState: ReachStopped, wantName: rvName, wantReason: []string{"Tailscale is stopped", "Start Tailscale first"},
		},
		{
			name: "stopped rule there", status: rvStopped, serve: rvServeRoot, wantServe: true, wantRules: true,
			wantTitle: "Other devices cannot open obor web: Tailscale is stopped", wantState: ReachStopped, wantName: rvName, wantReason: []string{"https://" + rvName + "/", "works again once Tailscale runs"},
			wantAddrs: []ReachAddress{serve443},
		},
		{
			name: "stopped funnel rule", status: rvStopped, serve: rvFunnelRoot, wantServe: true, wantRules: true,
			wantTitle: "Other devices cannot open obor web: Tailscale is stopped", wantState: ReachStopped, wantName: rvName, wantReason: []string{"https://" + rvName + "/", "whole internet"},
			wantAddrs: []ReachAddress{funnel443},
		},
		{
			name:   "starting",
			status: `{"BackendState":"Starting","Self":{"DNSName":"mac.tailnet-abc.ts.net."}}`, serve: `{}`, wantServe: true, wantRules: true,
			wantTitle: "Tailscale is starting", wantState: ReachStarting, wantName: rvName, wantReason: []string{"moment"},
		},
		{
			name:   "no state is starting",
			status: `{"BackendState":"NoState"}`, serve: `{}`, wantServe: true, wantRules: true,
			wantTitle: "Tailscale is starting", wantState: ReachStarting, wantReason: []string{"moment"},
		},
		{
			name:   "signed out",
			status: `{"BackendState":"NeedsLogin","Self":{"DNSName":""}}`, serve: `{}`, wantServe: true, wantRules: true,
			wantTitle: "Other devices cannot open obor web: Tailscale is signed out", wantState: ReachSignedOut, wantReason: []string{"Sign in", "tailscale up"},
		},
		{
			name:   "waiting for approval",
			status: `{"BackendState":"NeedsMachineAuth"}`, serve: `{}`, wantServe: true, wantRules: true,
			wantTitle: "Other devices cannot open obor web: this machine waits for approval", wantState: ReachSignedOut, wantReason: []string{"Approve", "admin console"},
		},
		{
			name: "funnel rule", status: rvRunning, serve: rvFunnelRoot, wantServe: true, wantRules: true,
			wantTitle: "Anyone on the internet can open obor web", wantState: ReachFunnel, wantName: rvName, wantReason: []string{"Funnel"},
			wantAddrs: []ReachAddress{funnel443},
		},
		{
			name: "serve rule", status: rvRunning, serve: rvServeRoot, wantServe: true, wantRules: true,
			wantTitle: "Your tailnet can open obor web", wantState: ReachServe, wantName: rvName, wantAddrs: []ReachAddress{serve443},
		},
		{
			name: "rule with a path", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/obor":{"Proxy":"http://127.0.0.1:6267"}}}}}`,
			wantState: ReachServe, wantName: rvName, wantAddrs: []ReachAddress{servePath},
		},
		{
			name: "root and another path both lead here", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"},"/obor/":{"Proxy":"http://localhost:6267/"}}}}}`,
			wantState: ReachServe, wantName: rvName, wantAddrs: []ReachAddress{serve443, servePath},
		},
		{
			name: "web root and another path elsewhere", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"},"/admin":{"Proxy":"http://127.0.0.1:9999"}}}}}`,
			wantState: ReachServe, wantName: rvName, wantAddrs: []ReachAddress{serve443},
			wantOther: 9999, wantOtherAt: "https://" + rvName + "/admin",
		},
		{
			name: "two rules on another port", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true},"8443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9999"}}},"mac.tailnet-abc.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}}}`,
			wantState: ReachServe, wantName: rvName,
			wantAddrs: []ReachAddress{serve8443},
			wantOther: 9999, wantOtherAt: "https://" + rvName,
		},
		{
			name: "root on 8443 before path on 443", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true},"8443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/obor":{"Proxy":"http://127.0.0.1:6267"}}},"mac.tailnet-abc.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}}}`,
			wantState: ReachServe, wantName: rvName,
			wantAddrs: []ReachAddress{serve8443, servePath},
		},
		{
			name: "https before http", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"8080":{"HTTP":true},"8443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:8080":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}},"mac.tailnet-abc.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}}}`,
			wantState: ReachServe, wantName: rvName,
			wantAddrs: []ReachAddress{serve8443, serveHTTP8080},
		},
		{
			name: "other port only", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8788"}}}}}`,
			wantTitle: "Other devices cannot open obor web", wantOnNote: "Check first what uses port 8788", wantState: ReachOtherPort, wantName: rvName, wantReason: []string{"8788", "not obor web's port 6267"},
			wantOther: 8788, wantOtherAt: "https://" + rvName,
		},
		{
			name: "https+insecure proxy elsewhere", status: rvRunning, wantServe: true, wantRules: true,
			serve:      `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"https+insecure://localhost:8443"}}}}}`,
			wantOnNote: "Check first what uses port 8443", wantState: ReachOtherPort, wantName: rvName, wantReason: []string{"8443", "not obor web's port 6267"},
			wantOther: 8443, wantOtherAt: "https://" + rvName,
		},
		{
			name: "foreground funnel rule", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{},"Web":{},"Foreground":{"sess-1":{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":true}}}}`,
			wantState: ReachFunnel, wantName: rvName, wantReason: []string{"Funnel"},
			wantAddrs: []ReachAddress{{Address: "https://" + rvName, Kind: ReachKindFunnel, Off: ""}},
		},
		{
			name: "foreground serve rule has no off command", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"Foreground":{"sess-1":{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}}}}}`,
			wantState: ReachServe, wantName: rvName,
			wantAddrs: []ReachAddress{{Address: "https://" + rvName, Kind: ReachKindServe, Off: ""}},
		},
		{
			name: "funnel on another rule", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true},"8443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}},"mac.tailnet-abc.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9999"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:8443":true}}`,
			wantState: ReachServe, wantName: rvName, wantAddrs: []ReachAddress{serve443},
			wantOther: 9999, wantOtherAt: "https://" + rvName + ":8443",
		},
		{
			name: "no rule", status: rvRunning, serve: `{}`, wantServe: true, wantRules: true,
			wantTitle: "Only this machine can open obor web", wantOnNote: "Tailscale then forwards https://" + rvName + "/ to obor web", wantState: ReachNoRule, wantName: rvName, wantReason: []string{"no tailscale serve rule", "127.0.0.1:6267"},
		},
		{
			name: "empty serve output", status: rvRunning, serve: " \n", wantServe: true, wantRules: true,
			wantOnNote: "Tailscale then forwards https://" + rvName + "/ to obor web", wantState: ReachNoRule, wantName: rvName, wantReason: []string{"no tailscale serve rule"},
		},
		{
			name: "the on command's address is free: the other rule is on 8443", status: rvRunning, wantServe: true, wantRules: true,
			serve:      `{"TCP":{"8443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8788"}}}}}`,
			wantOnNote: "Tailscale then forwards https://" + rvName + "/ to obor web", wantState: ReachOtherPort, wantName: rvName,
			wantReason: []string{"8788"}, wantOther: 8788, wantOtherAt: "https://" + rvName + ":8443",
		},
		{
			name: "of two other ports, the one at the on command's address", status: rvRunning, wantServe: true, wantRules: true,
			serve:      `{"TCP":{"443":{"HTTPS":true},"10000":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:10000":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9999"}}},"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8788"}}}}}`,
			wantOnNote: "Check first what uses port 8788", wantState: ReachOtherPort, wantName: rvName,
			wantReason: []string{"8788"}, wantOther: 8788, wantOtherAt: "https://" + rvName,
		},
		{
			name: "stopped and the rules cannot be read", status: rvStopped, serveErr: errors.New("serve broke"), wantServe: true,
			wantTitle: "Other devices cannot open obor web: Tailscale is stopped",
			wantState: ReachStopped, wantName: rvName, wantReason: []string{"could not read its rules", "serve broke"},
		},
		{
			name: "unknown fields", wantServe: true, wantRules: true,
			status:    `{"Version":"1.81.0","BackendState":"Running","MagicDNSSuffix":"tailnet-abc.ts.net","Health":[],"Self":{"ID":"node-abc","DNSName":"mac.tailnet-abc.ts.net.","HostName":"mac"},"Peer":{"node-xyz":{}}}`,
			serve:     `{"Version":"1","TCP":{"443":{"HTTPS":true,"HTTP":false}},"Services":{"svc:other":{"TCP":{}}},"Foreground":{},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267","Text":"ignored"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":false}}`,
			wantState: ReachServe, wantName: rvName, wantAddrs: []ReachAddress{serve443},
		},
		{
			name: "bare port proxy", status: rvRunning, wantServe: true, wantRules: true, port: 8787,
			serve:     `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"8787"}}}}}`,
			wantState: ReachServe, wantName: rvName,
			wantAddrs: []ReachAddress{{Address: "https://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --https=443 off"}},
		},
		{
			name: "http rule", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"80":{"HTTP":true}},"Web":{"mac.tailnet-abc.ts.net:80":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}}}`,
			wantState: ReachServe, wantName: rvName,
			wantAddrs: []ReachAddress{{Address: "http://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --http=80 off"}},
		},
		{
			name: "quoted app path word", bin: tailscaleBin{path: "/Applications/Tailscale.app/Contents/MacOS/Tailscale", word: quotedWord},
			status: rvRunning, serve: rvServeRoot, wantServe: true, wantRules: true,
			wantState: ReachServe, wantName: rvName,
			wantAddrs: []ReachAddress{{Address: "https://" + rvName, Kind: ReachKindServe,
				Off: quotedWord + " serve --https=443 off"}},
		},
		{
			name: "unknown backend state", status: `{"BackendState":"Weird"}`,
			wantState: ReachCouldNotAsk, wantReason: []string{"BackendState", "Weird"},
		},
		{
			name: "broken status JSON", status: `{"BackendState":`,
			wantTitle: "Not known whether other devices can open obor web", wantState: ReachCouldNotAsk, wantReason: []string{"could not ask Tailscale", "tailscale status --json"},
		},
		{
			name: "broken serve JSON", status: rvRunning, serve: `{"Web":`, wantServe: true,
			wantState: ReachCouldNotAsk, wantName: rvName, wantReason: []string{"tailscale serve status --json"},
		},
		{
			name: "status command fails", statusErr: errors.New("exit status 1"),
			wantTitle: "Not known whether other devices can open obor web", wantState: ReachCouldNotAsk, wantReason: []string{"could not ask Tailscale", "tailscale status --json", "exit status 1"},
		},
		{
			name:      "failed command names stderr's first line",
			statusErr: &exec.ExitError{Stderr: []byte("failed to connect to local tailscaled\nsecond line\n")},
			wantState: ReachCouldNotAsk, wantReason: []string{"tailscale status --json", "failed to connect to local tailscaled"},
			wantNot: []string{"second line"},
		},
		{
			name: "serve command fails", status: rvRunning, serveErr: errors.New("serve broke"), wantServe: true,
			wantState: ReachCouldNotAsk, wantName: rvName, wantReason: []string{"tailscale serve status --json", "serve broke"},
		},
		{
			name: "status command hangs", hangStatus: true,
			wantState: ReachCouldNotAsk, wantReason: []string{"tailscale status --json", "timed out"},
		},
		{
			name: "serve command hangs", status: rvRunning, hangServe: true, wantServe: true,
			wantTitle: "Not known whether other devices can open obor web", wantState: ReachCouldNotAsk, wantName: rvName, wantReason: []string{"tailscale serve status --json", "timed out"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			port := c.port
			if port == 0 {
				port = DefaultPort
			}
			bin := c.bin
			if bin.path == "" {
				bin = tailscaleBin{path: "/fake/tailscale", word: "tailscale"}
			}
			ctx := context.Background()
			if c.hangStatus || c.hangServe {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
				defer cancel()
			}
			statusCalls, serveCalls := 0, 0
			var order []string
			run := func(ctx context.Context, path string, args ...string) ([]byte, error) {
				if path != bin.path {
					t.Errorf("path = %q, want %q", path, bin.path)
				}
				if d, ok := ctx.Deadline(); !ok || time.Until(d) > tailscaleWait {
					t.Errorf("command %v has no deadline within %v", args, tailscaleWait)
				}
				wantArgs := "status --json"
				if len(args) > 0 && args[0] == "serve" {
					wantArgs = "serve status --json"
				}
				if got := strings.Join(args, " "); got != wantArgs {
					t.Errorf("args = %q, want %q", got, wantArgs)
				}
				if len(args) > 0 && args[0] == "serve" {
					serveCalls++
					order = append(order, "serve")
					if c.hangServe {
						<-ctx.Done()
						return nil, ctx.Err()
					}
					if c.serveErr != nil {
						return nil, c.serveErr
					}
					return []byte(c.serve), nil
				}
				statusCalls++
				order = append(order, "status")
				if c.hangStatus {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				if c.statusErr != nil {
					return nil, c.statusErr
				}
				return []byte(c.status), nil
			}
			start := time.Now()
			got, rulesKnown := tailscaleReach(ctx, port, bin, run)
			if (c.hangStatus || c.hangServe) && time.Since(start) > time.Second {
				t.Errorf("a hanging command took %v, want the read bounded", time.Since(start))
			}
			if statusCalls != 1 {
				t.Errorf("status ran %d times, want once", statusCalls)
			}
			wantServe := 0
			if c.wantServe {
				wantServe = 1
			}
			if serveCalls != wantServe {
				t.Errorf("serve ran %d times, want %d", serveCalls, wantServe)
			}
			if len(order) > 1 && order[0] != "status" {
				t.Errorf("commands ran in order %v, want status before serve", order)
			}
			if rulesKnown != c.wantRules {
				t.Errorf("rulesKnown = %v, want %v", rulesKnown, c.wantRules)
			}
			if got.State != c.wantState {
				t.Errorf("state = %q, want %q (reason %q)", got.State, c.wantState, got.Reason)
			}
			if c.wantTitle != "" && got.Title != c.wantTitle || got.Title == "" {
				t.Errorf("title = %q, want %q", got.Title, c.wantTitle)
			}
			if open := got.State == ReachServe || got.State == ReachFunnel; (got.Warning != "") != open || (got.OffNote != "") != open {
				t.Errorf("state %s: warning %q, off note %q; want both exactly while a way in is open", got.State, got.Warning, got.OffNote)
			}
			if (got.OnNote != "") != (c.wantOnNote != "") || !strings.Contains(got.OnNote, c.wantOnNote) {
				t.Errorf("on note = %q, want it to contain %q", got.OnNote, c.wantOnNote)
			}
			if got.Name != c.wantName {
				t.Errorf("name = %q, want %q", got.Name, c.wantName)
			}
			if len(c.wantReason) == 0 {
				if got.Reason != "" {
					t.Errorf("reason = %q, want empty", got.Reason)
				}
			} else {
				for _, want := range c.wantReason {
					if !strings.Contains(got.Reason, want) {
						t.Errorf("reason = %q, want it to contain %q", got.Reason, want)
					}
				}
			}
			for _, not := range c.wantNot {
				if strings.Contains(got.Reason, not) {
					t.Errorf("reason = %q, want it not to contain %q", got.Reason, not)
				}
			}
			if len(got.Addresses) != len(c.wantAddrs) {
				t.Fatalf("addresses = %+v, want %+v", got.Addresses, c.wantAddrs)
			}
			for i := range c.wantAddrs {
				if got.Addresses[i] != c.wantAddrs[i] {
					t.Errorf("addresses[%d] = %+v, want %+v", i, got.Addresses[i], c.wantAddrs[i])
				}
			}
			if got.OtherPort != c.wantOther || got.OtherAddress != c.wantOtherAt {
				t.Errorf("other = port %d address %q, want port %d address %q", got.OtherPort, got.OtherAddress, c.wantOther, c.wantOtherAt)
			}
			wantOn := bin.word + " serve --bg " + fmt.Sprint(port)
			if got.On != wantOn {
				t.Errorf("on = %q, want %q", got.On, wantOn)
			}
		})
	}
}

// TestTailscaleReachNoCLI: neither tailscale on PATH nor Tailscale's Mac app is not-installed with the reason and no
// commands or addresses.
func TestTailscaleReachNoCLI(t *testing.T) {
	find, now, every := tailscaleFind, tailscaleNow, tailscaleCacheFor
	t.Cleanup(func() { tailscaleFind, tailscaleNow, tailscaleCacheFor = find, now, every; forgetTailscaleReach() })
	app := tailscaleApp
	t.Cleanup(func() { tailscaleApp = app })
	tailscaleFind, tailscaleNow, tailscaleCacheFor = tailscaleCLI, time.Now, time.Minute
	forgetTailscaleReach()
	t.Setenv("PATH", t.TempDir())
	tailscaleApp = filepath.Join(t.TempDir(), "Tailscale")
	got := TailscaleReach(context.Background(), DefaultPort)
	if got.State != ReachNotInstalled || !strings.Contains(got.Reason, "obor finds no Tailscale") ||
		len(got.Addresses) != 0 || got.On != "" {
		t.Errorf("with no CLI: %+v, want not-installed naming why and no commands or addresses", got)
	}
}

// TestTailscaleCLIWord: tailscale found on PATH is the bare word tailscale; the Mac app's fallback path is its full
// path quoted for a shell.
func TestTailscaleCLIWord(t *testing.T) {
	oldApp := tailscaleApp
	t.Cleanup(func() { tailscaleApp = oldApp })
	binDir := t.TempDir()
	path := filepath.Join(binDir, "tailscale")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	got, err := tailscaleCLI()
	if err != nil || got.path != path || got.word != "tailscale" {
		t.Errorf("on PATH: tailscaleCLI() = %+v, %v; want path %s and the bare word tailscale", got, err, path)
	}
	t.Setenv("PATH", t.TempDir())
	appDir := t.TempDir()
	appPath := filepath.Join(appDir, "Tailscale")
	if err := os.WriteFile(appPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tailscaleApp = appPath
	got, err = tailscaleCLI()
	if err != nil || got.path != appPath || got.word != "'"+appPath+"'" {
		t.Errorf("Mac app fallback: tailscaleCLI() = %+v, %v; want path %s and its quoted word %q", got, err, appPath, "'"+appPath+"'")
	}
}

// TestTailscaleReachCachesAndKeepsLastKnown: the answer is cached for tailscaleCacheFor and read again after it or
// for another port; a stopped Tailscale still lists the rule and its address; when Tailscale cannot be asked the
// last known address stays; a rule that is gone clears it.
func TestTailscaleReachCachesAndKeepsLastKnown(t *testing.T) {
	find, run, now, every := tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor
	t.Cleanup(func() {
		tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor = find, run, now, every
		forgetTailscaleReach()
	})
	forgetTailscaleReach()
	calls := 0
	state, serveJSON, failStatus := "Running", rvServeRoot, false
	tailscaleFind = func() (tailscaleBin, error) {
		return tailscaleBin{path: "/fake/tailscale", word: "tailscale"}, nil
	}
	tailscaleExec = func(ctx context.Context, path string, args ...string) ([]byte, error) {
		calls++
		if len(args) > 0 && args[0] == "serve" {
			return []byte(serveJSON), nil
		}
		if failStatus {
			return nil, errors.New("no answer")
		}
		return []byte(fmt.Sprintf(`{"BackendState":%q,"Self":{"DNSName":"%s."}}`, state, rvName)), nil
	}
	clock := time.Unix(1700000000, 0)
	tailscaleNow = func() time.Time { return clock }
	tailscaleCacheFor = 5 * time.Second
	wantAddr := []ReachAddress{{Address: "https://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --https=443 off"}}

	first := TailscaleReach(context.Background(), DefaultPort)
	if first.State != ReachServe || len(first.Addresses) != 1 || first.Addresses[0] != wantAddr[0] || calls != 2 {
		t.Fatalf("first read = %+v after %d commands, want serve with %+v and two commands", first, calls, wantAddr)
	}
	second := TailscaleReach(context.Background(), DefaultPort)
	if second.State != first.State || len(second.Addresses) != 1 || second.Addresses[0] != first.Addresses[0] || calls != 2 {
		t.Errorf("second read = %+v after %d commands, want the cached answer and no command", second, calls)
	}

	clock = clock.Add(6 * time.Second)
	state = "Stopped"
	stopped := TailscaleReach(context.Background(), DefaultPort)
	if stopped.State != ReachStopped || len(stopped.Addresses) != 1 || stopped.Addresses[0] != wantAddr[0] || calls != 4 {
		t.Errorf("stopped read = %+v after %d commands, want stopped with the rule's address still listed", stopped, calls)
	}

	clock = clock.Add(6 * time.Second)
	failStatus = true
	cannotAsk := TailscaleReach(context.Background(), DefaultPort)
	if cannotAsk.State != ReachCouldNotAsk || len(cannotAsk.Addresses) != 1 || cannotAsk.Addresses[0] != wantAddr[0] || calls != 5 {
		t.Errorf("could-not-ask read = %+v after %d commands, want could-not-ask keeping the last known address", cannotAsk, calls)
	}

	clock = clock.Add(6 * time.Second)
	failStatus, state, serveJSON = false, "Running", `{}`
	gone := TailscaleReach(context.Background(), DefaultPort)
	if gone.State != ReachNoRule || len(gone.Addresses) != 0 || calls != 7 {
		t.Errorf("rule gone read = %+v after %d commands, want no-rule with no addresses", gone, calls)
	}

	serveJSON = rvServeRoot
	other := TailscaleReach(context.Background(), 8787)
	if other.State != ReachOtherPort || other.OtherPort != DefaultPort || calls != 9 {
		t.Errorf("another port = %+v after %d commands, want a fresh read for that port (other-port %d)", other, calls, DefaultPort)
	}
}

// TestTailscaleReachDoesNotCacheCallerCancel: a request canceled mid-read does not store "canceled" in the shared
// cache for other pages or the plugin supervisor; a later call reads Tailscale fresh.
func TestTailscaleReachDoesNotCacheCallerCancel(t *testing.T) {
	find, run, now, every := tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor
	t.Cleanup(func() {
		tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor = find, run, now, every
		forgetTailscaleReach()
	})
	forgetTailscaleReach()
	entered := make(chan struct{})
	calls := 0
	tailscaleFind = func() (tailscaleBin, error) {
		return tailscaleBin{path: "/fake/tailscale", word: "tailscale"}, nil
	}
	tailscaleExec = func(ctx context.Context, path string, args ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		if len(args) > 0 && args[0] == "serve" {
			return []byte(rvServeRoot), nil
		}
		return []byte(rvRunning), nil
	}
	tailscaleNow = time.Now
	tailscaleCacheFor = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Reach, 1)
	go func() { done <- TailscaleReach(ctx, DefaultPort) }()
	<-entered
	cancel()
	canceled := <-done
	if canceled.State != ReachCouldNotAsk || !strings.Contains(canceled.Reason, "canceled") {
		t.Fatalf("canceled read = %+v, want could-not-ask saying canceled", canceled)
	}
	fresh := TailscaleReach(context.Background(), DefaultPort)
	if fresh.State != ReachServe || len(fresh.Addresses) != 1 {
		t.Errorf("fresh read after the canceled one = %+v, want serve with its address", fresh)
	}
	if calls != 3 {
		t.Errorf("Tailscale ran %d commands, want the canceled status read and then two fresh commands", calls)
	}
}

// TestReachAPIReturnsReach: GET /api/reach answers the server's reach read for its listen port (DefaultPort when no
// --listen), with state, reason, addresses and commands.
func TestReachAPIReturnsReach(t *testing.T) {
	for _, c := range []struct {
		listen string
		port   int
		local  string
	}{
		{"", DefaultPort, "http://127.0.0.1:6267/"},
		{"127.0.0.1:8787", 8787, "http://127.0.0.1:8787/"},
		{"100.64.0.10:9000", 9000, "http://100.64.0.10:9000/"},
	} {
		_, _, s := fixture(t)
		s.Listen = c.listen
		want := Reach{State: ReachServe, Name: rvName, On: "tailscale serve --bg " + fmt.Sprint(c.port),
			Addresses: []ReachAddress{{Address: "https://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --https=443 off"}}}
		s.Reach = func(ctx context.Context, port int) Reach {
			if port != c.port {
				t.Errorf("listen %q: reach asked for port %d, want %d", c.listen, port, c.port)
			}
			return want
		}
		r := get(t, s.Handler(), "/api/reach")
		if r.Code != http.StatusOK {
			t.Fatalf("listen %q: GET /api/reach: %d %s", c.listen, r.Code, r.Body.String())
		}
		var got Reach
		decode(t, r, &got)
		if got.State != want.State || got.Reason != want.Reason || got.Name != want.Name || got.On != want.On ||
			got.OtherPort != want.OtherPort || got.OtherAddress != want.OtherAddress || got.Local != c.local ||
			len(got.Addresses) != 1 || got.Addresses[0] != want.Addresses[0] {
			t.Errorf("listen %q: GET /api/reach = %+v, want %+v", c.listen, got, want)
		}
	}
}

// TestOriginAcceptsRulePorts: a page opened through a rule on another https port reads and may save
// (originCheck): the ports of rules that lead to this obor web are accepted (including a path rule's origin), and
// another port, another host or plain http is refused.
func TestOriginAcceptsRulePorts(t *testing.T) {
	name := rvName
	_, _, s := fixture(t)
	s.SetTailscale(name)
	s.Reach = func(context.Context, int) Reach {
		return Reach{State: ReachServe, Name: name, Addresses: []ReachAddress{
			{Address: "https://" + name + ":8443", Kind: ReachKindServe, Off: "tailscale serve --https=8443 off"},
			{Address: "https://" + name + ":9443/obor", Kind: ReachKindServe, Off: "tailscale serve --https=9443 --set-path=/obor off"},
		}}
	}
	spy := &callSpy{reply: "PAUSE CLEARED"}
	s.Call = spy.call
	h := s.Handler()
	origin := func(o string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Origin", o) }
	}
	for _, host := range []string{name + ":8443", name + ":9443", name} {
		var o string
		switch host {
		case name + ":8443":
			o = "https://" + name + ":8443"
		case name + ":9443":
			o = "https://" + name + ":9443"
		default:
			o = "https://" + name
		}
		if w := post(h, "/api/pause?project=pj", `{"clear":true}`, host, origin(o)); w.Code != http.StatusOK {
			t.Errorf("POST from rule origin %s under Host %s: %d %s, want 200", o, host, w.Code, w.Body.String())
		}
	}
	if n := len(spy.all()); n != 3 {
		t.Errorf("the rule-origin POSTs asked serve %d times, want 3", n)
	}
	for _, c := range []struct{ host, origin string }{
		{name + ":9999", "https://" + name + ":9999"}, // no rule on this port
		{name + ":443", "https://" + name + ":443"},   // no default-port rule
		{"other.ts.net:8443", "https://other.ts.net:8443"},
		{DefaultListen, "http://" + name + ":8443"}, // the rule's port over plain http is not its https origin
	} {
		if w := post(h, "/api/pause?project=pj", `{"clear":true}`, c.host, origin(c.origin)); w.Code != http.StatusForbidden {
			t.Errorf("POST Origin %s under Host %s: %d %s, want 403", c.origin, c.host, w.Code, w.Body.String())
		}
	}
	if n := len(spy.all()); n != 3 {
		t.Errorf("a refused rule-origin POST asked serve: %d calls, want the 3 accepted", n)
	}
}
