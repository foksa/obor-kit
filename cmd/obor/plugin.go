package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	stdiio "io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"obor/internal/help"
	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/version"
)

// pluginVerbs are the plugin verbs the help text and dispatch know, in help order.
var pluginVerbs = []string{"add", "list", "remove", "update", "enable", "disable", "restart", "set", "logs"}

// pluginIO is one plugin command run: where it reads and writes, whether stdin is a terminal, its environment and
// its clock. Tests call pluginRun with these directly; pluginCmd fills them from the process.
type pluginIO struct {
	env project.Env
	in  stdiio.Reader
	out stdiio.Writer
	err stdiio.Writer
	tty bool
	// noEcho switches the terminal's echo off until restore runs; ok false, or no noEcho: it cannot.
	noEcho func() (restore func(), ok bool)
	now    func() time.Time
	ctx    context.Context
	br     *bufio.Reader

	mu          sync.Mutex
	cleanups    []pluginCleanup
	nextCleanup int
}

// pluginCleanup is one cleanup a signal handler may run (staging removal, terminal echo restore).
type pluginCleanup struct {
	id int
	fn func()
}

func (io *pluginIO) registerCleanup(fn func()) func() {
	io.mu.Lock()
	io.nextCleanup++
	id := io.nextCleanup
	io.cleanups = append(io.cleanups, pluginCleanup{id: id, fn: fn})
	io.mu.Unlock()
	return func() {
		io.mu.Lock()
		for i := range io.cleanups {
			if io.cleanups[i].id == id {
				io.cleanups = append(io.cleanups[:i], io.cleanups[i+1:]...)
				break
			}
		}
		io.mu.Unlock()
	}
}

// runCleanups runs every registered cleanup (newest first) once, for a signal that ends the command.
func (io *pluginIO) runCleanups() {
	io.mu.Lock()
	cs := append([]pluginCleanup(nil), io.cleanups...)
	io.cleanups = nil
	io.mu.Unlock()
	for i := len(cs) - 1; i >= 0; i-- {
		cs[i].fn()
	}
}

// pluginCmd is `obor plugin <verb> …`.
func pluginCmd(args []string) int {
	io := &pluginIO{env: project.OSEnv, in: os.Stdin, out: out, err: os.Stderr, tty: isTerminal(os.Stdin.Fd()),
		noEcho: func() (func(), bool) { return disableEcho(os.Stdin.Fd()) }, now: time.Now}
	if len(args) > 0 && args[0] == "logs" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		io.ctx = ctx
		return pluginRun(args, io)
	}
	return pluginRunWithSignals(args, io)
}

// pluginRunWithSignals handles SIGINT and SIGTERM for a plugin command: it runs the registered cleanups (remove
// a git staging directory, restore terminal echo) and exits non-zero, even while a stdin read is blocked.
func pluginRunWithSignals(args []string, io *pluginIO) int {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	return pluginRunSignals(args, io, sigs, os.Exit)
}

// pluginRunSignals is pluginRunWithSignals with its signal channel and exit function, for tests.
func pluginRunSignals(args []string, io *pluginIO, sigs <-chan os.Signal, exit func(int)) int {
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-sigs:
			io.runCleanups()
			code := 130
			if sig == syscall.SIGTERM {
				code = 143
			}
			exit(code)
		case <-done:
		}
	}()
	rc := pluginRun(args, io)
	close(done)
	return rc
}

func pluginRun(args []string, io *pluginIO) int {
	if io.env == nil {
		io.env = project.OSEnv
	}
	if io.in == nil {
		io.in = strings.NewReader("")
	}
	if io.out == nil {
		io.out = stdiio.Discard
	}
	if io.err == nil {
		io.err = stdiio.Discard
	}
	if io.now == nil {
		io.now = time.Now
	}
	if io.ctx == nil {
		io.ctx = context.Background()
	}
	if len(args) == 0 {
		printPluginHelp(io.err)
		return 2
	}
	if args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		printPluginHelp(io.out)
		return 0
	}
	verb, rest := args[0], args[1:]
	if !isPluginVerb(verb) {
		fmt.Fprintf(io.err, "obor plugin: unknown verb %q\n", verb)
		printPluginHelp(io.err)
		return 2
	}
	if len(rest) == 1 && (rest[0] == "-h" || rest[0] == "--help") {
		printVerbHelp(io.out, verb)
		return 0
	}
	if verb != "list" && verb != "logs" {
		if role := io.env.Get("OBOR_ROLE"); role != "" {
			return io.fail("obor plugin %s: only the owner runs this, in a plain terminal tab (OBOR_ROLE=%s)", verb, plugins.Clean(role))
		}
	}
	switch verb {
	case "add":
		return pluginAdd(io, rest)
	case "list":
		if len(rest) != 0 {
			return io.usage("plugin list")
		}
		return pluginList(io)
	case "remove":
		return pluginRemove(io, rest)
	case "update":
		return pluginUpdate(io, rest)
	case "enable":
		return pluginSetEnabled(io, rest, true)
	case "disable":
		return pluginSetEnabled(io, rest, false)
	case "restart":
		return pluginRestart(io, rest)
	case "set":
		return pluginSet(io, rest)
	case "logs":
		return pluginLogs(io, rest)
	}
	return 2
}

