//go:build integration

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/app/wire"
)

// A click's call to serve (askServe) over a real unix socket at the project's serve socket: one request line, the
// click_focus method with the project's root, the target's kind and id and no agent (the owner's); serve's reply is the
// bundle id, and its refusal is the call's error with serve's own words.
func TestAskServeOverTheSocket(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		answer string
		bundle string
		err    string
	}{
		{name: "a bundle id", answer: `{"reply":"dev.herdr.app"}`, bundle: "dev.herdr.app"},
		{name: "no app to raise", answer: `{}`},
		{name: "a refusal", answer: `{"error":"task T-8 holds no lane"}`, err: "task T-8 holds no lane"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, err := os.MkdirTemp("", "cf") // short: a unix socket path is limited
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(root) })
			sock := wire.SocketPath(root)
			if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("unix", sock)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { ln.Close() })
			lines := make(chan string, 1)
			go func() {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				line, _ := bufio.NewReader(conn).ReadString('\n')
				lines <- line
				_, _ = conn.Write([]byte(c.answer + "\n"))
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			bundle, err := askServe(ctx, root, webTarget{set: true, kind: "t", project: "proj", id: "T-8"})
			if bundle != c.bundle || c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Errorf("askServe = %q, %v; want %q and an error with %q", bundle, err, c.bundle, c.err)
			}
			var req struct {
				Method string `json:"method"`
				Call   struct {
					Root, Agent, Role, Kind, ID string
				} `json:"call"`
			}
			select {
			case line := <-lines:
				if err := json.Unmarshal([]byte(line), &req); err != nil {
					t.Fatalf("the request line %q: %v", line, err)
				}
			default:
				t.Fatal("serve got no request line")
			}
			if req.Method != wire.MethodClickFocus || req.Call.Root != root || req.Call.Kind != "t" || req.Call.ID != "T-8" ||
				req.Call.Agent != "" || req.Call.Role != "" {
				t.Errorf("request %+v, want click_focus of t T-8 at %s from the owner", req, root)
			}
		})
	}
}
