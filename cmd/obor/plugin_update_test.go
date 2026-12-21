package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/plugins"
	"obor/internal/project"
)

const (
	decisionOldCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	decisionNewCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func decisionEntry(commit string) plugins.Entry {
	return plugins.Entry{Name: "demo", Source: "file://repo", Ref: "main", Commit: commit, Enabled: true}
}

func listEntry(t *testing.T, env project.Env) plugins.Entry {
	t.Helper()
	l, err := plugins.LoadList(env)
	if err != nil || len(l.Plugins) != 1 {
		t.Fatalf("list = %+v, %v; want one plugin", l, err)
	}
	return l.Plugins[0]
}

func decisionIO(env project.Env, tty bool, in string) (*pluginIO, *bytes.Buffer) {
	var out bytes.Buffer
	return &pluginIO{env: env, in: strings.NewReader(in), out: &out, err: &out, tty: tty}, &out
}

func decisionManifest(t *testing.T, body string) plugins.Manifest {
	t.Helper()
	m, _, err := plugins.ParseManifest([]byte(body), "")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// fetchedDir is a directory checkout of the new commit: no git repository, just the files the fetched checkout has.
func fetchedDir(t *testing.T, body string) fetchedPlugin {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fetched")
	writePluginManifest(t, dir, body)
	return fetchedPlugin{repo: dir, root: dir, commit: decisionNewCommit}
}

// TestPluginUpdateConfirm checks the update confirmation decision alone: --yes covers an update with no change in the
// command, needs or settings, a change asks even with --yes, and without a terminal it is refused.
func TestPluginUpdateConfirm(t *testing.T) {
	for _, c := range []struct {
		name string
		opts pluginUpdateOpts
		asks []string
		tty  bool
		want updateConfirmation
	}{
		{"--yes covers the same needs", pluginUpdateOpts{yes: true}, nil, false, updateProceed},
		{"--yes does not cover new needs at a terminal", pluginUpdateOpts{yes: true}, []string{"network   + example.org"}, true, updateAsk},
		{"--yes does not cover new needs without a terminal", pluginUpdateOpts{yes: true}, []string{"network   + example.org"}, false, updateRefuseMore},
		{"no flag without a terminal", pluginUpdateOpts{}, nil, false, updateRefuseNoTerminal},
		{"no flag at a terminal asks", pluginUpdateOpts{}, nil, true, updateAsk},
		{"asks more without a terminal refuses more", pluginUpdateOpts{}, []string{"network   + example.org"}, false, updateRefuseMore},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := updateConfirm(c.opts, c.asks, c.tty); got != c.want {
				t.Errorf("updateConfirm(%+v, %q, tty=%v) = %v; want %v", c.opts, c.asks, c.tty, got, c.want)
			}
		})
	}
}

