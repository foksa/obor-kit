package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/project"
)

// logFor is the log of e, started with the token run ("" for none).
func logFor(t *testing.T, env project.Env, e Entry, run string) *pluginLog {
	t.Helper()
	l := (&Supervisor{Env: env}).logOf(e.Name)
	l.begin(e, Values{"token": NewSecret(run), "note": "hello"})
	t.Cleanup(l.close)
	return l
}

// filesOf is what log.1 and log hold, as they are on disk.
func filesOf(t *testing.T, l *pluginLog) (prev, log string) {
	t.Helper()
	var text [2]string
	for i, p := range []string{l.prev, l.path} {
		b, err := os.ReadFile(p)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		text[i] = string(b)
	}
	return text[0], text[1]
}

// TestPluginLogHidesSecrets: no stored secret reaches the file or the last line, in each form, whether the plugin
// prints the line at once, byte by byte or at its end with no newline; a value that is no secret stays.
func TestPluginLogHidesSecrets(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, settings, run, line, want string }{
		{"twice in a line", v1(`{"token":{"secret":"12:ab/c"}}`), "", "sent 12:ab/c twice 12:ab/c", "sent ••• twice •••"},
		{"a URL's path and query", v1(`{"token":{"secret":"12:ab/c"}}`), "", "GET /bot12:ab%2Fc?t=12%3Aab%2Fc", "GET /bot•••?t=•••"},
		{"a quoted string", v1(`{"token":{"secret":"a\"b\\c"}}`), "", `{"token":"a\"b\\c"}`, `{"token":"•••"}`},
		{"a colour code inside", v1(`{"token":{"secret":"abcdef"}}`), "", "abc\x1b[31mdef!", "•••!"},
		{"an escape that swallows its first character", v1(`{"token":{"secret":"hunter2"}}`), "", "a\x1b[hunter2 \x1bhunter2!", "a••• •••!"},
		{"in a window title", v1(`{"token":{"secret":"hunter2"}}`), "", "a\x1b]0;hunter2\x07b", "ab"},
		{"a tab inside", v1(`{"token":{"secret":"ab\tcd"}}`), "", "x ab\tcd", "x •••"},
		{"each line of a key", v1(`{"key":{"secret":"BEGIN\nabc123\nEND"}}`), "", "got abc123", "got •••"},
		{"more than ASCII", v1(`{"token":{"secret":"žutič"}}`), "", "je žutič ž", "je ••• ž"},
		{"one begins with the other", v1(`{"token":{"secret":"abc"},"key":{"secret":"abcdef"}}`), "", "abcdef abc", "••• •••"},
		{"one inside the other", v1(`{"token":{"secret":"cd"},"key":{"secret":"abcdef"}}`), "", "abcdef cd", "••• •••"},
		{"one overlaps the other", v1(`{"token":{"secret":"xabc"},"key":{"secret":"abcdef"}}`), "", "-xabcdef-", "-•••-"},
		{"a very short one", v1(`{"token":{"secret":"7"}}`), "", "17 and 8", "1••• and 8"},
		{"a very short one beside a colour code", v1(`{"token":{"secret":"m"},"key":{"secret":"abcdef"}}`), "", "abc\x1b[31mdef.", "•••."},
		{"the value the process was started with", v1(`{"token":{"secret":"new-one"}}`), "old-one", "old-one new-one", "••• •••"},
		{"a key the manifest does not have", v1(`{"gone":{"secret":"hunter2"}}`), "", "hunter2", "•••"},
		{"a secret written as a number", v1(`{"token":{"secret":987654}}`), "", "is 987654", "is •••"},
		{"no secret", v1(`{"token":{"secret":"abc"},"note":"hello"}`), "", "hello world ab", "hello world ab"},
		{"as the effective settings file spells it", v1(`{"token":{"secret":"a&b<c>"}}`), "", `{"token": "a\u0026b\u003cc\u003e"}`, `{"token": "•••"}`},
		{"a secret under a setting of another type", v1(`{"note":{"secret":"hunter2"}}`), "", "is hunter2", "is •••"},
		{"no settings", "", "", "a\tb\x07", "a  b"},
		{"settings that do not load", `{"token":"hunter2"`, "", "is hunter2", "•••"},
		{"settings in a form without a version", `{"token":"hunter2","note":"hello"}`, "", "hello hunter2", "•••"},
		{"settings of another version", `{"version":2,"values":{"token":{"secret":"hunter2"}}}`, "", "is hunter2", "•••"},
	} {
		for _, way := range []string{"at once", "byte by byte", "at the end"} {
			t.Run(c.name+" "+way, func(t *testing.T) {
				t.Parallel()
				env, e := logEntry(t, c.settings)
				l := logFor(t, env, e, c.run)
				want := c.want + "\n"
				switch way {
				case "at once":
					fmt.Fprint(l, c.line+"\n")
				case "byte by byte":
					for _, b := range []byte(c.line + "\n") {
						_, _ = l.Write([]byte{b})
					}
				case "at the end":
					want = c.want
					fmt.Fprint(l, c.line)
					if _, got := filesOf(t, l); got != "" {
						t.Errorf("before the plugin's end the log holds %q of a line that has not ended", got)
					}
				}
				l.finish()
				if _, got := filesOf(t, l); got != want {
					t.Errorf("%q is logged as %q, want %q", c.line, got, want)
				}
				if got := l.lastLine(); got != c.want {
					t.Errorf("last line %q, want %q", got, c.want)
				}
			})
		}
	}
}

