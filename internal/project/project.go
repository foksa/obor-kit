// Package project finds the project around a directory (git toplevel, main checkout = root), the session's role and
// agent, the lane agents (from the store's lanes table) and the operations registry.
package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"obor/internal/config"
	"obor/internal/roles"
	"obor/internal/sysproc"
)

// StopFailureLog is the project's StopFailure hook log under StateDir.
const StopFailureLog = "stop-failure.log"

// ErrNotGit: dir is not inside a git repository.
var ErrNotGit = errors.New("not a git repository")

// Fail is a refusal or failure: a command's last line is "FAIL <msg>".
type Fail string

// Error is the FAIL text.
func (f Fail) Error() string { return string(f) }

// Failf is a Fail of a formatted message.
func Failf(format string, a ...any) error { return Fail(fmt.Sprintf(format, a...)) }

// Repo is what one `git rev-parse` says about a directory; paths are absolute and physical.
type Repo struct {
	Top    string // root of the worktree holding the directory
	GitDir string
	Common string
	Root   string // main checkout: dirname of the common dir
}

// Linked reports whether the directory is in a linked worktree (not the main checkout).
func (r *Repo) Linked() bool { return r.GitDir != r.Common }

// Head reads r's HEAD from git's files: its commit sha and the branch it has checked out ("" detached or outside
// refs/heads). An error when the files do not resolve HEAD; a caller may ask git then.
func (r *Repo) Head() (sha, branch string, err error) {
	line, err := readTrimmed(filepath.Join(r.GitDir, "HEAD"))
	if err != nil {
		return "", "", err
	}
	if rest, ok := strings.CutPrefix(line, "ref:"); ok {
		ref := strings.TrimSpace(rest)
		if ref == "" {
			return "", "", errors.New("HEAD names no ref")
		}
		if b, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			branch = b
		}
		sha, err = r.resolveRef(ref)
		return sha, branch, err
	}
	if !isCommitSHA(line) {
		return "", "", fmt.Errorf("HEAD is no commit: %q", line)
	}
	return line, "", nil
}

// refDirs are the git directories a ref may live in: the common dir holds shared refs (branches, tags), a linked
// worktree's git dir its own.
func (r *Repo) refDirs() []string {
	if r.Common == r.GitDir {
		return []string{r.Common}
	}
	return []string{r.Common, r.GitDir}
}

// resolveRef resolves ref to its commit sha from the loose ref and packed-refs files, following symbolic refs.
func (r *Repo) resolveRef(ref string) (string, error) {
	for range 8 {
		next := ""
		for _, dir := range r.refDirs() {
			b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ref)))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			line := strings.TrimSpace(string(b))
			if rest, ok := strings.CutPrefix(line, "ref:"); ok {
				next = strings.TrimSpace(rest)
				if next == "" {
					return "", fmt.Errorf("ref %s names no ref", ref)
				}
				break
			}
			if !isCommitSHA(line) {
				return "", fmt.Errorf("ref %s holds %q", ref, line)
			}
			return line, nil
		}
		if next != "" {
			ref = next
			continue
		}
		for _, dir := range r.refDirs() {
			b, err := os.ReadFile(filepath.Join(dir, "packed-refs"))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			for _, line := range strings.Split(string(b), "\n") {
				if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
					continue
				}
				f := strings.Fields(line)
				if len(f) == 2 && f[1] == ref && isCommitSHA(f[0]) {
					return f[0], nil
				}
			}
		}
		return "", fmt.Errorf("ref %s does not resolve", ref)
	}
	return "", fmt.Errorf("ref %s is a symbolic ref loop", ref)
}