// TestPluginUpdateUnchanged checks update's same-commit decisions with a directory as the checkout: an intact
// checkout is up to date, a dry run says the files would be put back, and an update moves the changed checkout aside
// and places the fetched one.
func TestPluginUpdateUnchanged(t *testing.T) {
	t.Run("intact is up to date", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v1")+"\n")
		f.commit = decisionOldCommit
		io, out := decisionIO(env, false, "")
		if rc := updateUnchanged(io, e, pluginUpdateOpts{}, f, true); rc != 0 {
			t.Fatalf("exit %d, want 0", rc)
		}
		if got, want := out.String(), "OK plugin demo is up to date (main at aaaaaaaa)\n"; got != want {
			t.Errorf("output = %q; want %q", got, want)
		}
		if _, err := os.Stat(f.repo); err != nil {
			t.Errorf("an up-to-date update moved the fetched checkout: %v", err)
		}
	})
	t.Run("dry run says the files would be put back", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v1")+"\n")
		f.commit = decisionOldCommit
		io, out := decisionIO(env, false, "")
		if rc := updateUnchanged(io, e, pluginUpdateOpts{dryRun: true}, f, false); rc != 0 {
			t.Fatalf("exit %d, want 0", rc)
		}
		if got, want := out.String(), "plugin demo: its files are not those of aaaaaaaa; an update puts them back\n"; got != want {
			t.Errorf("output = %q; want %q", got, want)
		}
		if _, err := os.Stat(f.repo); err != nil {
			t.Errorf("a dry-run update moved the fetched checkout: %v", err)
		}
	})
	t.Run("files put back", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		oldDir, err := plugins.CodeDir(env, "demo", decisionOldCommit)
		if err != nil {
			t.Fatal(err)
		}
		writePluginManifest(t, oldDir, pluginManifestJSON("demo", "v1")+"\n")
		if err := os.WriteFile(filepath.Join(oldDir, "old.txt"), []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		f := fetchedDir(t, pluginManifestJSON("demo", "v1")+"\n")
		f.commit = decisionOldCommit
		if err := os.WriteFile(filepath.Join(f.repo, "new.txt"), []byte("new\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		io, out := decisionIO(env, false, "")
		if rc := updateUnchanged(io, e, pluginUpdateOpts{}, f, false); rc != 0 {
			t.Fatalf("exit %d, want 0", rc)
		}
		if got, want := out.String(), "OK plugin demo: the files of aaaaaaaa are back\n"; got != want {
			t.Errorf("output = %q; want %q", got, want)
		}
		if _, err := os.Stat(filepath.Join(oldDir, "new.txt")); err != nil {
			t.Errorf("the fetched checkout is not in place: %v", err)
		}
		if _, err := os.Stat(filepath.Join(oldDir, "old.txt")); !os.IsNotExist(err) {
			t.Errorf("the replaced checkout's file is still in place (%v)", err)
		}
		replaced, _ := filepath.Glob(filepath.Join(filepath.Dir(oldDir), ".replaced-*", "code", "old.txt"))
		if len(replaced) != 1 {
			t.Errorf("the old code was not moved aside: %v", replaced)
		}
	})
}

// decisionEnv is a machine whose terminal PATH is path.
func decisionEnv(t *testing.T, path string) (string, project.Env) {
	t.Helper()
	home, _ := pluginStateHome(t)
	return home, pluginTestEnv("OBOR_STATE_HOME="+home, "HOME="+home, "PATH="+path)
}

// writeTool writes an executable program name in dir.
func writeTool(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestPluginUpdatePrepare checks the checks an update makes before showing the screen, with a directory as the new
// checkout and no git: a manifest that does not load, a state file that does not load, the PATH obor web recorded
// (or this terminal's when none is), a missing program, and what changed from the installed manifest.
func TestPluginUpdatePrepare(t *testing.T) {
	t.Run("manifest that does not load", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, `{"api":1,"name":"demo"}`+"\n")
		io, out := decisionIO(env, false, "")
		if _, rc, stop := prepareUpdate(io, e, f, true); !stop || rc != 1 {
			t.Fatalf("prepareUpdate = stop %v, exit %d; want a refusal", stop, rc)
		}
		text := out.String()
		if !strings.HasPrefix(text, "FAIL plugin demo: ") || !strings.Contains(text, "version is required") ||
			!strings.HasSuffix(text, "; it stays at aaaaaaaa\n") {
			t.Errorf("refusal = %q; want the manifest error and the installed commit", text)
		}
	})
	t.Run("state that does not load", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		path, err := plugins.StatePath(env)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		io, out := decisionIO(env, false, "")
		if _, rc, stop := prepareUpdate(io, e, f, true); !stop || rc != 1 {
			t.Fatalf("prepareUpdate = stop %v, exit %d; want a refusal", stop, rc)
		}
		if !strings.Contains(out.String(), "not a JSON object") || !strings.HasSuffix(out.String(), "; it stays at aaaaaaaa\n") {
			t.Errorf("refusal = %q; want the state error and the installed commit", out.String())
		}
	})
	t.Run("missing program on the recorded PATH", func(t *testing.T) {
		home, _ := pluginStateHome(t)
		base := t.TempDir()
		termDir, recDir := filepath.Join(base, "term-bin"), filepath.Join(base, "rec-bin")
		writeTool(t, termDir, "mytool")
		if err := os.MkdirAll(recDir, 0o755); err != nil {
			t.Fatal(err)
		}
		env := pluginTestEnv("OBOR_STATE_HOME="+home, "HOME="+home, "PATH="+termDir)
		if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{Path: recDir}); err != nil {
			t.Fatal(err)
		}
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, `{"api":1,"name":"demo","version":"v2","description":"A test plugin","run":{"command":["mytool"]}}`+"\n")
		io, out := decisionIO(env, false, "")
		if _, rc, stop := prepareUpdate(io, e, f, true); !stop || rc != 1 {
			t.Fatalf("prepareUpdate = stop %v, exit %d; want a refusal", stop, rc)
		}
		text := out.String()
		if !strings.Contains(text, "bbbbbbbb cannot start: mytool is not on obor web's PATH") ||
			!strings.Contains(text, recDir) || strings.Contains(text, termDir) ||
			!strings.HasSuffix(text, "; it stays at aaaaaaaa\n") {
			t.Errorf("refusal = %q; want the recorded PATH's missing program only", text)
		}
	})
	t.Run("missing program on the terminal PATH when none is recorded", func(t *testing.T) {
		_, env := decisionEnv(t, filepath.Join(t.TempDir(), "term-bin"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, `{"api":1,"name":"demo","version":"v2","description":"A test plugin","run":{"command":["mytool"]}}`+"\n")
		io, out := decisionIO(env, false, "")
		if _, rc, stop := prepareUpdate(io, e, f, true); !stop || rc != 1 {
			t.Fatalf("prepareUpdate = stop %v, exit %d; want a refusal", stop, rc)
		}
		if !strings.Contains(out.String(), "mytool is not on this terminal's PATH (no PATH is recorded yet: obor web has not run)") {
			t.Errorf("refusal = %q; want the terminal PATH's missing program", out.String())
		}
	})
	t.Run("recorded PATH has the program and changes are listed", func(t *testing.T) {
		home, _ := pluginStateHome(t)
		base := t.TempDir()
		termDir, recDir := filepath.Join(base, "term-bin"), filepath.Join(base, "rec-bin")
		writeTool(t, recDir, "mytool")
		env := pluginTestEnv("OBOR_STATE_HOME="+home, "HOME="+home, "PATH="+termDir)
		if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{Path: recDir}); err != nil {
			t.Fatal(err)
		}
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		oldDir, err := plugins.CodeDir(env, "demo", decisionOldCommit)
		if err != nil {
			t.Fatal(err)
		}
		writePluginManifest(t, oldDir, `{"api":1,"name":"demo","version":"v1","description":"A test plugin","run":{"command":["mytool"]},"settings":[{"key":"gone","title":"Gone","type":"string"}]}`+"\n")
		f := fetchedDir(t, `{"api":1,"name":"demo","version":"v2","description":"A test plugin","run":{"command":["mytool"]},"needs":{"network":["example.org"]},"settings":[{"key":"extra","title":"Extra","type":"string"}]}`+"\n")
		io, out := decisionIO(env, false, "")
		p, rc, stop := prepareUpdate(io, e, f, true)
		if stop || rc != 0 {
			t.Fatalf("prepareUpdate = stop %v, exit %d, %q; want it to pass", stop, rc, out.String())
		}
		if !p.recorded || p.old.Version != "v1" || p.manifest.Version != "v2" {
			t.Errorf("prepared = recorded %v, old %q, new %q", p.recorded, p.old.Version, p.manifest.Version)
		}
		if got := strings.Join(p.asks, "\n"); !strings.Contains(got, "network   + example.org") ||
			!strings.Contains(got, `setting   + extra (string) "Extra"`) || !strings.Contains(got, "setting   - gone") {
			t.Errorf("asks for more = %q; want the needs and setting changes", got)
		}
		if out.Len() != 0 {
			t.Errorf("prepareUpdate printed %q; want nothing before the screen", out.String())
		}
	})
	t.Run("changed checkout has no old manifest", func(t *testing.T) {
		home, _ := pluginStateHome(t)
		recDir := filepath.Join(t.TempDir(), "rec-bin")
		writeTool(t, recDir, "mytool")
		env := pluginTestEnv("OBOR_STATE_HOME="+home, "HOME="+home, "PATH="+recDir)
		if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{Path: recDir}); err != nil {
			t.Fatal(err)
		}
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, `{"api":1,"name":"demo","version":"v2","description":"A test plugin","run":{"command":["mytool"]}}`+"\n")
		io, _ := decisionIO(env, false, "")
		p, rc, stop := prepareUpdate(io, e, f, false)
		if stop || rc != 0 {
			t.Fatalf("prepareUpdate = stop %v, exit %d; want it to pass", stop, rc)
		}
		if p.old.Name != "" {
			t.Errorf("old manifest = %+v; want zero for a changed checkout", p.old)
		}
		if got := strings.Join(p.asks, "\n"); !strings.Contains(got, "runs      mytool") {
			t.Errorf("asks for more = %q; want everything listed", got)
		}
	})
	t.Run("no recorded PATH uses the terminal's", func(t *testing.T) {
		termDir := filepath.Join(t.TempDir(), "term-bin")
		writeTool(t, termDir, "mytool")
		_, env := decisionEnv(t, termDir)
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, `{"api":1,"name":"demo","version":"v2","description":"A test plugin","run":{"command":["mytool"]}}`+"\n")
		io, _ := decisionIO(env, false, "")
		p, rc, stop := prepareUpdate(io, e, f, true)
		if stop || rc != 0 {
			t.Fatalf("prepareUpdate = stop %v, exit %d; want it to pass", stop, rc)
		}
		if p.recorded {
			t.Error("prepareUpdate recorded a PATH that state.json does not hold")
		}
	})
}

