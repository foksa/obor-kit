package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// relayBinary makes home's ~/.obor/bin/obor an executable file: the signed binary a plist starts when it is
// there (programArgs' relay form).
func relayBinary(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".obor", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "obor"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// installApp makes home's ~/Applications/obor.app/Contents/Info.plist a regular file: the installed app a plist
// names when it and the relay form are there.
func installApp(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, "Applications", "obor.app", "Contents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Info.plist"), []byte("<plist/>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The plist: obor serve from the kit in the project, at load, kept alive, its output in serve.log, the caller's PATH
// then the terminal's own variables (escaped, in the order the adapter names them); with none of them set, no such key.
// The golden's home is /Users/p&j (escaped as the plist writes it); the agent's home is a temp dir holding the
// relay binary and the installed app, so its path is swapped for the golden's before the comparison.
func TestPlistGolden(t *testing.T) {
	home := t.TempDir()
	relayBinary(t, home)
	installApp(t, home)
	s := Service{Name: "pj", Root: "/work/p&j", Kit: "/kit", Home: home, UID: 501, GOOS: "darwin", Path: "/opt/bin:/usr/bin",
		Env: []EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "/tmp/herdr.sock"}}}
	want, err := os.ReadFile(filepath.Join("testdata", "serve.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(string(launchdBackend{}.agent(s.job()).plist()), home, "/Users/p&amp;j"); got != string(want) {
		t.Errorf("plist:\n%s\nwant:\n%s", got, want)
	}
	s.Env = nil
	if got := string(launchdBackend{}.agent(s.job()).plist()); strings.Contains(got, "HERDR_SOCKET_PATH") || !strings.Contains(got, "<key>PATH</key>") {
		t.Errorf("plist without the terminal's variables:\n%s", got)
	}
	if s.File() != filepath.Join(s.Home, "Library", "LaunchAgents", "obor.serve.pj.plist") || s.Installed() {
		t.Errorf("file %s installed %v", s.File(), s.Installed())
	}
}

// The web agent's plist: obor web from the kit in the user's home (the page is every project's), at load, kept
// alive, its output in ~/.obor/web.log, the caller's PATH then the terminal's own variables; with none of them
// set, no such key. The agent's home is a temp dir holding the relay binary and the installed app, swapped
// for the golden's /Users/p&j (escaped) before the comparison, as TestPlistGolden's.
func TestWebPlistGolden(t *testing.T) {
	home := t.TempDir()
	relayBinary(t, home)
	installApp(t, home)
	w := Web{Kit: "/kit", Home: home, UID: 501, GOOS: "darwin", Path: "/opt/bin:/usr/bin",
		Env: []EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "/tmp/herdr.sock"}}}
	want, err := os.ReadFile(filepath.Join("testdata", "web.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.ReplaceAll(string(launchdBackend{}.agent(w.job()).plist()), home, "/Users/p&amp;j"); got != string(want) {
		t.Errorf("plist:\n%s\nwant:\n%s", got, want)
	}
	w.Env = nil
	if got := string(launchdBackend{}.agent(w.job()).plist()); strings.Contains(got, "HERDR_SOCKET_PATH") || !strings.Contains(got, "<key>PATH</key>") {
		t.Errorf("plist without the terminal's variables:\n%s", got)
	}
	if w.Label() != "obor.web" {
		t.Errorf("label %q", w.Label())
	}
	if w.File() != filepath.Join(w.Home, "Library", "LaunchAgents", "obor.web.plist") || w.Installed() {
		t.Errorf("file %s installed %v", w.File(), w.Installed())
	}
	if w.LogPath() != filepath.Join(w.Home, ".obor", "web.log") {
		t.Errorf("log path %s", w.LogPath())
	}
}

