package plugins

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/project"
)

// logEntry is a linked plugin demo with a secret token, a secret key and a plain note, its settings file and its
// effective copy as given ("" for no file).
func logEntry(t *testing.T, settings, effective string) (project.Env, Entry) {
	t.Helper()
	home := t.TempDir()
	env := project.Env(func(k string) (string, bool) { return home, k == "OBOR_STATE_HOME" })
	src := filepath.Join(home, "src")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(src, ManifestFile), `{"api":1,"name":"demo","version":"1","description":"d","run":{"command":["sh"]},"settings":[
		{"key":"token","title":"Token","type":"secret"},{"key":"key","title":"Key","type":"secret"},
		{"key":"note","title":"Note","type":"string"}]}`)
	for name, text := range map[string]string{SettingsFile: settings, EffectiveSettingsFile: effective} {
		if text != "" {
			write(filepath.Join(home, "plugins", "demo", name), text)
		}
	}
	return env, Entry{Name: "demo", Source: src, Linked: true, Enabled: true}
}

// TestLogLinesHideStoredSecrets: no stored secret is in a shown line, whole, in a URL, quoted, split by a colour code or
// beside another one it begins with; a value that is no secret stays.
func TestLogLinesHideStoredSecrets(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, settings, effective, line, want string }{
		{"plain", `{"token":"12:ab/c"}`, "", "sent 12:ab/c twice 12:ab/c", "sent ••• twice •••"},
		{"a URL's path and query", `{"token":"12:ab/c"}`, "", "GET /bot12:ab%2Fc?t=12%3Aab%2Fc", "GET /bot•••?t=•••"},
		{"a quoted string", `{"token":"a\"b\\c"}`, "", `{"token":"a\"b\\c"}`, `{"token":"•••"}`},
		{"a colour code inside", `{"token":"abcdef"}`, "", "abc\x1b[31mdef!", "•••!"},
		{"a tab inside", `{"token":"ab\tcd"}`, "", "x ab\tcd", "x •••"},
		{"each line of a key", `{"key":"BEGIN\nabc123\nEND"}`, "", "got abc123", "got •••"},
		{"one begins with the other", `{"token":"abc","key":"abcdef"}`, "", "abcdef abc", "••• •••"},
		{"the value the process was started with", `{"token":"new-one"}`, `{"token":"old-one"}`, "old-one new-one", "••• •••"},
		{"a key the manifest does not have", `{"gone":"hunter2"}`, "", "hunter2", "•••"},
		{"a secret written as a number", `{"token":987654}`, "", "is 987654", "is •••"},
		{"no secret", `{"token":"abc","note":"hello"}`, "", "hello world", "hello world"},
		{"no settings", "", "", "a\tb\x07", "a  b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			env, e := logEntry(t, c.settings, c.effective)
			got, err := (&LogLines{Env: env, Entry: e}).Add([]byte(c.line + "\n"))
			if err != nil || !slices.Equal(got, []string{c.want}) {
				t.Errorf("Add(%q) = %q, %v; want %q", c.line, got, err, c.want)
			}
		})
	}
}

// TestLogLinesWithoutAManifestHideEveryText: with no manifest to say which setting is a secret, every stored text is one.
func TestLogLinesWithoutAManifestHideEveryText(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, `{"token":"abc","note":"hello"}`, "")
	if err := os.Remove(filepath.Join(e.Source, ManifestFile)); err != nil {
		t.Fatal(err)
	}
	got, err := (&LogLines{Env: env, Entry: e}).Add([]byte("hello abc\n"))
	if err != nil || !slices.Equal(got, []string{"••• •••"}) {
		t.Errorf("Add = %q, %v; want both values hidden", got, err)
	}
}

// TestLogLinesRefuseUnreadableSettings: a settings file that does not load can hold a secret, so no line is shown, and
// the error names the file and not what is in it.
func TestLogLinesRefuseUnreadableSettings(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, `{"token":"hunter2"`, "")
	got, err := (&LogLines{Env: env, Entry: e}).Add([]byte("hunter2\n"))
	if got != nil || err == nil || !strings.Contains(err.Error(), SettingsFile) || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("Add = %q, %v; want no line and an error that names the file alone", got, err)
	}
}

// TestLogLinesHoldAnUnfinishedLine: a line that has not ended is not shown, as it can stop inside a secret; its rest
// completes it.
func TestLogLinesHoldAnUnfinishedLine(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, `{"token":"hunter2"}`, "")
	l := &LogLines{Env: env, Entry: e}
	if got, err := l.Add([]byte("one\nis hun")); err != nil || !slices.Equal(got, []string{"one"}) {
		t.Fatalf("Add = %q, %v; want the finished line alone", got, err)
	}
	if got, err := l.Add([]byte("ter2\n")); err != nil || !slices.Equal(got, []string{"is •••"}) {
		t.Errorf("Add of the rest = %q, %v; want the whole line, its secret hidden", got, err)
	}
}