// TestPluginUpdateFinish checks what update shows, asks and does after the checks pass, with a directory as the
// checkout and no git: the screen and PATH notice, dry run, the --yes refusals, the prompt's answers, putting the
// checkout and list in place, removing settings the new version does not take, and asking missing required settings.
func TestPluginUpdateFinish(t *testing.T) {
	simple := decisionManifest(t, pluginManifestJSON("demo", "v2"))
	old := decisionManifest(t, pluginManifestJSON("demo", "v1"))
	prepared := func(recorded bool, asks []string, m plugins.Manifest, o plugins.Manifest) preparedUpdate {
		return preparedUpdate{manifest: m, old: o, asks: asks, recorded: recorded,
			meta: gitMeta{date: "2026-12-21", subject: "version 2", files: 4}, history: "1 new",
			files: []string{"M run.sh"}}
	}
	t.Run("dry run shows the screen and the terminal PATH notice", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		io, out := decisionIO(env, false, "")
		rc := finishUpdate(io, e, pluginUpdateOpts{dryRun: true}, f, prepared(false, nil, simple, old))
		if rc != 0 {
			t.Fatalf("exit %d, want 0", rc)
		}
		text := out.String()
		for _, want := range []string{"demo v1 → v2 — A test plugin\n", "  commit    aaaaaaaa → bbbbbbbb  2026-12-21  \"version 2\"\n",
			"  commits   1 new\n", "  files     1 changed\n            M run.sh\n", plugins.TerminalPathNotice(false),
			"dry run: nothing changed\n"} {
			if !strings.Contains(text, want) {
				t.Errorf("dry run output lacks %q:\n%s", want, text)
			}
		}
		if _, err := os.Stat(f.repo); err != nil {
			t.Errorf("a dry run moved the fetched checkout: %v", err)
		}
		if e := listEntry(t, env); e.Commit != decisionOldCommit {
			t.Errorf("a dry run changed the list: %+v", e)
		}
	})
	t.Run("recorded PATH prints no terminal PATH notice", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		io, out := decisionIO(env, false, "")
		if rc := finishUpdate(io, e, pluginUpdateOpts{dryRun: true}, f, prepared(true, nil, simple, old)); rc != 0 {
			t.Fatalf("exit %d, want 0", rc)
		}
		if strings.Contains(out.String(), plugins.TerminalPathNotice(false)) {
			t.Errorf("a recorded PATH printed the terminal PATH notice:\n%s", out.String())
		}
	})
	t.Run("no terminal without asks", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		io, out := decisionIO(env, false, "")
		if rc := finishUpdate(io, e, pluginUpdateOpts{}, f, prepared(true, nil, simple, old)); rc != 1 {
			t.Fatalf("exit %d, want 1", rc)
		}
		if want := "FAIL plugin demo: no terminal on stdin to ask; run it in a plain terminal tab or pass --yes; it stays at aaaaaaaa\n"; !strings.HasSuffix(out.String(), want) {
			t.Errorf("output = %q; want it to end %q", out.String(), want)
		}
		if _, err := os.Stat(f.repo); err != nil {
			t.Errorf("a refused update moved the fetched checkout: %v", err)
		}
	})
	t.Run("no terminal with asks and --yes refuses more", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		io, out := decisionIO(env, false, "")
		rc := finishUpdate(io, e, pluginUpdateOpts{yes: true}, f, prepared(true, []string{"network   + example.org"}, simple, old))
		if rc != 1 {
			t.Fatalf("exit %d, want 1", rc)
		}
		if want := "FAIL plugin demo: it asks for more, which --yes does not cover: run obor plugin update demo in a plain terminal tab; it stays at aaaaaaaa\n"; !strings.HasSuffix(out.String(), want) {
			t.Errorf("output = %q; want it to end %q", out.String(), want)
		}
		if _, err := os.Stat(f.repo); err != nil {
			t.Errorf("a refused update moved the fetched checkout: %v", err)
		}
	})
	t.Run("prompt answered no", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		io, out := decisionIO(env, true, "n\n")
		rc := finishUpdate(io, e, pluginUpdateOpts{yes: true}, f, prepared(false, []string{"network   + example.org"}, simple, old))
		text := out.String()
		if rc != 1 || !strings.Contains(text, "Update it? [y/N] not updated\n") {
			t.Errorf("exit %d, output %q; want 1 and not updated", rc, text)
		}
		notice := plugins.TerminalPathNotice(false)
		if strings.Contains(text, notice) && strings.Index(text, notice) > strings.Index(text, "Update it? [y/N]") {
			t.Errorf("the terminal PATH notice does not come before the prompt:\n%s", text)
		}
		if !strings.Contains(text, notice) {
			t.Errorf("no recorded PATH printed no terminal PATH notice:\n%s", text)
		}
		if e := listEntry(t, env); e.Commit != decisionOldCommit {
			t.Errorf("an unconfirmed update changed the list: %+v", e)
		}
		if _, err := os.Stat(f.repo); err != nil {
			t.Errorf("an unconfirmed update moved the fetched checkout: %v", err)
		}
	})
	t.Run("prompt answered yes with --yes and new needs", func(t *testing.T) {
		_, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		if err := os.WriteFile(filepath.Join(f.repo, "placed.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		io, out := decisionIO(env, true, "y\n")
		rc := finishUpdate(io, e, pluginUpdateOpts{yes: true}, f, prepared(true, []string{"network   + example.org"}, simple, old))
		if rc != 0 || !strings.Contains(out.String(), "Update it? [y/N] ") ||
			!strings.Contains(out.String(), "OK plugin demo updated (aaaaaaaa → bbbbbbbb)\n") {
			t.Errorf("exit %d, output %q; want 0 and the update line", rc, out.String())
		}
		if e := listEntry(t, env); e.Commit != decisionNewCommit {
			t.Errorf("list commit = %s, want %s", e.Commit, decisionNewCommit)
		}
		codeDir, err := plugins.CodeDir(env, "demo", decisionNewCommit)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(codeDir, "placed.txt")); err != nil {
			t.Errorf("the fetched checkout is not in place: %v", err)
		}
	})
	t.Run("settings the new version does not take are removed", func(t *testing.T) {
		home, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		settingsPath := filepath.Join(home, "plugins", "demo", "settings.json")
		pluginWriteFile(t, settingsPath, `{"version":1,"values":{"gone":"x"}}`)
		f := fetchedDir(t, pluginManifestJSON("demo", "v2")+"\n")
		io, out := decisionIO(env, false, "")
		rc := finishUpdate(io, e, pluginUpdateOpts{yes: true}, f, prepared(true, nil, simple, old))
		if rc != 0 || !strings.Contains(out.String(), "settings the new version does not take were removed: gone\n") {
			t.Errorf("exit %d, output %q; want 0 and the removed-setting line", rc, out.String())
		}
		if b, err := os.ReadFile(settingsPath); err != nil || strings.Contains(string(b), `"gone"`) {
			t.Errorf("settings after update = %s, %v; want gone removed", b, err)
		}
	})
	t.Run("prompt answers the new version's required settings", func(t *testing.T) {
		home, env := decisionEnv(t, os.Getenv("PATH"))
		e := decisionEntry(decisionOldCommit)
		setPluginList(t, env, e)
		withSetting := decisionManifest(t, `{"api":1,"name":"demo","version":"v2","description":"A test plugin","run":{"command":["sh","run.sh"]},"settings":[{"key":"chat_id","title":"Chat id","type":"string","required":true}]}`)
		f := fetchedDir(t, `{"api":1,"name":"demo","version":"v2","description":"A test plugin","run":{"command":["sh","run.sh"]},"settings":[{"key":"chat_id","title":"Chat id","type":"string","required":true}]}`+"\n")
		io, out := decisionIO(env, true, "y\nchat-1\n")
		rc := finishUpdate(io, e, pluginUpdateOpts{}, f, prepared(true, nil, withSetting, old))
		text := out.String()
		if rc != 0 || !strings.Contains(text, "Chat id (chat_id) [not set]: ") || strings.Contains(text, "needs settings:") {
			t.Errorf("exit %d, output %q; want 0 and the settings prompt answered", rc, text)
		}
		if b, err := os.ReadFile(filepath.Join(home, "plugins", "demo", "settings.json")); err != nil || !strings.Contains(string(b), `"chat_id": "chat-1"`) {
			t.Errorf("settings after update = %s, %v; want chat_id saved", b, err)
		}
	})
}