// Without an executable ~/.obor/bin/obor (none there, or one that is not executable) both agents run the kit's
// shim directly: [<kit>/bin/obor, serve|web], no relay path, no "from".
func TestPlistFallbackWithoutRelayBinary(t *testing.T) {
	for _, c := range []struct {
		name    string
		prepare func(t *testing.T, home string)
	}{
		{"no relay binary", func(t *testing.T, home string) {
			t.Helper()
			if _, err := os.Stat(filepath.Join(home, ".obor", "bin", "obor")); !os.IsNotExist(err) {
				t.Fatalf("precondition: no relay binary: %v", err)
			}
		}},
		{"a relay file that is not executable", func(t *testing.T, home string) {
			t.Helper()
			dir := filepath.Join(home, ".obor", "bin")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "obor"), []byte("#!/bin/sh\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Stat(filepath.Join(dir, "obor")); err != nil || fi.Mode()&0o111 != 0 {
				t.Fatalf("precondition: the relay file is not executable: %v %v", fi, err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			c.prepare(t, home)
			s := Service{Name: "pj", Root: "/work/pj", Kit: "/kit", Home: home, Path: "/usr/bin"}
			w := Web{Kit: "/kit", Home: home, Path: "/usr/bin"}
			for name, plist := range map[string]string{"serve": string(launchdBackend{}.agent(s.job()).plist()), "web": string(launchdBackend{}.agent(w.job()).plist())} {
				verb := "serve"
				if name == "web" {
					verb = "web"
				}
				want := "<string>/kit/bin/obor</string>\n\t\t<string>" + verb + "</string>"
				if !strings.Contains(plist, want) {
					t.Errorf("%s plist is not the direct form:\n%s", name, plist)
				}
				if strings.Contains(plist, "<string>from</string>") ||
					strings.Contains(plist, filepath.Join(home, ".obor", "bin", "obor")) {
					t.Errorf("%s plist names the relay binary:\n%s", name, plist)
				}
			}
		})
	}
}

// AssociatedBundleIdentifiers is written only for the relay form with the app installed: the relay without
// the app, the app without the relay and the relay with the app's Info.plist a directory all write neither
// the key nor the identifier, in both agents' plists.
func TestPlistNamesNoAppWithoutRelayAndApp(t *testing.T) {
	for _, c := range []struct {
		name    string
		relay   bool
		prepare func(t *testing.T, home string)
	}{
		{"relay and no app", true, func(t *testing.T, home string) {
			t.Helper()
			relayBinary(t, home)
			if _, err := os.Stat(filepath.Join(home, "Applications", "obor.app", "Contents", "Info.plist")); !os.IsNotExist(err) {
				t.Fatalf("precondition: no app: %v", err)
			}
		}},
		{"app and no relay", false, func(t *testing.T, home string) {
			t.Helper()
			installApp(t, home)
			if _, err := os.Stat(filepath.Join(home, ".obor", "bin", "obor")); !os.IsNotExist(err) {
				t.Fatalf("precondition: no relay binary: %v", err)
			}
		}},
		{"relay and the app's Info.plist is a directory", true, func(t *testing.T, home string) {
			t.Helper()
			relayBinary(t, home)
			path := filepath.Join(home, "Applications", "obor.app", "Contents", "Info.plist")
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
				t.Fatalf("precondition: Info.plist is a directory: %v %v", fi, err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			c.prepare(t, home)
			s := Service{Name: "pj", Root: "/work/pj", Kit: "/kit", Home: home, Path: "/usr/bin"}
			w := Web{Kit: "/kit", Home: home, Path: "/usr/bin"}
			for name, plist := range map[string]string{"serve": string(launchdBackend{}.agent(s.job()).plist()), "web": string(launchdBackend{}.agent(w.job()).plist())} {
				if c.relay && !strings.Contains(plist, "<string>from</string>") {
					t.Fatalf("precondition: the %s plist is the relay form:\n%s", name, plist)
				}
				if !c.relay && strings.Contains(plist, "<string>from</string>") {
					t.Fatalf("precondition: the %s plist is the direct form:\n%s", name, plist)
				}
				if strings.Contains(plist, "AssociatedBundleIdentifiers") || strings.Contains(plist, appBundleID) {
					t.Errorf("%s plist names the app:\n%s", name, plist)
				}
			}
		})
	}
}

// appBundleID is the identifier in macos/obor.app/Contents/Info.plist, the app a plist names with it.
func TestAppBundleIDIsTheAppsIdentifier(t *testing.T) {
	path := filepath.Join("..", "..", "macos", "obor.app", "Contents", "Info.plist")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]*)</string>`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("precondition: no CFBundleIdentifier in %s:\n%s", path, b)
	}
	if got := string(m[1]); got != appBundleID {
		t.Errorf("Info.plist's identifier %q, want appBundleID %q", got, appBundleID)
	}
}

// A plist installed in the direct form (no relay binary then) is not current once ~/.obor/bin/obor is
// executable: what an install would write is now the relay form, so obor serve install, obor start and obor
// init reinstall it. With the file gone the same plist is current again.
func TestCurrentOldPlistWhenRelayBinaryAppears(t *testing.T) {
	fakeLaunchctl(t)
	s := darwin(t)
	ctx := context.Background()
	if _, err := s.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Inspect(ctx).Current {
		t.Fatal("precondition: current after the install")
	}
	b, err := os.ReadFile(s.File())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "<string>/kit/bin/obor</string>\n\t\t<string>serve</string>") ||
		strings.Contains(string(b), "<string>from</string>") {
		t.Fatalf("precondition: the installed plist is the direct form:\n%s", b)
	}
	relayBinary(t, s.Home)
	if got := string(launchdBackend{}.agent(s.job()).plist()); !strings.Contains(got, "<string>from</string>") {
		t.Fatalf("precondition: an install would now write the relay form:\n%s", got)
	}
	if s.Inspect(ctx).Current {
		t.Error("current with the old-form plist once the relay binary is there")
	}
	if err := os.Remove(filepath.Join(s.Home, ".obor", "bin", "obor")); err != nil {
		t.Fatal(err)
	}
	if !s.Inspect(ctx).Current {
		t.Error("not current with the relay binary gone")
	}
}

// The plist's PATH: a per-shell fnm entry is fnm's stable default alias in its place when fnm has one (FNM_DIR,
// else ~/.local/share/fnm), dropped when it has none, written once however many per-shell entries the caller's
// PATH carries; an entry that is no per-shell directory is kept as it is, present or not.
func TestPlistPathFnmMultishell(t *testing.T) {
	makeAlias := func(dir string) string {
		t.Helper()
		alias := filepath.Join(dir, "aliases", "default", "bin")
		if err := os.MkdirAll(alias, 0o755); err != nil {
			t.Fatal(err)
		}
		return alias
	}
	fnmdir := t.TempDir()
	alias := makeAlias(fnmdir)
	home := t.TempDir()
	multi := filepath.Join(home, ".local", "state", "fnm_multishells", "123_456", "bin")
	s := Service{Name: "pj", Root: "/work/pj", Kit: "/kit", Home: home,
		Path: "/usr/bin:" + multi + ":/opt/bin", FNMDir: fnmdir}
	if got := string(launchdBackend{}.agent(s.job()).plist()); !strings.Contains(got, "<string>/usr/bin:"+alias+":/opt/bin</string>") ||
		strings.Contains(got, "fnm_multishells") {
		t.Errorf("the alias in the per-shell entry's place:\n%s", got)
	}
	w := Web{Kit: "/kit", Home: home, Path: multi + ":/usr/bin", FNMDir: fnmdir}
	if got := string(launchdBackend{}.agent(w.job()).plist()); !strings.Contains(got, "<string>"+alias+":/usr/bin</string>") {
		t.Errorf("the web plist's PATH with the alias:\n%s", got)
	}
	// No alias directory (an FNM_DIR without one): the entry is dropped.
	s.FNMDir = t.TempDir()
	if got := string(launchdBackend{}.agent(s.job()).plist()); !strings.Contains(got, "<string>/usr/bin:/opt/bin</string>") ||
		strings.Contains(got, "fnm_multishells") {
		t.Errorf("the per-shell entry with no alias:\n%s", got)
	}
	// No FNM_DIR: ~/.local/share/fnm's alias, and two per-shell entries write it once.
	homeAlias := makeAlias(filepath.Join(home, ".local", "share", "fnm"))
	other := filepath.Join(home, ".local", "state", "fnm_multishells", "789_0", "bin")
	s.FNMDir = ""
	s.Path = multi + ":/usr/bin:" + other
	if got := string(launchdBackend{}.agent(s.job()).plist()); !strings.Contains(got, "<string>"+homeAlias+":/usr/bin</string>") ||
		strings.Count(got, homeAlias) != 1 || strings.Contains(got, "fnm_multishells") {
		t.Errorf("two per-shell entries with the home alias, written once:\n%s", got)
	}
	// Nothing else is rewritten: an entry naming no directory there is kept.
	s.Path = "/no/such/bin:/usr/bin"
	if got := string(launchdBackend{}.agent(s.job()).plist()); !strings.Contains(got, "<string>/no/such/bin:/usr/bin</string>") {
		t.Errorf("a PATH with no per-shell entry:\n%s", got)
	}
}

// webAgent is the machine's web agent in a temp home, on darwin's launchd.
func webAgent(t *testing.T) Web {
	return Web{Kit: "/kit", Home: t.TempDir(), UID: 501, GOOS: "darwin", Path: "/usr/bin"}
}

// fakeLaunchd is an in-process launchctl (ExecLaunchctl): it records every call in calls and keeps one label's state:
// loaded and pid (print's answer while loaded; 0: loaded, no serve). Its knobs are launchd's states a test needs: eio,
// the number of bootstraps that fail with launchd's "5: Input/output error"; noload, a bootstrap that returns 0 loading
// nothing; printFail, every print failing exit 1 (a manager that could not be asked, not one that does not know the
// label); and kick, what kickstart -k does to a loaded label.
type fakeLaunchd struct {
	calls       []string
	loaded      bool
	pid         int // print's pid while loaded (0: loaded, no serve)
	eio         int
	loadOnError bool
	noload      bool
	printFail   bool
	kick        kick
}

// kick is kickstart -k's work: the new serve's pid (nil: the pid stays), whether it unloads the label, how long it
// waits for the old serve to exit, and its exit code.
type kick struct {
	pid    *int
	unload bool
	wait   time.Duration
	exit   int
}

// pidOf is a pid a kickstart gives serve (0: no serve runs).
func pidOf(p int) *int { return &p }

// pidLoaded is a State's pid and loaded: the flat pair a test reads off an Inspect.
func pidLoaded(st State) (int, bool) { return st.PID, st.Loaded }

// fakeLaunchctl installs a fake launchd for the test (the label not loaded, print's pid 4242 once it is) and returns
// it: its calls are the launchctl calls the verbs make.
func fakeLaunchctl(t *testing.T) *fakeLaunchd {
	t.Helper()
	f := &fakeLaunchd{pid: 4242}
	was := ExecLaunchctl
	ExecLaunchctl = f.run
	t.Cleanup(func() { ExecLaunchctl = was })
	return f
}

// run is the fake's ExecLaunchctl: one launchctl call's output and error. kickstart's wait is the bubble's clock in the
// tests that set it (synctest.Test), so a slow or a killed kickstart costs no wall time.
func (f *fakeLaunchd) run(ctx context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	switch args[0] {
	case "bootstrap":
		if f.eio > 0 {
			f.eio--
			if f.loadOnError {
				f.loaded = true
			}
			return []byte("Bootstrap failed: 5: Input/output error\n"), errors.New("exit status 5")
		}
		if !f.noload {
			f.loaded = true
		}
	case "bootout":
		if !f.loaded {
			return nil, errors.New("exit status 3")
		}
		f.loaded = false
	case "kickstart":
		if !f.loaded {
			return nil, errors.New("exit status 113")
		}
		if f.kick.pid != nil {
			f.pid = *f.kick.pid
		}
		if f.kick.unload {
			f.loaded = false
		}
		if f.kick.wait > 0 {
			select {
			case <-time.After(f.kick.wait):
			case <-ctx.Done(): // what launchctl's deadline makes of a kickstart still waiting
				return nil, errors.New("signal: killed")
			}
		}
		if f.kick.exit != 0 {
			return nil, fmt.Errorf("exit status %d", f.kick.exit)
		}
	case "print":
		if f.printFail {
			return []byte("launchd unavailable\n"), errors.New("exit status 1")
		}
		if !f.loaded {
			return []byte("Could not find service\n"), errors.New("exit status 113")
		}
		return []byte(fmt.Sprintf("\tpid = %d\n", f.pid)), nil
	default:
		return nil, fmt.Errorf("unexpected launchctl call %q", strings.Join(args, " "))
	}
	return nil, nil
}

// joined is the calls, one per line.
func (f *fakeLaunchd) joined() string { return strings.Join(f.calls, "\n") }

// darwin is a service in a temp home, on darwin's launchd.
func darwin(t *testing.T) Service {
	home := t.TempDir()
	return Service{Name: "pj", Root: filepath.Join(home, "pj"), Kit: "/kit", Home: home, UID: 501, GOOS: "darwin",
		Path: "/usr/bin"}
}

// installed is s installed in f (loaded, pid 4242), f's calls emptied.
func installed(t *testing.T, f *fakeLaunchd) Service {
	t.Helper()
	s := darwin(t)
	if _, err := s.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pid, loaded := pidLoaded(s.Inspect(context.Background())); !loaded || pid != 4242 {
		t.Fatalf("precondition: installed, pid 4242: %d %v", pid, loaded)
	}
	f.calls = nil
	return s
}

// install writes the plist and bootstraps it (a second install boots the loaded one out first); restart kickstarts
// it; uninstall boots it out and removes the plist; uninstall again and restart of nothing say it is not installed.
func TestVerbs(t *testing.T) {
	f := fakeLaunchctl(t)
	s := darwin(t)
	ctx := context.Background()
	if _, loaded := pidLoaded(s.Inspect(ctx)); loaded {
		t.Fatal("precondition: loaded before the install")
	}
	line, err := s.Install(ctx)
	if err != nil || !strings.HasPrefix(line, "INSTALLED obor.serve.pj (") {
		t.Fatalf("install: %q, %v", line, err)
	}
	if b, err := os.ReadFile(s.File()); err != nil || string(b) != string(launchdBackend{}.agent(s.job()).plist()) {
		t.Errorf("plist on disk: %v\n%s", err, b)
	}
	if _, err := os.Stat(filepath.Dir(s.LogPath())); err != nil {
		t.Errorf("log dir: %v", err)
	}
	if pid, loaded := pidLoaded(s.Inspect(ctx)); !loaded || pid != 4242 {
		t.Errorf("after install: pid %d, loaded %v; want 4242", pid, loaded)
	}
	if _, err := s.Install(ctx); err != nil {
		t.Fatalf("install again: %v", err)
	}
	if line, err := s.Restart(ctx); err != nil || line != "RESTARTED obor.serve.pj" {
		t.Errorf("restart: %q, %v", line, err)
	}
	if line, err := s.Uninstall(ctx); err != nil || line != "UNINSTALLED obor.serve.pj" {
		t.Errorf("uninstall: %q, %v", line, err)
	}
	if _, err := os.Stat(s.File()); !os.IsNotExist(err) {
		t.Errorf("plist left: %v", err)
	}
	plist := s.File()
	// each verb's owner print first; a bootstrap is followed by the print that it loaded, a bootout by the one that
	// it unloaded; the test's own PID reads are the 1st and 5th
	want := []string{"print gui/501/obor.serve.pj",
		"print gui/501/obor.serve.pj", "bootstrap gui/501 " + plist, "print gui/501/obor.serve.pj",
		"print gui/501/obor.serve.pj",
		"print gui/501/obor.serve.pj", "bootout gui/501/obor.serve.pj", "print gui/501/obor.serve.pj",
		"bootstrap gui/501 " + plist, "print gui/501/obor.serve.pj",
		"print gui/501/obor.serve.pj", "kickstart -k gui/501/obor.serve.pj",
		"print gui/501/obor.serve.pj", "bootout gui/501/obor.serve.pj", "print gui/501/obor.serve.pj"}
	if got := f.joined(); got != strings.Join(want, "\n") {
		t.Errorf("launchctl calls:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if line, err := s.Uninstall(ctx); err != nil || line != "obor.serve.pj is not installed" {
		t.Errorf("uninstall again: %q, %v", line, err)
	}
	if _, err := s.Restart(ctx); err == nil || !strings.Contains(err.Error(), "not installed (obor serve install)") {
		t.Errorf("restart of nothing: %v", err)
	}
}

// A plist of this label that runs serve for another project: install FAILs and leaves it (and launchd) alone; the
// same project's plist is no clash.
func TestInstallLabelClash(t *testing.T) {
	f := fakeLaunchctl(t)
	s := darwin(t)
	other := s
	other.Root = "/elsewhere/pj"
	if err := os.MkdirAll(filepath.Dir(s.File()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.File(), launchdBackend{}.agent(other.job()).plist(), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.Install(context.Background())
	if err == nil || !strings.Contains(err.Error(), "runs obor serve for /elsewhere/pj, not "+s.Root) {
		t.Fatalf("install over another project's plist: %v", err)
	}
	if b, _ := os.ReadFile(s.File()); string(b) != string(launchdBackend{}.agent(other.job()).plist()) {
		t.Errorf("the other project's plist was changed:\n%s", b)
	}
	if len(f.calls) != 0 {
		t.Errorf("launchctl called: %q", f.calls)
	}
	if err := os.WriteFile(s.File(), launchdBackend{}.agent(s.job()).plist(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Install(context.Background()); err != nil {
		t.Errorf("install over its own plist: %v", err)
	}
}

// uninstall and restart check the plist's owner first: another project's plist of this label FAILs naming
// it, and launchctl is never called — its agent is not booted out or kickstarted.
func TestVerbsLeaveAnotherRootsAgent(t *testing.T) {
	f := fakeLaunchctl(t)
	s := darwin(t)
	other := s
	other.Root = "/elsewhere/pj"
	if err := os.MkdirAll(filepath.Dir(s.File()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.File(), launchdBackend{}.agent(other.job()).plist(), 0o644); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(launchdBackend{}.agent(other.job()).plist()), "<string>/elsewhere/pj</string>") {
		t.Fatal("precondition: the plist runs serve for another root")
	}
	f.loaded = true
	ctx := context.Background()
	if _, loaded := pidLoaded(s.Inspect(ctx)); !loaded {
		t.Fatal("precondition: the label is loaded")
	}
	f.calls = nil // the precondition's own print is not the verbs' doing
	for name, verb := range map[string]func(context.Context) (string, error){"uninstall": s.Uninstall, "restart": s.Restart} {
		_, err := verb(ctx)
		if err == nil || !strings.Contains(err.Error(), "runs obor serve for /elsewhere/pj, not "+s.Root) {
			t.Fatalf("%s over another project's plist: %v", name, err)
		}
		if b, _ := os.ReadFile(s.File()); string(b) != string(launchdBackend{}.agent(other.job()).plist()) {
			t.Errorf("%s changed the other project's plist:\n%s", name, b)
		}
		if !f.loaded {
			t.Errorf("%s unloaded the other project's agent", name)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("launchctl called: %q", f.calls)
	}
}

// a label launchd has loaded with no plist at all is nobody's to boot out or kickstart: uninstall and
// restart FAIL saying whose it is cannot be told, and launchctl is only asked whether it is loaded.
func TestVerbsRefuseUnownedLabel(t *testing.T) {
	f := fakeLaunchctl(t)
	s := darwin(t)
	f.loaded = true
	if _, err := os.Stat(s.File()); !os.IsNotExist(err) {
		t.Fatalf("precondition: no plist: %v", err)
	}
	ctx := context.Background()
	for name, verb := range map[string]func(context.Context) (string, error){"uninstall": s.Uninstall, "restart": s.Restart} {
		_, err := verb(ctx)
		if err == nil || !strings.Contains(err.Error(), "cannot tell whose it is (launchctl bootout gui/501/obor.serve.pj by hand)") {
			t.Fatalf("%s of a loaded label with no plist: %v", name, err)
		}
		if !f.loaded {
			t.Errorf("%s unloaded the label", name)
		}
	}
	want := []string{"print gui/501/obor.serve.pj", "print gui/501/obor.serve.pj"}
	if got := f.joined(); got != strings.Join(want, "\n") {
		t.Errorf("launchctl calls:\n%s\nwant only the prints that read it:\n%s", got, strings.Join(want, "\n"))
	}
}

// On linux with no user manager answering (TestMain's systemctl) every verb prints the one line and does nothing
// (no launchctl, no definition).
func TestElsewhere(t *testing.T) {
	f := fakeLaunchctl(t)
	s := darwin(t)
	s.GOOS = "linux"
	ctx := context.Background()
	for name, verb := range map[string]func(context.Context) (string, error){
		"install": s.Install, "uninstall": s.Uninstall, "restart": s.Restart} {
		if line, err := verb(ctx); err != nil || line != "run `obor serve` yourself (no service manager on this platform)" {
			t.Errorf("%s on linux: %q, %v", name, line, err)
		}
	}
	if _, loaded := pidLoaded(s.Inspect(ctx)); loaded {
		t.Error("loaded on linux")
	}
	if len(f.calls) != 0 {
		t.Errorf("launchctl called: %q", f.calls)
	}
	if _, err := os.Stat(s.File()); !os.IsNotExist(err) {
		t.Errorf("plist written on linux: %v", err)
	}
}

// On linux with no user manager answering the web agent's verbs print the one line and do nothing (no launchctl,
// no definition).
func TestWebElsewhere(t *testing.T) {
	f := fakeLaunchctl(t)
	w := webAgent(t)
	w.GOOS = "linux"
	ctx := context.Background()
	for name, verb := range map[string]func(context.Context) (string, error){
		"install": w.Install, "uninstall": w.Uninstall, "uninstall last": w.UninstallLast} {
		if line, err := verb(ctx); err != nil || line != "run `obor serve` yourself (no service manager on this platform)" {
			t.Errorf("%s on linux: %q, %v", name, line, err)
		}
	}
	if _, loaded := pidLoaded(w.Inspect(ctx)); loaded {
		t.Error("loaded on linux")
	}
	if w.Inspect(ctx).Current {
		t.Error("current off darwin")
	}
	if len(f.calls) != 0 {
		t.Errorf("launchctl called: %q", f.calls)
	}
	if _, err := os.Stat(w.File()); !os.IsNotExist(err) {
		t.Errorf("plist written on linux: %v", err)
	}
}

// Inspect (State): the installed path, whether the definition is installed and current, loaded and pid, and
// the owner the installed definition names; a manager that could not be asked is CouldNotAsk with Err naming
// why, the disk facts still readable, never a plain not-installed.
func TestState(t *testing.T) {
	ctx := context.Background()
	wantFile := func(s Service) string {
		return filepath.Join(s.Home, "Library", "LaunchAgents", "obor.serve.pj.plist")
	}
	t.Run("nothing installed", func(t *testing.T) {
		fakeLaunchctl(t)
		s := darwin(t)
		if s.Manager() != "launchd" || s.Installed() {
			t.Fatalf("precondition: manager %q installed %v", s.Manager(), s.Installed())
		}
		st := s.Inspect(ctx)
		if st.File != wantFile(s) || st.Installed || st.Current || st.Loaded || st.PID != 0 ||
			st.Owner != "" || st.CouldNotAsk || st.Err != nil {
			t.Errorf("state of nothing installed: %+v", st)
		}
	})
	t.Run("installed and loaded", func(t *testing.T) {
		fakeLaunchctl(t)
		s := darwin(t)
		if _, err := s.Install(ctx); err != nil {
			t.Fatal(err)
		}
		st := s.Inspect(ctx)
		if st.File != wantFile(s) || !st.Installed || !st.Current || !st.Loaded || st.PID != 4242 ||
			st.Owner != s.Root || st.CouldNotAsk || st.Err != nil {
			t.Errorf("state of the installed job: %+v", st)
		}
	})
	t.Run("could not ask", func(t *testing.T) {
		f := fakeLaunchctl(t)
		s := darwin(t)
		if _, err := s.Install(ctx); err != nil {
			t.Fatal(err)
		}
		f.printFail = true
		st := s.Inspect(ctx)
		if !st.CouldNotAsk || st.Err == nil || !strings.Contains(st.Err.Error(), "launchd unavailable") ||
			st.Loaded || st.PID != 0 || st.Current || !st.Installed || st.Owner != s.Root {
			t.Errorf("state when launchd could not be asked: %+v (err %v)", st, st.Err)
		}
	})
}

// A manager that could not be asked blocks every mutation: the verb FAILs naming launchd and why, and no
// bootstrap, bootout or kickstart runs — a failed query never reads as not installed, so nothing is
// overwritten, unloaded or restarted on its say-so.
func TestCouldNotAskBlocksMutations(t *testing.T) {
	ctx := context.Background()
	blocked := func(t *testing.T, f *fakeLaunchd, inspect func() State) {
		t.Helper()
		st := inspect()
		if !st.CouldNotAsk || st.Err == nil {
			t.Fatalf("precondition: could-not-ask state: %+v (err %v)", st, st.Err)
		}
		f.calls = nil // the precondition's own print is not the verb's doing
	}
	for _, c := range []struct {
		name    string
		prepare func(t *testing.T, f *fakeLaunchd) (verb func(context.Context) (string, error), file string, installed bool)
	}{
		{"serve install", func(t *testing.T, f *fakeLaunchd) (func(context.Context) (string, error), string, bool) {
			s := darwin(t)
			f.printFail = true
			blocked(t, f, func() State { return s.Inspect(ctx) })
			return s.Install, s.File(), false
		}},
		{"serve restart", func(t *testing.T, f *fakeLaunchd) (func(context.Context) (string, error), string, bool) {
			s := darwin(t)
			if _, err := s.Install(ctx); err != nil {
				t.Fatal(err)
			}
			f.printFail = true
			blocked(t, f, func() State { return s.Inspect(ctx) })
			return s.Restart, s.File(), true
		}},
		{"serve uninstall", func(t *testing.T, f *fakeLaunchd) (func(context.Context) (string, error), string, bool) {
			s := darwin(t)
			if _, err := s.Install(ctx); err != nil {
				t.Fatal(err)
			}
			f.printFail = true
			blocked(t, f, func() State { return s.Inspect(ctx) })
			return s.Uninstall, s.File(), true
		}},
		{"web install", func(t *testing.T, f *fakeLaunchd) (func(context.Context) (string, error), string, bool) {
			w := webAgent(t)
			f.printFail = true
			blocked(t, f, func() State { return w.Inspect(ctx) })
			return w.Install, w.File(), false
		}},
		{"web uninstall", func(t *testing.T, f *fakeLaunchd) (func(context.Context) (string, error), string, bool) {
			w := webAgent(t)
			if _, err := w.Install(ctx); err != nil {
				t.Fatal(err)
			}
			f.printFail = true
			blocked(t, f, func() State { return w.Inspect(ctx) })
			return w.Uninstall, w.File(), true
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := fakeLaunchctl(t)
			verb, file, installed := c.prepare(t, f)
			if _, err := os.Stat(file); installed && err != nil {
				t.Fatalf("precondition: the installed file is there: %v", err)
			} else if !installed && !os.IsNotExist(err) {
				t.Fatalf("precondition: no installed file: %v", err)
			}
			line, err := verb(ctx)
			if err == nil || !strings.Contains(err.Error(), "could not ask launchd about") ||
				!strings.Contains(err.Error(), "launchd unavailable") {
				t.Fatalf("%s when launchd could not be asked: %q, %v", c.name, line, err)
			}
			for _, call := range f.calls {
				if strings.HasPrefix(call, "bootstrap") || strings.HasPrefix(call, "bootout") ||
					strings.HasPrefix(call, "kickstart") {
					t.Errorf("%s mutated launchd: %q", c.name, call)
				}
			}
			if _, err := os.Stat(file); installed && err != nil {
				t.Errorf("%s removed the installed file: %v", c.name, err)
			} else if !installed && !os.IsNotExist(err) {
				t.Errorf("%s wrote the installed file: %v", c.name, err)
			}
		})
	}
}

// The web agent's verbs: install writes the plist and bootstraps it; a current plist with its label loaded is
// reported current (the callers leave it alone); a stale one is written again and its agent reloaded; uninstall
// boots it out and removes the plist; uninstall again says it is not installed.
func TestWebVerbs(t *testing.T) {
	f := fakeLaunchctl(t)
	w := webAgent(t)
	ctx := context.Background()
	if _, loaded := pidLoaded(w.Inspect(ctx)); loaded {
		t.Fatal("precondition: loaded before the install")
	}
	if w.Inspect(ctx).Current {
		t.Fatal("current before the install")
	}
	line, err := w.Install(ctx)
	if err != nil || !strings.HasPrefix(line, "INSTALLED obor.web (") {
		t.Fatalf("install: %q, %v", line, err)
	}
	if b, err := os.ReadFile(w.File()); err != nil || string(b) != string(launchdBackend{}.agent(w.job()).plist()) {
		t.Errorf("plist on disk: %v\n%s", err, b)
	}
	if _, err := os.Stat(filepath.Dir(w.LogPath())); err != nil {
		t.Errorf("log dir: %v", err)
	}
	if pid, loaded := pidLoaded(w.Inspect(ctx)); !loaded || pid != 4242 {
		t.Errorf("after install: pid %d, loaded %v; want 4242", pid, loaded)
	}
	if !w.Inspect(ctx).Current {
		t.Error("not current after its install")
	}
	// another PATH than the plist's alone: current, so the agent is left alone; another terminal variable is
	// stale, so the next install writes and reloads it (and writes its PATH with it).
	moved := w
	moved.Path = "/opt/bin:/usr/bin"
	if !moved.Inspect(ctx).Current {
		t.Error("not current with only another PATH than the plist's")
	}
	stale := w
	stale.Env = []EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h.sock"}}
	if stale.Inspect(ctx).Current {
		t.Error("current with another terminal variable than the plist's")
	}
	f.calls = nil
	if line, err := stale.Install(ctx); err != nil || !strings.HasPrefix(line, "INSTALLED obor.web (") {
		t.Fatalf("install of the stale plist: %q, %v", line, err)
	}
	if b, _ := os.ReadFile(stale.File()); string(b) != string(launchdBackend{}.agent(stale.job()).plist()) {
		t.Errorf("stale plist not rewritten:\n%s", b)
	}
	if !strings.Contains(f.joined(), "bootout gui/501/obor.web") || !strings.Contains(f.joined(), "bootstrap gui/501 ") {
		t.Errorf("the stale agent's reload: %q", f.calls)
	}
	if line, err := moved.Uninstall(ctx); err != nil || line != "UNINSTALLED obor.web" {
		t.Errorf("uninstall: %q, %v", line, err)
	}
	if _, err := os.Stat(moved.File()); !os.IsNotExist(err) {
		t.Errorf("plist left: %v", err)
	}
	if _, loaded := pidLoaded(moved.Inspect(ctx)); loaded {
		t.Error("still loaded after the uninstall")
	}
	if line, err := moved.Uninstall(ctx); err != nil || line != "obor.web is not installed" {
		t.Errorf("uninstall again: %q, %v", line, err)
	}
}

// The web agent goes with the machine's last serve agent: uninstall leaves it (and its page running) while another
// project's obor.serve.* plist exists, and removes it with the last.
func TestWebUninstallLast(t *testing.T) {
	f := fakeLaunchctl(t)
	w := webAgent(t)
	ctx := context.Background()
	if _, err := w.Install(ctx); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(w.File()), "obor.serve.other.plist")
	if err := os.WriteFile(other, []byte("another project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if line, err := w.UninstallLast(ctx); err != nil || line != "" {
		t.Fatalf("uninstall with another project's agent: %q, %v; want nothing done", line, err)
	}
	if !f.loaded {
		t.Error("the web agent is unloaded while another project's serve agent is left")
	}
	if _, err := os.Stat(w.File()); err != nil {
		t.Errorf("the web plist is gone while another project's serve agent is left: %v", err)
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	if line, err := w.UninstallLast(ctx); err != nil || line != "UNINSTALLED obor.web" {
		t.Fatalf("uninstall with no serve agent left: %q, %v", line, err)
	}
	if f.loaded {
		t.Error("the web agent is still loaded with no serve agent left")
	}
	if _, err := os.Stat(w.File()); !os.IsNotExist(err) {
		t.Errorf("the web plist is left: %v", err)
	}
}

// Current: only after an install of this very plist that launchd has loaded; a PATH difference alone is current
// (unless the installed one is the PATH macOS gives an app),
// a changed program, working directory, log or another variable is not, and neither are an unloaded label and
// off darwin. An explicit Install still writes the new PATH.
func TestCurrent(t *testing.T) {
	f := fakeLaunchctl(t)
	s := darwin(t)
	ctx := context.Background()
	if s.Inspect(ctx).Current {
		t.Fatal("current before an install")
	}
	if _, err := s.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Inspect(ctx).Current {
		t.Fatal("not current after the install")
	}
	installed, err := os.ReadFile(s.File())
	if err != nil {
		t.Fatal(err)
	}
	if string(installed) != string(launchdBackend{}.agent(s.job()).plist()) {
		t.Fatal("precondition: the plist on disk is the installed one")
	}
	swap := func(old, new string) []byte {
		return []byte(strings.ReplaceAll(string(installed), old, new))
	}
	otherKit, otherEnv := s, s
	otherKit.Kit = "/other-kit"
	otherEnv.Env = []EnvVar{{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h.sock"}}
	for _, c := range []struct {
		name  string
		plist []byte
		want  bool
	}{
		{"only the PATH differs", swap("<string>/usr/bin</string>", "<string>/opt/bin:/usr/bin</string>"), true},
		{"the installed PATH is an app's", swap("<string>/usr/bin</string>", "<string>/usr/bin:/bin:/usr/sbin:/sbin</string>"), false},
		{"the program differs", launchdBackend{}.agent(otherKit.job()).plist(), false},
		{"the working directory differs", swap("<string>"+s.Root+"</string>", "<string>/elsewhere/pj</string>"), false},
		{"the log differs", swap("<string>"+s.LogPath()+"</string>", "<string>/elsewhere.log</string>"), false},
		{"another variable differs", launchdBackend{}.agent(otherEnv.job()).plist(), false},
	} {
		if string(c.plist) == string(installed) {
			t.Fatalf("precondition: %s: the plist differs from the installed one", c.name)
		}
		if err := os.WriteFile(s.File(), c.plist, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := s.Inspect(ctx).Current; got != c.want {
			t.Errorf("%s: current %v, want %v", c.name, got, c.want)
		}
		if err := os.WriteFile(s.File(), installed, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !s.Inspect(ctx).Current {
		t.Fatal("not current after the installed plist is restored")
	}
	moved := s
	moved.Path = "/opt/bin:/usr/bin"
	if _, err := moved.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(moved.File()); err != nil || string(b) != string(launchdBackend{}.agent(moved.job()).plist()) {
		t.Errorf("an explicit install with another PATH: the plist it wrote:\n%s\n%v", b, err)
	}
	f.loaded = false
	if s.Inspect(ctx).Current {
		t.Error("current while launchd has it unloaded")
	}
	s.GOOS = "linux"
	if s.Inspect(ctx).Current {
		t.Error("current off darwin")
	}
}

// Current with a per-shell fnm PATH installed: the rest of the plist is the installed one and fnm's stable
// alias is there, but its PATH still holds a …/fnm_multishells/1_2/bin entry → not current (the next install
// writes the alias once); a stable PATH that merely differs from the caller's → current.
func TestCurrentFnmMultishellPATH(t *testing.T) {
	fakeLaunchctl(t)
	s := darwin(t)
	fnmDir := t.TempDir()
	alias := filepath.Join(fnmDir, "aliases", "default", "bin")
	if err := os.MkdirAll(alias, 0o755); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(alias); err != nil || !fi.IsDir() {
		t.Fatalf("precondition: the alias dir is there: %v", err)
	}
	s.FNMDir = fnmDir
	ctx := context.Background()
	if _, err := s.Install(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Inspect(ctx).Current {
		t.Fatal("precondition: current after the install")
	}
	installed, err := os.ReadFile(s.File())
	if err != nil {
		t.Fatal(err)
	}
	multi := filepath.Join(s.Home, ".local", "state", "fnm_multishells", "1_2", "bin")
	for _, c := range []struct {
		name string
		path string
		want bool
	}{
		{"a per-shell fnm entry", multi + ":/usr/bin", false},
		{"a stable PATH differing from the caller's", alias + ":/opt/bin:/usr/bin", true},
	} {
		plist := []byte(strings.Replace(string(installed), "<string>/usr/bin</string>", "<string>"+c.path+"</string>", 1))
		if string(plist) == string(installed) || !strings.Contains(string(plist), "<string>"+c.path+"</string>") {
			t.Fatalf("precondition: %s: the plist's PATH is %s:\n%s", c.name, c.path, plist)
		}
		if err := os.WriteFile(s.File(), plist, 0o644); err != nil {
			t.Fatal(err)
		}
		if got := s.Inspect(ctx).Current; got != c.want {
			t.Errorf("%s: current %v, want %v", c.name, got, c.want)
		}
	}
}

// Install and Restart move a serve.log over MaxLog to serve.log.1 (replacing an old one) before they start
// the agent; a smaller or missing log is left; a failed rename returns the error and launchctl is not called to
// start anything.
func TestRotateLog(t *testing.T) {
	for _, verb := range []string{"install", "restart"} {
		run := func(s Service) error {
			var err error
			if verb == "install" {
				_, err = s.Install(context.Background())
			} else {
				_, err = s.Restart(context.Background())
			}
			return err
		}
		prep := func(t *testing.T) (Service, *fakeLaunchd) {
			f := fakeLaunchctl(t)
			s := darwin(t)
			if err := os.MkdirAll(filepath.Dir(s.LogPath()), 0o755); err != nil {
				t.Fatal(err)
			}
			if verb == "restart" {
				if _, err := s.Install(context.Background()); err != nil {
					t.Fatal(err)
				}
				if !f.loaded {
					t.Fatal("precondition: loaded")
				}
				f.calls = nil
			}
			return s, f
		}
		t.Run(verb+"/over the limit is renamed and the old .1 replaced", func(t *testing.T) {
			s, _ := prep(t)
			bigLog(t, s.LogPath(), MaxLog+1)
			if err := os.WriteFile(s.LogPath()+".1", []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := run(s); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(s.LogPath()); !os.IsNotExist(err) {
				t.Errorf("serve.log kept: %v", err)
			}
			if fi, err := os.Stat(s.LogPath() + ".1"); err != nil || fi.Size() != MaxLog+1 {
				t.Errorf("serve.log.1: %v %v", fi, err)
			}
		})
		t.Run(verb+"/at the limit is kept", func(t *testing.T) {
			s, _ := prep(t)
			bigLog(t, s.LogPath(), MaxLog)
			if err := run(s); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(s.LogPath()); err != nil {
				t.Errorf("serve.log gone: %v", err)
			}
			if _, err := os.Stat(s.LogPath() + ".1"); !os.IsNotExist(err) {
				t.Errorf("serve.log.1 made: %v", err)
			}
		})
		t.Run(verb+"/missing does nothing", func(t *testing.T) {
			s, _ := prep(t)
			if err := run(s); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(s.LogPath() + ".1"); !os.IsNotExist(err) {
				t.Errorf("serve.log.1 made: %v", err)
			}
		})
		t.Run(verb+"/rename error is returned and nothing is started", func(t *testing.T) {
			s, f := prep(t)
			bigLog(t, s.LogPath(), MaxLog+1)
			// a non-empty directory at .1 cannot be replaced by a file
			if err := os.MkdirAll(filepath.Join(s.LogPath()+".1", "x"), 0o755); err != nil {
				t.Fatal(err)
			}
			before := len(f.calls)
			if err := run(s); err == nil {
				t.Fatal("no error")
			}
			// only the owner check's print may have run; no bootstrap, bootout or kickstart
			for _, call := range f.calls[before:] {
				if !strings.HasPrefix(call, "print") {
					t.Errorf("%s after the failed rotation: %q", verb, call)
				}
			}
		})
	}
}

// bigLog makes path a sparse log of size bytes.
func bigLog(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
}

// serve's own start copies a serve.log over MaxLog to serve.log.1 (replacing an old one) and truncates
// serve.log in place, so the append-mode fd launchd holds keeps writing the same file at offset 0; a log at the limit
// or a missing one is left.
func TestRotateServeLog(t *testing.T) {
	const keep = "the old log\n"
	// setup is a project root with a serve.log of size bytes, its first bytes keep.
	setup := func(t *testing.T, size int64) (root, log, old string) {
		t.Helper()
		root = t.TempDir()
		log = ServeLog(root)
		if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
			t.Fatal(err)
		}
		bigLog(t, log, size)
		f, err := os.OpenFile(log, os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(keep); err != nil {
			t.Fatal(err)
		}
		return root, log, keep + strings.Repeat("\x00", int(size)-len(keep))
	}
	t.Run("over the limit is copied and truncated in place", func(t *testing.T) {
		root, log, old := setup(t, MaxLog+int64(len(keep)))
		if _, err := os.Stat(log + ".1"); !os.IsNotExist(err) {
			t.Fatalf("precondition: no .1: %v", err)
		}
		if err := os.WriteFile(log+".1", []byte("stale"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := RotateServeLog(root); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(log + ".1"); err != nil || string(b) != old {
			t.Errorf("serve.log.1: %v, %d bytes; want the old log, %d bytes", err, len(b), len(old))
		}
		if fi, err := os.Stat(log); err != nil || fi.Size() != 0 {
			t.Fatalf("serve.log: %v %v; want an empty file", fi, err)
		}
		// launchd's fd is in O_APPEND: its next write is the file's first byte, not the old offset.
		f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("after\n"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(log); err != nil || string(b) != "after\n" {
			t.Errorf("serve.log after an append: %v %q; want %q", err, b, "after\n")
		}
	})
	t.Run("at the limit is untouched", func(t *testing.T) {
		root, log, old := setup(t, MaxLog)
		if err := RotateServeLog(root); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(log); err != nil || string(b) != old {
			t.Errorf("serve.log changed: %v, %d bytes; want %d", err, len(b), len(old))
		}
		if _, err := os.Stat(log + ".1"); !os.IsNotExist(err) {
			t.Errorf("serve.log.1 made: %v", err)
		}
	})
	t.Run("a failed copy keeps the log", func(t *testing.T) {
		root, log, old := setup(t, MaxLog+int64(len(keep)))
		// a non-empty directory at .1 cannot be replaced by a file
		if err := os.MkdirAll(filepath.Join(log+".1", "x"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := RotateServeLog(root); err == nil {
			t.Fatal("no error")
		}
		if b, err := os.ReadFile(log); err != nil || string(b) != old {
			t.Errorf("serve.log changed: %v, %d bytes; want the old %d", err, len(b), len(old))
		}
	})
	t.Run("missing does nothing", func(t *testing.T) {
		root := t.TempDir()
		if err := RotateServeLog(root); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(ServeLog(root) + ".1"); !os.IsNotExist(err) {
			t.Errorf("serve.log.1 made: %v", err)
		}
	})
}

// kickstart -k waits for the old serve to exit; one slower than callTimeout (which does not bound it) but inside
// stopTimeout is a plain RESTARTED, no warning, kickstart called once. The wait is the bubble's clock.
func TestRestartSlowKickstart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := fakeLaunchctl(t)
		s := installed(t, f)
		f.kick = kick{pid: pidOf(4243), wait: callTimeout + time.Second}
		if f.kick.wait >= stopTimeout {
			t.Fatal("precondition: the kickstart is inside stopTimeout")
		}
		line, err := s.Restart(context.Background())
		if err != nil || line != "RESTARTED obor.serve.pj" {
			t.Fatalf("restart with a slow kickstart: %q, %v", line, err)
		}
		if n := strings.Count(f.joined(), "kickstart -k"); n != 1 {
			t.Errorf("kickstart called %d times: %q", n, f.calls)
		}
	})
}

// launchctl ended by its deadline (signal: killed, as the axis leads saw) while launchd did restart serve —
// the pid changed: RESTARTED with the new pid and a warning line naming launchctl's error and the old pid.
func TestRestartKickstartErrorPidChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := fakeLaunchctl(t)
		s := installed(t, f)
		was := stopTimeout
		stopTimeout = 300 * time.Millisecond
		t.Cleanup(func() { stopTimeout = was })
		f.kick = kick{pid: pidOf(4243), wait: 5 * time.Second}
		start := time.Now()
		line, err := s.Restart(context.Background())
		if err != nil {
			t.Fatalf("restart that happened reported a failure: %v", err)
		}
		lines := strings.Split(line, "\n")
		if len(lines) != 2 || lines[0] != "RESTARTED obor.serve.pj (pid 4243)" {
			t.Fatalf("restart: %q", line)
		}
		if lines[1] != "warning: launchctl kickstart -k gui/501/obor.serve.pj: signal: killed: serve restarted all the same (pid 4242 before)" {
			t.Errorf("warning line: %q", lines[1])
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("restart took %v: the killed kickstart was waited out", d)
		}
	})
}

// a kickstart error after which serve was not restarted is a FAIL naming launchctl's error and the state it
// left: the old pid still running, no serve running (the pid moved from 4242 to 0, which is no restart), or the label
// gone from launchd. The poll that finds it reads the whole settle window, on the bubble's clock.
func TestRestartKickstartErrorNotRestarted(t *testing.T) {
	for _, c := range []struct {
		name string
		kick kick
		want string
	}{
		{"pid unchanged", kick{exit: 1},
			"obor.serve.pj still runs the old serve (pid 4242), not restarted: obor serve restart again"},
		{"no serve runs", kick{exit: 1, pid: pidOf(0)},
			"obor.serve.pj is loaded but no serve runs (log "},
		{"unloaded", kick{exit: 1, unload: true},
			"obor.serve.pj is no longer loaded in launchd: obor serve install"},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := fakeLaunchctl(t)
				s := installed(t, f)
				f.kick = c.kick
				line, err := s.Restart(context.Background())
				if err == nil {
					t.Fatalf("restart: %q, no error", line)
				}
				if !strings.HasPrefix(err.Error(), "launchctl kickstart -k gui/501/obor.serve.pj: exit status 1") ||
					!strings.Contains(err.Error(), c.want) {
					t.Errorf("error: %v\nwant it to name %q", err, c.want)
				}
			})
		})
	}
}

// a reinstall whose bootstrap meets the label half torn down (5: Input/output error, nothing loaded) boots it
// out and bootstraps once more: INSTALLED, the label loaded.
func TestInstallBootstrapEIORetried(t *testing.T) {
	f := fakeLaunchctl(t)
	s := installed(t, f)
	f.eio = 1
	line, err := s.Install(context.Background())
	if err != nil || !strings.HasPrefix(line, "INSTALLED obor.serve.pj (") {
		t.Fatalf("install after a bootstrap EIO: %q, %v", line, err)
	}
	if !f.loaded {
		t.Error("the label is not loaded after the install")
	}
	var verbs []string
	for _, c := range f.calls {
		if !strings.HasPrefix(c, "print") {
			verbs = append(verbs, strings.Fields(c)[0])
		}
	}
	if got := strings.Join(verbs, " "); got != "bootout bootstrap bootout bootstrap" {
		t.Errorf("launchctl verbs: %s; want bootout bootstrap bootout bootstrap", got)
	}
}

// A failed bootstrap or a successful one that loads nothing reports the label's state and the agent's retry command.
func TestInstallFailure(t *testing.T) {
	t.Run("bootstrap fails twice", func(t *testing.T) {
		f := fakeLaunchctl(t)
		s := darwin(t)
		f.eio = 2
		line, err := s.Install(context.Background())
		if err == nil {
			t.Fatalf("install: %q, no error", line)
		}
		for _, want := range []string{"Bootstrap failed: 5: Input/output error; after a bootout, again: launchctl bootstrap",
			"obor.serve.pj is not loaded in launchd: obor serve install again (launchctl print gui/501/obor.serve.pj"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error: %v\nwant %q", err, want)
			}
		}
		if n := strings.Count(f.joined(), "bootstrap gui/501"); n != 2 {
			t.Errorf("bootstrap called %d times: %q", n, f.calls)
		}
		if f.loaded {
			t.Error("precondition of the message: the fake has the label loaded")
		}
	})
	t.Run("bootstrap loads nothing", func(t *testing.T) {
		f := fakeLaunchctl(t)
		s := darwin(t)
		f.noload = true
		line, err := s.Install(context.Background())
		if err == nil || !strings.Contains(err.Error(), "returned, but obor.serve.pj is not loaded in launchd: obor serve install again") {
			t.Errorf("install that loaded nothing: %q, %v", line, err)
		}
	})
	for _, tc := range []struct {
		name   string
		eio    int
		loaded bool
		want   string
	}{
		{"web bootstrap fails twice", 2, false, "obor.web is not loaded in launchd: obor web open again (launchctl print gui/501/obor.web"},
		{"web bootstrap loads nothing", 0, false, "returned, but obor.web is not loaded in launchd: obor web open again"},
		{"web bootstrap fails with label loaded", 2, true, "obor.web is loaded (pid 4242), maybe from the plist before this one: obor web open again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fakeLaunchctl(t)
			f.eio = tc.eio
			f.loadOnError = tc.loaded
			f.noload = tc.eio == 0
			line, err := webAgent(t).Install(context.Background())
			if f.loaded != tc.loaded || f.eio != 0 {
				t.Fatalf("unexpected bootstrap state: %+v", f)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("install: %q, %v\nwant %q", line, err, tc.want)
			}
		})
	}
}

// The exec boundary, the package's one test that starts a process: launchctl's arguments reach the binary, its output
// and exit code come back in the error, and a call past its deadline is killed. Every other test answers launchd in
// process (fakeLaunchctl).
func TestLaunchctlExec(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$1" in
exit) echo "launchd said no" >&2; exit 3 ;;
slow) exec sleep 30 ;;
esac
echo "$*"
`
	if err := os.WriteFile(filepath.Join(dir, "launchctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	out, err := launchctl(context.Background(), callTimeout, "print", "gui/501/obor.serve.pj")
	if err != nil || out != "print gui/501/obor.serve.pj\n" {
		t.Errorf("print: %q, %v", out, err)
	}
	if _, err := launchctl(context.Background(), callTimeout, "exit"); err == nil ||
		!strings.Contains(err.Error(), "exit status 3") || !strings.Contains(err.Error(), "launchd said no") {
		t.Errorf("a failing call: %v", err)
	}
	start := time.Now()
	if _, err := launchctl(context.Background(), 100*time.Millisecond, "slow"); err == nil ||
		!strings.Contains(err.Error(), "signal: killed") {
		t.Errorf("a call past its deadline: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the call took %v: its deadline did not end it", d)
	}
}