// TestPluginLogBeginForgetsTheLastLine: a new run has no last output line until it prints one.
func TestPluginLogBeginForgetsTheLastLine(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, "")
	l := logFor(t, env, e, "")
	fmt.Fprint(l, "old fatal error\n")
	l.finish()
	if got := l.lastLine(); got != "old fatal error" {
		t.Fatalf("precondition: last line %q", got)
	}
	l.begin(e, nil)
	if got := l.lastLine(); got != "" {
		t.Errorf("the new run's last line is %q, want none", got)
	}
}

// TestPluginLogWithoutAManifest: what is a secret is read from the settings file alone.
func TestPluginLogWithoutAManifest(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, v1(`{"token":{"secret":"abc"},"note":"hello"}`))
	if err := os.Remove(filepath.Join(e.Source, ManifestFile)); err != nil {
		t.Fatal(err)
	}
	l := logFor(t, env, e, "")
	fmt.Fprint(l, "hello abc\n")
	if _, got := filesOf(t, l); got != "hello •••\n" {
		t.Errorf("logged %q; want the secret hidden and the note shown", got)
	}
}

// TestPluginLogLongLine: a line that does not end is logged once it is longer than what is kept back, with no part of a
// secret wherever the writes split it.
func TestPluginLogLongLine(t *testing.T) {
	t.Parallel()
	pad := strings.Repeat("x", maxHeld-2)
	for _, c := range []struct{ name, secret, want string }{
		{"whole", "hunter2", "•••"},
		{"with a colour code inside", "hun\x1b[31mter2", "•••"},
		{"with a window title inside", "hun\x1b]0;a title\x07ter2", "•••"},
		{"overlapped by another one", "r2d2hunter2", "•••"},
		{"its beginning alone", "hunted", "hunted"},
		{"more than ASCII", "žutič", "•••"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for at := range len(c.secret) + 1 {
				env, e := logEntry(t, v1(`{"token":{"secret":"hunter2"},"key":{"secret":"r2d2hu"},"gone":{"secret":"žutič"}}`))
				l := logFor(t, env, e, "")
				fmt.Fprint(l, pad+" z"+c.secret[:at]) // longer than maxHeld
				_, early := filesOf(t, l)
				if at > 0 && !strings.HasPrefix(early, pad) {
					t.Fatalf("split at %d: %d bytes logged of a line of %d", at, len(early), len(pad)+2+at)
				}
				fmt.Fprint(l, c.secret[at:])
				fmt.Fprint(l, " end")
				l.finish()
				_, got := filesOf(t, l)
				// A cut inside overlapping secrets writes their dots in two parts.
				got = strings.ReplaceAll(strings.TrimPrefix(got, pad), "••••••", "•••")
				if want := " z" + c.want + " end"; got != want {
					t.Errorf("split at %d: logged %q, want %q", at, got, want)
				}
			}
		})
	}
}