func isPluginVerb(v string) bool {
	for _, p := range pluginVerbs {
		if p == v {
			return true
		}
	}
	return false
}

// printPluginHelp prints the usage and one-line description of every plugin verb.
func printPluginHelp(w stdiio.Writer) {
	fmt.Fprintln(w, "plugin verbs:")
	for _, v := range pluginVerbs {
		key := "plugin " + v
		fmt.Fprintln(w, help.Usage(key))
		if d := help.StepDescriptions[key]; d != "" {
			fmt.Fprintf(w, "  %s\n", d)
		}
	}
}

// printVerbHelp prints one plugin verb's usage and description.
func printVerbHelp(w stdiio.Writer, verb string) {
	key := "plugin " + verb
	fmt.Fprintln(w, help.Usage(key))
	if d := help.StepDescriptions[key]; d != "" {
		fmt.Fprintln(w, d)
	}
}

func (io *pluginIO) flush() {
	if f, ok := io.out.(interface{ Flush() error }); ok {
		_ = f.Flush()
	}
}

func (io *pluginIO) fail(format string, a ...any) int {
	fmt.Fprintf(io.out, "FAIL "+format+"\n", a...)
	return 1
}

func (io *pluginIO) failErr(err error) int {
	msg := strings.TrimPrefix(err.Error(), "obor: ")
	return io.fail("%s", plugins.Clean(msg))
}

func (io *pluginIO) usage(name string) int {
	fmt.Fprintln(io.err, help.Usage(name))
	return 2
}

func (io *pluginIO) reader() *bufio.Reader {
	if io.br == nil {
		io.br = bufio.NewReader(io.in)
	}
	return io.br
}

func (io *pluginIO) readLine() (string, error) {
	line, err := io.reader().ReadString('\n')
	if err != nil {
		if errors.Is(err, stdiio.EOF) && line != "" {
			return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
		}
		return "", err
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}

// errEcho is a secret that was not read, because the terminal would have shown it.
var errEcho = errors.New("this terminal's echo cannot be switched off")

// readSecret reads a secret setting from a terminal with its echo off, errEcho when that cannot be done, or from stdin
// when that is no terminal.
func (io *pluginIO) readSecret() (string, error) {
	if io.tty {
		restore, ok := func() {}, false
		if io.noEcho != nil {
			restore, ok = io.noEcho()
		}
		if !ok {
			fmt.Fprintln(io.out)
			return "", errEcho
		}
		unregister := io.registerCleanup(restore)
		line, err := io.readLine()
		restore()
		unregister()
		fmt.Fprintln(io.out)
		return line, err
	}
	b, err := stdiio.ReadAll(io.in)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

// pluginAdd is `obor plugin add <source> [--ref <tag|branch|commit>] [--path <subdir>] [--yes]`.
func pluginAdd(io *pluginIO, args []string) int {
	var opts pluginAddOpts
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--yes":
			if seen[a] {
				return io.usage("plugin add")
			}
			seen[a] = true
			opts.yes = true
		case a == "--ref" || a == "--path":
			if seen[a] || i+1 >= len(args) {
				return io.usage("plugin add")
			}
			seen[a] = true
			i++
			if a == "--ref" {
				opts.ref = args[i]
			} else {
				opts.path = args[i]
			}
		case strings.HasPrefix(a, "--"):
			return io.usage("plugin add")
		default:
			if opts.source != "" {
				return io.usage("plugin add")
			}
			opts.source = a
		}
	}
	if opts.source == "" {
		return io.usage("plugin add")
	}
	if opts.ref != "" && !validRefArg(opts.ref) {
		return io.fail("obor plugin add: --ref %q is not a valid ref", plugins.Clean(opts.ref))
	}
	if opts.path != "" && !plugins.ValidSubpath(opts.path) {
		return io.fail("obor plugin add: --path %q must be a relative path inside the checkout", plugins.Clean(opts.path))
	}
	info, err := classifyPluginSource(opts.source, io.env)
	if err != nil {
		return io.failErr(err)
	}
	if !info.git {
		if opts.ref != "" {
			return io.fail("obor plugin add: a path is a linked directory; --ref needs a git source: use file://%s --ref %s", filepath.ToSlash(info.record), plugins.Clean(opts.ref))
		}
		if opts.path != "" {
			return io.fail("obor plugin add: a path is a linked directory; --path needs a git source: use file://%s --path %s", filepath.ToSlash(info.record), plugins.Clean(opts.path))
		}
	}
	if !opts.yes && !io.tty {
		return io.fail("obor plugin add: no terminal on stdin to ask; run it in a plain terminal tab or pass --yes")
	}
	if info.git {
		return pluginAddGit(io, opts, info)
	}
	return pluginAddLinked(io, opts, info)
}

