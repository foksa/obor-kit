package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"obor/internal/plugins"
	"obor/internal/project"
)

// pluginSource is where `add` gets a plugin: a linked directory in place, or a git repository cloned and pinned.
type pluginSource struct {
	git    bool
	record string // what the list records as source
	clone  string // what git clone fetches
}

var schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
var shorthandRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var scpRe = regexp.MustCompile(`^[^/@:\s]+@[^/:\s]+:.+$`)

// classifyPluginSource tells a linked directory from a git source and refuses other protocols. The source's form
// decides: any path is a linked directory, also when it is a git repository; a URL (https, ssh, file://) or
// owner/repo is a git source. An https URL with credentials in it is refused, and owner/repo is refused when a
// path of that name exists.
func classifyPluginSource(source string, env project.Env) (pluginSource, error) {
	return classifyPluginSourceIn(source, env, true)
}

// classifyRecordedPluginSource classifies a source the plugin list recorded: a shorthand stays a git source whatever
// path of that name the current directory holds.
func classifyRecordedPluginSource(source string, env project.Env) (pluginSource, error) {
	return classifyPluginSourceIn(source, env, false)
}

func classifyPluginSourceIn(source string, env project.Env, checkShorthandPath bool) (pluginSource, error) {
	if source == "" {
		return pluginSource{}, errors.New("obor: a source is required")
	}
	for _, r := range source {
		if r == 0 || unicode.IsControl(r) {
			return pluginSource{}, errors.New("obor: source contains a control character")
		}
	}
	s := source
	if s == "~" || strings.HasPrefix(s, "~/") {
		home := env.Get("HOME")
		if home == "" || !filepath.IsAbs(home) {
			return pluginSource{}, errors.New("obor: HOME is unset; cannot expand ~ in the source")
		}
		s = filepath.Join(home, strings.TrimPrefix(s, "~"))
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "https://"):
		if sourceHasUserInfo(s[len("https://"):]) {
			return pluginSource{}, errors.New("obor: an https source with credentials in the URL is refused: the source is stored and shown; use ssh:// for a private repository (git's credential helpers are not read)")
		}
		return pluginSource{git: true, record: s, clone: s}, nil
	case strings.HasPrefix(lower, "ssh://"):
		return pluginSource{git: true, record: s, clone: s}, nil
	case strings.HasPrefix(lower, "file://"):
		return pluginSource{git: true, record: s, clone: s}, nil
	case scpRe.MatchString(s):
		return pluginSource{git: true, record: s, clone: s}, nil
	case strings.HasPrefix(s, "ext::") || strings.Contains(s, "::"):
		return pluginSource{}, fmt.Errorf("obor: unsupported protocol in %q: use https, ssh or a local path", plugins.Clean(source))
	case schemeRe.MatchString(s):
		return pluginSource{}, fmt.Errorf("obor: unsupported protocol in %q: use https, ssh or a local path", plugins.Clean(source))
	}
	shorthand := shorthandRe.MatchString(s) && !strings.HasPrefix(s, ".") && !strings.HasPrefix(s, "~") && !strings.HasPrefix(s, "/") && strings.Count(s, "/") == 1
	if shorthand && !checkShorthandPath {
		return pluginSource{git: true, record: s, clone: "https://github.com/" + s}, nil
	}
	abs, err := filepath.Abs(s)
	if err != nil {
		return pluginSource{}, fmt.Errorf("obor: source %q: %v", plugins.Clean(source), err)
	}
	if shorthand {
		if _, statErr := os.Stat(abs); statErr == nil {
			return pluginSource{}, fmt.Errorf("obor: source %q is ambiguous: that path exists; use ./%s for the linked directory or https://github.com/%s for the repository", plugins.Clean(s), s, s)
		}
		return pluginSource{git: true, record: s, clone: "https://github.com/" + s}, nil
	}
	_, statErr := os.Stat(abs)
	if statErr == nil {
		return pluginSource{record: abs}, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return pluginSource{}, fmt.Errorf("obor: source %q: %v", plugins.Clean(source), statErr)
	}
	return pluginSource{}, fmt.Errorf("obor: source %q: no such directory or repository", plugins.Clean(source))
}

