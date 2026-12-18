package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"time"

	"obor/internal/app/port"
	"obor/internal/osnotify"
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
// notify and withdraw are obor web's owner notes.
func startPlugins(ctx context.Context, env project.Env, addr net.Addr, notify func(context.Context, osnotify.Note) (string, error),
	withdraw func(context.Context, string) error) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	shim := ""
	if kit := project.KitRoot(env); kit != "" {
		shim = filepath.Join(kit, "bin", "obor")
	}
	s := &plugins.Supervisor{Env: env, Shim: shim, Version: version.Version, Out: flushWriter{}, WebURL: pluginURL(addr),
		Checkout: checkoutChanges, Notify: pluginNotify(notify), Withdraw: withdraw}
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

// pluginNotify is notify as the supervisor asks for it: a note that no backend showed is an UnavailableError.
func pluginNotify(notify func(context.Context, osnotify.Note) (string, error)) func(context.Context, osnotify.Note) error {
	return func(ctx context.Context, n osnotify.Note) error {
		backend, err := notify(ctx, n)
		var not *port.NotShown
		if errors.As(err, &not) {
			return &osnotify.UnavailableError{Reason: backend + ": " + not.Reason}
		}
		return err
	}
}

// tailscaleReach is web.TailscaleReach; a test stubs it, so no test runs the tailscale CLI.
var tailscaleReach = web.TailscaleReach

// pluginURL asks for OBOR_WEB_URL: the address at which other devices open the obor web that listens on addr.
func pluginURL(addr net.Addr) func(context.Context) (string, bool) {
	listen := ""
	if addr != nil {
		listen = addr.String()
	}
	return func(ctx context.Context) (string, bool) { return web.ReachURL(tailscaleReach(ctx, listen)) }
}