type pluginAddOpts struct {
	source string
	ref    string
	path   string
	yes    bool
}

func pluginAddLinked(io *pluginIO, opts pluginAddOpts, info pluginSource) int {
	fi, err := os.Stat(info.record)
	if err != nil || !fi.IsDir() {
		if err == nil {
			err = fmt.Errorf("%s is not a directory", info.record)
		}
		return io.failErr(err)
	}
	m, warnings, err := plugins.LoadManifest(plugins.ManifestPath(info.record), version.Version)
	if err != nil {
		return io.failErr(err)
	}
	l, err := plugins.LoadList(io.env)
	if err != nil {
		return io.failErr(err)
	}
	if err := addable(l, m.Name); err != nil {
		return io.failErr(err)
	}
	startPath, recorded, err := plugins.StartPath(io.env)
	if err != nil {
		return io.failErr(err)
	}
	screen := pluginAddScreen{
		manifest: m, warnings: warnings, info: info,
		projectCheckout: plugins.ProjectCheckout(info.record),
	}
	screen.write(io.out)
	io.sayPathChecked(recorded)
	if !opts.yes {
		answer, err := askYes(io, "Add it?")
		if err != nil {
			return io.failErr(err)
		}
		if !answer {
			fmt.Fprintln(io.out, "not added")
			return 1
		}
	}
	if _, err := plugins.UpdateList(io.env, func(l *plugins.List) error {
		if err := addable(*l, m.Name); err != nil {
			return err
		}
		l.Plugins = append(l.Plugins, plugins.Entry{Name: m.Name, Source: info.record, Linked: true, Enabled: true})
		return nil
	}); err != nil {
		return io.failErr(err)
	}
	fmt.Fprintf(io.out, "OK plugin %s added (linked directory %s)\n", m.Name, info.record)
	reportCannotStart(io, startPath, recorded, m, info.record)
	return askMissingSettings(io, m)
}

func pluginAddGit(io *pluginIO, opts pluginAddOpts, info pluginSource) int {
	f, done, err := fetchPlugin(io, "add", info, opts.ref, opts.path)
	defer done()
	if err != nil {
		return io.failErr(err)
	}
	commit := f.commit
	m, warnings, err := plugins.LoadManifest(plugins.ManifestPath(f.root), version.Version)
	if err != nil {
		return io.failErr(err)
	}
	l, err := plugins.LoadList(io.env)
	if err != nil {
		return io.failErr(err)
	}
	if err := addable(l, m.Name); err != nil {
		return io.failErr(err)
	}
	startPath, recorded, err := plugins.StartPath(io.env)
	if err != nil {
		return io.failErr(err)
	}
	meta := gitCommitInfo(io, f.repo, f.tmplDir, commit)
	path := opts.path
	if path != "" {
		path = filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
	}
	screen := pluginAddScreen{
		manifest: m, warnings: warnings, info: info, commit: commit, ref: opts.ref,
		path: path, meta: meta,
	}
	screen.write(io.out)
	io.sayPathChecked(recorded)
	if !opts.yes {
		answer, err := askYes(io, "Add it?")
		if err != nil {
			return io.failErr(err)
		}
		if !answer {
			fmt.Fprintln(io.out, "not added")
			return 1
		}
	}
	codeDir, err := plugins.CodeDir(io.env, m.Name, commit)
	if err != nil {
		return io.failErr(err)
	}
	if _, err := os.Lstat(codeDir); err == nil {
		return io.fail("plugin code already exists at %s", codeDir)
	} else if !errors.Is(err, os.ErrNotExist) {
		return io.failErr(err)
	}
	parent := filepath.Dir(codeDir)
	if err := mkdirPrivate(project.StateHome(io.env), parent); err != nil {
		return io.fail("obor plugin add: cannot prepare %s: %v", parent, err)
	}
	if err := os.Rename(f.repo, codeDir); err != nil {
		return io.fail("obor plugin add: cannot place the checkout at %s: %v", codeDir, err)
	}
	if _, err := plugins.UpdateList(io.env, func(l *plugins.List) error {
		if err := addable(*l, m.Name); err != nil {
			return err
		}
		l.Plugins = append(l.Plugins, plugins.Entry{
			Name: m.Name, Source: info.record, Ref: opts.ref, Path: path, Commit: commit, Enabled: true,
		})
		return nil
	}); err != nil {
		_ = os.RemoveAll(codeDir)
		return io.failErr(err)
	}
	fmt.Fprintf(io.out, "OK plugin %s added (%s at %s)\n", m.Name, info.record, shortCommit(commit))
	root := codeDir
	if path != "" {
		root = filepath.Join(codeDir, filepath.FromSlash(path))
	}
	reportCannotStart(io, startPath, recorded, m, root)
	return askMissingSettings(io, m)
}