// TestLogLinesSkipTheRestOfADroppedLine: a line too long to keep is dropped whole: its rest, which can begin inside a
// secret, is not shown as a line of its own.
func TestLogLinesSkipTheRestOfADroppedLine(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, `{"token":"hunter2"}`, "")
	l := &LogLines{Env: env, Entry: e}
	for _, p := range []string{strings.Repeat("x", maxLog) + " hun", "te", "r2 rest"} {
		if got, err := l.Add([]byte(p)); err != nil || len(got) != 0 {
			t.Fatalf("Add of %d bytes with no line's end = %q, %v; want none", len(p), got, err)
		}
	}
	if got, err := l.Add([]byte(" end\nnext hunter2\n")); err != nil || !slices.Equal(got, []string{"next •••"}) {
		t.Errorf("Add = %q, %v; want the next line alone", got, err)
	}
}

// TestLogLinesOpen: a log goes on with the line that log.1 ends inside; when that line's beginning is not read, its rest
// is left out; a log.1 that ends with a line changes nothing.
func TestLogLinesOpen(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, prev string
		want       []string
	}{
		{"no log.1", "", []string{"er2 ok", "next"}},
		{"log.1 ends with a line", "one\n", []string{"er2 ok", "next"}},
		{"log.1 ends inside a line", "one\nsent hunt", []string{"sent ••• ok", "next"}},
		{"log.1 ends inside a line longer than what is read of it", strings.Repeat("x", tailWindow) + " hunt", []string{"next"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			env, e := logEntry(t, `{"token":"hunter2"}`, "")
			path, _ := LogPath(env, "demo")
			prev, _ := LogPrevPath(env, "demo")
			l := &LogLines{Env: env, Entry: e}
			if f, err := l.Open(); f != nil || err != nil {
				t.Fatalf("Open with no log = %v, %v; want none", f, err)
			}
			if c.prev != "" {
				if err := os.WriteFile(prev, []byte(c.prev), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte("er2 ok\nnext\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f, err := l.Open()
			if err != nil || f == nil {
				t.Fatalf("Open = %v, %v", f, err)
			}
			defer f.Close()
			b, err := io.ReadAll(f)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := l.Add(b); err != nil || !slices.Equal(got, c.want) {
				t.Errorf("lines = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// TestLogTail: the last lines, continued from the log that was moved aside; a first line the window cuts is left out.
func TestLogTail(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, `{"token":"hunter2"}`, "")
	if got, err := LogTail(env, e, 3); err != nil || len(got) != 0 {
		t.Fatalf("LogTail with no log = %q, %v; want none", got, err)
	}
	path, _ := LogPath(env, "demo")
	prev, _ := LogPrevPath(env, "demo")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(prev, "one\ntwo\nis hun")
	write(path, "ter2\nfour\nunfin")
	if got, err := LogTail(env, e, 3); err != nil || !slices.Equal(got, []string{"two", "is •••", "four"}) {
		t.Errorf("LogTail = %q, %v; want two, the line the move split, and four", got, err)
	}
	write(path, strings.Repeat("x", 100)+"hunter2\n"+strings.Repeat(strings.Repeat("y", 1023)+"\n", tailWindow/1024-1)+strings.Repeat("z", 1018)+"\n")
	got, err := LogTail(env, e, tailWindow)
	if err != nil || len(got) != tailWindow/1024 || strings.ContainsAny(got[0], "hunter2") {
		t.Errorf("LogTail of a log longer than its window: %d lines, %v; want %d without the cut one", len(got), err, tailWindow/1024)
	}
}

// TestShown: the list's word counts where the supervisor has not acted on it yet, else what it recorded.
func TestShown(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, "", "")
	off := e
	off.Enabled = false
	removing := e
	removing.Removing = true
	gone := e
	gone.Source = filepath.Join(e.Source, "gone")
	bad := fmt.Errorf("obor: x: %w", otherNameError{manifest: "other", list: "demo"})
	running := PluginState{State: StateRunning, PID: 7}
	for _, c := range []struct {
		name     string
		entry    Entry
		recorded *PluginState
		err      error
		want     PluginState
	}{
		{"recorded", e, &running, nil, running},
		{"recorded, its manifest broken since", e, &running, bad, running},
		{"new", e, nil, nil, PluginState{State: StateRestarting}},
		{"switched on just now", e, &PluginState{State: StateDisabled}, nil, PluginState{State: StateRestarting}},
		{"switched off just now", off, &running, nil, PluginState{State: StateStopping}},
		{"being removed", removing, &running, nil, PluginState{State: StateStopping}},
		{"off", off, &PluginState{State: StateFailing}, nil, PluginState{State: StateDisabled}},
		{"new, another name", e, nil, bad, PluginState{State: StateCannotStart, Reason: OtherNameReason("other", "demo")}},
		{"new, no directory", gone, nil, bad, PluginState{State: StateCannotStart, Reason: NoDirectoryReason()}},
	} {
		s := State{Plugins: map[string]PluginState{}}
		if c.recorded != nil {
			s.Plugins["demo"] = *c.recorded
		}
		if got := s.Shown(env, c.entry, c.err); got.State != c.want.State || got.Reason != c.want.Reason || got.PID != c.want.PID {
			t.Errorf("%s: Shown = %+v, want %+v", c.name, got, c.want)
		}
	}
}
