package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"obor/internal/project"
)

// A plugin can print its own token, and agents may read a log, so no line of one is shown as it was written: LogLines
// is the one way to it, for `obor plugin logs` and the Settings page.

// tailWindow is how much of the end of a log and of log.1 is read.
const tailWindow = 1 << 20

// LogLines turns the bytes of the listed plugin Entry's log into the lines obor shows: plain text, every stored secret
// replaced by dots.
type LogLines struct {
	Env   project.Env
	Entry Entry
	rest  []byte // the line that has not ended
	skip  bool   // the next bytes go on with a line whose beginning is not known: it can begin inside a secret
}

// Open opens the log at its start, for Add to be given what it holds, nil when there is none. The log is moved aside at
// its size, not at a line's end, so its first bytes can go on with a line that log.1 begins: Open has that beginning.
func (l *LogLines) Open() (*os.File, error) {
	f, before, cut, err := openLog(l.Env, l.Entry.Name)
	if err != nil || f == nil {
		return nil, err
	}
	end := bytes.LastIndexByte(before, '\n')
	l.rest, l.skip = slices.Clone(before[end+1:]), cut && end < 0
	if l.skip {
		l.rest = nil
	}
	return f, nil
}

// Add is the lines that end in p, the log's next bytes. The line that has not ended is kept for the next call: it can
// stop inside a secret. The stored secrets are read after p was, so one set meanwhile is not missed; when they cannot be
// read there are no lines.
func (l *LogLines) Add(p []byte) ([]string, error) {
	if l.skip {
		end := bytes.IndexByte(p, '\n')
		if end < 0 {
			return nil, nil
		}
		p, l.skip = p[end+1:], false
	}
	l.rest = append(l.rest, p...)
	end := bytes.LastIndexByte(l.rest, '\n')
	if end < 0 {
		if len(l.rest) > maxLog { // too long to keep
			l.rest, l.skip = nil, true
		}
		return nil, nil
	}
	secrets, err := storedSecrets(l.Env, l.Entry)
	if err != nil {
		return nil, fmt.Errorf("%w: its log is not shown, a secret could be in it", err)
	}
	mask := newMask(secrets)
	lines := strings.Split(string(l.rest[:end]), "\n")
	for i, line := range lines {
		lines[i] = mask.Replace(plain(line))
	}
	l.rest = slices.Clone(l.rest[end+1:])
	return lines, nil
}

// LogTail is the last n lines of the listed plugin e's log as LogLines shows them, each bounded. None: nothing is
// written yet.
func LogTail(env project.Env, e Entry, n int) ([]string, error) {
	f, b, cut, err := openLog(env, e.Name)
	if err != nil {
		return nil, err
	}
	if f != nil {
		defer f.Close()
		last, over, err := tailOf(f, tailWindow)
		if err != nil {
			return nil, err
		}
		if over {
			b, cut = nil, true
		}
		b = append(b, last...)
	}
	lines, err := (&LogLines{Env: env, Entry: e, skip: cut}).Add(b)
	if err != nil {
		return nil, err
	}
	lines = lines[max(0, len(lines)-n):]
	for i, line := range lines {
		lines[i] = bounded(line, maxLineKept)
	}
	return lines, nil
}

// ShownLine is line, one of the listed plugin e's output that its state file holds, as LogLines shows it.
func ShownLine(env project.Env, e Entry, line string) (string, error) {
	if line == "" {
		return "", nil
	}
	secrets, err := storedSecrets(env, e)
	if err != nil {
		return "", err
	}
	return newMask(secrets).Replace(plain(line)), nil
}

