//go:build integration

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"obor/internal/app/wire"
)

// obor serve install / restart / uninstall in a project: the plist of its config name under HOME's LaunchAgents,
// running the kit's bin/obor in the project with the caller's PATH, and launchctl (a fake on PATH) told; obor status
// says down (install it) before and after. Off darwin each verb prints the one line (internal/service tests it).
func TestServeServiceVerbs(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("launchd: darwin only")
	}
	p := servedProject(t)
	home := t.TempDir()
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\ncase \"$1\" in print) [ -f " + bin + "/loaded ] || exit 113; " +
		"echo '\tpid = 999999' ;; bootstrap) : > " + bin + "/loaded ;; bootout) rm -f " + bin + "/loaded ;; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "launchctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	path := bin + ":" + os.Getenv("PATH")
	// The plist's PATH with the caller's per-shell fnm entries dropped (FNM_DIR here has no default alias): the
	// entries a shell carries (internal/service's TestPlistPathFnmMultishell pins the alias in their place).
	wantPath := path
	{
		var kept []string
		for _, entry := range strings.Split(path, ":") {
			if !strings.Contains(entry, "fnm_multishells/") {
				kept = append(kept, entry)
			}
		}
		wantPath = strings.Join(kept, ":")
	}
	env := []string{"HOME=" + home, "PATH=" + path, "FNM_DIR=" + t.TempDir(), "OBOR_STATE_HOME=" + t.TempDir(), "HERDR_SOCKET_PATH="}
	if rc, stdout, stderr := run(t, p.Root, env, "status"); rc != 0 || !strings.HasPrefix(stdout, "serve: down (obor serve install)\n") {
		t.Fatalf("status before install: %d %q %q", rc, stdout, stderr)
	}
	// Install and restart wait for the agent's serve to answer: the fake launchd's new serve is this project's
	// socket, there before install's preamble asks and stopped before status reads serve as down.
	serve := startFakeServeAt(t, wire.SocketPath(p.Root), wire.Status{}, "", "")
	rc, stdout, stderr := run(t, p.Root, env, "serve", "install")
	if rc != 0 || !strings.HasPrefix(stdout, "INSTALLED obor.serve.") || !strings.HasSuffix(stdout, "\nserve ready\n") {
		t.Fatalf("install: %d %q %q", rc, stdout, stderr)
	}
	if !strings.Contains(stdout, "warning: no obor.app at "+filepath.Join(home, "Applications", "obor.app")+":") {
		t.Errorf("install with no app installed prints no missing-app line:\n%s", stdout)
	}
	serve.stop()
	plists, _ := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "obor.serve.*.plist"))
	if len(plists) != 1 {
		t.Fatalf("plists: %q", plists)
	}
	// obor serve install brings the machine's page agent with it.
	webPlist := filepath.Join(home, "Library", "LaunchAgents", "obor.web.plist")
	if b, err := os.ReadFile(webPlist); err != nil || !strings.Contains(string(b), "<string>web</string>") {
		t.Errorf("obor serve install left no obor.web plist: %v\n%s", err, b)
	}
	b, _ := os.ReadFile(plists[0])
	for _, want := range []string{"<string>" + p.Root + "</string>", "/bin/obor</string>", "<string>serve</string>",
		"<string>" + wantPath + "</string>", p.Root + "/.obor/state/logs/serve.log"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("plist has no %q:\n%s", want, b)
		}
	}
	if strings.Contains(string(b), "HERDR_SOCKET_PATH") {
		t.Errorf("plist names an unset HERDR_SOCKET_PATH:\n%s", b)
	}
	if rc, stdout, stderr := run(t, p.Root, env, "status"); rc != 0 || !strings.HasPrefix(stdout, "serve: down (") ||
		strings.HasPrefix(stdout, "serve: down (obor serve install)") {
		t.Errorf("status with the agent installed, serve down: %d %q %q", rc, stdout, stderr)
	}
	serve = startFakeServeAt(t, wire.SocketPath(p.Root), wire.Status{}, "", "")
	if rc, stdout, stderr := run(t, p.Root, env, "serve", "restart"); rc != 0 ||
		!strings.HasPrefix(stdout, "RESTARTED obor.serve.") || !strings.HasSuffix(stdout, "\nserve ready\n") {
		t.Errorf("restart: %d %q %q", rc, stdout, stderr)
	}
	serve.stop()
	if rc, stdout, stderr := run(t, p.Root, env, "serve", "uninstall"); rc != 0 || !strings.HasPrefix(stdout, "UNINSTALLED obor.serve.") {
		t.Errorf("uninstall: %d %q %q", rc, stdout, stderr)
	}
	if _, err := os.Stat(plists[0]); !os.IsNotExist(err) {
		t.Errorf("plist left: %v", err)
	}
	// The last project's serve agent takes the machine's page agent with it.
	if _, err := os.Stat(webPlist); !os.IsNotExist(err) {
		t.Errorf("obor.web plist left after the last serve agent: %v", err)
	}
	calls, _ := os.ReadFile(log)
	for _, verb := range []string{"bootstrap gui/", "kickstart -k gui/", "bootout gui/"} {
		if !strings.Contains(string(calls), verb) {
			t.Errorf("launchctl never got %q:\n%s", verb, calls)
		}
	}
}