// sourceHasUserInfo reports whether an https URL's authority carries credentials (user:token@ or token@host).
func sourceHasUserInfo(rest string) bool {
	authority, _, _ := strings.Cut(rest, "/")
	if i := strings.IndexAny(authority, "?#"); i >= 0 {
		authority = authority[:i]
	}
	return strings.Contains(authority, "@")
}

// validRefArg accepts a tag, branch or commit name suitable to hand to git as one argument.
func validRefArg(ref string) bool {
	if ref == "" || len(ref) > 256 || strings.HasPrefix(ref, "-") || strings.HasPrefix(ref, ".") ||
		strings.HasSuffix(ref, ".") || strings.HasSuffix(ref, ".lock") || ref == "@" ||
		strings.Contains(ref, "..") || strings.Contains(ref, "@{") {
		return false
	}
	for _, r := range ref {
		if r <= 0x20 || r == 0x7f || unicode.IsControl(r) {
			return false
		}
		switch r {
		case '~', '^', ':', '?', '*', '[', '\\':
			return false
		}
	}
	return true
}

// pluginGitConfigArgs are what every git command of a plugin source carries: no hooks, no submodule recursion, no
// protocol but https, ssh and file, and no fsmonitor.
func pluginGitConfigArgs() []string {
	return []string{
		"-c", "core.hooksPath=/dev/null",
		"-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always",
		"-c", "protocol.ssh.allow=always",
		"-c", "protocol.file.allow=always",
		"-c", "submodule.recurse=false",
		"-c", "core.fsmonitor=false",
		"-c", "core.symlinks=false",
		"-c", "uploadpack.packObjectsHook=",
		"-c", "advice.detachedHead=false",
	}
}

// pluginGitEnv is the environment of a plugin source's git: the process environment stripped of every GIT_*
// variable, with no system or global config, no prompts and an empty template directory.
func pluginGitEnv(tmplDir string) []string {
	keep := map[string]bool{
		"PATH": true, "HOME": true, "TMPDIR": true, "TMP": true, "TEMP": true, "USER": true, "LOGNAME": true,
		"LANG": true, "SSH_AUTH_SOCK": true, "SSH_AGENT_PID": true, "SSL_CERT_FILE": true, "SSL_CERT_DIR": true,
		"HTTP_PROXY": true, "HTTPS_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true,
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") {
			continue
		}
		if keep[k] || strings.HasPrefix(k, "LC_") {
			out = append(out, kv)
		}
	}
	return append(out,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_ALLOW_PROTOCOL=https:ssh:file",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_LFS_SKIP_SMUDGE=1",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TEMPLATE_DIR="+tmplDir,
	)
}

func pluginGit(io *pluginIO, dir, tmplDir string, args ...string) (string, error) {
	return pluginGitCtx(io.ctx, dir, pluginGitEnv(tmplDir), args...)
}

// pluginGitCtx is one git command under the settings of a plugin source, with env as its environment.
func pluginGitCtx(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return project.GitCtxEnv(ctx, dir, env, append(pluginGitConfigArgs(), args...)...)
}