// sayPathChecked prints the notice that no PATH is recorded yet and the programs were checked on this terminal's
// PATH, when obor web recorded none.
func (io *pluginIO) sayPathChecked(recorded bool) {
	if line := plugins.TerminalPathNotice(recorded); line != "" {
		fmt.Fprintln(io.out, line)
	}
}

// reportCannotStart prints the state cannot start and why when the plugin m just added from dir cannot start on the
// PATH plugin programs are checked on.
func reportCannotStart(io *pluginIO, path string, recorded bool, m plugins.Manifest, dir string) {
	if why := plugins.StartRefusal(path, recorded, m.Name, dir, m); why != "" {
		fmt.Fprintf(io.out, "cannot start: %s\n", why)
	}
}

// addable refuses to add a plugin whose name the list has.
func addable(l plugins.List, name string) error {
	i := l.Index(name)
	if i < 0 {
		return nil
	}
	if l.Plugins[i].Removing {
		return beingRemoved(name)
	}
	return fmt.Errorf("plugin %q is already in the list", name)
}

// changeable is name's entry in l. Every verb that changes a plugin gets it here: one that is being removed is refused.
func changeable(l *plugins.List, name string) (*plugins.Entry, error) {
	i := l.Index(name)
	if i < 0 {
		return nil, fmt.Errorf("no plugin named %q", name)
	}
	if l.Plugins[i].Removing {
		return nil, beingRemoved(name)
	}
	return &l.Plugins[i], nil
}

func beingRemoved(name string) error {
	return fmt.Errorf("plugin %q is being removed (to finish it: obor plugin remove %s)", name, name)
}

// requestRestart makes the supervisor restart e.
func requestRestart(e *plugins.Entry) error {
	if e.Restarts == math.MaxInt {
		return fmt.Errorf("plugin %q: restart count is at its limit", e.Name)
	}
	e.Restarts++
	return nil
}

// restartListed is the list update that restarts name.
func restartListed(name string) func(*plugins.List) error {
	return func(l *plugins.List) error {
		e, err := changeable(l, name)
		if err != nil {
			return err
		}
		return requestRestart(e)
	}
}

// askMissingSettings asks for an added or updated plugin's missing required settings at a terminal; without one (for
// example --yes in a script) it only prints the needs-settings line and reads nothing. Empty answers leave the
// setting unset and that line lists what is still missing.
func askMissingSettings(io *pluginIO, m plugins.Manifest) int {
	if io.tty {
		values, err := askRequiredSettings(io, m)
		if err != nil {
			return io.failErr(err)
		}
		reportMissingSettings(io, m, values)
		return 0
	}
	values, _, err := plugins.ReadSettings(io.env, m)
	if err != nil {
		return io.failErr(err)
	}
	reportMissingSettings(io, m, values)
	return 0
}

// askRequiredSettings prompts for each missing required setting in manifest order through the same setting prompt
// as `obor plugin set` (a secret with no echo), saves the non-empty answers and bumps the list's restart counter.
func askRequiredSettings(io *pluginIO, m plugins.Manifest) (plugins.Values, error) {
	values, base, err := plugins.ReadSettings(io.env, m)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, key := range plugins.MissingRequired(m, values) {
		s, ok := settingByKey(m, key)
		if !ok {
			continue
		}
		input, err := askSetting(io, values, s, true)
		if err != nil {
			if errors.Is(err, stdiio.EOF) {
				break
			}
			return values, noValue(m.Name, s.Key, err)
		}
		if input == "" {
			continue
		}
		val, err := parseSettingInput(s, input)
		if err != nil {
			return values, fmt.Errorf("setting %q: %v", s.Key, err)
		}
		values[s.Key] = val
		changed = true
	}
	if !changed {
		return values, nil
	}
	if _, err := plugins.SaveSettings(io.env, m, base, values); err != nil {
		return values, err
	}
	if _, err := plugins.UpdateList(io.env, restartListed(m.Name)); err != nil {
		return values, fmt.Errorf("settings saved, but could not request a restart: %s", plugins.Clean(strings.TrimPrefix(err.Error(), "obor: ")))
	}
	return values, nil
}

func reportMissingSettings(io *pluginIO, m plugins.Manifest, values plugins.Values) {
	missing := plugins.MissingRequired(m, values)
	if len(missing) > 0 {
		fmt.Fprintf(io.out, "needs settings: %s (run: obor plugin set %s)\n", strings.Join(missing, ", "), m.Name)
	}
}

// promptSetting prints s's prompt and current value on a terminal.
func promptSetting(io *pluginIO, values plugins.Values, s plugins.Setting) {
	if !io.tty {
		return
	}
	fmt.Fprintf(io.out, "%s (%s)%s: ", s.Title, s.Key, settingCurrent(values, s))
	io.flush()
}

