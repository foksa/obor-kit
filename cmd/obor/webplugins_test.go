package main

import (
	"encoding/json"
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

// OBOR_WEB_URL is the first https address of a rule that leads to obor web, whether Tailscale runs or not; with no such
// rule there is none, and an answer that does not tell is not known.
func TestReachURL(t *testing.T) {
	t.Parallel()
	at := func(urls ...string) (out []web.ReachAddress) {
		for _, u := range urls {
			out = append(out, web.ReachAddress{Address: u})
		}
		return out
	}
	for _, c := range []struct {
		name string
		r    web.Reach
		url  string
		ok   bool
	}{
		{"a rule", web.Reach{State: web.ReachServe, Addresses: at("https://a.ts.net", "https://a.ts.net:8443")}, "https://a.ts.net", true},
		{"http before https", web.Reach{State: web.ReachServe, Addresses: at("http://a.ts.net", "https://a.ts.net:8443/")}, "https://a.ts.net:8443", true},
		{"stopped, with a rule", web.Reach{State: web.ReachStopped, Addresses: at("https://a.ts.net")}, "https://a.ts.net", true},
		{"could not ask, the last rule kept", web.Reach{State: web.ReachCouldNotAsk, Addresses: at("https://a.ts.net")}, "https://a.ts.net", true},
		{"could not ask", web.Reach{State: web.ReachCouldNotAsk}, "", false},
		{"starting", web.Reach{State: web.ReachStarting}, "", false},
		{"signed out", web.Reach{State: web.ReachSignedOut}, "", false},
		{"no rule", web.Reach{State: web.ReachNoRule}, "", true},
		{"stopped, no rule", web.Reach{State: web.ReachStopped}, "", true},
		{"not installed", web.Reach{State: web.ReachNotInstalled}, "", true},
	} {
		if url, ok := reachURL(c.r); url != c.url || ok != c.ok {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, url, ok, c.url, c.ok)
		}
	}
}
