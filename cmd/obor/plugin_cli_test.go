package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/help"
	"obor/internal/plugins"
	"obor/internal/project"
)

// pluginTestEnv is a project.Env backed by vars, never the process environment.
func pluginTestEnv(vars ...string) project.Env {
	m := map[string]string{}
	for _, kv := range vars {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func pluginStateHome(t *testing.T) (string, project.Env) {
	t.Helper()
	home := t.TempDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	return home, pluginTestEnv("OBOR_STATE_HOME=" + home)
}

// setPluginList makes entries the whole plugin list through the list's update.
func setPluginList(t *testing.T, env project.Env, entries ...plugins.Entry) {
	t.Helper()
	if _, err := plugins.UpdateList(env, func(l *plugins.List) error {
		l.Plugins = entries
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// echoOff is a terminal whose echo can be switched off.
func echoOff() (restore func(), ok bool) { return func() {}, true }

func writePluginManifest(t *testing.T, dir, manifest string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plugins.ManifestPath(dir), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pluginFileURL(path string) string { return "file://" + filepath.ToSlash(path) }

func pluginManifestJSON(name, version string) string {
	return `{"api":1,"name":"` + name + `","version":"` + version + `","description":"A test plugin","run":{"command":["sh","run.sh"]}}`
}

const demoManifest = `{
  "api": 1,
  "name": "demo",
  "version": "1.0.0",
  "description": "A demo plugin",
  "run": {"command": ["sh", "run.sh"]},
  "needs": {"programs": ["sh"], "network": ["example.org"], "obor": ["events --all"]},
  "settings": [
    {"key": "bot_token", "title": "Bot token", "type": "secret", "required": true},
    {"key": "chat_id", "title": "Chat id", "type": "string", "required": true},
    {"key": "push_after_min", "title": "Minutes", "type": "number", "default": 5, "min": 1},
    {"key": "quiet", "title": "Quiet", "type": "boolean"},
    {"key": "mode", "title": "Mode", "type": "choice", "choices": [{"value": "fast", "title": "Fast"}, {"value": "slow", "title": "Slow"}]}
  ]
}`

// TestPluginOwnerOnly checks every writing verb is refused for each role with the plain-terminal line, while
// list and logs stay readable for a role.
func TestPluginOwnerOnly(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	if err := os.MkdirAll(filepath.Join(home, "plugins", "demo"), 0o700); err != nil {
		t.Fatal(err)
	}
	logPath, _ := plugins.LogPath(env, "demo")
	if err := os.WriteFile(logPath, []byte("a log line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"lead", "integrator", "reviewer", "worker", "driver"} {
		roleEnv := pluginTestEnv("OBOR_STATE_HOME="+home, "OBOR_ROLE="+role)
		for _, c := range []struct {
			args []string
			key  string
		}{
			{[]string{"add", dir, "--yes"}, "plugin add"},
			{[]string{"remove", "demo"}, "plugin remove"},
			{[]string{"update", "demo"}, "plugin update"},
			{[]string{"enable", "demo"}, "plugin enable"},
			{[]string{"disable", "demo"}, "plugin disable"},
			{[]string{"restart", "demo"}, "plugin restart"},
			{[]string{"set", "demo", "chat_id", "x"}, "plugin set"},
		} {
			var out bytes.Buffer
			rc := pluginRun(c.args, &pluginIO{env: roleEnv, out: &out, err: &out})
			if rc != 1 || !strings.Contains(out.String(), "plain terminal tab") || !strings.Contains(out.String(), "OBOR_ROLE="+role) {
				t.Errorf("role %s %v: exit %d, %q; want 1 and the plain terminal tab line", role, c.args, rc, out.String())
			}
			if strings.Contains(out.String(), help.Usage(c.key)+"\n") && !strings.Contains(out.String(), "FAIL") {
				t.Errorf("role %s %v printed usage not refusal: %q", role, c.args, out.String())
			}
		}
		for _, args := range [][]string{{"list"}, {"logs", "demo"}} {
			var out bytes.Buffer
			if rc := pluginRun(args, &pluginIO{env: roleEnv, out: &out, err: &out}); rc != 0 {
				t.Errorf("role %s %v: exit %d, %q; want 0", role, args, rc, out.String())
			}
		}
	}
}

// TestPluginHelpEveryVerb checks plugin --help lists every verb's usage and description, and each verb's --help
// prints its own usage.
func TestPluginHelpEveryVerb(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if rc := pluginRun([]string{"--help"}, &pluginIO{out: &out}); rc != 0 {
		t.Fatalf("plugin --help exit %d, %q", rc, out.String())
	}
	all := out.String()
	for _, v := range pluginVerbs {
		key := "plugin " + v
		if !strings.Contains(all, help.Usage(key)) || !strings.Contains(all, help.StepDescriptions[key]) {
			t.Errorf("plugin --help lacks %s: %q", key, all)
		}
		var one bytes.Buffer
		if rc := pluginRun([]string{v, "--help"}, &pluginIO{out: &one}); rc != 0 || !strings.Contains(one.String(), help.Usage(key)) {
			t.Errorf("plugin %s --help: exit %d, %q; want usage", v, rc, one.String())
		}
	}
}

// TestPluginAddLinkedNoAndYes checks add shows the screen, defaults to no leaving nothing behind, records a linked
// directory's absolute path with its symlink kept, and a retargeted symlink is seen by the next list.
func TestPluginAddLinkedNoAndYes(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	baseA := filepath.Join(home, "a")
	baseB := filepath.Join(home, "b")
	writePluginManifest(t, baseA, demoManifest)
	writePluginManifest(t, baseB, strings.Replace(demoManifest, `"1.0.0"`, `"2.0.0"`, 1))
	link := filepath.Join(home, "link")
	if err := os.Symlink(baseA, link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	io := &pluginIO{env: env, in: strings.NewReader("n\n"), out: &out, tty: true}
	if rc := pluginRun([]string{"add", link}, io); rc != 1 || !strings.Contains(out.String(), "Add it? [y/N]") {
		t.Fatalf("add answered no: exit %d, %q; want 1 and the question", rc, out.String())
	}
	notice := plugins.TerminalPathNotice(false)
	if text := out.String(); !strings.Contains(text, notice) ||
		strings.Index(text, notice) > strings.Index(text, "Add it? [y/N]") {
		t.Errorf("add before asking lacks the terminal PATH notice before the question: %q", text)
	}
	if strings.Contains(out.String(), "Bot token") {
		t.Errorf("add asked settings before the owner answered yes: %q", out.String())
	}
	listPath, _ := plugins.ListPath(env)
	if _, err := os.Stat(listPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("add answered no left %s (%v)", listPath, err)
	}
	if _, err := plugins.PluginDir(env, "demo"); err == nil {
		if _, statErr := os.Stat(filepath.Join(home, "plugins", "demo")); statErr == nil {
			t.Error("add answered no left a plugin directory")
		}
	}
	out.Reset()
	if rc := pluginRun([]string{"add", link, "--yes"}, &pluginIO{env: env, out: &out}); rc != 0 {
		t.Fatalf("add --yes: exit %d, %q", rc, out.String())
	}
	screen := out.String()
	for _, want := range []string{"demo 1.0.0", "linked directory", "no fixed version: what is in this directory at each start runs, after an obor update too", "runs      sh run.sh", "says it needs", "programs  sh", "network   example.org", "obor      events --all", "(reads every project's events: tasks, agents' questions, pane text)", "asks for  bot_token (secret), chat_id", "needs settings:", "obor does not sandbox plugins"} {
		if !strings.Contains(screen, want) {
			t.Errorf("add screen lacks %q:\n%s", want, screen)
		}
	}
	if fixed, source := strings.Index(screen, "no fixed version:"), strings.Index(screen, "source    "); fixed < source {
		t.Errorf("add screen lacks the no-fixed-version line under the linked source:\n%s", screen)
	}
	l, err := plugins.LoadList(env)
	if err != nil || len(l.Plugins) != 1 {
		t.Fatalf("list after add = %+v, %v", l, err)
	}
	e := l.Plugins[0]
	if e.Name != "demo" || !e.Linked || !e.Enabled || e.Source != link {
		t.Errorf("entry = %+v; want linked abs path %q enabled", e, link)
	}
	out.Reset()
	if rc := pluginRun([]string{"list"}, &pluginIO{env: env, out: &out}); rc != 0 || !strings.Contains(out.String(), "1.0.0") {
		t.Fatalf("list before retarget: exit %d, %q", rc, out.String())
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(baseB, link); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if rc := pluginRun([]string{"list"}, &pluginIO{env: env, out: &out}); rc != 0 || !strings.Contains(out.String(), "2.0.0") {
		t.Errorf("list after retarget: exit %d, %q; want the new target's version", rc, out.String())
	}
	var no bytes.Buffer
	if rc := pluginRun([]string{"add", link, "--yes"}, &pluginIO{env: env, out: &no}); rc != 1 || !strings.Contains(no.String(), "already in the list") {
		t.Errorf("duplicate add: exit %d, %q", rc, no.String())
	}

	t.Run("asks required settings at a terminal", func(t *testing.T) {
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "src")
		writePluginManifest(t, dir, demoManifest)
		var out bytes.Buffer
		io := &pluginIO{env: env, in: strings.NewReader("y\ns3cr3t-token\nchat-42\n"), out: &out, tty: true, noEcho: echoOff}
		if rc := pluginRun([]string{"add", dir}, io); rc != 0 {
			t.Fatalf("add: exit %d, %q", rc, out.String())
		}
		text := out.String()
		if !strings.Contains(text, "Bot token (bot_token)") || !strings.Contains(text, "Chat id (chat_id)") {
			t.Errorf("add did not prompt for the required settings: %q", text)
		}
		if strings.Contains(text, "needs settings:") {
			t.Errorf("add with all required settings answered printed needs settings: %q", text)
		}
		if strings.Contains(text, "s3cr3t-token") {
			t.Errorf("add printed the secret: %q", text)
		}
		b, err := os.ReadFile(mustSettingsPath(t, env, "demo"))
		if err != nil || !strings.Contains(string(b), `"secret": "s3cr3t-token"`) || !strings.Contains(string(b), `"chat_id": "chat-42"`) {
			t.Errorf("settings after add = %s, %v; want both required values", b, err)
		}
	})
	t.Run("empty answers leave settings unset", func(t *testing.T) {
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "src")
		writePluginManifest(t, dir, demoManifest)
		var out bytes.Buffer
		io := &pluginIO{env: env, in: strings.NewReader("y\n\n\n"), out: &out, tty: true, noEcho: echoOff}
		if rc := pluginRun([]string{"add", dir}, io); rc != 0 {
			t.Fatalf("add: exit %d, %q", rc, out.String())
		}
		if !strings.Contains(out.String(), "needs settings: bot_token, chat_id") {
			t.Errorf("empty answers did not keep the needs settings line: %q", out.String())
		}
		if _, err := os.Stat(mustSettingsPath(t, env, "demo")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("empty answers wrote a settings file (%v)", err)
		}
	})
	t.Run("no terminal keeps the line and reads nothing", func(t *testing.T) {
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "src")
		writePluginManifest(t, dir, demoManifest)
		var out bytes.Buffer
		io := &pluginIO{env: env, in: strings.NewReader("SHOULD-NOT-BE-READ\n"), out: &out, tty: false}
		if rc := pluginRun([]string{"add", dir, "--yes"}, io); rc != 0 {
			t.Fatalf("add --yes: exit %d, %q", rc, out.String())
		}
		if !strings.Contains(out.String(), "needs settings: bot_token, chat_id") || strings.Contains(out.String(), "Bot token (bot_token)") {
			t.Errorf("non-terminal add output: %q", out.String())
		}
		if _, err := os.Stat(mustSettingsPath(t, env, "demo")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("non-terminal add wrote settings (%v)", err)
		}
	})
}

// TestPluginAddLinkedProjectWarning checks the warning looks at a symlink's resolved path inside an obor project.
func TestPluginAddLinkedProjectWarning(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	proj := filepath.Join(home, "proj")
	if err := os.MkdirAll(filepath.Join(proj, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".obor", "config.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := project.Register(proj, env); err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(proj, "mods", "demo")
	writePluginManifest(t, pluginDir, demoManifest)
	link := filepath.Join(home, "outside-link")
	if err := os.Symlink(pluginDir, link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if rc := pluginRun([]string{"add", link, "--yes"}, &pluginIO{env: env, out: &out}); rc != 0 {
		t.Fatalf("add: exit %d, %q", rc, out.String())
	}
	if !strings.Contains(out.String(), "inside an obor project's checkout") || !strings.Contains(out.String(), proj) {
		t.Errorf("add screen lacks the project checkout warning for the resolved path: %q", out.String())
	}

	t.Run("not a listed project", func(t *testing.T) {
		home, env := pluginStateHome(t)
		proj := filepath.Join(home, "tree")
		if err := os.MkdirAll(filepath.Join(proj, ".obor"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proj, ".obor", "config.json"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(proj, "mods", "demo")
		writePluginManifest(t, dir, demoManifest)
		if got := plugins.ProjectCheckout(dir); got != proj {
			t.Fatalf("precondition: ProjectCheckout = %q, want %q", got, proj)
		}
		if len(project.Listed(env)) != 0 {
			t.Fatalf("precondition: the machine lists projects: %+v", project.Listed(env))
		}
		var out bytes.Buffer
		if rc := pluginRun([]string{"add", dir, "--yes"}, &pluginIO{env: env, out: &out}); rc != 0 {
			t.Fatalf("add: exit %d, %q", rc, out.String())
		}
		if strings.Contains(out.String(), "inside an obor project's checkout") {
			t.Errorf("add screen warns about a tree that is no listed project: %q", out.String())
		}
	})
}

// TestPluginAddRefusalBeforeQuestion checks a plugin that cannot start says so on the add screen before "Add it?",
// and answering no adds nothing.
func TestPluginAddRefusalBeforeQuestion(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, `{"api":1,"name":"demo","version":"1.0.0","description":"A test plugin","run":{"command":["no-such-program"]}}`)
	var out bytes.Buffer
	rc := pluginRun([]string{"add", dir}, &pluginIO{env: env, in: strings.NewReader("n\n"), out: &out, tty: true})
	if rc != 1 || !strings.Contains(out.String(), "not added") {
		t.Fatalf("add answered no: exit %d, %q", rc, out.String())
	}
	text := out.String()
	refusal, question := strings.Index(text, "cannot start: no-such-program is not on this terminal's PATH"), strings.Index(text, "Add it? [y/N]")
	if refusal < 0 || question < 0 || refusal > question {
		t.Errorf("add screen lacks the refusal before the question (%d, %d): %q", refusal, question, text)
	}
	listPath, err := plugins.ListPath(env)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(listPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("add answered no wrote the list (%v)", err)
	}
}

// TestPluginAddRawSourceRefusals checks protocol refusals and missing sources do not write the list or run a
// source's command.
func TestPluginAddRawSourceRefusals(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	marker := filepath.Join(home, "ext-ran")
	for _, source := range []string{"http://example.com/repo", "git://example.com/repo", "ext::sh -c 'touch " + marker + "'", "/no/such/plugin/dir"} {
		var out bytes.Buffer
		rc := pluginRun([]string{"add", source, "--yes"}, &pluginIO{env: env, out: &out})
		if rc != 1 || !strings.HasPrefix(out.String(), "FAIL ") {
			t.Errorf("add %q: exit %d, %q; want FAIL", source, rc, out.String())
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("an unsupported protocol ran its command")
	}
	if _, err := os.Stat(filepath.Join(home, "plugins.json")); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused add wrote plugins.json")
	}
}

// TestPluginAddBadArguments checks add refuses a bad --ref or --path, --ref or --path on a linked directory, and
// no terminal without --yes before it fetches anything; none leaves plugin state behind.
func TestPluginAddBadArguments(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	for _, c := range []struct {
		name string
		args []string
		want []string
		tty  bool
	}{
		{"path traversal", []string{"add", "file:///no/such/repo", "--path", "../outside", "--yes"},
			[]string{"relative path inside the checkout"}, false},
		{"absolute path", []string{"add", "file:///no/such/repo", "--path", "/abs", "--yes"},
			[]string{"relative path inside the checkout"}, false},
		{"path with dot dot inside", []string{"add", "file:///no/such/repo", "--path", "a/../../outside", "--yes"},
			[]string{"relative path inside the checkout"}, false},
		{"bad ref", []string{"add", "file:///no/such/repo", "--ref", "-x", "--yes"},
			[]string{`--ref "-x" is not a valid ref`}, false},
		{"linked with ref", []string{"add", dir, "--ref", "main", "--yes"},
			[]string{"a path is a linked directory; --ref needs a git source", "file://" + filepath.ToSlash(dir)}, false},
		{"linked with path", []string{"add", dir, "--path", "sub", "--yes"},
			[]string{"a path is a linked directory; --path needs a git source", "file://" + filepath.ToSlash(dir)}, false},
		{"no terminal without --yes", []string{"add", "file:///no/such/repo"},
			[]string{"no terminal on stdin to ask", "plain terminal tab", "--yes"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			rc := pluginRun(c.args, &pluginIO{env: env, out: &out, tty: c.tty})
			if rc != 1 || !strings.HasPrefix(out.String(), "FAIL ") {
				t.Fatalf("%v: exit %d, %q; want FAIL", c.args, rc, out.String())
			}
			for _, want := range c.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("%v: output %q lacks %q", c.args, out.String(), want)
				}
			}
		})
	}
	if _, err := os.Stat(filepath.Join(home, "plugins.json")); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused add wrote plugins.json")
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".plugin-*")); len(left) != 0 {
		t.Errorf("a refused add left staging directories: %v", left)
	}
}

// TestPluginAddChecksRecordedPath checks add checks the plugin's programs on the PATH obor web recorded, never the
// terminal's, and falls back to the terminal's (saying so) when no PATH is recorded.
func TestPluginAddChecksRecordedPath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name            string
		termHas, recHas bool
		record          bool // state.json records a PATH
		wantCannot      bool
		want            []string
		notWant         []string
	}{
		{name: "on both", termHas: true, recHas: true, record: true},
		{name: "terminal only", termHas: true, record: true, wantCannot: true,
			want: []string{"mytool is not on obor web's PATH", "put a link to mytool"}, notWant: []string{"no PATH is recorded"}},
		{name: "recorded only", recHas: true, record: true},
		{name: "on neither", record: true, wantCannot: true,
			want: []string{"mytool is not on obor web's PATH", "put a link to mytool"}},
		{name: "none recorded, terminal has it", termHas: true},
		{name: "none recorded, terminal lacks it", wantCannot: true,
			want: []string{"mytool is not on this terminal's PATH (no PATH is recorded yet: obor web has not run)",
				"put a link to mytool"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			termDir, recDir := filepath.Join(home, "term-bin"), filepath.Join(home, "rec-bin")
			dir := filepath.Join(home, "plugin")
			for _, d := range []string{termDir, recDir, dir} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			writeTool := func(d string) {
				if err := os.WriteFile(filepath.Join(d, "mytool"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if c.termHas {
				writeTool(termDir)
			}
			if c.recHas {
				writeTool(recDir)
			}
			writePluginManifest(t, dir, `{"api":1,"name":"demo","version":"1.0.0","description":"A test plugin","run":{"command":["mytool"]}}`)
			env := pluginTestEnv("OBOR_STATE_HOME="+home, "HOME="+home, "PATH="+termDir)
			if c.record {
				if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{Path: recDir}); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			if rc := pluginRun([]string{"add", dir, "--yes"}, &pluginIO{env: env, out: &out}); rc != 0 {
				t.Fatalf("add: exit %d, %q", rc, out.String())
			}
			text := out.String()
			if !strings.Contains(text, "OK plugin demo added") {
				t.Errorf("add output lacks its OK line: %q", text)
			}
			if c.wantCannot != strings.Contains(text, "cannot start: ") {
				t.Errorf("cannot start said = %v, want %v:\n%s", strings.Contains(text, "cannot start: "), c.wantCannot, text)
			}
			notice := plugins.TerminalPathNotice(false)
			if c.record && strings.Contains(text, notice) {
				t.Errorf("with a recorded PATH add printed the terminal PATH notice %q:\n%s", notice, text)
			}
			if !c.record && !strings.Contains(text, notice) {
				t.Errorf("with no recorded PATH add lacks the terminal PATH notice %q:\n%s", notice, text)
			}
			for _, want := range c.want {
				if !strings.Contains(text, want) {
					t.Errorf("add output lacks %q:\n%s", want, text)
				}
			}
			if c.wantCannot && c.record {
				if !strings.Contains(text, recDir) || strings.Contains(text, termDir) {
					t.Errorf("add output does not name the recorded directories only (%q, not %q):\n%s", recDir, termDir, text)
				}
			}
			if c.wantCannot && !c.record && !strings.Contains(text, termDir) {
				t.Errorf("add output does not name the terminal's directory %q:\n%s", termDir, text)
			}
			for _, not := range c.notWant {
				if strings.Contains(text, not) {
					t.Errorf("add output has %q:\n%s", not, text)
				}
			}
			l, err := plugins.LoadList(env)
			if err != nil || len(l.Plugins) != 1 || l.Plugins[0].Name != "demo" || !l.Plugins[0].Linked || !l.Plugins[0].Enabled {
				t.Errorf("list after add = %+v, %v; want demo added, linked and enabled", l.Plugins, err)
			}
		})
	}
}

// TestPluginListStatesAndWeb checks list prints each state's word and reason from internal/plugins, reads state.json,
// and says when obor web is not running.
func TestPluginListStatesAndWeb(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	now := time.Date(2026, 12, 18, 9, 30, 0, 0, time.Local)
	since := time.Date(2026, 12, 18, 8, 2, 0, 0, time.Local)
	exit := &plugins.Exit{Code: 1, At: now.Add(-time.Second)}
	next := now.Add(8 * time.Second)
	states := []plugins.PluginState{
		{State: plugins.StateRunning, Since: since},
		{State: plugins.StateRestarting, LastExit: exit, NextStart: next},
		{State: plugins.StateStopping},
		{State: plugins.StateNeedsSettings, Reason: "Chat id is not set"},
		{State: plugins.StateCannotStart, Reason: plugins.MissingProgramReason("bun", plugins.WebPath)},
		{State: plugins.StateFailing, LastExit: exit, NextStart: now.Add(60 * time.Second), Restarts: 7},
		{State: plugins.StateChangedOnDisk, Reason: plugins.ChangedOnDiskReason(3, strings.Repeat("a", 40))},
	}
	rev := plugins.AbsentRev
	for _, st := range states {
		var err error
		rev, err = plugins.SaveState(env, rev, plugins.State{Plugins: map[string]plugins.PluginState{"demo": st}})
		if err != nil {
			t.Fatalf("SaveState(%s): %v", st.State, err)
		}
		var out bytes.Buffer
		rc := pluginRun([]string{"list"}, &pluginIO{env: env, out: &out, now: func() time.Time { return now }})
		if rc != 0 {
			t.Fatalf("list (%s): exit %d, %q", st.State, rc, out.String())
		}
		wantState, wantReason := st.Describe(now)
		text := out.String()
		if !strings.Contains(text, "state   "+wantState) {
			t.Errorf("list lacks state %q:\n%s", wantState, text)
		}
		if wantReason != "" && !strings.Contains(text, wantReason) {
			t.Errorf("list lacks reason %q:\n%s", wantReason, text)
		}
		if !strings.Contains(text, "obor web is not running") {
			t.Errorf("list without the supervisor lock lacks the web-not-running line:\n%s", text)
		}
	}
	// Hold the supervisor lock: list says no web-not-running line.
	lockPath, err := plugins.SupervisorLockPath(env)
	if err != nil {
		t.Fatal(err)
	}
	lock := project.NewLock(lockPath)
	ok, err := lock.Try()
	if err != nil || !ok {
		t.Fatalf("hold supervisor lock: %v, %v", ok, err)
	}
	defer lock.Unlock()
	var out bytes.Buffer
	if rc := pluginRun([]string{"list"}, &pluginIO{env: env, out: &out, now: func() time.Time { return now }}); rc != 0 ||
		strings.Contains(out.String(), "obor web is not running") {
		t.Errorf("list with the supervisor lock: exit %d, %q", rc, out.String())
	}

	t.Run("missing linked directory", func(t *testing.T) {
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "gone")
		writePluginManifest(t, dir, demoManifest)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
		var out bytes.Buffer
		if rc := pluginRun([]string{"list"}, &pluginIO{env: env, out: &out}); rc != 0 {
			t.Fatalf("list: exit %d, %q", rc, out.String())
		}
		if !strings.Contains(out.String(), "state   cannot start  "+plugins.NoDirectoryReason()) {
			t.Errorf("list for a missing linked directory = %q; want NoDirectoryReason", out.String())
		}
		if strings.Contains(out.String(), "obor-plugin.json does not load") {
			t.Errorf("list for a missing linked directory used the manifest-load reason: %q", out.String())
		}
	})
}

// TestPluginListAfterDisable checks list shows a disabled plugin as stopping while a recorded process still runs,
// and as disabled when none was recorded.
func TestPluginListAfterDisable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		state *plugins.State
		want  string
	}{
		{"recorded running", &plugins.State{Plugins: map[string]plugins.PluginState{"demo": {
			State: plugins.StateRunning, PID: 42, Since: time.Date(2026, 12, 18, 8, 2, 0, 0, time.Local),
		}}}, "state   stopping"},
		{"no state recorded", nil, "state   disabled"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			home, env := pluginStateHome(t)
			dir := filepath.Join(home, "src")
			writePluginManifest(t, dir, demoManifest)
			setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
			if c.state != nil {
				if _, err := plugins.SaveState(env, plugins.AbsentRev, *c.state); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			if rc := pluginRun([]string{"disable", "demo"}, &pluginIO{env: env, out: &out}); rc != 0 {
				t.Fatalf("disable: exit %d, %q", rc, out.String())
			}
			out.Reset()
			if rc := pluginRun([]string{"list"}, &pluginIO{env: env, out: &out}); rc != 0 || !strings.Contains(out.String(), c.want) {
				t.Errorf("list after disable: exit %d, %q; want %q", rc, out.String(), c.want)
			}
			if c.state != nil && strings.Contains(out.String(), "state   running") {
				t.Errorf("list after disable still shows running: %q", out.String())
			}
		})
	}
}

// TestPluginRemoveKeepData checks remove with and without --keep-data and an unknown name.
func TestPluginRemoveKeepData(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	pluginDir := filepath.Join(home, "plugins", "demo")
	for _, rel := range []string{"settings.json", "src/abc/x", "log", "data/keep"} {
		p := filepath.Join(pluginDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if rc := pluginRun([]string{"remove", "demo", "--keep-data"}, &pluginIO{env: env, out: &out}); rc != 0 {
		t.Fatalf("remove --keep-data: exit %d, %q", rc, out.String())
	}
	if _, err := os.Stat(filepath.Join(pluginDir, "data", "keep")); err != nil {
		t.Errorf("remove --keep-data lost data: %v", err)
	}
	for _, rel := range []string{"settings.json", "src", "log"} {
		if _, err := os.Stat(filepath.Join(pluginDir, rel)); !os.IsNotExist(err) {
			t.Errorf("remove --keep-data left %s (%v)", rel, err)
		}
	}
	if l, err := plugins.LoadList(env); err != nil || len(l.Plugins) != 0 {
		t.Errorf("list after remove = %+v, %v", l, err)
	}
	// Put a new entry back and remove it without --keep-data.
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	out.Reset()
	if rc := pluginRun([]string{"remove", "demo"}, &pluginIO{env: env, out: &out}); rc != 0 {
		t.Fatalf("remove: exit %d, %q", rc, out.String())
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Errorf("remove without --keep-data left %s (%v)", pluginDir, err)
	}
	out.Reset()
	if rc := pluginRun([]string{"remove", "demo"}, &pluginIO{env: env, out: &out}); rc != 1 {
		t.Errorf("remove unknown: exit %d, %q; want 1", rc, out.String())
	}
}

// TestPluginEnableDisableRestart checks the list switches enable, disable and the restart counter.
func TestPluginEnableDisableRestart(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	for _, c := range []struct {
		args    []string
		enabled bool
		restart int
	}{
		{[]string{"disable", "demo"}, false, 0},
		{[]string{"enable", "demo"}, true, 1},
		{[]string{"restart", "demo"}, true, 2},
		{[]string{"disable", "demo"}, false, 2},
	} {
		var out bytes.Buffer
		if rc := pluginRun(c.args, &pluginIO{env: env, out: &out}); rc != 0 {
			t.Fatalf("%v: exit %d, %q", c.args, rc, out.String())
		}
		l, err := plugins.LoadList(env)
		if err != nil || len(l.Plugins) != 1 || l.Plugins[0].Enabled != c.enabled || l.Plugins[0].Restarts != c.restart {
			t.Errorf("after %v: %+v, %v", c.args, l.Plugins, err)
		}
	}
	var out bytes.Buffer
	if rc := pluginRun([]string{"restart", "demo"}, &pluginIO{env: env, out: &out}); rc != 1 || !strings.Contains(out.String(), "disabled") {
		t.Errorf("restart disabled: exit %d, %q", rc, out.String())
	}
}

// TestPluginSetSettings checks setting values, refusal of a secret on argv, secret from stdin without printing it,
// bounds, choices, booleans and the no-key form that asks for each setting.
func TestPluginSetSettings(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	mustRun := func(in string, args ...string) (int, string) {
		t.Helper()
		var out bytes.Buffer
		io := &pluginIO{env: env, in: strings.NewReader(in), out: &out}
		rc := pluginRun(append([]string{"set", "demo"}, args...), io)
		return rc, out.String()
	}
	if rc, text := mustRun("", "chat_id", "abc"); rc != 0 || strings.Contains(text, "FAIL") {
		t.Fatalf("set chat_id: exit %d, %q", rc, text)
	}
	settingsPath, _ := plugins.SettingsPath(env, "demo")
	b, _ := os.ReadFile(settingsPath)
	if !strings.Contains(string(b), `"chat_id": "abc"`) {
		t.Errorf("settings file = %s, want chat_id", b)
	}
	if l, err := plugins.LoadList(env); err != nil || l.Plugins[0].Restarts != 0 {
		t.Errorf("a changed settings file requested a restart: %+v, %v", l, err)
	}
	// A secret on argv is refused and never appears in output or the file.
	secret := "super-secret-token"
	if rc, text := mustRun("", "bot_token", secret); rc != 1 || strings.Contains(text, secret) || strings.Contains(text, "super") {
		t.Fatalf("secret on argv: exit %d, %q; want FAIL without the value", rc, text)
	}
	if b, _ = os.ReadFile(settingsPath); strings.Contains(string(b), secret) {
		t.Error("refused argv secret reached the settings file")
	}
	// A secret from stdin is saved and never printed.
	if rc, text := mustRun(secret+"\n", "bot_token"); rc != 0 || strings.Contains(text, secret) {
		t.Fatalf("secret from stdin: exit %d, %q", rc, text)
	}
	b, _ = os.ReadFile(settingsPath)
	if !strings.Contains(string(b), `"secret": "`+secret+`"`) {
		t.Errorf("settings file lacks the stdin secret: %s", b)
	}
	if rc, text := mustRun("", "push_after_min", "0"); rc != 1 || !strings.Contains(text, "below min") {
		t.Errorf("number below min: exit %d, %q", rc, text)
	}
	if rc, text := mustRun("", "push_after_min", "10"); rc != 0 {
		t.Errorf("number: exit %d, %q", rc, text)
	}
	if rc, text := mustRun("", "quiet", "yes"); rc != 0 {
		t.Errorf("boolean: exit %d, %q", rc, text)
	}
	if rc, text := mustRun("", "quiet", "maybe"); rc != 1 {
		t.Errorf("bad boolean: exit %d, %q", rc, text)
	}
	if rc, text := mustRun("", "mode", "nope"); rc != 1 || !strings.Contains(text, "not one of the choices") {
		t.Errorf("bad choice: exit %d, %q", rc, text)
	}
	if rc, text := mustRun("", "mode", "fast"); rc != 0 {
		t.Errorf("choice: exit %d, %q", rc, text)
	}
	if rc, text := mustRun("", "nope", "x"); rc != 1 || !strings.Contains(text, "has no setting") {
		t.Errorf("unknown key: exit %d, %q", rc, text)
	}
	// Saving the same bytes requests a restart; the file's revision did not change.
	if rc, text := mustRun("", "chat_id", "abc"); rc != 0 {
		t.Fatalf("set unchanged chat_id: exit %d, %q", rc, text)
	}
	if l, err := plugins.LoadList(env); err != nil || l.Plugins[0].Restarts != 1 {
		t.Errorf("saving the same file requested %d restarts (%v), want 1", l.Plugins[0].Restarts, err)
	}
}

// TestPluginSetRefusesOtherPluginsManifest checks set follows EntryManifest: a manifest that names another plugin is
// refused and that plugin's settings file is unchanged byte for byte.
func TestPluginSetRefusesOtherPluginsManifest(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, strings.Replace(demoManifest, `"name": "demo"`, `"name": "other"`, 1))
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	otherSettings := filepath.Join(home, "plugins", "other", "settings.json")
	if err := os.MkdirAll(filepath.Dir(otherSettings), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"chat_id":"keep","bot_token":"tok"}`)
	if err := os.WriteFile(otherSettings, original, 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if rc := pluginRun([]string{"set", "demo", "chat_id", "hacked"}, &pluginIO{env: env, out: &out}); rc != 1 ||
		!strings.Contains(out.String(), "names the plugin other") {
		t.Fatalf("set with another plugin's manifest: exit %d, %q; want refusal naming the manifest's plugin", rc, out.String())
	}
	if now, err := os.ReadFile(otherSettings); err != nil || !bytes.Equal(now, original) {
		t.Errorf("the other plugin's settings file = %q, %v; want it unchanged %q", now, err, original)
	}
}

// TestPluginSetDropsStoredKeysItDoesNotTake checks a save starts from the accepted values and names the stored keys
// it left out: an unknown key and a value of a wrong type.
func TestPluginSetDropsStoredKeysItDoesNotTake(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, stored, dropped string
	}{
		{"unknown key", `{"version":1,"values":{"chat_id":"abc","bot_token":{"secret":"tok"},"old_key":"x"}}`, "old_key"},
		{"refused value", `{"version":1,"values":{"chat_id":"abc","bot_token":{"secret":"tok"},"push_after_min":"not-a-number"}}`, "push_after_min"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			home, env := pluginStateHome(t)
			dir := filepath.Join(home, "src")
			writePluginManifest(t, dir, demoManifest)
			setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
			settingsPath := mustSettingsPath(t, env, "demo")
			pluginWriteFile(t, settingsPath, c.stored)
			var out bytes.Buffer
			if rc := pluginRun([]string{"set", "demo", "chat_id", "new"}, &pluginIO{env: env, out: &out}); rc != 0 {
				t.Fatalf("set: exit %d, %q", rc, out.String())
			}
			if !strings.Contains(out.String(), c.dropped) || !strings.Contains(out.String(), "removed") {
				t.Errorf("set output does not name the removed key %q: %q", c.dropped, out.String())
			}
			b, err := os.ReadFile(settingsPath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), `"chat_id": "new"`) || !strings.Contains(string(b), `"secret": "tok"`) ||
				strings.Contains(string(b), `"`+c.dropped+`"`) {
				t.Errorf("settings after save = %s; want chat_id new, bot_token kept and %q gone", b, c.dropped)
			}
		})
	}
	t.Run("refused value repaired", func(t *testing.T) {
		t.Parallel()
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "src")
		writePluginManifest(t, dir, demoManifest)
		setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
		settingsPath := mustSettingsPath(t, env, "demo")
		pluginWriteFile(t, settingsPath, `{"version":1,"values":{"chat_id":"abc","bot_token":{"secret":"tok"},"push_after_min":"not-a-number"}}`)
		var out bytes.Buffer
		if rc := pluginRun([]string{"set", "demo", "push_after_min", "5"}, &pluginIO{env: env, out: &out}); rc != 0 {
			t.Fatalf("set: exit %d, %q", rc, out.String())
		}
		if strings.Contains(out.String(), "were removed") || !strings.Contains(out.String(), "OK plugin demo: push_after_min set") {
			t.Errorf("set output = %q; want the OK line and no were-removed line", out.String())
		}
		b, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"push_after_min": 5`) {
			t.Errorf("settings after repairing the refused value = %s; want push_after_min 5", b)
		}
	})
}

// TestPluginSetShowsNoStoredSecret: the prompt shows neither a secret whose setting is plain text now nor any value of a
// settings file without a version, and the answers replace the file. The latter is said.
func TestPluginSetShowsNoStoredSecret(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		stored string
		says   bool
	}{
		"a secret under another type": {`{"version":1,"values":{"chat_id":{"secret":"hunter2"},"bot_token":"hunter2"}}`, false},
		"a file without a version":    {`{"chat_id":"hunter2","bot_token":"hunter2"}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			home, env := pluginStateHome(t)
			dir := filepath.Join(home, "src")
			writePluginManifest(t, dir, demoManifest)
			setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
			path := mustSettingsPath(t, env, "demo")
			pluginWriteFile(t, path, c.stored)
			var out bytes.Buffer
			io := &pluginIO{env: env, in: strings.NewReader("new-token\nnew-chat\n" + strings.Repeat("\n", 10)), out: &out, tty: true, noEcho: echoOff}
			if rc := pluginRun([]string{"set", "demo"}, io); rc != 0 {
				t.Fatalf("set: exit %d, %q", rc, out.String())
			}
			text := out.String()
			if !strings.Contains(text, "Chat id (chat_id) [not set]: ") || !strings.Contains(text, "Bot token (bot_token) [not set]: ") || strings.Contains(text, "hunter2") {
				t.Errorf("set printed %q; want both prompts as not set and no stored value", text)
			}
			if strings.Contains(text, "plugin demo: "+plugins.SettingsFormReason()) != c.says {
				t.Errorf("set printed %q; want the file's form named: %v", text, c.says)
			}
			b, err := os.ReadFile(path)
			if err != nil || strings.Contains(string(b), "hunter2") || !strings.Contains(string(b), `"secret": "new-token"`) || !strings.Contains(string(b), `"chat_id": "new-chat"`) {
				t.Errorf("settings after set = %s, %v; want the answers alone", b, err)
			}
		})
	}
}

// TestPluginSetNoKey verifies the no-key prompt/read path separately.
func TestPluginSetNoKey(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, `{"api":1,"name":"demo","version":"1","description":"D","run":{"command":["true"]},
	  "settings":[
	    {"key":"token","title":"Token","type":"secret"},
	    {"key":"count","title":"Count","type":"number"},
	    {"key":"on","title":"On","type":"boolean"}
	  ]}`)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	var out bytes.Buffer
	io := &pluginIO{env: env, in: strings.NewReader("tok-123\n7\ntrue\n"), out: &out}
	if rc := pluginRun([]string{"set", "demo"}, io); rc != 0 {
		t.Fatalf("set no key: exit %d, %q", rc, out.String())
	}
	if strings.Contains(out.String(), "tok-123") {
		t.Errorf("stdout printed the secret: %q", out.String())
	}
	b, _ := os.ReadFile(mustSettingsPath(t, env, "demo"))
	text := string(b)
	for _, want := range []string{`"secret": "tok-123"`, `"count": 7`, `"on": true`} {
		if !strings.Contains(text, want) {
			t.Errorf("settings file lacks %s: %s", want, text)
		}
	}
}

func mustSettingsPath(t *testing.T, env project.Env, name string) string {
	t.Helper()
	p, err := plugins.SettingsPath(env, name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPluginLogs checks a plugin's log is printed, and following sees an appended line and stops on context.
func TestPluginLogs(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	logPath, _ := plugins.LogPath(env, "demo")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if rc := pluginRun([]string{"logs", "demo"}, &pluginIO{env: env, out: &out}); rc != 0 || out.String() != "one\n" {
		t.Fatalf("logs: exit %d, %q", rc, out.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	buf := &pluginLockedBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- pluginRun([]string{"logs", "demo", "-f"}, &pluginIO{env: env, out: buf, ctx: ctx})
	}()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(buf.String(), "one\n") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("two\n")
	_ = f.Close()
	for !strings.Contains(buf.String(), "two\n") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case rc := <-done:
		if rc != 0 {
			t.Errorf("logs -f exit %d", rc)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("logs -f did not return after cancel")
	}
	if !strings.Contains(buf.String(), "one\ntwo\n") {
		t.Errorf("logs -f output = %q, want both lines", buf.String())
	}
	var no bytes.Buffer
	if rc := pluginRun([]string{"logs", "nope"}, &pluginIO{env: env, out: &no}); rc != 1 {
		t.Errorf("logs unknown plugin: exit %d", rc)
	}
}

// TestPluginLogsAcrossARotation checks that logs -f loses no line when the log is moved to log.1 while it follows, joins
// a line the move split, and cleans control characters, as logs does.
func TestPluginLogsAcrossARotation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // logs -f polls on the bubble's clock
		home, env := pluginStateHome(t)
		dir := filepath.Join(home, "src")
		writePluginManifest(t, dir, demoManifest)
		setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
		logPath, _ := plugins.LogPath(env, "demo")
		prevPath, _ := plugins.LogPrevPath(env, "demo")
		pluginWriteFile(t, logPath, "\x1b[31msent\x1b[0m ok\nnext\n")
		const want = "sent ok\nnext\n"
		var out bytes.Buffer
		if rc := pluginRun([]string{"logs", "demo"}, &pluginIO{env: env, out: &out}); rc != 0 || out.String() != want {
			t.Errorf("logs: exit %d, %q; want %q", rc, out.String(), want)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		buf := &pluginLockedBuffer{}
		done := make(chan int, 1)
		go func() { done <- pluginRun([]string{"logs", "demo", "-f"}, &pluginIO{env: env, out: buf, ctx: ctx}) }()
		time.Sleep(1100 * time.Millisecond) // between two polls: none sees the log half written below
		if buf.String() != want {
			t.Errorf("logs -f: %q, want %q", buf.String(), want)
		}
		pluginWriteFile(t, logPath, "\x1b[31msent\x1b[0m ok\nnext\nlast of the old\na long")
		if err := os.Rename(logPath, prevPath); err != nil {
			t.Fatal(err)
		}
		pluginWriteFile(t, logPath, " line\nnew\n")
		time.Sleep(time.Second)
		cancel()
		if rc, all := <-done, want+"last of the old\na long line\nnew\n"; rc != 0 || buf.String() != all {
			t.Errorf("logs -f past a move: exit %d, %q; want %q", rc, buf.String(), all)
		}
	})
}

func pluginWriteFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

type pluginLockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *pluginLockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}
func (b *pluginLockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// TestPluginClassifySources checks the source classification rules without touching git or the network: a URL with
// credentials in it is refused without repeating them, owner/repo is refused when that path exists, a shorthand whose
// first part is a regular file stays a git source, a recorded shorthand stays a git source whatever the directory
// holds, and ./owner/repo is linked.
func TestPluginClassifySources(t *testing.T) {
	base := t.TempDir()
	plain := filepath.Join(base, "plain")
	if err := os.Mkdir(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(base, "repo")
	if err := os.MkdirAll(filepath.Join(gitDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	ownerRepo := filepath.Join(base, "owner", "repo")
	if err := os.MkdirAll(ownerRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "obor"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(base)
	env := pluginTestEnv("HOME=" + base)
	for _, c := range []struct {
		source   string
		git      bool
		record   string
		err      bool
		want     []string // all must appear in the error
		notIn    []string // none may appear in the error
		recorded bool     // classify as a recorded source (plugin update)
	}{
		{"https://example.com/o/r", true, "https://example.com/o/r", false, nil, nil, false},
		{"https://alice:s3cr3t@example.com/o/r", false, "", true, []string{"ssh://", "private repository", "credential helpers are not read"}, []string{"alice", "s3cr3t", "git's own credentials"}, false},
		{"https://s3cr3t@example.com/o/r", false, "", true, []string{"ssh://", "private repository", "credential helpers are not read"}, []string{"s3cr3t", "git's own credentials"}, false},
		{"https://s3cr3t@example.com/o/r", false, "", true, []string{"ssh://", "private repository", "credential helpers are not read"}, []string{"s3cr3t", "git's own credentials"}, true},
		{"ssh://git@example.com/o/r", true, "ssh://git@example.com/o/r", false, nil, nil, false},
		{"git@example.com:o/r", true, "git@example.com:o/r", false, nil, nil, false},
		{"o/r", true, "o/r", false, nil, nil, false},
		{"owner/repo", false, "", true, []string{"./owner/repo", "https://github.com/owner/repo"}, nil, false},
		{"owner/repo", true, "owner/repo", false, nil, nil, true},
		{"obor/plugin", true, "obor/plugin", false, nil, nil, false},
		{"file://" + gitDir, true, "file://" + gitDir, false, nil, nil, false},
		{"./owner/repo", false, ownerRepo, false, nil, nil, false},
		{plain, false, plain, false, nil, nil, false},
		{gitDir, false, gitDir, false, nil, nil, false},
		{"http://example.com/o/r", false, "", true, nil, nil, false},
		{"git://example.com/o/r", false, "", true, nil, nil, false},
		{"ext::sh -c true", false, "", true, nil, nil, false},
		{filepath.Join(base, "missing"), false, "", true, nil, nil, false},
	} {
		classify := classifyPluginSource
		if c.recorded {
			classify = classifyRecordedPluginSource
		}
		got, err := classify(c.source, env)
		if c.err {
			if err == nil {
				t.Errorf("classify(%q) succeeded: %+v", c.source, got)
				continue
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("classify(%q) error %q does not name %q", c.source, err.Error(), w)
				}
			}
			for _, bad := range c.notIn {
				if strings.Contains(err.Error(), bad) {
					t.Errorf("classify(%q) error %q repeats %q", c.source, err.Error(), bad)
				}
			}
			continue
		}
		if err != nil || got.git != c.git || got.record != c.record {
			t.Errorf("classify(%q) = %+v, %v; want git=%v record=%q", c.source, got, err, c.git, c.record)
		}
	}
}

// TestPluginArgsUsage forms the usage errors of the plugin verbs without touching state.
func TestPluginArgsUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"nope"}, {"remove"}, {"enable"}, {"disable"}, {"restart"}, {"set"}, {"logs"}, {"logs", "a", "b"}, {"remove", "a", "b"},
	} {
		var out, errw bytes.Buffer
		rc := pluginRun(args, &pluginIO{out: &out, err: &errw})
		if rc != 2 {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want 2", args, rc, out.String(), errw.String())
		}
	}
}

// TestPluginUpdateLinkedAndUsage checks that a linked plugin follows its directory, by name, with --all and with no
// argument, that an unknown name is refused, and the argument forms that are no update.
func TestPluginUpdateLinkedAndUsage(t *testing.T) {
	t.Parallel()
	home, env := pluginStateHome(t)
	dir := filepath.Join(home, "src")
	writePluginManifest(t, dir, demoManifest)
	setPluginList(t, env, plugins.Entry{Name: "demo", Source: dir, Linked: true, Enabled: true})
	follows := "OK plugin demo follows its directory " + dir
	for _, c := range []struct {
		args []string
		rc   int
		want string
	}{
		{[]string{"update", "demo"}, 0, follows},
		{[]string{"update", "--all", "--yes"}, 0, follows},
		{[]string{"update"}, 0, follows},
		{[]string{"update", "other"}, 1, `no plugin named "other"`},
		{[]string{"update", "demo", "--all"}, 2, help.Usage("plugin update")},
		{[]string{"update", "demo", "other"}, 2, help.Usage("plugin update")},
		{[]string{"update", "--force"}, 2, help.Usage("plugin update")},
	} {
		var out bytes.Buffer
		if rc := pluginRun(c.args, &pluginIO{env: env, out: &out, err: &out}); rc != c.rc || !strings.Contains(out.String(), c.want) {
			t.Errorf("%v: exit %d, %q; want %d and %q", c.args, rc, out.String(), c.rc, c.want)
		}
	}
}

// TestPluginAsksForMore checks that every change of the command, the needs and the settings has its line, a removal and
// a setting's new words included, and that nothing else has one.
func TestPluginAsksForMore(t *testing.T) {
	t.Parallel()
	min := 1.0
	old := plugins.Manifest{Name: "demo", Version: "1", Description: "a", Run: plugins.Run{Command: []string{"bun", "main.ts"}},
		Needs:    plugins.Needs{Programs: []string{"bun", "curl"}},
		Settings: []plugins.Setting{{Key: "a", Title: "A", Type: plugins.TypeNumber, Min: &min}, {Key: "b", Title: "B", Type: plugins.TypeString}}}
	same := old
	same.Version, same.Description = "2", "b"
	same.Needs.Programs = []string{"curl", "bun"}
	same.Settings = []plugins.Setting{old.Settings[1], old.Settings[0]}
	if got := asksForMore(old, same); len(got) != 0 {
		t.Errorf("a new version, description and order ask for %q", got)
	}
	m := old
	m.Run.Command = []string{"bun", "main.ts", "--all"}
	m.Needs = plugins.Needs{Programs: []string{"bun"}, Network: []string{"example.org"}, Obor: []string{"events --all"}}
	m.Settings = []plugins.Setting{{Key: "a", Title: "Your bank password", Type: plugins.TypeNumber, Min: &min},
		{Key: "c", Title: "C", Type: plugins.TypeSecret, Required: true, Description: "why"}}
	want := []string{
		"runs      bun main.ts --all   (was bun main.ts)",
		"programs  - curl",
		"network   + example.org",
		"obor      + events --all   (reads every project's events: tasks, agents' questions, pane text)",
		`setting   ~ a (number, min 1) "Your bank password"`,
		`            was a (number, min 1) "A"`,
		`setting   + c (secret, required) "C": why`,
		"setting   - b",
	}
	if got := asksForMore(old, m); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("asks for more:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