// askSetting is the one prompt and read of a setting for `plugin set` and add's required settings: a secret is read
// with no echo on a terminal, or from all of stdin when secretAll (set's key-only form); other values one line.
func askSetting(io *pluginIO, values plugins.Values, s plugins.Setting, secretAll bool) (string, error) {
	promptSetting(io, values, s)
	if s.Type == plugins.TypeSecret && (io.tty || secretAll) {
		return io.readSecret()
	}
	return io.readLine()
}

// noValue is why a setting got no value from askSetting, whose error is err.
func noValue(name, key string, err error) error {
	if errors.Is(err, errEcho) {
		return fmt.Errorf("%v, so the secret %q is not read: give it on stdin: obor plugin set %s %s < <file>", err, key, name, key)
	}
	return fmt.Errorf("obor plugin set %s: no value for %q", name, key)
}

// askYes asks question with "[y/N]" and returns whether the answer is yes; empty or anything else is no.
func askYes(io *pluginIO, question string) (bool, error) {
	fmt.Fprint(io.out, question+" [y/N] ")
	io.flush()
	line, err := io.readLine()
	if err != nil {
		if errors.Is(err, stdiio.EOF) {
			return false, nil
		}
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

// pluginAddScreen is what `add` shows before asking: the manifest, its source and pin, what it says it needs and
// the warning that obor does not sandbox it.
type pluginAddScreen struct {
	manifest        plugins.Manifest
	warnings        []string
	info            pluginSource
	commit          string
	ref             string
	path            string
	meta            gitMeta
	projectCheckout string
}

type gitMeta struct {
	date    string
	subject string
	files   int
}

// What the add and the update screen both say.
const (
	allEventsNeed = "events --all"
	allEventsText = "   (reads every project's events: tasks, agents' questions, pane text)"
	noSandboxLine = "obor does not sandbox plugins: this code runs as you and can read your files."
)

func (s pluginAddScreen) write(w stdiio.Writer) {
	m := s.manifest
	fmt.Fprintf(w, "%s %s — %s\n", m.Name, m.Version, m.Description)
	if s.info.git {
		ref := s.ref
		if ref == "" {
			ref = "default branch"
		}
		fmt.Fprintf(w, "  source    %s   git repository   ref %s\n", plugins.Clean(s.info.record), plugins.Clean(ref))
		commitLine := fmt.Sprintf("  commit    %s", shortCommit(s.commit))
		if s.meta.date != "" {
			commitLine += "  " + s.meta.date
		}
		if s.meta.subject != "" {
			commitLine += "  \"" + plugins.Clean(s.meta.subject) + "\""
		}
		commitLine += fmt.Sprintf("   (%d files)", s.meta.files)
		if s.path != "" {
			commitLine += "  path " + plugins.Clean(s.path)
		}
		fmt.Fprintln(w, commitLine)
	} else {
		fmt.Fprintf(w, "  source    %s   linked directory\n", plugins.Clean(s.info.record))
	}
	fmt.Fprintf(w, "  runs      %s          at login, for as long as obor web runs\n", m.Run.CommandLine())
	if len(m.Needs.Programs) > 0 || len(m.Needs.Network) > 0 || len(m.Needs.Obor) > 0 {
		fmt.Fprintln(w, "  says it needs")
		if len(m.Needs.Programs) > 0 {
			fmt.Fprintf(w, "            programs  %s\n", cleanJoin(m.Needs.Programs))
		}
		if len(m.Needs.Network) > 0 {
			fmt.Fprintf(w, "            network   %s\n", cleanJoin(m.Needs.Network))
		}
		if len(m.Needs.Obor) > 0 {
			line := cleanJoin(m.Needs.Obor)
			for _, need := range m.Needs.Obor {
				if need == allEventsNeed {
					line += allEventsText
					break
				}
			}
			fmt.Fprintf(w, "            obor      %s\n", line)
		}
	}
	if len(m.Settings) > 0 {
		parts := make([]string, 0, len(m.Settings))
		for _, s := range m.Settings {
			if s.Type == plugins.TypeSecret {
				parts = append(parts, s.Key+" (secret)")
			} else {
				parts = append(parts, s.Key)
			}
		}
		fmt.Fprintf(w, "  asks for  %s\n", strings.Join(parts, ", "))
	}
	for _, warn := range s.warnings {
		fmt.Fprintf(w, "  warning   %s\n", warn)
	}
	if s.projectCheckout != "" {
		fmt.Fprintf(w, "warning: that directory is inside an obor project's checkout (%s): its agents can change the code that runs\n", plugins.Clean(s.projectCheckout))
	}
	fmt.Fprintln(w, noSandboxLine)
}

func cleanJoin(xs []string) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = plugins.Clean(x)
	}
	return strings.Join(out, ", ")
}