// checkoutGit is one git read of the plugin checkout at dir. Its own .git can have changed too, so nothing in it may fetch
// a missing object (which runs the remote's commands) or stand in for another one; args name a plumbing command, which
// runs no program that the checkout's config names.
func checkoutGit(ctx context.Context, dir string, args ...string) (string, error) {
	env := append(pluginGitEnv(""), "GIT_ALLOW_PROTOCOL=none", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1")
	return pluginGitCtx(ctx, dir, env, append([]string{"--git-dir=" + filepath.Join(dir, ".git")}, args...)...)
}

// checkoutChanges counts the files of the checkout at dir that are not as commit has them (plugins.CompareCheckout).
func checkoutChanges(ctx context.Context, dir, commit string) (int, error) {
	out, err := checkoutGit(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return 0, err
	}
	tree, err := parseTree(out)
	if err != nil {
		return 0, err
	}
	return plugins.CompareCheckout(ctx, dir, tree)
}

// updateChanges counts the files of the installed checkout at dir that are not as oldCommit has them. When the
// fetched commit is oldCommit, the entries fetched once for this update stand for the old checkout's ls-tree; the
// checkout itself must still have its .git, as before.
func updateChanges(ctx context.Context, dir, oldCommit string, f fetchedPlugin) (int, error) {
	if f.commit != oldCommit {
		return checkoutChanges(ctx, dir, oldCommit)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return 0, err
	}
	return plugins.CompareCheckout(ctx, dir, f.tree)
}

// commitDates is the date of a checkout's commit (zero: it cannot be read). A commit does not change, so each is read
// once.
func commitDates() func(ctx context.Context, dir, commit string) time.Time {
	var known sync.Map
	return func(ctx context.Context, dir, commit string) time.Time {
		if at, ok := known.Load(commit); ok {
			return at.(time.Time)
		}
		out, err := checkoutGit(ctx, dir, "cat-file", "commit", commit)
		if err != nil {
			return time.Time{}
		}
		at := commitDate(out)
		if !at.IsZero() {
			known.Store(commit, at)
		}
		return at
	}
}

// commitDate is the committer's time, in their zone, of a commit as git cat-file prints it (zero: none).
func commitDate(commit string) time.Time {
	header, _, _ := strings.Cut(commit, "\n\n")
	for line := range strings.Lines(header) {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "committer" {
			continue
		}
		sec, err := strconv.ParseInt(fields[len(fields)-2], 10, 64)
		zone, zerr := time.Parse("-0700", fields[len(fields)-1])
		if err != nil || zerr != nil {
			return time.Time{}
		}
		return time.Unix(sec, 0).In(zone.Location())
	}
	return time.Time{}
}

// parseTree reads the output of git ls-tree -z.
func parseTree(out string) ([]plugins.TreeEntry, error) {
	var tree []plugins.TreeEntry
	for _, rec := range strings.Split(out, "\x00") {
		if rec == "" {
			continue
		}
		meta, path, ok := strings.Cut(rec, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) < 3 {
			return nil, fmt.Errorf("git ls-tree answered %q", plugins.Clean(rec))
		}
		tree = append(tree, plugins.TreeEntry{Mode: fields[0], Object: fields[2], Path: path})
	}
	return tree, nil
}

// fetchedPlugin is a plugin's commit checked out in a staging directory under the state home.
type fetchedPlugin struct {
	workspace string // the staging directory
	repo      string // the checkout in it
	tmplDir   string // the empty template directory
	root      string // the plugin's root in the checkout
	commit    string
	tree      []plugins.TreeEntry // the commit's entries, read once for the tree check and the screen
}

// fetchPlugin fetches ref of info into a fresh staging directory and checks it out; path is the plugin's root in it.
// done removes the staging directory, and a signal that ends the command does too; it is never nil.
func fetchPlugin(io *pluginIO, verb string, info pluginSource, ref, path string) (f fetchedPlugin, done func(), err error) {
	done = func() {}
	home := project.StateHome(io.env)
	if !filepath.IsAbs(home) {
		return f, done, fmt.Errorf("obor plugin %s: plugins path: HOME is unset and OBOR_STATE_HOME does not give an absolute path (%q)", verb, home)
	}
	homeExisted := false
	if fi, err := os.Stat(home); err == nil && fi.IsDir() {
		homeExisted = true
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return f, done, fmt.Errorf("obor plugin %s: cannot prepare %s: %v", verb, home, err)
	}
	if f.workspace, err = os.MkdirTemp(home, ".plugin-"+verb+"-*"); err != nil {
		return f, done, fmt.Errorf("obor plugin %s: cannot stage the checkout: %v", verb, err)
	}
	cleanup := sync.OnceFunc(func() {
		_ = os.RemoveAll(f.workspace)
		if !homeExisted {
			_ = os.Remove(home) // only when empty
		}
	})
	unregister := io.registerCleanup(cleanup)
	done = func() { cleanup(); unregister() }
	if f.repo, f.tmplDir, err = gitCloneSource(io, info, f.workspace); err != nil {
		return f, done, err
	}
	if f.commit, f.tree, err = gitResolveAndCheckout(io, f.repo, f.tmplDir, ref, path); err != nil {
		return f, done, err
	}
	f.root, err = resolveCheckoutPluginRoot(f.repo, path)
	return f, done, err
}

// rawAttributes makes a checkout write each file's bytes as the commit holds them, whatever its .gitattributes say: no
// filter, line ending, encoding or keyword. $GIT_DIR/info/attributes comes before every other attributes file.
const rawAttributes = "* -text -ident !eol !filter !working-tree-encoding\n"

// gitCloneSource clones info into workspace with nothing checked out yet, returning the repository, the empty template
// directory and any error.
func gitCloneSource(io *pluginIO, info pluginSource, workspace string) (repo, tmplDir string, err error) {
	tmplDir = filepath.Join(workspace, "templates")
	if err := os.Mkdir(tmplDir, 0o700); err != nil {
		return "", "", fmt.Errorf("obor: cannot prepare the staging directory: %v", err)
	}
	repo = filepath.Join(workspace, "repo")
	args := []string{"clone", "--no-checkout", "--no-recurse-submodules", "--", info.clone, repo}
	if _, err := pluginGit(io, workspace, tmplDir, args...); err != nil {
		return "", "", fmt.Errorf("obor: cannot fetch %s: %s", plugins.Clean(info.record), plugins.Clean(err.Error()))
	}
	attributes := filepath.Join(repo, ".git", "info", "attributes")
	if err := os.MkdirAll(filepath.Dir(attributes), 0o700); err != nil {
		return "", "", fmt.Errorf("obor: cannot prepare the checkout: %v", err)
	}
	if err := os.WriteFile(attributes, []byte(rawAttributes), 0o600); err != nil {
		return "", "", fmt.Errorf("obor: cannot prepare the checkout: %v", err)
	}
	return repo, tmplDir, nil
}

// gitResolveAndCheckout resolves ref (the remote's default HEAD when empty) to a full commit, refuses a symlink
// or submodule under the plugin root from the commit's tree, checks it out detached with core.symlinks=false and
// returns the full commit and its tree entries.
func gitResolveAndCheckout(io *pluginIO, repo, tmplDir, ref, rootPath string) (string, []plugins.TreeEntry, error) {
	var candidates []string
	if ref == "" {
		candidates = []string{"HEAD^{commit}"}
	} else {
		candidates = []string{ref + "^{commit}", "refs/tags/" + ref + "^{commit}", "origin/" + ref + "^{commit}", "refs/remotes/origin/" + ref + "^{commit}"}
	}
	var commit string
	for _, c := range candidates {
		out, err := pluginGit(io, repo, tmplDir, "rev-parse", "--verify", "--quiet", c)
		if err == nil {
			if s := strings.TrimSpace(out); fullCommit(s) {
				commit = s
				break
			}
		}
	}
	if commit == "" && ref != "" {
		if _, err := pluginGit(io, repo, tmplDir, "fetch", "--no-tags", "origin", ref); err == nil {
			if out, err := pluginGit(io, repo, tmplDir, "rev-parse", "--verify", "--quiet", "FETCH_HEAD^{commit}"); err == nil {
				if s := strings.TrimSpace(out); fullCommit(s) {
					commit = s
				}
			}
		}
	}
	if commit == "" {
		if ref == "" {
			return "", nil, errors.New("obor: the repository has no commit at its default branch")
		}
		return "", nil, fmt.Errorf("obor: cannot resolve ref %q in the repository", plugins.Clean(ref))
	}
	tree, err := readCommitTree(io, repo, tmplDir, commit)
	if err != nil {
		return "", nil, err
	}
	if err := checkCommitTree(tree, rootPath); err != nil {
		return "", nil, err
	}
	if _, err := pluginGit(io, repo, tmplDir, "checkout", "--detach", "--quiet", commit); err != nil {
		return "", nil, fmt.Errorf("obor: cannot check out %s: %s", shortCommit(commit), plugins.Clean(err.Error()))
	}
	head, err := pluginGit(io, repo, tmplDir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) != commit {
		return "", nil, fmt.Errorf("obor: the checkout is not commit %s", commit)
	}
	return commit, tree, nil
}

func fullCommit(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// resolveCheckoutPluginRoot resolves --path inside the checkout to a directory and refuses a path that leaves it.
// Symlinks and submodules under the plugin root (or on the way to it) were already refused from the commit tree.
func resolveCheckoutPluginRoot(repo, sub string) (string, error) {
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return "", fmt.Errorf("obor: cannot resolve the checkout: %v", err)
	}
	candidate := root
	if sub != "" {
		if !plugins.ValidSubpath(sub) {
			return "", fmt.Errorf("obor: --path %q must be a relative path inside the checkout", plugins.Clean(sub))
		}
		candidate = filepath.Join(root, filepath.FromSlash(sub))
	}
	if !pathWithin(root, candidate) {
		return "", fmt.Errorf("obor: --path %q leaves the checkout", plugins.Clean(sub))
	}
	fi, err := os.Stat(candidate)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("obor: --path %q is not a directory", plugins.Clean(sub))
	}
	return candidate, nil
}

