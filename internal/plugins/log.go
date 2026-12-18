package plugins

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode/utf8"
)

// maxLog is the size a plugin's log is moved aside at: log and log.1 together hold at most twice this.
const maxLog = 5 << 20

// maxLineKept is how much of an output line is kept for the last output line.
const maxLineKept = 4096

// pluginLog is a plugin's log: its output and the supervisor's own lines. obor web is its one writer, so its size is
// bounded whatever a plugin writes. A log that cannot be written loses lines and never stops the plugin: Write takes
// everything.
type pluginLog struct {
	path, prev string
	max        int64

	mu   sync.Mutex
	f    *os.File
	size int64
	mid  bool   // the file ends inside a line
	cur  []byte // the output line being written, its first maxLineKept bytes
	last string // the last output line that is not blank
}

// Write appends a plugin's output.
func (l *pluginLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.append(p)
	for rest := p; len(rest) > 0; {
		line, after, ended := bytes.Cut(rest, []byte("\n"))
		if room := maxLineKept - len(l.cur); room > 0 {
			l.cur = append(l.cur, line[:min(room, len(line))]...)
		}
		if ended {
			if s := outputLine(l.cur); s != "" {
				l.last = s
			}
			l.cur = l.cur[:0]
		}
		rest = after
	}
	return len(p), nil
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

// lastLine is the plugin's last output line that is not blank. An unfinished line counts once the plugin has ended:
// before that it can stop inside a secret, which withoutSecrets would not know.
func (l *pluginLog) lastLine(ended bool) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ended {
		if s := outputLine(l.cur); s != "" {
			l.last = s
		}
		l.cur = l.cur[:0]
	}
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

// outputLine is b as a last output line: valid text, cleaned and trimmed.
func outputLine(b []byte) string {
	return strings.TrimSpace(Clean(strings.ToValidUTF8(string(b), "")))
}

// bounded is s cut to max characters.
func bounded(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

// withoutSecrets is line with every secret of values replaced by dots, each line of a secret by itself.
func withoutSecrets(line string, values Values) string {
	for _, v := range values {
		s, ok := v.(Secret)
		if !ok {
			continue
		}
		for part := range strings.Lines(s.Reveal()) {
			if part = strings.TrimSpace(Clean(part)); part != "" {
				line = strings.ReplaceAll(line, part, "•••")
			}
		}
	}
	return line
}