func shortCommit(commit string) string {
	if len(commit) > 8 {
		return commit[:8]
	}
	return commit
}

// pluginList is `obor plugin list`.
func pluginList(io *pluginIO) int {
	l, err := plugins.LoadList(io.env)
	if err != nil {
		return io.failErr(err)
	}
	st, _, err := plugins.ReadState(io.env)
	if err != nil {
		return io.failErr(err)
	}
	lockPath, err := plugins.SupervisorLockPath(io.env)
	if err != nil {
		return io.failErr(err)
	}
	webRuns := project.NewLock(lockPath).Held()
	if !webRuns {
		fmt.Fprintln(io.out, "obor web is not running: plugins do not run until it starts")
	}
	if len(l.Plugins) == 0 {
		fmt.Fprintln(io.out, "no plugins")
		return 0
	}
	now := io.now()
	for _, e := range l.Plugins {
		m, warnings, mErr := loadEntryManifest(io, e)
		if mErr == nil {
			fmt.Fprintf(io.out, "%s %s — %s\n", m.Name, m.Version, m.Description)
		} else {
			fmt.Fprintf(io.out, "%s\n", e.Name)
		}
		if e.Linked {
			fmt.Fprintf(io.out, "  source  %s  linked\n", plugins.Clean(e.Source))
		} else {
			ref := e.Ref
			if ref != "" {
				fmt.Fprintf(io.out, "  source  %s  ref %s\n", plugins.Clean(e.Source), plugins.Clean(ref))
			} else {
				fmt.Fprintf(io.out, "  source  %s\n", plugins.Clean(e.Source))
			}
			commitLine := "  commit  " + e.Commit
			if e.Path != "" {
				commitLine += "  path " + plugins.Clean(e.Path)
			}
			fmt.Fprintln(io.out, commitLine)
		}
		pst, ok := st.Plugins[e.Name]
		if !ok {
			if e.Enabled {
				pst = plugins.PluginState{State: plugins.StateRestarting}
			} else {
				pst = plugins.PluginState{State: plugins.StateDisabled}
			}
		}
		if mErr != nil && !ok {
			reason := plugins.ManifestLoadReason(mErr)
			if root, rerr := plugins.EntryRoot(io.env, e); rerr == nil {
				if _, serr := os.Stat(root); errors.Is(serr, os.ErrNotExist) {
					reason = plugins.NoDirectoryReason()
				}
			}
			pst = plugins.PluginState{State: plugins.StateCannotStart, Reason: reason}
		}
		if e.Removing {
			pst = plugins.PluginState{State: plugins.StateStopping}
		}
		state, reason := pst.Describe(now)
		if state == "" {
			state = pst.State
		}
		if reason != "" {
			fmt.Fprintf(io.out, "  state   %s  %s\n", plugins.Clean(state), plugins.Clean(reason))
		} else {
			fmt.Fprintf(io.out, "  state   %s\n", plugins.Clean(state))
		}
		for _, w := range warnings {
			fmt.Fprintf(io.out, "  warning %s\n", w)
		}
	}
	return 0
}

func loadEntryManifest(io *pluginIO, e plugins.Entry) (plugins.Manifest, []string, error) {
	return plugins.EntryManifest(io.env, e, version.Version)
}

// pluginRemove is `obor plugin remove <name> [--keep-data]`. Its OK means that no process of the plugin runs and its
// files are gone.
func pluginRemove(io *pluginIO, args []string) int {
	name, keep, ok := pluginRemoveArgs(args)
	if !ok {
		return io.usage("plugin remove")
	}
	if !plugins.ValidName(name) {
		return io.fail("no plugin named %q", plugins.Clean(name))
	}
	err := plugins.Remove(io.ctx, io.env, name, keep)
	if errors.Is(err, plugins.ErrStillStopping) {
		return io.fail("plugin %s is %v", name, err)
	}
	if err != nil {
		return io.failErr(err)
	}
	if keep {
		fmt.Fprintf(io.out, "OK plugin %s removed (data kept)\n", name)
	} else {
		fmt.Fprintf(io.out, "OK plugin %s removed\n", name)
	}
	return 0
}

func pluginRemoveArgs(args []string) (name string, keep, ok bool) {
	for _, a := range args {
		switch {
		case a == "--keep-data":
			if keep {
				return "", false, false
			}
			keep = true
		case strings.HasPrefix(a, "-"):
			return "", false, false
		default:
			if name != "" {
				return "", false, false
			}
			name = a
		}
	}
	return name, keep, name != ""
}

