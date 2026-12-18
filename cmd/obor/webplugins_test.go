package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/sysproc"
	"obor/internal/web"
)

// obor web runs the list's plugins, and has stopped them when it hands over to a new binary.
func TestWebRunsPluginsAndStopsThemFirst(t *testing.T) {
	every := webFollowEvery
	webFollowEvery = 10 * time.Millisecond
	t.Cleanup(func() { webFollowEvery = every })
	var changed atomic.Bool
	pid, aliveAtExec := 0, true
	rec := &execRec{at: func() { aliveAtExec = sysproc.Alive(pid) }}
	follows(t, changed.Load, rec)

	dir := t.TempDir()
	manifest, err := json.Marshal(map[string]any{"api": 1, "name": "demo", "version": "1", "description": "d",
		"run": map[string]any{"command": []string{"/bin/sleep", "300"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, plugins.ManifestFile), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.SaveList(project.OSEnv, plugins.AbsentRev, plugins.List{Plugins: []plugins.Entry{
		{Name: "demo", Source: dir, Linked: true, Enabled: true}}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { done <- webCmd([]string{"--listen", "127.0.0.1:0"}) }()
	waitUntil(t, "the plugin's process", func() bool {
		st, _, err := plugins.ReadState(project.OSEnv)
		pid = st.Plugins["demo"].PID
		return err == nil && pid != 0
	})
	if !sysproc.Alive(pid) {
		t.Fatalf("precondition: the plugin's pid %d does not run", pid)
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

func TestPluginURL(t *testing.T) {
	old := tailscaleReach
	t.Cleanup(func() { tailscaleReach = old })
	const listen = "100.101.102.103:6267"
	var asked string
	tailscaleReach = func(_ context.Context, l string) web.Reach {
		asked = l
		return web.Reach{State: web.ReachListen, Addresses: []web.ReachAddress{{Address: "http://" + listen, Kind: web.ReachKindListen}}}
	}
	got, ok := pluginURL(&net.TCPAddr{IP: net.ParseIP("100.101.102.103"), Port: 6267})(context.Background())
	if asked != listen || got != "http://"+listen || !ok {
		t.Errorf("pluginURL on %s asked %q and got %q, %v; want %q, %q, true", listen, asked, got, ok, listen, "http://"+listen)
	}
}
