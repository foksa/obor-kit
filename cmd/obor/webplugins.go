package main

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/version"
	"obor/internal/web"
)

// pluginsStopWait bounds obor web's wait for its plugins to stop: above a plugin's own 5 s from TERM to KILL, and below
// the 20 s launchd gives obor web before it KILLs it.
const pluginsStopWait = 10 * time.Second

// startPlugins starts the supervisor of this machine's plugins beside an obor web that listens on addr. The returned
// stop ends the plugins and waits for that, at most pluginsStopWait; a second call does nothing. ctx's end stops them too.
func startPlugins(ctx context.Context, env project.Env, addr net.Addr) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	shim := ""
	if kit := project.KitRoot(env); kit != "" {
		shim = filepath.Join(kit, "bin", "obor")
	}
	s := &plugins.Supervisor{Env: env, Shim: shim, Version: version.Version, Out: flushWriter{}, WebURL: pluginURL(addr)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(ctx)
	}()
	return sync.OnceFunc(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(pluginsStopWait):
			fmt.Fprintln(flushWriter{}, "obor web: plugins: not stopped in time: the next obor web ends them")
		}
	})
}

// tailscaleReach is web.TailscaleReach; a test stubs it, so no test runs the tailscale CLI.
var tailscaleReach = web.TailscaleReach

// pluginURL asks for OBOR_WEB_URL: the address at which other devices open the obor web that listens on addr.
func pluginURL(addr net.Addr) func(context.Context) (string, bool) {
	port := 0
	if a, ok := addr.(*net.TCPAddr); ok {
		port = a.Port
	}
	return func(ctx context.Context) (string, bool) { return reachURL(tailscaleReach(ctx, port)) }
}

// reachURL is the https address of r's first rule that leads to obor web, "" for none. It follows the rule, not whether
// Tailscale runs. ok is false when r does not tell whether there is one: Tailscale could not be asked, or it does not
// know this machine's name yet.
func reachURL(r web.Reach) (url string, ok bool) {
	for _, a := range r.Addresses {
		if strings.HasPrefix(a.Address, "https://") {
			return strings.TrimSuffix(a.Address, "/"), true
		}
	}
	switch r.State {
	case web.ReachCouldNotAsk, web.ReachStarting, web.ReachSignedOut:
		return "", false
	}
	return "", true
}