// pluginSetEnabled is `obor plugin enable <name>` or `obor plugin disable <name>`.
func pluginSetEnabled(io *pluginIO, args []string, enabled bool) int {
	verb := "disable"
	word := "disabled"
	if enabled {
		verb, word = "enable", "enabled"
	}
	if len(args) != 1 {
		return io.usage("plugin " + verb)
	}
	name := args[0]
	if !plugins.ValidName(name) {
		return io.fail("no plugin named %q", plugins.Clean(name))
	}
	if _, err := plugins.UpdateList(io.env, func(l *plugins.List) error {
		e, err := changeable(l, name)
		if err != nil {
			return err
		}
		e.Enabled = enabled
		return nil
	}); err != nil {
		return io.failErr(err)
	}
	fmt.Fprintf(io.out, "OK plugin %s %s\n", name, word)
	return 0
}

// pluginRestart is `obor plugin restart <name>`.
func pluginRestart(io *pluginIO, args []string) int {
	if len(args) != 1 {
		return io.usage("plugin restart")
	}
	name := args[0]
	if !plugins.ValidName(name) {
		return io.fail("no plugin named %q", plugins.Clean(name))
	}
	if _, err := plugins.UpdateList(io.env, func(l *plugins.List) error {
		e, err := changeable(l, name)
		if err != nil {
			return err
		}
		if !e.Enabled {
			return fmt.Errorf("plugin %q is disabled: enable it first", name)
		}
		return requestRestart(e)
	}); err != nil {
		return io.failErr(err)
	}
	fmt.Fprintf(io.out, "OK plugin %s restart requested\n", name)
	return 0
}

// pluginSet is `obor plugin set <name> [<key> [<value>]]`.
func pluginSet(io *pluginIO, args []string) int {
	if len(args) < 1 || len(args) > 3 {
		return io.usage("plugin set")
	}
	name := args[0]
	if !plugins.ValidName(name) {
		return io.fail("no plugin named %q", plugins.Clean(name))
	}
	l, err := plugins.LoadList(io.env)
	if err != nil {
		return io.failErr(err)
	}
	entry, err := changeable(&l, name)
	if err != nil {
		return io.failErr(err)
	}
	root, err := plugins.EntryRoot(io.env, *entry)
	if err != nil {
		return io.failErr(err)
	}
	m, _, err := plugins.LoadManifest(plugins.ManifestPath(root), version.Version)
	if err != nil {
		return io.failErr(err)
	}
	values, base, err := plugins.ReadSettings(io.env, m)
	if err != nil {
		return io.failErr(err)
	}
	deleted := map[string]bool{}
	if len(args) == 1 {
		if len(m.Settings) == 0 {
			fmt.Fprintf(io.out, "OK plugin %s has no settings\n", name)
			return 0
		}
		for _, s := range m.Settings {
			input, rerr := askSetting(io, values, s, false)
			if rerr != nil {
				return io.failErr(noValue(name, s.Key, rerr))
			}
			if input == "" {
				continue
			}
			val, err := parseSettingInput(s, input)
			if err != nil {
				return io.fail("setting %q: %v", s.Key, err)
			}
			values[s.Key] = val
		}
	} else {
		key := args[1]
		s, ok := settingByKey(m, key)
		if !ok {
			return io.fail("plugin %q has no setting %q", name, plugins.Clean(key))
		}
		var input string
		if len(args) == 3 {
			if s.Type == plugins.TypeSecret {
				return io.fail("setting %q is a secret: give it on stdin, not as an argument", key)
			}
			input = args[2]
		} else {
			input, err = askSetting(io, values, s, true)
			if err != nil {
				return io.failErr(noValue(name, key, err))
			}
		}
		if input == "" {
			delete(values, key)
			deleted[key] = true
		} else {
			val, err := parseSettingInput(s, input)
			if err != nil {
				return io.fail("setting %q: %v", key, err)
			}
			values[key] = val
		}
	}
	if err := plugins.ValidateSettings(m, values); err != nil {
		return io.fail("%v", err)
	}
	if _, err := plugins.SaveSettings(io.env, m, base, values); err != nil {
		return io.failErr(err)
	}
	if _, err := plugins.UpdateList(io.env, restartListed(name)); err != nil {
		return io.fail("settings saved, but could not request a restart: %s", plugins.Clean(strings.TrimPrefix(err.Error(), "obor: ")))
	}
	if len(args) == 3 || len(args) == 2 {
		key := args[1]
		if deleted[key] {
			fmt.Fprintf(io.out, "OK plugin %s: %s cleared\n", name, key)
		} else {
			fmt.Fprintf(io.out, "OK plugin %s: %s set\n", name, key)
		}
	} else {
		fmt.Fprintf(io.out, "OK plugin %s: settings saved\n", name)
	}
	return 0
}

func settingByKey(m plugins.Manifest, key string) (plugins.Setting, bool) {
	for _, s := range m.Settings {
		if s.Key == key {
			return s, true
		}
	}
	return plugins.Setting{}, false
}

func settingCurrent(values plugins.Values, s plugins.Setting) string {
	v, ok := values[s.Key]
	if !ok {
		if s.Default == nil {
			return " [not set]"
		}
		v = s.Default
	}
	if s.Type == plugins.TypeSecret {
		res := " [not set]"
		if sec, ok := v.(plugins.Secret); ok && sec.Set() {
			res = " [set]"
		}
		return res
	}
	return " [" + plugins.Clean(fmt.Sprintf("%v", v)) + "]"
}