// readTrimmed is the file at path without surrounding whitespace.
func readTrimmed(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// isCommitSHA reports whether s is a full git commit id (SHA-1 or SHA-256).
func isCommitSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// Find reads .git and commondir files where possible, then falls back to one git rev-parse when the marker is unreadable
// or GIT_DIR names a repository. A directory with no .git marker up to the filesystem root and no GIT_DIR in the
// environment is not a repository: Find returns ErrNotGit without running git.
func Find(dir string) (*Repo, error) {
	if r, err := findFromGitFiles(dir); err == nil {
		return r, nil
	} else if errors.Is(err, errNoGitMarker) && os.Getenv("GIT_DIR") == "" {
		return nil, ErrNotGit
	}
	out, err := Git(dir, "rev-parse", "--show-toplevel", "--git-dir", "--git-common-dir")
	if err != nil {
		return nil, ErrNotGit
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 3 {
		return nil, ErrNotGit
	}
	abs := func(p string) string {
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		return Physical(p)
	}
	r := &Repo{Top: Physical(lines[0]), GitDir: abs(lines[1]), Common: abs(lines[2])}
	r.Root = filepath.Dir(r.Common)
	return r, nil
}

// errNoGitMarker: no .git marker in dir or any parent directory.
var errNoGitMarker = errors.New("no .git marker")

func findFromGitFiles(dir string) (*Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, ErrNotGit
	}
	cur := Physical(abs)
	for {
		marker := filepath.Join(cur, ".git")
		fi, statErr := os.Stat(marker)
		if statErr == nil {
			gitDir := marker
			if !fi.IsDir() {
				b, readErr := os.ReadFile(marker)
				line := strings.TrimSpace(string(b))
				if readErr != nil || !strings.HasPrefix(line, "gitdir:") {
					return nil, ErrNotGit
				}
				gitDir = strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
				if !filepath.IsAbs(gitDir) {
					gitDir = filepath.Join(cur, gitDir)
				}
			}
			gitDir = Physical(gitDir)
			common := gitDir
			if b, readErr := os.ReadFile(filepath.Join(gitDir, "commondir")); readErr == nil {
				common = strings.TrimSpace(string(b))
				if common == "" {
					return nil, ErrNotGit
				}
				if !filepath.IsAbs(common) {
					common = filepath.Join(gitDir, common)
				}
				common = Physical(common)
			}
			return &Repo{Top: cur, GitDir: gitDir, Common: common, Root: filepath.Dir(common)}, nil
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return nil, ErrNotGit
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil, errNoGitMarker
		}
		cur = parent
	}
}

// Running is dir's running obor project ("": none): the nearest repository's main checkout, when it holds an obor
// config and no stop marker. A repository nested in an obor project is its own: Find stops at the nearest .git, so the
// outer project's config is never read for it.
func Running(dir string) *Repo {
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return nil
	}
	repo, err := Find(dir)
	if err != nil || Stopped(repo.Root) || !Configured(repo.Root) {
		return nil
	}
	return repo
}

// InProject is whether dir is in a running obor project (Running): outside one a hook stands down.
func InProject(dir string) bool { return Running(dir) != nil }

// Physical is `cd p && pwd -P` (p unchanged when it does not resolve).
func Physical(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// GitOptionalLocksOff is what every git command obor runs carries (GitEnv): git skips the opportunistic index refresh
// a read would do, so the read takes no index.lock; a write's locks are as always.
const GitOptionalLocksOff = "GIT_OPTIONAL_LOCKS=0"

// GitEnv is env with GitOptionalLocksOff set (nil: this process's environment), the environment of every git command
// obor runs. An entry env already has for it is replaced, so a caller's environment never overrides the rule.
func GitEnv(env []string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_OPTIONAL_LOCKS=") {
			out = append(out, kv)
		}
	}
	return append(out, GitOptionalLocksOff)
}

// Git runs git -C dir args… with no ctx (GitCtx): its stdout (also on failure, as $(…) would capture it); a failure's
// error carries git's stderr, the reason a read failed.
func Git(dir string, args ...string) (string, error) {
	return GitCtx(context.Background(), dir, args...)
}

// GitCtx is Git under ctx: git is the leader of its own process group (Group), so a canceled ctx kills it and whatever
// it started, not just the git process.
func GitCtx(ctx context.Context, dir string, args ...string) (string, error) {
	return gitRun(ctx, dir, nil, args...)
}

// GitCtxEnv is GitCtx with env as the command's whole environment (nil: this process's), for a caller that runs git on
// a file of its own: Tree's temporary GIT_INDEX_FILE.
func GitCtxEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	return gitRun(ctx, dir, env, args...)
}

func gitRun(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = GitEnv(env)
	cmd.Stderr = &stderr
	cleanup := Group(cmd)
	defer cleanup()
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return string(out), fmt.Errorf("%w: %s", err, msg)
		}
	}
	return string(out), err
}

// Grace is how long a process group has between TERM and KILL.
const Grace = 2 * time.Second

// Group makes cmd (from exec.CommandContext, not started) the leader of its own process group (sysproc.Group with
// Grace): when its context ends the group gets TERM, then KILL after Grace; Wait gives up on pipes a descendant
// still holds a second later, WaitDelay Grace+1s here. Call the returned cleanup after Wait (Run, Output) returns:
// it KILLs what is left of the group, so a TERM-ignoring child or a descendant of a parent that exited normally
// doesn't outlive the command.
func Group(cmd *exec.Cmd) (cleanup func()) {
	cleanup = sysproc.Group(cmd, Grace)
	cmd.WaitDelay = Grace + time.Second
	return cleanup
}

// StateDir is <root>/.obor/state (not created: readers never write).
func StateDir(root string) string { return filepath.Join(root, ".obor", "state") }

// RecordKind records kind as the terminal kind of the project at root (config.KindFile): the file's one writer.
func RecordKind(root, kind string) error {
	if err := os.MkdirAll(StateDir(root), 0o755); err != nil {
		return err
	}
	return WriteAtomic(config.KindFile(root), []byte(kind+"\n"))
}

