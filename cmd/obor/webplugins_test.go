package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/sysproc"
	"obor/internal/web"
)

// obor web runs the list's plugins, with the address its Tailscale read gives for the address it bound, and has stopped
// them when it hands over to a new binary.
func TestWebRunsPluginsAndStopsThemFirst(t *testing.T) {
	every := webFollowEvery
	webFollowEvery = 10 * time.Millisecond
	t.Cleanup(func() { webFollowEvery = every })
	var changed atomic.Bool
	pid, aliveAtExec := 0, true
	rec := &execRec{at: func() { aliveAtExec = sysproc.Alive(pid) }}
	follows(t, changed.Load, rec)
	tailscaleReach = func(_ context.Context, listen string) web.Reach { // follows restores it
		return web.Reach{State: web.ReachListen, Addresses: []web.ReachAddress{{Address: "http://" + listen, Kind: web.ReachKindListen}}}
	}

	dir := t.TempDir()
	manifest, err := json.Marshal(map[string]any{"api": 1, "name": "demo", "version": "1", "description": "d",
		"run": map[string]any{"command": []string{"/bin/sleep", "300"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, plugins.ManifestFile), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.UpdateList(project.OSEnv, func(l *plugins.List) error {
		l.Plugins = append(l.Plugins, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- webCmd([]string{"--listen", "127.0.0.1:0"}) }()
	url := ""
	waitUntil(t, "the plugin's process", func() bool {
		st, _, err := plugins.ReadState(project.OSEnv)
		pid, url = st.Plugins["demo"].PID, st.WebURL
		return err == nil && pid != 0
	})
	if !sysproc.Alive(pid) {
		t.Fatalf("precondition: the plugin's pid %d does not run", pid)
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") || strings.HasSuffix(url, ":0") {
		t.Errorf("the plugins' address is %q, want the one read for the address obor web bound", url)
	}
	changed.Store(true)
	select {
	case rc := <-done:
		if rc != 0 || len(rec.got()) != 1 || aliveAtExec {
			t.Errorf("obor web returned %d after %d execs, the plugin alive at the exec: %v; want 0, 1, false", rc,
				len(rec.got()), aliveAtExec)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("obor web did not follow the new binary")
	}
}