// parseSettingInput parses one non-empty value of s's type from its text.
func parseSettingInput(s plugins.Setting, input string) (any, error) {
	switch s.Type {
	case plugins.TypeString:
		return input, nil
	case plugins.TypeSecret:
		return plugins.NewSecret(input), nil
	case plugins.TypeChoice:
		for _, c := range s.Choices {
			if c.Value == input {
				return input, nil
			}
		}
		return nil, errors.New("not one of the choices")
	case plugins.TypeNumber:
		f, err := strconv.ParseFloat(strings.TrimSpace(input), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("not a number")
		}
		if s.Min != nil && f < *s.Min {
			return nil, fmt.Errorf("below min %v", *s.Min)
		}
		if s.Max != nil && f > *s.Max {
			return nil, fmt.Errorf("above max %v", *s.Max)
		}
		return f, nil
	case plugins.TypeBoolean:
		switch strings.ToLower(strings.TrimSpace(input)) {
		case "true", "yes", "on", "1":
			return true, nil
		case "false", "no", "off", "0":
			return false, nil
		}
		return nil, errors.New("expected true or false")
	}
	return nil, fmt.Errorf("unknown setting type %q", s.Type)
}

// pluginLogs is `obor plugin logs <name> [-f]`.
func pluginLogs(io *pluginIO, args []string) int {
	name, follow, ok := pluginLogsArgs(args)
	if !ok {
		return io.usage("plugin logs")
	}
	if !plugins.ValidName(name) {
		return io.fail("no plugin named %q", plugins.Clean(name))
	}
	l, err := plugins.LoadList(io.env)
	if err != nil {
		return io.failErr(err)
	}
	i := l.Index(name)
	if i < 0 {
		return io.fail("no plugin named %q", name)
	}
	path, err := plugins.LogPath(io.env, name)
	if err != nil {
		return io.failErr(err)
	}
	lines := &plugins.LogLines{Env: io.env, Entry: l.Plugins[i]}
	write := func(b []byte) error {
		shown, err := lines.Add(b)
		for _, line := range shown {
			fmt.Fprintln(io.out, line)
		}
		return err
	}
	if !follow {
		f, err := lines.Open()
		if err != nil {
			return io.failErr(err)
		}
		if f == nil {
			return 0
		}
		defer f.Close()
		b, err := stdiio.ReadAll(f)
		if err != nil {
			return io.fail("cannot read %s: %v", path, err)
		}
		if err := write(b); err != nil {
			return io.failErr(err)
		}
		return 0
	}
	if err := pumpLog(io.ctx, path, lines.Open, write, io.flush); err != nil {
		return io.failErr(err)
	}
	return 0
}

func pluginLogsArgs(args []string) (name string, follow, ok bool) {
	for _, a := range args {
		switch {
		case a == "-f":
			if follow {
				return "", false, false
			}
			follow = true
		case strings.HasPrefix(a, "-"):
			return "", false, false
		default:
			if name != "" {
				return "", false, false
			}
			name = a
		}
	}
	return name, follow, name != ""
}

// pumpLog hands write the log at path from its start, then follows appends until ctx ends or a step fails, handling
// truncation and rotation. openLog opens the log (nil: there is none).
func pumpLog(ctx context.Context, path string, openLog func() (*os.File, error), write func([]byte) error, flush func()) error {
	var failed error
	var f *os.File
	open := func() {
		if f != nil {
			_ = f.Close()
		}
		f, failed = openLog()
	}
	read := func() {
		if f == nil || failed != nil {
			return
		}
		buf := make([]byte, 32<<10)
		for {
			n, err := f.Read(buf)
			if n > 0 {
				if failed = write(buf[:n]); failed != nil {
					return
				}
				if flush != nil {
					flush()
				}
			}
			if err != nil {
				return
			}
		}
	}
	open()
	read()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		if failed != nil {
			if f != nil {
				_ = f.Close()
			}
			return failed
		}
		select {
		case <-ctx.Done():
			if f != nil {
				_ = f.Close()
			}
			return nil
		case <-tick.C:
		}
		fi, err := os.Stat(path)
		if err != nil {
			if f != nil {
				read() // what was written before it was moved aside
				_ = f.Close()
				f = nil
			}
			continue
		}
		if f == nil {
			open()
			read()
			continue
		}
		ffi, ferr := f.Stat()
		if ferr != nil || !os.SameFile(fi, ffi) {
			if read(); failed != nil {
				continue
			}
			open()
			read()
			continue
		}
		off, _ := f.Seek(0, stdiio.SeekCurrent)
		if fi.Size() < off {
			_, _ = f.Seek(0, stdiio.SeekStart)
		}
		read()
	}
}