// readCommitTree reads a commit's tree entries, including its subtrees, with one git ls-tree.
func readCommitTree(io *pluginIO, repo, tmplDir, commit string) ([]plugins.TreeEntry, error) {
	out, err := pluginGit(io, repo, tmplDir, "ls-tree", "-r", "-t", "-z", "--full-tree", commit)
	if err != nil {
		return nil, fmt.Errorf("obor: cannot read the commit's tree: %s", plugins.Clean(err.Error()))
	}
	entries, err := parseTree(out)
	if err != nil {
		return nil, fmt.Errorf("obor: cannot read the commit's tree: %v", err)
	}
	return entries, nil
}

// checkCommitTree refuses a symlink (mode 120000) or submodule (mode 160000) under rootPath, or on the way to
// it, then requires rootPath (when non-empty) to be a tree entry (mode 040000) in the commit, before anything
// is checked out. A symlink elsewhere in the repository is allowed.
func checkCommitTree(entries []plugins.TreeEntry, rootPath string) error {
	for _, e := range entries {
		if e.Mode != plugins.ModeSymlink && e.Mode != plugins.ModeModule {
			continue
		}
		if !treeEntryUnderRoot(e.Path, rootPath) {
			continue
		}
		if e.Mode == plugins.ModeSymlink {
			return fmt.Errorf("obor: the commit has a symlink %q: a git plugin holds no symlinks", plugins.Clean(e.Path))
		}
		return fmt.Errorf("obor: the commit has a submodule %q: a git plugin holds no symlinks or submodules", plugins.Clean(e.Path))
	}
	if rootPath != "" {
		for _, e := range entries {
			if e.Path == rootPath && e.Mode == plugins.ModeTree {
				return nil
			}
		}
		return fmt.Errorf("obor: --path %q is not a directory in the commit", plugins.Clean(rootPath))
	}
	return nil
}

