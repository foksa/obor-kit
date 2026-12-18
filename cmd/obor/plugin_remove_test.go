package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"obor/internal/plugins"
	"obor/internal/project"
)

// A removal that obor web does not finish in time says so and leaves the plugin marked: its state is stopping, every
// verb that would change it is refused, and so is a new add, until a second remove finishes it.
func TestPluginBeingRemoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // remove waits on the bubble's clock
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "src")
		writePluginManifest(t, dir, demoManifest)
		plugin := func(rc int, says string, args ...string) {
			t.Helper()
			var out bytes.Buffer
			if got := pluginRun(args, &pluginIO{env: env, out: &out, err: &out}); got != rc || !strings.Contains(out.String(), says) {
				t.Errorf("%v: exit %d, %q; want %d, %q", args, got, out.String(), rc, says)
			}
		}
		plugin(0, "OK plugin demo added", "add", dir, "--yes")
		data := filepath.Join(home, "plugins", "demo", "data", "keep")
		if err := os.MkdirAll(filepath.Dir(data), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(data, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		lockPath, err := plugins.SupervisorLockPath(env)
		if err != nil {
			t.Fatal(err)
		}
		web := project.NewLock(lockPath)
		if got, err := web.Try(); !got || err != nil {
			t.Fatalf("precondition: the supervisor lock: %v, %v", got, err)
		}

		plugin(1, "FAIL plugin demo is still stopping: obor web removes it once it has stopped", "remove", "demo")
		if _, err := os.Stat(data); err != nil {
			t.Errorf("the files went before the plugin stopped: %v", err)
		}
		listPath, _ := plugins.ListPath(env)
		marked, err := os.ReadFile(listPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"enable", "demo"}, {"disable", "demo"}, {"restart", "demo"}, {"set", "demo", "chat_id", "5"},
			{"update", "demo"}, {"update", "--all"}, {"add", dir, "--yes"}} {
			plugin(1, "is being removed", args...)
		}
		if now, err := os.ReadFile(listPath); err != nil || !bytes.Equal(now, marked) {
			t.Errorf("a refused verb changed the list: %s, %v", now, err)
		}
		plugin(0, "  state   stopping\n", "list")
		plugin(0, "", "logs", "demo")

		if err := web.Unlock(); err != nil {
			t.Fatal(err)
		}
		plugin(0, "OK plugin demo removed (data kept)", "remove", "demo", "--keep-data")
		if _, err := os.Stat(data); err != nil {
			t.Errorf("the last remove's --keep-data did not count: %v", err)
		}
		plugin(0, "OK plugin demo added", "add", dir, "--yes")
	})
}

// A terminal whose echo stays on gets no secret: the command names the stdin form and stores nothing.
func TestPluginSecretNeedsEchoOff(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"set", "demo", "bot_token"}, {"set", "demo"}, {"add"}} {
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "src")
		writePluginManifest(t, dir, demoManifest)
		var out bytes.Buffer
		if args[0] == "add" {
			args = append(args, dir, "--yes")
		} else if rc := pluginRun([]string{"add", dir, "--yes"}, &pluginIO{env: env, out: &out}); rc != 0 {
			t.Fatalf("precondition: add: exit %d, %q", rc, out.String())
		}
		out.Reset()
		asked := false
		rc := pluginRun(args, &pluginIO{env: env, in: strings.NewReader("s3cret\n"), out: &out, tty: true,
			noEcho: func() (func(), bool) { asked = true; return nil, false }})
		if rc != 1 || !asked || !strings.Contains(out.String(), "obor plugin set demo bot_token < <file>") {
			t.Errorf("%v: exit %d, asked %v, %q; want 1 and the stdin form", args, rc, asked, out.String())
		}
		if _, err := os.Stat(mustSettingsPath(t, env, "demo")); !os.IsNotExist(err) {
			t.Errorf("%v stored a setting (%v)", args, err)
		}
	}
}