// openLog opens the log of the plugin name (nil: there is none) and reads the end of log.1 that it goes on from, with
// whether log.1 holds more. A log moved aside between the two reads would be taken for its own beginning, so they are read
// again then.
func openLog(env project.Env, name string) (f *os.File, before []byte, cut bool, err error) {
	path, err := LogPath(env, name)
	if err != nil {
		return nil, nil, false, err
	}
	prev, err := LogPrevPath(env, name)
	if err != nil {
		return nil, nil, false, err
	}
	for {
		f, err = os.Open(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, false, fmt.Errorf("obor: cannot read %s: %v", path, err)
		}
		if err != nil {
			f = nil
		}
		if before, cut, err = readTail(prev, tailWindow); err != nil {
			if f != nil {
				_ = f.Close()
			}
			return nil, nil, false, err
		}
		if f == nil {
			return nil, before, cut, nil
		}
		opened, err := f.Stat()
		if err == nil {
			if now, err := os.Stat(path); err == nil && os.SameFile(opened, now) {
				return f, before, cut, nil
			}
		}
		_ = f.Close()
	}
}

// readTail is the last max bytes of the file at path, and whether it holds more. No file is no bytes.
func readTail(path string, max int64) (b []byte, cut bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	defer f.Close()
	return tailOf(f, max)
}

// tailOf is the last max bytes of f, and whether it holds more.
func tailOf(f *os.File, max int64) (b []byte, cut bool, err error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("obor: cannot read %s: %v", f.Name(), err)
	}
	from := fi.Size() - max
	if from < 0 {
		from = 0
	}
	if b, err = io.ReadAll(io.NewSectionReader(f, from, max)); err != nil {
		return nil, false, fmt.Errorf("obor: cannot read %s: %v", f.Name(), err)
	}
	return b, from > 0, nil
}

// storedSecrets is every value on disk that e's log must not show: the secrets of its settings file and of the effective
// copy its process was started with, which can still hold a value the owner has replaced since. A key that the manifest
// does not declare can have been a secret in another version of it, so its text counts, and without a manifest every
// text does.
func storedSecrets(env project.Env, e Entry) ([]string, error) {
	m, _, err := EntryManifest(env, e, "")
	if err != nil {
		m = Manifest{}
	}
	decl := settingsByKey(m)
	owner, err := SettingsPath(env, e.Name)
	if err != nil {
		return nil, err
	}
	effective, err := EffectiveSettingsPath(env, e.Name)
	if err != nil {
		return nil, err
	}
	var secrets []string
	for _, path := range []string{owner, effective} {
		raw, _, err := readRaw(path)
		if err != nil {
			return nil, err
		}
		for key, value := range raw {
			s, declared := decl[key]
			if declared && s.Type != TypeSecret {
				continue
			}
			var text string
			if json.Unmarshal(value, &text) == nil {
				secrets = append(secrets, text)
			} else if declared { // written by hand as another type
				secrets = append(secrets, string(value))
			}
		}
	}
	return secrets, nil
}

// maskOf is the mask of the secrets in values.
func maskOf(values Values) *strings.Replacer {
	var secrets []string
	for _, v := range values {
		if s, ok := v.(Secret); ok {
			secrets = append(secrets, s.Reveal())
		}
	}
	return newMask(secrets)
}

// newMask replaces each of secrets with dots in a line that plain made: each line of a secret by itself, as it is and as
// a URL or a quoted string holds it.
func newMask(secrets []string) *strings.Replacer {
	var forms []string
	for _, secret := range secrets {
		for line := range strings.Lines(secret) {
			if part := strings.TrimSpace(plain(line)); part != "" {
				quoted := strconv.Quote(part)
				forms = append(forms, part, url.QueryEscape(part), url.PathEscape(part), quoted[1:len(quoted)-1])
			}
		}
	}
	// The replacer takes the first form that fits at a place, so the longest comes first: a secret that begins with
	// another one is replaced whole.
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, 2*len(forms))
	for _, form := range forms {
		pairs = append(pairs, form, "•••")
	}
	return strings.NewReplacer(pairs...)
}

// plain is a line of a plugin's output as text to show: valid, its tabs as spaces, and cleaned.
func plain(s string) string {
	return Clean(strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\t", "  "))
}