// TestPluginLogKeepsLittleBack: whatever a plugin prints with no newline, what is kept in memory stays bounded.
func TestPluginLogKeepsLittleBack(t *testing.T) {
	t.Parallel()
	for name, chunk := range map[string]string{
		"text": "waiting ", "a secret's beginning and escapes": "\x1b[0m", "a title without an end": "\x1b]0;title",
		"a short secret": "7",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env, e := logEntry(t, v1(`{"token":{"secret":"hunter2"},"key":{"secret":"7"}}`))
			l := logFor(t, env, e, "")
			fmt.Fprint(l, "hunt")
			part := strings.Repeat(chunk, (8<<10)/len(chunk))
			for range 40 {
				fmt.Fprint(l, part)
				if len(l.held) > 2*maxHeld {
					t.Fatalf("%d bytes kept back", len(l.held))
				}
			}
		})
	}
}

// TestPluginLogUnreadableSettingsMidLine: once the settings cannot be read, the rest of the line stays hidden, also
// after they can: it can go on with a secret.
func TestPluginLogUnreadableSettingsMidLine(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, `{"token":"hunter2"`)
	l := logFor(t, env, e, "")
	fmt.Fprint(l, strings.Repeat("x", maxHeld)+" hunt")
	path, _ := SettingsPath(env, e.Name)
	if err := os.WriteFile(path, []byte(v1(`{"token":{"secret":"hunter2"}}`)), 0o600); err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(l, "er2 rest\nnext\n")
	if _, got := filesOf(t, l); strings.Trim(got, "•") != "\nnext\n" {
		t.Errorf("logged %q; want dots, then the next line", got)
	}
}

// TestPluginLogIsBounded: a plugin's output never takes more than two files of the bound, none holds a secret printed
// where the log is moved aside, and the supervisor's lines stay lines of their own.
func TestPluginLogIsBounded(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, v1(`{"token":{"secret":"hunter2"}}`))
	l := logFor(t, env, e, "")
	l.max = 1000
	for i := range 100 {
		line := fmt.Sprintf("%090d hunter2\n", i)
		fmt.Fprint(l, line[:95])
		fmt.Fprint(l, line[95:])
	}
	fmt.Fprint(l, "no newline")
	l.say("stopping pid %d", 7)
	l.finish()
	l.say("exited %d", 1)
	prev, log := filesOf(t, l)
	for name, text := range map[string]string{"log.1": prev, "log": log} {
		if len(text) == 0 || len(text) > 1000 || strings.Contains(text, "hunt") || strings.Contains(text, "er2") {
			t.Errorf("%s: %d bytes, want 1 to 1000 with no secret: %q", name, len(text), text)
		}
	}
	if all := prev + log; !strings.HasSuffix(all, fmt.Sprintf("%090d •••\nobor: stopping pid 7\nno newline\nobor: exited 1\n", 99)) {
		t.Errorf("the logs end in %q", all[max(0, len(all)-150):])
	}
}

// TestLogTail: the last lines, cleaned, continued from the log that was moved aside; a first line the window cuts is
// left out.
func TestLogTail(t *testing.T) {
	t.Parallel()
	env, e := logEntry(t, "")
	if got, err := LogTail(env, e.Name, 3); err != nil || len(got) != 0 {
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
	write(prev, "one\ntwo\na long")
	write(path, " line\nfour\x07\nunfin")
	if got, err := LogTail(env, e.Name, 4); err != nil || !slices.Equal(got, []string{"two", "a long line", "four", "unfin"}) {
		t.Errorf("LogTail = %q, %v; want two, the line the move split, four and the last", got, err)
	}
	write(path, "cut "+strings.Repeat(strings.Repeat("y", 1023)+"\n", tailWindow/1024))
	got, err := LogTail(env, e.Name, tailWindow)
	if err != nil || len(got) != tailWindow/1024-1 || len(got[0]) != 1023 {
		t.Errorf("LogTail of a log longer than its window: %d lines, %v; want %d without the cut one", len(got), err, tailWindow/1024-1)
	}
}
