package plugins

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"obor/internal/project"
)

// maxLog is the size a plugin's log is moved aside at: log and log.1 together hold at most twice this.
const maxLog = 5 << 20

// maxHeld is how much of an output line that has not ended is kept back. Of a longer one only an end that can be the
// beginning of a secret is.
const maxHeld = 64 << 10

// pluginLog is a plugin's log: its output and the supervisor's own lines. obor web is its one writer, so its size is
// bounded whatever a plugin writes. A log that cannot be written loses lines and never stops the plugin: Write takes
// everything. The output is written as plain text, line by line, each stored secret as dots.
type pluginLog struct {
	env        project.Env
	path, prev string
	max        int64

	mu   sync.Mutex
	f    *os.File
	size int64
	mid  bool // the file ends inside a line

	entry Entry    // the plugin, as it was started
	run   []string // the secrets it was started with
	mask  *mask    // hides run and what the settings file of revision rev holds; nil: not made yet
	rev   string

	held   []byte // the end of the output that is not written yet
	hidden int    // how many of the next bytes belong to a secret whose beginning is written as dots
	inside bool   // held goes on with a line whose beginning is written
	last   string // the last output line that is not blank
}

// begin tells the log that e starts with the settings values: its output can hold their secrets. The new run has no last
// line yet.
func (l *pluginLog) begin(e Entry, values Values) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entry, l.run, l.mask, l.last = e, secretsIn(values), nil, ""
}

// Write takes a plugin's output. The line that has not ended is kept back: it can stop inside a secret.
func (l *pluginLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = append(l.held, p...)
	if len(l.held) > maxHeld || bytes.IndexByte(p, '\n') >= 0 {
		l.flush()
	}
	return len(p), nil
}

// finish writes what is kept back: the plugin has ended, so nothing follows it.
func (l *pluginLog) finish() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.held) > 0 {
		l.flush()
		shown, _, _ := l.masks().hide(string(l.held), l.hidden, false)
		l.output(shown)
	}
	l.held, l.hidden, l.inside = nil, 0, false
}

// flush writes the lines of held that have ended, and of a line longer than maxHeld what can be written. The caller
// holds mu.
func (l *pluginLog) flush() {
	mask := l.masks()
	end := bytes.LastIndexByte(l.held, '\n') + 1
	var out strings.Builder
	for line := range bytes.Lines(l.held[:end]) {
		shown, _, _ := mask.hide(string(line[:len(line)-1]), l.hidden, false)
		l.note(shown)
		out.WriteString(shown + "\n")
		l.hidden, l.inside = 0, false
	}
	l.append([]byte(out.String()))
	l.held = bytes.Clone(l.held[end:])
	if len(l.held) > maxHeld {
		shown, rest, hidden := mask.hide(string(l.held), l.hidden, true)
		l.output(shown)
		l.held, l.hidden, l.inside = []byte(rest), hidden, true
	}
}

// output writes shown, a part of an output line.
func (l *pluginLog) output(shown string) {
	l.note(shown)
	l.append([]byte(shown))
}

// note keeps shown as the last output line, unless it goes on with one or is blank.
func (l *pluginLog) note(shown string) {
	if s := strings.TrimSpace(shown); s != "" && !l.inside {
		l.last = bounded(s, maxLastLineLen)
	}
}

// masks is the mask for output that has been read: it hides the secrets this run was started with and the ones the
// settings file holds now. A file that cannot be read, or is in another form, can hold any, so all text is hidden then.
func (l *pluginLog) masks() *mask {
	path, err := SettingsPath(l.env, l.entry.Name)
	if err != nil {
		return &mask{all: true}
	}
	raw, rev, err := readValues(path)
	if err != nil {
		return &mask{all: true}
	}
	if l.mask == nil || rev != l.rev {
		l.mask, l.rev = newMask(append(storedSecrets(raw), l.run...)), rev
	}
	return l.mask
}

// say appends one line of the supervisor's own, on a line of its own.
func (l *pluginLog) say(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	line := "obor: " + fmt.Sprintf(format, args...) + "\n"
	if l.mid {
		line = "\n" + line
	}
	l.append([]byte(line))
}

// lastLine is the plugin's last output line that is not blank, as the log holds it.
func (l *pluginLog) lastLine() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// close closes the file; a later write opens it again.
func (l *pluginLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.shut()
}

func (l *pluginLog) shut() {
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
}

// append writes p to the file, which is moved aside first when p would take it over max. The caller holds mu.
func (l *pluginLog) append(p []byte) {
	if len(p) == 0 {
		return
	}
	if l.f == nil && !l.open(0) {
		return
	}
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		l.shut()
		flag := 0
		if os.Rename(l.path, l.prev) != nil {
			flag = os.O_TRUNC // the bound holds even when the old log cannot be kept
		}
		if !l.open(flag) {
			return
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	if n > 0 {
		l.mid = p[n-1] != '\n'
	}
	if err != nil {
		l.shut()
	}
}

// open opens the file for append. It makes no directory, so a removed plugin's is not made again.
func (l *pluginLog) open(flag int) bool {
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|flag, 0o600)
	if err != nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return false
	}
	l.f, l.size, l.mid = f, fi.Size(), false
	return true
}

// bounded is s cut to max characters.
func bounded(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}
