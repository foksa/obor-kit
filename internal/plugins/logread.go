package plugins

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"obor/internal/project"
)

// tailWindow is how much of the end of a log LogTail reads.
const tailWindow = 1 << 20

// maxLineShown is how much of a line LogTail shows.
const maxLineShown = 4096

// LogLines is b, a part of a plugin's log, as the lines obor shows: plain text.
func LogLines(b []byte) []string {
	var lines []string
	for line := range strings.Lines(string(b)) {
		lines = append(lines, plain(line))
	}
	return lines
}

// LogTail is the last n lines of the plugin name's log, each bounded, continued from log.1 when the log is short. None:
// nothing is written yet.
func LogTail(env project.Env, name string, n int) ([]string, error) {
	path, err := LogPath(env, name)
	if err != nil {
		return nil, err
	}
	prev, err := LogPrevPath(env, name)
	if err != nil {
		return nil, err
	}
	// log.1 first: a log moved aside between the two reads is then missing from this answer, not in it twice.
	before, cut, err := readTail(prev)
	if err != nil {
		return nil, err
	}
	b, over, err := readTail(path)
	if err != nil {
		return nil, err
	}
	if over {
		cut = true
	} else {
		b = append(before, b...)
	}
	if cut { // the first line has lost its beginning
		b = b[bytes.IndexByte(b, '\n')+1:]
	}
	lines := LogLines(b)
	lines = lines[max(0, len(lines)-n):]
	for i, line := range lines {
		lines[i] = bounded(line, maxLineShown)
	}
	return lines, nil
}

// readTail is the last tailWindow bytes of the file at path, and whether it holds more. No file is no bytes.
func readTail(path string) (b []byte, cut bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	from := max(0, fi.Size()-tailWindow)
	if b, err = io.ReadAll(io.NewSectionReader(f, from, tailWindow)); err != nil {
		return nil, false, fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	return b, from > 0, nil
}