// treeEntryUnderRoot reports whether a commit tree entry is at/under the plugin root or on the way to it.
func treeEntryUnderRoot(entry, root string) bool {
	if root == "" {
		return true
	}
	return entry == root || strings.HasPrefix(entry, root+"/") || strings.HasPrefix(root, entry+"/")
}

func pathWithin(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel))
}

// gitCommitInfo reads the commit's date, subject and file count for the add screen; an unreadable piece is blank.
// One git show gives the date and subject, and the fetched commit's tree entries give the file count.
func gitCommitInfo(io *pluginIO, f fetchedPlugin) gitMeta {
	var meta gitMeta
	if out, err := pluginGit(io, f.repo, f.tmplDir, "show", "-s", "--format=%cs%x00%s", f.commit); err == nil {
		date, subject, _ := strings.Cut(out, "\x00")
		meta.date = plugins.Clean(strings.TrimSpace(date))
		meta.subject = plugins.Clean(strings.TrimRight(subject, "\r\n"))
	}
	for _, e := range f.tree {
		if e.Mode != plugins.ModeTree {
			meta.files++
		}
	}
	return meta
}

// mkdirPrivateUnder makes target and its parents under base (base excluded) exist with mode 0700.
func mkdirPrivate(base, target string) error {
	var dirs []string
	for cur := target; cur != base && cur != filepath.Dir(cur); cur = filepath.Dir(cur) {
		dirs = append(dirs, cur)
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if err := os.MkdirAll(dirs[i], 0o700); err != nil {
			return err
		}
		if err := os.Chmod(dirs[i], 0o700); err != nil {
			return err
		}
	}
	return nil
}
