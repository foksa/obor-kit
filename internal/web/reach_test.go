package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	rvName   = "mac.tailnet-abc.ts.net"
	rvListen = "100.101.102.103:6267"

	rvRunning = `{"Version":"1.80.0","BackendState":"Running","Self":{"ID":"node-abc","DNSName":"mac.tailnet-abc.ts.net.","TailscaleIPs":["100.64.0.10","fd7a:115c:a1e0::10"],"Online":true},"Peer":{},"User":{}}`

	rvServeRoot = `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":false}}`

	rvFunnelRoot = `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":true}}`

	rvServeHere = `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://100.101.102.103:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":false}}`

	rvFunnelHere = `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/":{"Proxy":"http://100.101.102.103:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":true}}`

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
			wantReason: []string{"needs a rule at the root"},
		},
		{
			name: "Funnel on a path", status: rvRunning, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/obor":{"Proxy":"http://127.0.0.1:6267"}}}},"AllowFunnel":{"mac.tailnet-abc.ts.net:443":true}}`,
			wantState: ReachFunnel, wantName: rvName,
			wantAddrs: []ReachAddress{{Address: "https://" + rvName + "/obor", Kind: ReachKindFunnel,
				Off: "tailscale funnel --https=443 --set-path=/obor off"}},
			wantReason: []string{"Funnel rule forwards to obor web", "needs a rule at the root"},
		},
		{
			name: "stopped, a rule with a path", status: rvStopped, wantServe: true, wantRules: true,
			serve:     `{"TCP":{"443":{"HTTPS":true}},"Web":{"mac.tailnet-abc.ts.net:443":{"Handlers":{"/obor":{"Proxy":"http://127.0.0.1:6267"}}}}}`,
			wantState: ReachStopped, wantName: rvName, wantAddrs: []ReachAddress{servePath},
			wantReason: []string{"in place, on a path", "needs a rule at the root"}, wantNot: []string{"works again"},
		},
		{
			name: "a name in capitals with no closing dot", serve: rvServeRoot, wantServe: true, wantRules: true,
			status:    `{"BackendState":"Running","Self":{"DNSName":"Mac.Tailnet-ABC.ts.net"}}`,
			wantState: ReachServe, wantName: rvName, wantAddrs: []ReachAddress{serve443},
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
			got, rulesKnown := tailscaleReach(ctx, fmt.Sprintf("127.0.0.1:%d", port), bin, run)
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

// TestTailscaleReachListeners: the reach table beside both listeners (loopback and the Mac's Tailscale address):
// no rule, a rule here, a rule to another port, Funnel, and Tailscale stopped. It says each row's title, warning,
// commands, addresses and why a non-matching rule is only listed elsewhere. Made-up names only; no test runs
// tailscale.
func TestTailscaleReachListeners(t *testing.T) {
	serve443 := ReachAddress{Address: "https://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --https=443 off"}
	funnel443 := ReachAddress{Address: "https://" + rvName, Kind: ReachKindFunnel, Off: "tailscale funnel --https=443 off"}
	direct := ReachAddress{Address: "http://" + rvListen, Kind: ReachKindListen}
	otherPort := `{"TCP":{"443":{"HTTPS":true}},"Web":{"` + rvName + `:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8788"}}}},"AllowFunnel":{"` + rvName + `:443":false}}`
	serveHere, funnelHere := rvServeHere, rvFunnelHere
	for _, c := range []struct {
		name       string
		listen     string
		status     string
		serve      string
		serveErr   error
		wantState  ReachState
		wantTitle  string
		wantWarn   string
		wantAddrs  []ReachAddress
		wantOn     string
		wantOnNote string
		wantOff    string
		wantOther  int
		wantAddr   string // the other rule's address
		wantURL    string // the plugin address
		wantReason []string
	}{
		{
			name: "loopback: no rule", listen: DefaultListen, status: rvRunning, serve: `{}`,
			wantState: ReachNoRule, wantTitle: "Only this machine can open obor web",
			wantAddrs: []ReachAddress{}, wantOn: "tailscale serve --bg 6267", wantOnNote: "There is no login",
			wantReason: []string{"no tailscale serve rule", "127.0.0.1:6267"},
		},
		{
			name: "loopback: rule here", listen: DefaultListen, status: rvRunning, serve: rvServeRoot,
			wantState: ReachServe, wantTitle: "Your tailnet can open obor web", wantWarn: reachOnTailnet,
			wantAddrs: []ReachAddress{serve443}, wantOn: "tailscale serve --bg 6267",
			wantOff: "This page then stops on your other devices. Only this machine can turn it on again.", wantURL: "https://" + rvName,
		},
		{
			name: "loopback: rule to another port", listen: DefaultListen, status: rvRunning, serve: otherPort,
			wantState: ReachOtherPort, wantTitle: "Other devices cannot open obor web",
			wantAddrs: []ReachAddress{}, wantOn: "tailscale serve --bg 6267",
			wantOnNote: "Check first what uses port 8788", wantOther: 8788, wantAddr: "https://" + rvName,
			wantReason: []string{"8788", "not obor web's port 6267"},
		},
		{
			name: "loopback: Funnel rule here", listen: DefaultListen, status: rvRunning, serve: rvFunnelRoot,
			wantState: ReachFunnel, wantTitle: "Anyone on the internet can open obor web", wantWarn: reachOnInternet,
			wantAddrs: []ReachAddress{funnel443}, wantOn: "tailscale serve --bg 6267",
			wantOff: "Then look here again: your tailnet may still have a way in.", wantURL: "https://" + rvName, wantReason: []string{"Funnel"},
		},
		{
			name: "loopback: Tailscale stopped", listen: DefaultListen, status: rvStopped, serve: `{}`,
			wantState: ReachStopped, wantTitle: "Only this machine can open obor web",
			wantAddrs: []ReachAddress{}, wantOn: "tailscale serve --bg 6267", wantOnNote: "Tailscale then forwards https://" + rvName + "/ to obor web",
			wantReason: []string{"Tailscale is stopped", "Start Tailscale first"},
		},
		{
			name: "tailnet listener: no rule", listen: rvListen, status: rvRunning, serve: `{}`,
			wantState: ReachListen, wantTitle: "Your tailnet can open obor web", wantWarn: reachOnTailnet,
			wantAddrs: []ReachAddress{direct}, wantURL: "http://" + rvListen, wantReason: []string{"started by hand with --listen; it ends with that process"},
		},
		{
			name: "tailnet listener: rule here", listen: rvListen, status: rvRunning, serve: serveHere,
			wantState: ReachListen, wantTitle: "Your tailnet can open obor web", wantWarn: reachOnTailnet,
			wantAddrs:  []ReachAddress{direct, serve443},
			wantOff:    "A rule turned off does not end the direct listener: it stays open until this obor web ends.",
			wantURL:    "https://" + rvName,
			wantReason: []string{"started by hand with --listen; it ends with that process"},
		},
		{
			name: "tailnet listener: rule to another port", listen: rvListen, status: rvRunning, serve: otherPort,
			wantState: ReachListen, wantTitle: "Your tailnet can open obor web", wantWarn: reachOnTailnet,
			wantAddrs: []ReachAddress{direct}, wantOther: 8788, wantAddr: "https://" + rvName, wantURL: "http://" + rvListen,
			wantReason: []string{"started by hand with --listen; it ends with that process", "A rule forwards https://" + rvName + "/ to port 8788, not obor web's port 6267."},
		},
		{
			name: "tailnet listener: loopback rule on the same port leads elsewhere", listen: rvListen, status: rvRunning, serve: rvServeRoot,
			wantState: ReachListen, wantTitle: "Your tailnet can open obor web", wantWarn: reachOnTailnet,
			wantAddrs: []ReachAddress{direct}, wantOther: DefaultPort, wantAddr: "https://" + rvName, wantURL: "http://" + rvListen,
			wantReason: []string{"started by hand with --listen; it ends with that process", "A rule forwards https://" + rvName + "/ to another address, not this obor web at " + rvListen + "."},
		},
		{
			name: "tailnet listener: Funnel rule here", listen: rvListen, status: rvRunning, serve: funnelHere,
			wantState: ReachFunnel, wantTitle: "Anyone on the internet can open obor web", wantWarn: reachOnInternet,
			wantAddrs:  []ReachAddress{direct, funnel443},
			wantOff:    "Then look here again: your tailnet may still have a way in.",
			wantURL:    "https://" + rvName,
			wantReason: []string{"Funnel"},
		},
		{
			name: "tailnet listener: Funnel rule to loopback does not lead here", listen: rvListen, status: rvRunning, serve: rvFunnelRoot,
			wantState: ReachListen, wantTitle: "Your tailnet can open obor web", wantWarn: reachOnTailnet,
			wantAddrs: []ReachAddress{direct}, wantOther: DefaultPort, wantAddr: "https://" + rvName, wantURL: "http://" + rvListen,
			wantReason: []string{"started by hand with --listen; it ends with that process", "A rule forwards https://" + rvName + "/ to another address, not this obor web at " + rvListen + "."},
		},
		{
			name: "tailnet listener: Tailscale stopped", listen: rvListen, status: rvStopped, serve: `{}`,
			wantState: ReachStopped, wantTitle: "Other devices cannot open obor web: Tailscale is stopped",
			wantAddrs: []ReachAddress{direct}, wantURL: "http://" + rvListen,
			wantReason: []string{"direct listener is in place", "http://" + rvListen + "/ works again once Tailscale runs"},
		},
		{
			name: "tailnet listener: rules cannot be read, Tailscale runs", listen: rvListen, status: rvRunning, serveErr: errors.New("serve broke"),
			wantState: ReachListen, wantTitle: "Your tailnet can open obor web", wantWarn: reachOnTailnet,
			wantAddrs: []ReachAddress{direct}, wantURL: "http://" + rvListen,
			wantReason: []string{"started by hand with --listen; it ends with that process", "could not read its rules", "serve broke", "Funnel rule may be open"},
		},
		{
			name: "tailnet listener: rules cannot be read, Tailscale stopped", listen: rvListen, status: rvStopped, serveErr: errors.New("serve broke"),
			wantState: ReachStopped, wantTitle: "Other devices cannot open obor web: Tailscale is stopped",
			wantAddrs: []ReachAddress{direct}, wantURL: "http://" + rvListen,
			wantReason: []string{"direct listener is in place", "http://" + rvListen + "/ works again once Tailscale runs", "could not read its rules", "serve broke", "Funnel rule may be open"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := tailscaleBin{path: "/fake/tailscale", word: "tailscale"}
			run := func(ctx context.Context, path string, args ...string) ([]byte, error) {
				if path != bin.path {
					t.Errorf("path = %q, want %q", path, bin.path)
				}
				if d, ok := ctx.Deadline(); !ok || time.Until(d) > tailscaleWait {
					t.Errorf("command %v has no deadline within %v", args, tailscaleWait)
				}
				if len(args) > 0 && args[0] == "serve" {
					if c.serveErr != nil {
						return nil, c.serveErr
					}
					return []byte(c.serve), nil
				}
				return []byte(c.status), nil
			}
			got, rulesKnown := tailscaleReach(context.Background(), c.listen, bin, run)
			if wantRulesKnown := c.serveErr == nil; rulesKnown != wantRulesKnown {
				t.Errorf("rulesKnown = %v, want %v", rulesKnown, wantRulesKnown)
			}
			if got.State != c.wantState {
				t.Errorf("state = %q, want %q (reason %q)", got.State, c.wantState, got.Reason)
			}
			if got.Title != c.wantTitle {
				t.Errorf("title = %q, want %q", got.Title, c.wantTitle)
			}
			if got.Warning != c.wantWarn {
				t.Errorf("warning = %q, want %q", got.Warning, c.wantWarn)
			}
			if got.On != c.wantOn {
				t.Errorf("on = %q, want %q", got.On, c.wantOn)
			}
			if (got.OnNote != "") != (c.wantOnNote != "") || !strings.Contains(got.OnNote, c.wantOnNote) {
				t.Errorf("on note = %q, want it to contain %q", got.OnNote, c.wantOnNote)
			}
			if got.OffNote != c.wantOff {
				t.Errorf("off note = %q, want %q", got.OffNote, c.wantOff)
			}
			if len(got.Addresses) != len(c.wantAddrs) {
				t.Fatalf("addresses = %+v, want %+v", got.Addresses, c.wantAddrs)
			}
			for i := range c.wantAddrs {
				if got.Addresses[i] != c.wantAddrs[i] {
					t.Errorf("addresses[%d] = %+v, want %+v", i, got.Addresses[i], c.wantAddrs[i])
				}
			}
			if got.OtherPort != c.wantOther || got.OtherAddress != c.wantAddr {
				t.Errorf("other = port %d address %q, want port %d address %q", got.OtherPort, got.OtherAddress, c.wantOther, c.wantAddr)
			}
			if got.Name != rvName {
				t.Errorf("name = %q, want %q", got.Name, rvName)
			}
			if url, ok := ReachURL(got); url != c.wantURL || !ok {
				t.Errorf("plugin URL = %q, %v; want %q, true", url, ok, c.wantURL)
			}
			for _, want := range c.wantReason {
				if !strings.Contains(got.Reason, want) {
					t.Errorf("reason = %q, want it to contain %q", got.Reason, want)
				}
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
	got := TailscaleReach(context.Background(), DefaultListen)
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

	first := TailscaleReach(context.Background(), DefaultListen)
	if first.State != ReachServe || len(first.Addresses) != 1 || first.Addresses[0] != wantAddr[0] || calls != 2 {
		t.Fatalf("first read = %+v after %d commands, want serve with %+v and two commands", first, calls, wantAddr)
	}
	second := TailscaleReach(context.Background(), DefaultListen)
	if second.State != first.State || len(second.Addresses) != 1 || second.Addresses[0] != first.Addresses[0] || calls != 2 {
		t.Errorf("second read = %+v after %d commands, want the cached answer and no command", second, calls)
	}

	clock = clock.Add(6 * time.Second)
	state = "Stopped"
	stopped := TailscaleReach(context.Background(), DefaultListen)
	if stopped.State != ReachStopped || len(stopped.Addresses) != 1 || stopped.Addresses[0] != wantAddr[0] || calls != 4 {
		t.Errorf("stopped read = %+v after %d commands, want stopped with the rule's address still listed", stopped, calls)
	}

	clock = clock.Add(6 * time.Second)
	failStatus = true
	cannotAsk := TailscaleReach(context.Background(), DefaultListen)
	if cannotAsk.State != ReachCouldNotAsk || len(cannotAsk.Addresses) != 1 || cannotAsk.Addresses[0] != wantAddr[0] || calls != 5 {
		t.Errorf("could-not-ask read = %+v after %d commands, want could-not-ask keeping the last known address", cannotAsk, calls)
	}

	clock = clock.Add(6 * time.Second)
	failStatus, state, serveJSON = false, "Running", `{}`
	gone := TailscaleReach(context.Background(), DefaultListen)
	if gone.State != ReachNoRule || len(gone.Addresses) != 0 || calls != 7 {
		t.Errorf("rule gone read = %+v after %d commands, want no-rule with no addresses", gone, calls)
	}

	serveJSON = rvServeRoot
	other := TailscaleReach(context.Background(), "127.0.0.1:8787")
	if other.State != ReachOtherPort || other.OtherPort != DefaultPort || calls != 9 {
		t.Errorf("another port = %+v after %d commands, want a fresh read for that port (other-port %d)", other, calls, DefaultPort)
	}
}

// TestTailscaleReachKeepsDirectListenerAcrossCache: on a Tailscale-address listener the direct address is in every
// answer, also when the serve rules cannot be read; a previous answer's rules stay, a previous not-installed answer
// does not remove the direct address, and the direct address is listed once.
func TestTailscaleReachKeepsDirectListenerAcrossCache(t *testing.T) {
	find, run, now, every := tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor
	t.Cleanup(func() {
		tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor = find, run, now, every
		forgetTailscaleReach()
	})
	forgetTailscaleReach()
	clock := time.Unix(1700000000, 0)
	tailscaleNow = func() time.Time { return clock }
	tailscaleCacheFor = 5 * time.Second
	bin := tailscaleBin{path: "/fake/tailscale", word: "tailscale"}
	findErr, serveErr := errors.New("no tailscale CLI"), error(nil)
	tailscaleFind = func() (tailscaleBin, error) {
		if findErr != nil {
			return tailscaleBin{}, findErr
		}
		return bin, nil
	}
	tailscaleExec = func(ctx context.Context, path string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "serve" {
			if serveErr != nil {
				return nil, serveErr
			}
			return []byte(rvServeHere), nil
		}
		return []byte(rvRunning), nil
	}
	const listen = "http://" + rvListen
	direct := ReachAddress{Address: listen, Kind: ReachKindListen}
	rule := ReachAddress{Address: "https://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --https=443 off"}

	missing := TailscaleReach(context.Background(), rvListen)
	if missing.State != ReachNotInstalled || len(missing.Addresses) != 0 {
		t.Fatalf("not-installed read = %+v, want not-installed with no addresses", missing)
	}
	clock = clock.Add(6 * time.Second)
	findErr, serveErr = nil, errors.New("serve broke")
	unread := TailscaleReach(context.Background(), rvListen)
	if unread.State != ReachListen || len(unread.Addresses) != 1 || unread.Addresses[0] != direct {
		t.Fatalf("rules unreadable after not-installed = %+v, want listen with only the direct address", unread)
	}
	if url, ok := ReachURL(unread); url != listen || !ok {
		t.Errorf("plugin URL with rules unreadable = %q, %v; want %q, true", url, ok, listen)
	}
	clock = clock.Add(6 * time.Second)
	serveErr = nil
	known := TailscaleReach(context.Background(), rvListen)
	if known.State != ReachListen || len(known.Addresses) != 2 || known.Addresses[0] != direct || known.Addresses[1] != rule {
		t.Fatalf("rules read = %+v, want listen with the direct address and the matching rule", known)
	}
	clock = clock.Add(6 * time.Second)
	serveErr = errors.New("serve broke")
	kept := TailscaleReach(context.Background(), rvListen)
	if kept.State != ReachListen || len(kept.Addresses) != 2 || kept.Addresses[0] != direct || kept.Addresses[1] != rule {
		t.Errorf("rules unreadable after a rule was known = %+v, want the direct address once and the last known rule", kept)
	}
	if url, ok := ReachURL(kept); url != "https://"+rvName || !ok {
		t.Errorf("plugin URL with last known rule = %q, %v; want %q, true", url, ok, "https://"+rvName)
	}
	if !strings.Contains(kept.Reason, "could not read its rules") || strings.Contains(kept.Reason, "no tailscale serve rule") {
		t.Errorf("rules unreadable reason = %q, want it to say the rules could not be read", kept.Reason)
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
	go func() { done <- TailscaleReach(ctx, DefaultListen) }()
	<-entered
	cancel()
	canceled := <-done
	if canceled.State != ReachCouldNotAsk || !strings.Contains(canceled.Reason, "canceled") {
		t.Fatalf("canceled read = %+v, want could-not-ask saying canceled", canceled)
	}
	fresh := TailscaleReach(context.Background(), DefaultListen)
	if fresh.State != ReachServe || len(fresh.Addresses) != 1 {
		t.Errorf("fresh read after the canceled one = %+v, want serve with its address", fresh)
	}
	if calls != 3 {
		t.Errorf("Tailscale ran %d commands, want the canceled status read and then two fresh commands", calls)
	}
}

// TestReachURL: the plugin address is the first https rule address at the root, else the direct http listener address,
// whether Tailscale runs or not; with neither there is none, and an answer that does not tell, the rules not read
// included, is not known.
func TestReachURL(t *testing.T) {
	at := func(urls ...string) (out []ReachAddress) {
		for _, u := range urls {
			out = append(out, ReachAddress{Address: u})
		}
		return out
	}
	direct := func(u string) []ReachAddress {
		return []ReachAddress{{Address: u, Kind: ReachKindListen}}
	}
	withDirect := func(u string, rules ...string) []ReachAddress {
		return append(direct(u), at(rules...)...)
	}
	const listen = "http://100.101.102.103:6267"
	for _, c := range []struct {
		name string
		r    Reach
		url  string
		ok   bool
	}{
		{"a rule", Reach{State: ReachServe, Addresses: at("https://a.ts.net", "https://a.ts.net:8443")}, "https://a.ts.net", true},
		{"http before https", Reach{State: ReachServe, Addresses: at("http://a.ts.net", "https://a.ts.net:8443/")}, "https://a.ts.net:8443", true},
		{"stopped, with a rule", Reach{State: ReachStopped, Addresses: at("https://a.ts.net")}, "https://a.ts.net", true},
		{"could not ask, the last rule kept", Reach{State: ReachCouldNotAsk, Addresses: at("https://a.ts.net")}, "https://a.ts.net", true},
		{"could not ask", Reach{State: ReachCouldNotAsk}, "", false},
		{"starting", Reach{State: ReachStarting, rulesKnown: true}, "", false},
		{"signed out", Reach{State: ReachSignedOut, rulesKnown: true}, "", false},
		{"no rule", Reach{State: ReachNoRule, rulesKnown: true}, "", true},
		{"stopped, no rule", Reach{State: ReachStopped, rulesKnown: true}, "", true},
		{"stopped, the rules not read", Reach{State: ReachStopped}, "", false},
		{"not installed", Reach{State: ReachNotInstalled}, "", false},
		{"a rule on a path", Reach{State: ReachServe, rulesKnown: true, Addresses: at("https://a.ts.net/obor")}, "", true},
		{"a rule on a path before one at the root", Reach{State: ReachServe, rulesKnown: true, Addresses: at("https://a.ts.net/obor", "https://a.ts.net:8443")}, "https://a.ts.net:8443", true},
		{"could not ask, the last rule on a path", Reach{State: ReachCouldNotAsk, Addresses: at("https://a.ts.net/obor")}, "", false},
		{"direct listener with a rule on a path", Reach{State: ReachListen, rulesKnown: true, Addresses: withDirect(listen, "https://a.ts.net/obor")}, listen, true},
		{"direct listener, no rule", Reach{State: ReachListen, Addresses: direct(listen)}, listen, true},
		{"direct listener with a rule here", Reach{State: ReachListen, Addresses: withDirect(listen, "https://a.ts.net")}, "https://a.ts.net", true},
		{"direct listener with a rule elsewhere", Reach{State: ReachListen, Addresses: direct(listen), OtherPort: 8788, OtherAddress: "https://a.ts.net"}, listen, true},
		{"direct listener with a Funnel rule here", Reach{State: ReachFunnel, Addresses: withDirect(listen, "https://a.ts.net")}, "https://a.ts.net", true},
		{"stopped direct listener", Reach{State: ReachStopped, Addresses: direct(listen)}, listen, true},
		{"could not ask, direct listener kept", Reach{State: ReachCouldNotAsk, Addresses: direct(listen)}, listen, true},
	} {
		if url, ok := ReachURL(c.r); url != c.url || ok != c.ok {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, url, ok, c.url, c.ok)
		}
	}
}

// TestReachAPIReturnsReach: GET /api/reach answers the server's reach read for its listen address (DefaultListen
// when no --listen), with state, reason, addresses and commands.
func TestReachAPIReturnsReach(t *testing.T) {
	for _, c := range []struct {
		listen string
		asked  string
		port   int
		local  string
	}{
		{"", DefaultListen, DefaultPort, "http://127.0.0.1:6267/"},
		{"127.0.0.1:8787", "127.0.0.1:8787", 8787, "http://127.0.0.1:8787/"},
		{"100.64.0.10:9000", "100.64.0.10:9000", 9000, "http://100.64.0.10:9000/"},
	} {
		_, _, s := fixture(t)
		s.Listen = c.listen
		want := Reach{State: ReachServe, Name: rvName, On: "tailscale serve --bg " + fmt.Sprint(c.port),
			Addresses: []ReachAddress{{Address: "https://" + rvName, Kind: ReachKindServe, Off: "tailscale serve --https=443 off"}}}
		s.Reach = func(ctx context.Context, listen string) Reach {
			if listen != c.asked {
				t.Errorf("listen %q: reach asked for %q, want %q", c.listen, listen, c.asked)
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

// TestWebURLIsTheServersOneRead: the plugins' question asks for the server's listen address, and its answer also sets
// the name the Host check takes and reaches the internet note.
func TestWebURLIsTheServersOneRead(t *testing.T) {
	_, _, s := fixture(t)
	s.Listen = rvListen
	asked := ""
	s.Reach = func(_ context.Context, listen string) Reach {
		asked = listen
		return Reach{State: ReachFunnel, Name: rvName, Addresses: funnelOpen.Addresses}
	}
	if s.Tailscale() != "" {
		t.Fatalf("precondition: the name is %q before any read", s.Tailscale())
	}
	if url, ok := s.WebURL(context.Background()); url != "https://"+rvName+":8443" || !ok || asked != rvListen {
		t.Errorf("WebURL asked for %q and is %q, %v; want %s and the first rule's address", asked, url, ok, rvListen)
	}
	if s.Tailscale() != rvName {
		t.Errorf("the name is %q after the read, want %q", s.Tailscale(), rvName)
	}
	select {
	case r := <-s.reached.answers():
		if r.State != ReachFunnel {
			t.Errorf("the internet note got %+v, want the Funnel answer", r)
		}
	default:
		t.Error("the internet note got no answer")
	}
}

// TestHostCheckLearnsTailscalesName: a request under the name Tailscale has had since the last read is answered after
// one read, and its page may write; a foreign Host stays refused, with one read per cache time however many ask at once
// and also when the caller hangs up; an answer without a name keeps the name; after a rename the new name is answered
// and the old one refused. The address is said once per name.
func TestHostCheckLearnsTailscalesName(t *testing.T) {
	find, run, now, every := tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor
	t.Cleanup(func() {
		tailscaleFind, tailscaleExec, tailscaleNow, tailscaleCacheFor = find, run, now, every
		forgetTailscaleReach()
	})
	forgetTailscaleReach()
	var reads atomic.Int64
	name := "" // the name Tailscale reports, "" while it does not answer
	tailscaleFind = func() (tailscaleBin, error) { return tailscaleBin{path: "/fake/tailscale", word: "tailscale"}, nil }
	tailscaleExec = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "serve" {
			return []byte(`{}`), nil
		}
		reads.Add(1)
		time.Sleep(5 * time.Millisecond) // requests at the same moment overlap this read
		if name == "" {
			return nil, errors.New("no answer")
		}
		return []byte(`{"BackendState":"Running","Self":{"DNSName":"` + name + `."}}`), nil
	}
	clock := time.Unix(1700000000, 0)
	tailscaleNow = func() time.Time { return clock }
	tailscaleCacheFor = 5 * time.Second
	_, _, s := fixture(t)
	var log bytes.Buffer
	s.Log = &log
	s.Call = (&callSpy{reply: "PAUSE CLEARED"}).call
	h := s.Handler()
	want := func(when, host string, code int, total int64) {
		t.Helper()
		if w := at(h, http.MethodGet, "/api/projects", host); w.Code != code || reads.Load() != total {
			t.Errorf("%s: GET as %s: %d after %d reads, want %d after %d", when, host, w.Code, reads.Load(), code, total)
		}
	}
	flood := func(when string, total int64) {
		t.Helper()
		var wg sync.WaitGroup
		var refused atomic.Int64
		for range 20 {
			wg.Go(func() {
				if at(h, http.MethodGet, "/api/projects", "evil.example").Code == http.StatusForbidden {
					refused.Add(1)
				}
			})
		}
		wg.Wait()
		if refused.Load() != 20 || reads.Load() != total {
			t.Errorf("%s: %d of 20 foreign requests refused after %d reads, want all after %d", when, refused.Load(), reads.Load(), total)
		}
	}
	later := func() { clock = clock.Add(tailscaleCacheFor + time.Second) }

	want("a loopback Host asks nothing", DefaultListen, http.StatusOK, 0)
	want("Tailscale does not answer yet", rvName, http.StatusForbidden, 1)
	name = rvName
	later()
	want("the name is there", rvName, http.StatusOK, 2)
	if w := post(h, "/api/pause?project=pj", `{"clear":true}`, rvName,
		func(r *http.Request) { r.Header.Set("Origin", "https://"+rvName) }); w.Code != http.StatusOK {
		t.Errorf("the https page's POST: %d %s, want 200", w.Code, w.Body.String())
	}

	flood("within the cache time", 2)
	later()
	flood("after the cache time", 3)
	later()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gone := httptest.NewRequest(http.MethodGet, "/api/projects", nil).WithContext(ctx)
	gone.Host = "evil.example"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, gone)
	if w.Code != http.StatusForbidden || reads.Load() != 4 {
		t.Errorf("a caller that hung up: %d after %d reads, want 403 after 4", w.Code, reads.Load())
	}
	want("after the caller that hung up", "evil.example", http.StatusForbidden, 4)

	name = ""
	later()
	want("an answer without a name", "evil.example", http.StatusForbidden, 5)
	want("the name stays", rvName, http.StatusOK, 5)

	const renamed = "new.tailnet-abc.ts.net"
	name = renamed
	later()
	want("renamed", renamed, http.StatusOK, 6)
	want("the old name", rvName, http.StatusForbidden, 6)
	said := "obor web: https://%s/ (Tailscale serve; the certificate is Tailscale's)\n"
	if got := log.String(); got != fmt.Sprintf(said+said, rvName, renamed) {
		t.Errorf("obor web said %q, want each name's address once", got)
	}
}

// TestOriginAcceptsRulePorts: a page opened through a rule on another https port reads and may save
// (originCheck): the ports of rules that lead to this obor web are accepted (including a path rule's origin), and
// another port, another host or plain http is refused.
func TestOriginAcceptsRulePorts(t *testing.T) {
	name := rvName
	_, _, s := fixture(t)
	s.SetTailscale(name)
	s.Reach = func(context.Context, string) Reach {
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
