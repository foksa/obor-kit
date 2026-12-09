package project

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"obor/internal/agents"
	"obor/internal/store"
)

// TranscriptOf is the transcript file of an agent session id: the one the project at root recorded for it (serve's
// session facts; root "": none read), else as the project's kinds keep them (agents.Kind.Transcript, in Kinds.Names
// order: $CLAUDE_CONFIG_DIR (~/.claude)/projects/*/<sid>.jsonl, $CODEX_HOME
// (~/.codex)/sessions/*/*/*/rollout-*-<sid>.jsonl); "" when none, when the project at root deleted that session
// (serve's session delete: a file its kind could not remove is not read either), or when sid is no uuid-like word (it
// is matched inside a file name).
func TranscriptOf(root, sid string, env Env, kinds agents.Kinds) string {
	if len(sid) < 8 || !sidRe.MatchString(sid) {
		return ""
	}
	if root != "" && store.SessionDeletedAt(root, sid) {
		return ""
	}
	if root != "" {
		if path := store.TranscriptAt(root, sid); path != "" {
			if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
				return path
			}
		}
	}
	for _, name := range kinds.Names() {
		k, _ := kinds.Lookup(name)
		if !k.Caps().Transcript {
			continue
		}
		matches, _ := filepath.Glob(k.Transcript(env.Get, sid))
		for _, m := range matches {
			if fi, err := os.Stat(m); err == nil && fi.Mode().IsRegular() {
				return m
			}
		}
	}
	return ""
}

var sidRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// ContextOf is the context size of a session of kind kind (the kind its session is recorded as) from its transcript
// file, as that kind alone reads it: the file's last 400 lines (TailLines) given to its agents.Kind.Context. A plugin
// kind's read is one process bounded by the context timeout (internal/agents/plugin: Timeouts["context"]), short
// enough for a hook; serve reads it outside its lock (internal/app: pastRead). ok false: no kind or an unknown one, a kind that keeps no transcript, no
// file, no tail, or the kind reads none in it.
func ContextOf(kinds agents.Kinds, kind, file string) (agents.Context, bool) {
	k, ok := kinds.Lookup(kind)
	if kind == "" || !ok || !k.Caps().Transcript || file == "" {
		return agents.Context{}, false
	}
	lines, err := TailLines(file, 400)
	if err != nil || len(lines) == 0 {
		return agents.Context{}, false
	}
	return k.Context([]byte(strings.Join(lines, "\n") + "\n"))
}

// tailBudget bounds how far back TailLines reads: a hook reading a transcript must stay fast whatever its size.
const tailBudget = 8 << 20

// TailLines is the file's last n lines, read from the end, at most tailBudget bytes back. Stopped by the budget, it
// returns the complete lines found so far: the line the budget cut is dropped, never returned partial.
func TailLines(file string, n int) ([]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, err
	}
	const chunk = 64 << 10
	var chunks [][]byte // the newest first
	pos, newlines, trail := size, 0, 0
	for pos > 0 && newlines-trail < n && size-pos < tailBudget {
		step := min(chunk, pos, tailBudget-(size-pos))
		pos -= step
		b := make([]byte, step)
		if _, err := f.ReadAt(b, pos); err != nil && err != io.EOF {
			return nil, err
		}
		if pos+step == size && b[step-1] == '\n' {
			trail = 1
		}
		newlines += bytes.Count(b, []byte{'\n'})
		chunks = append(chunks, b)
	}
	if size == 0 {
		return nil, nil
	}
	slices.Reverse(chunks)
	lines := strings.Split(strings.TrimSuffix(string(bytes.Join(chunks, nil)), "\n"), "\n")
	if pos > 0 {
		lines = lines[1:] // cut by the budget or past the n lines asked for
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// NewestChange is the later of dir's tip commit time and the newest mtime of its tracked and untracked (not ignored)
// files, in epoch seconds.
func NewestChange(dir string) int64 {
	var newest int64
	if out, err := Git(dir, "log", "-1", "--format=%ct"); err == nil {
		newest, _ = strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	}
	out, _ := Git(dir, "ls-files", "-z", "-co", "--exclude-standard")
	for _, f := range strings.Split(out, "\x00") {
		if fi, err := os.Lstat(filepath.Join(dir, f)); f != "" && err == nil && fi.ModTime().Unix() > newest {
			newest = fi.ModTime().Unix()
		}
	}
	return newest
}

// WriteAtomic writes data to a temp file next to path (mode 0644), then renames it over path: a reader sees the old
// file or the new one, never a part.
func WriteAtomic(path string, data []byte) error { return writeAtomic(path, data, 0o644) }

// WritePrivate is WriteAtomic with mode 0600, its directory made first: a state file only its owner reads.
func WritePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeAtomic(path, data, 0o600)
}

// writeAtomic is every atomic write's one path: data written to a temp file next to path with mode perm, then renamed
// over path.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".obor-tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(perm)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// LookPath finds name in the directories of the PATH value path (an Env's PATH, not the process's), as exec.LookPath
// does: dirs in order, an empty component is the cwd, and only a regular file with an execute bit matches (a directory
// named like it, or a file without one, is passed over). The one PATH search setup and launch share.
func LookPath(path, name string) (string, error) {
	for _, dir := range filepath.SplitList(path) {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// InstallHost is the machine a kind's CLI is installed on, as the install checks read it (agents.InstallHost):
// the CLI on env's PATH (project.LookPath), its symlinks followed, and com.apple.quarantine read with macOS's xattr.
// The check itself runs nothing of the CLI.
func InstallHost(env Env) agents.InstallHost {
	if env == nil {
		env = OSEnv
	}
	path, _ := env("PATH")
	return agents.InstallHost{
		GOOS:     runtime.GOOS,
		LookPath: func(name string) (string, error) { return LookPath(path, name) },
		Resolve:  filepath.EvalSymlinks,
		Quarantine: func(p string) (uint32, bool) {
			if _, err := os.Stat(p); err != nil {
				return 0, false
			}
			out, err := exec.Command("xattr", "-p", "com.apple.quarantine", p).Output()
			if err != nil {
				return 0, false
			}
			return QuarantineFlags(string(out))
		},
	}
}

// QuarantineFlags is xattr's value of com.apple.quarantine as its flags: the hex number before its first (';').
func QuarantineFlags(out string) (flags uint32, ok bool) {
	head, _, _ := strings.Cut(strings.TrimSpace(out), ";")
	n, err := strconv.ParseUint(head, 16, 32)
	return uint32(n), err == nil
}

// IsDir: p resolves to a directory.
func IsDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// FirstLine is s up to its first newline.
func FirstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// SafeName is name as a file name part: every rune but A-Za-z0-9._- becomes _; "" → unknown.
func SafeName(name string) string {
	if name == "" {
		return "unknown"
	}
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '.' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, name)
}

// StateWriter writes a start's file (agents.Start.WriteState) as name in root's state dir, atomically, and returns its
// path.
func StateWriter(root string) func(name string, data []byte) (string, error) {
	return func(name string, data []byte) (string, error) {
		path := filepath.Join(StateDir(root), name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		return path, WriteAtomic(path, data)
	}
}