// LaneAddMarker is <root>/.obor/state/lanes/<lane>.adding, beside the lane's .setup marker: serve's add of the lane
// (worktree, lanes.links, lanes.setup: setup.EnsureLane) writes it before it starts and removes it only once the add
// succeeded, as does `obor setup lane <LANE>` succeeding (the manual repair). While it is there the lane table calls the
// lane missing whatever its worktree holds (checks.LaneTable.LaneState): an add that failed or a serve that stopped
// mid-add leaves a lane no dispatch takes, and the next serve adds it again.
func LaneAddMarker(root, lane string) string {
	return filepath.Join(StateDir(root), "lanes", lane+".adding")
}

// Env looks up an environment variable (os.LookupEnv's shape): the process environment in the binary, a map in
// tests. Commands read the environment only through it, so tests can run in parallel.
type Env func(key string) (string, bool)

// OSEnv is the process environment.
var OSEnv Env = os.LookupEnv

// Get is the value of key, "" when unset.
func (e Env) Get(key string) string {
	v, _ := e(key)
	return v
}

// Seconds is a whole number of seconds s (def when s is ""); ok false, with def, when s is not one.
func Seconds(s string, def int) (time.Duration, bool) {
	if s == "" {
		return time.Duration(def) * time.Second, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || strings.HasPrefix(s, "+") {
		return time.Duration(def) * time.Second, false
	}
	return time.Duration(n) * time.Second, true
}

// Seconds is Seconds of the variable key.
func (e Env) Seconds(key string, def int) (time.Duration, bool) { return Seconds(e.Get(key), def) }

// StateHome is obor's machine-wide state dir: ${OBOR_STATE_HOME:-$HOME/.obor}.
func StateHome(env Env) string {
	if h := env.Get("OBOR_STATE_HOME"); h != "" {
		return h
	}
	return filepath.Join(env.Get("HOME"), ".obor")
}

// KitRoot is the obor kit this binary belongs to: OBOR_PLUGIN_ROOT (bin/obor, scripts and the hook wrapper export
// it), else the directory above the binary's (<kit>/dist/obor).
func KitRoot(env Env) string {
	if r := env.Get("OBOR_PLUGIN_ROOT"); r != "" {
		return r
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(filepath.Dir(Physical(exe)))
}

// Role is a session's role and lane, and where they came from (env, cwd, env+cwd, none).
type Role struct {
	Role, Lane, Source string
}

// DetectRole is the session's role: OBOR_ROLE / OBOR_LANE from env; a directory in a linked worktree directly under
// lanes.dir (not the merge scratch) → a worker in that lane. The lane cwd wins over the env, except OBOR_ROLE=driver
// there: the owner's drive agent.
func DetectRole(r *Repo, cfg *config.Config, env Env) Role {
	envRole, envLane := env.Get("OBOR_ROLE"), env.Get("OBOR_LANE")
	cwdLane := LaneOf(r, cfg)
	switch {
	case envRole == roles.Driver && cwdLane != "": // the owner's drive agent in its lane
		return Role{roles.Driver, cwdLane, "env+cwd"}
	case envRole != "" && cwdLane != "":
		return Role{"worker", cwdLane, "env+cwd"}
	case envRole != "":
		if role, ok := roles.LookupEnv(envRole); ok {
			return Role{role.Name, envLane, "env"}
		}
		return Role{envRole, envLane, "env"}
	case cwdLane != "":
		return Role{"worker", cwdLane, "cwd"}
	}
	return Role{"none", "", "none"}
}

// LaneOf is the lane whose worktree r is: a linked worktree directly under lanes.dir (compared physically), not the
// merge scratch and not a role worktree (the reviewer's, the deep dive's). "" when none (a lane is any
// other worktree there).
func LaneOf(r *Repo, cfg *config.Config) string {
	if r == nil || cfg == nil || !r.Linked() {
		return ""
	}
	if filepath.Dir(r.Top) != Physical(cfg.LanesDir()) || r.Top == Physical(cfg.ScratchDir()) {
		return ""
	}
	for _, d := range cfg.RoleWorktrees() {
		if r.Top == Physical(d) {
			return ""
		}
	}
	return filepath.Base(r.Top)
}

// SelfAgent is the herdr agent name of a session in role (DetectRole: OBOR_ROLE, its lane's cwd winning): the name
// config.Self derives from the role's slot and the current config. "" when none (no role, the owner). An
// OBOR_AGENT in the environment is never read: a stored copy went stale on every rename.
func SelfAgent(cfg *config.Config, role Role) string {
	if cfg == nil {
		return ""
	}
	return cfg.Self(role.Role, role.Lane)
}

// Self is the session's own agent name: SelfAgent of DetectRole of its repo r (nil: no repo) and env. Every "who am
// I" (hooks, the MCP server, CLI calls to serve) is this one call.
func Self(r *Repo, cfg *config.Config, env Env) string {
	return SelfAgent(cfg, DetectRole(r, cfg, env))
}
