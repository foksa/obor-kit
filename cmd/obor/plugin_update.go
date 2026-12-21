package main

import (
	"fmt"
	stdiio "io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/version"
)

// maxUpdateFiles is how many changed files the update screen names.
const maxUpdateFiles = 100

type pluginUpdateOpts struct {
	name   string
	dryRun bool
	yes    bool
}

// pluginUpdate is `obor plugin update [<name>|--all] [--dry-run] [--yes]`. With neither a name nor --all it updates
// every plugin, as --all does.
func pluginUpdate(io *pluginIO, args []string) int {
	opts, ok := pluginUpdateArgs(args)
	if !ok {
		return io.usage("plugin update")
	}
	l, err := plugins.LoadList(io.env)
	if err != nil {
		return io.failErr(err)
	}
	entries := l.Plugins
	if opts.name != "" {
		i := l.Index(opts.name)
		if i < 0 {
			return io.fail("no plugin named %q", plugins.Clean(opts.name))
		}
		entries = entries[i : i+1]
	}
	if len(entries) == 0 {
		fmt.Fprintln(io.out, "no plugins")
	}
	rc := 0
	for _, e := range entries {
		rc = max(rc, updatePlugin(io, e, opts))
	}
	return rc
}

func pluginUpdateArgs(args []string) (opts pluginUpdateOpts, ok bool) {
	all := false
	for _, a := range args {
		switch {
		case a == "--all" && !all:
			all = true
		case a == "--dry-run" && !opts.dryRun:
			opts.dryRun = true
		case a == "--yes" && !opts.yes:
			opts.yes = true
		case a == "" || strings.HasPrefix(a, "-") || opts.name != "":
			return opts, false
		default:
			opts.name = a
		}
	}
	return opts, !all || opts.name == ""
}

// refuseUpdate is update's refusal of a plugin, which stays at its installed commit.
func refuseUpdate(io *pluginIO, e plugins.Entry, why string) int {
	return io.fail("plugin %s: %s; it stays at %s", e.Name, plugins.Clean(strings.TrimPrefix(why, "obor: ")), shortCommit(e.Commit))
}

// updatePlugin updates one plugin. Until the list names the new commit, the old one is what runs.
func updatePlugin(io *pluginIO, e plugins.Entry, opts pluginUpdateOpts) int {
	if e.Removing {
		return io.failErr(beingRemoved(e.Name))
	}
	if e.Linked {
		fmt.Fprintf(io.out, "OK plugin %s follows its directory %s: nothing to update (after an edit: obor plugin restart %s)\n",
			e.Name, plugins.Clean(e.Source), e.Name)
		return 0
	}
	info, err := classifyRecordedPluginSource(e.Source, io.env)
	if err == nil && !info.git {
		err = fmt.Errorf("its source %q is not a git repository", e.Source)
	}
	if err != nil {
		return refuseUpdate(io, e, err.Error())
	}
	f, done, err := fetchPlugin(io, "update", info, e.Ref, e.Path)
	defer done()
	if err != nil {
		return refuseUpdate(io, e, err.Error())
	}
	codeDir, err := plugins.CodeDir(io.env, e.Name, e.Commit)
	if err != nil {
		return refuseUpdate(io, e, err.Error())
	}
	changed, err := updateChanges(io.ctx, codeDir, e.Commit, f)
	intact := err == nil && changed == 0
	if f.commit == e.Commit {
		return updateUnchanged(io, e, opts, f, intact)
	}
	p, rc, stop := prepareUpdate(io, e, f, intact)
	if stop {
		return rc
	}
	p.meta = gitCommitInfo(io, f)
	p.history, p.files = gitChanges(io, f, codeDir, e.Commit)
	return finishUpdate(io, e, opts, f, p)
}

// updateUnchanged is update when the fetched commit is the installed one: nothing is compared or shown, and files
// that differ from the commit are put back from the fetched copy.
func updateUnchanged(io *pluginIO, e plugins.Entry, opts pluginUpdateOpts, f fetchedPlugin, intact bool) int {
	if intact {
		fmt.Fprintf(io.out, "OK plugin %s is up to date (%s at %s)\n", e.Name, refText(e.Ref), shortCommit(e.Commit))
		return 0
	}
	if opts.dryRun {
		fmt.Fprintf(io.out, "plugin %s: its files are not those of %s; an update puts them back\n", e.Name, shortCommit(e.Commit))
		return 0
	}
	if err := switchPlugin(io, e, f); err != nil {
		return refuseUpdate(io, e, err.Error())
	}
	fmt.Fprintf(io.out, "OK plugin %s: the files of %s are back\n", e.Name, shortCommit(e.Commit))
	return 0
}

// preparedUpdate is what an update shows and asks about the new commit, before its git metadata is read.
type preparedUpdate struct {
	manifest plugins.Manifest
	warnings []string
	old      plugins.Manifest // the zero Manifest when the installed one is not known
	asks     []string
	recorded bool // the PATH obor web recorded: StartRefusal checked it
	meta     gitMeta
	history  string
	files    []string
}

// prepareUpdate checks the fetched commit's manifest and start on the PATH obor web recorded (or this terminal's
// when none is), and compares it with the installed manifest when the checkout is intact. A refusal is printed and
// returned with stop true.
func prepareUpdate(io *pluginIO, e plugins.Entry, f fetchedPlugin, intact bool) (p preparedUpdate, rc int, stop bool) {
	m, warnings, err := plugins.LoadManifest(plugins.ManifestPath(f.root), version.Version)
	if err != nil {
		// without the staging directory's path, which is gone by the time it is read
		return p, refuseUpdate(io, e, strings.ReplaceAll(err.Error(), f.root+string(filepath.Separator), "")), true
	}
	path, recorded, err := plugins.StartPath(io.env)
	if err != nil {
		return p, refuseUpdate(io, e, err.Error()), true
	}
	if why := plugins.StartRefusal(path, recorded, e.Name, f.root, m); why != "" {
		return p, refuseUpdate(io, e, shortCommit(f.commit)+" cannot start: "+why), true
	}
	p = preparedUpdate{manifest: m, warnings: warnings, recorded: recorded}
	// Only an unchanged checkout tells what the owner approved. Without one, everything counts as new.
	if intact {
		if old, _, err := loadEntryManifest(io, e); err == nil {
			p.old = old
		}
	}
	p.asks = asksForMore(p.old, m)
	return p, 0, false
}

// updateConfirmation says what an update does before running the new code: proceed without asking, ask the owner,
// or refuse because there is no terminal or the update asks for more than --yes covers.
type updateConfirmation int

const (
	updateProceed updateConfirmation = iota
	updateAsk
	updateRefuseMore
	updateRefuseNoTerminal
)

// updateConfirm decides whether an update asks, proceeds, or refuses. --yes covers an update whose needs, command and
// settings did not change; a change asks whatever the flag, and without a terminal it is refused.
func updateConfirm(opts pluginUpdateOpts, asks []string, tty bool) updateConfirmation {
	if len(asks) > 0 && !tty {
		return updateRefuseMore
	}
	if len(asks) > 0 || !opts.yes {
		if !tty {
			return updateRefuseNoTerminal
		}
		return updateAsk
	}
	return updateProceed
}

// finishUpdate shows the new version, asks when it must, switches the checkout and settings, and asks for missing
// required settings.
func finishUpdate(io *pluginIO, e plugins.Entry, opts pluginUpdateOpts, f fetchedPlugin, p preparedUpdate) int {
	screen := pluginUpdateScreen{entry: e, manifest: p.manifest, warnings: p.warnings, commit: f.commit,
		meta: p.meta, old: p.old, asks: p.asks, history: p.history, files: p.files}
	screen.write(io.out)
	io.sayPathChecked(p.recorded)
	if opts.dryRun {
		fmt.Fprintln(io.out, "dry run: nothing changed")
		return 0
	}
	switch updateConfirm(opts, p.asks, io.tty) {
	case updateRefuseMore:
		return refuseUpdate(io, e, "it asks for more, which --yes does not cover: run obor plugin update "+e.Name+" in a plain terminal tab")
	case updateRefuseNoTerminal:
		return refuseUpdate(io, e, "no terminal on stdin to ask; run it in a plain terminal tab or pass --yes")
	case updateAsk:
		answer, err := askYes(io, "Update it?")
		if err != nil {
			return refuseUpdate(io, e, err.Error())
		}
		if !answer {
			fmt.Fprintln(io.out, "not updated")
			return 1
		}
	}
	if err := switchPlugin(io, e, f); err != nil {
		return refuseUpdate(io, e, err.Error())
	}
	fmt.Fprintf(io.out, "OK plugin %s updated (%s → %s)\n", e.Name, shortCommit(e.Commit), shortCommit(f.commit))
	dropped, err := plugins.DropStaleSettings(io.env, p.manifest)
	if err != nil {
		return io.failErr(err)
	}
	if len(dropped) > 0 {
		fmt.Fprintf(io.out, "settings the new version does not take were removed: %s\n", cleanJoin(dropped))
	}
	return askMissingSettings(io, p.manifest)
}

func refText(ref string) string {
	if ref == "" {
		return "default branch"
	}
	return plugins.Clean(ref)
}

// switchPlugin puts f's checkout in place and makes the list name it, in one write under the list's lock: its commit, or
// for the commit the list already names a restart. It deletes no code: the plugin runs from the old one until obor web
// has restarted it, and obor web then deletes what is left beside the new one.
func switchPlugin(io *pluginIO, e plugins.Entry, f fetchedPlugin) error {
	codeDir, err := plugins.CodeDir(io.env, e.Name, f.commit)
	if err != nil {
		return err
	}
	placed := false
	if _, err := plugins.UpdateList(io.env, func(l *plugins.List) error {
		c, err := l.Lookup(e.Name)
		if err != nil {
			return err
		}
		if c.Linked || c.Source != e.Source || c.Ref != e.Ref || c.Path != e.Path || c.Commit != e.Commit {
			return fmt.Errorf("plugin %q changed meanwhile: run the update again", e.Name)
		}
		if f.commit != c.Commit {
			c.Commit = f.commit
		} else if err := c.RequestRestart(); err != nil {
			return err
		}
		if err := placeCode(io, f.repo, codeDir); err != nil {
			return err
		}
		placed = true
		return nil
	}); err != nil {
		if placed {
			dropUnlisted(io, e.Name, codeDir)
		}
		return err
	}
	return nil
}

// placeCode moves the checkout repo to codeDir. One that is there can be what the plugin runs from, so it is moved aside
// in the same src/.
func placeCode(io *pluginIO, repo, codeDir string) error {
	src := filepath.Dir(codeDir)
	if err := mkdirPrivate(project.StateHome(io.env), src); err != nil {
		return fmt.Errorf("cannot prepare %s: %v", src, err)
	}
	aside := ""
	if _, err := os.Lstat(codeDir); err == nil {
		dir, err := os.MkdirTemp(src, ".replaced-*")
		if err == nil {
			aside = filepath.Join(dir, "code")
			err = os.Rename(codeDir, aside)
		}
		if err != nil {
			return fmt.Errorf("cannot replace %s: %v", codeDir, err)
		}
	}
	if err := os.Rename(repo, codeDir); err != nil {
		if aside != "" {
			_ = os.Rename(aside, codeDir)
		}
		return fmt.Errorf("cannot place the checkout at %s: %v", codeDir, err)
	}
	return nil
}

// dropUnlisted removes the checkout at codeDir, placed for a list write that failed, unless the list names it.
func dropUnlisted(io *pluginIO, name, codeDir string) {
	l, err := plugins.LoadList(io.env)
	if err != nil {
		return
	}
	for _, e := range l.Plugins {
		if dir, err := plugins.CodeDir(io.env, e.Name, e.Commit); err == nil && e.Name == name && dir == codeDir {
			return
		}
	}
	_ = os.RemoveAll(codeDir)
	if l.Index(name) < 0 { // the plugin was removed: only empty directories go
		_ = os.Remove(filepath.Dir(codeDir))
		_ = os.Remove(filepath.Dir(filepath.Dir(codeDir)))
	}
}

// gitChanges is what lies between the installed commit and f's: the history in one line, and the changed files, each
// after its status letter. The installed commit can be gone from the repository, so its checkout's objects are read too.
// files is nil when the two cannot be compared.
func gitChanges(io *pluginIO, f fetchedPlugin, oldDir, old string) (history string, files []string) {
	env := append(pluginGitEnv(f.tmplDir), "GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(oldDir, ".git", "objects"))
	const unknown = "not known: the installed commit cannot be read"
	out, err := pluginGitCtx(io.ctx, f.repo, env, "rev-list", "--left-right", "--count", old+"..."+f.commit, "--")
	if err != nil {
		return unknown, nil
	}
	var gone, added int
	if _, err := fmt.Sscan(out, &gone, &added); err != nil {
		return unknown, nil
	}
	history = fmt.Sprintf("%d new", added)
	if gone > 0 {
		history += fmt.Sprintf(", and %d of the installed version's are not in it: its history was rewritten or it went back", gone)
	}
	out, err = pluginGitCtx(io.ctx, f.repo, env, "diff-tree", "-r", "-z", "--no-renames", "--no-ext-diff", "--name-status", old, f.commit, "--")
	if err != nil {
		return history, nil
	}
	files = []string{}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		files = append(files, fields[i]+" "+plugins.Clean(fields[i+1]))
	}
	return history, files
}

// pluginUpdateScreen is what `update` shows before asking. What the new version asks for beyond the old one is first.
type pluginUpdateScreen struct {
	entry    plugins.Entry
	old      plugins.Manifest // the zero Manifest when the installed one is not known
	manifest plugins.Manifest
	warnings []string
	commit   string
	meta     gitMeta
	asks     []string
	history  string
	files    []string
}

func (s pluginUpdateScreen) write(w stdiio.Writer) {
	m, from := s.manifest, s.old.Version
	if from == "" {
		from = "?"
	}
	fmt.Fprintf(w, "%s %s → %s — %s\n", m.Name, from, m.Version, m.Description)
	if len(s.asks) > 0 {
		fmt.Fprintln(w, "  asks for more:")
		for _, a := range s.asks {
			fmt.Fprintf(w, "            %s\n", a)
		}
		if s.old.Name == "" {
			fmt.Fprintln(w, "            (the installed copy changed or cannot be read, so everything is listed)")
		}
	}
	fmt.Fprintf(w, "  source    %s   git repository   ref %s\n", plugins.Clean(s.entry.Source), refText(s.entry.Ref))
	line := fmt.Sprintf("  commit    %s → %s", shortCommit(s.entry.Commit), shortCommit(s.commit))
	if s.meta.date != "" {
		line += "  " + s.meta.date
	}
	if s.meta.subject != "" {
		line += "  \"" + s.meta.subject + "\""
	}
	fmt.Fprintln(w, line)
	fmt.Fprintf(w, "  commits   %s\n", s.history)
	if s.files == nil {
		fmt.Fprintf(w, "  files     not compared: take all %d as changed\n", s.meta.files)
	} else {
		fmt.Fprintf(w, "  files     %d changed\n", len(s.files))
		for i, f := range s.files {
			if i == maxUpdateFiles {
				fmt.Fprintf(w, "            and %d more\n", len(s.files)-i)
				break
			}
			fmt.Fprintf(w, "            %s\n", f)
		}
	}
	for _, warn := range s.warnings {
		fmt.Fprintf(w, "  warning   %s\n", warn)
	}
	fmt.Fprintln(w, noSandboxLine)
}

// asksForMore is every change from old to m in what runs, what it says it needs and the settings it asks for, one line
// each. A change that takes something away counts too: the owner confirmed the other text.
func asksForMore(old, m plugins.Manifest) []string {
	var out []string
	if !slices.Equal(old.Run.Command, m.Run.Command) {
		line := "runs      " + m.Run.CommandLine()
		if len(old.Run.Command) > 0 {
			line += "   (was " + old.Run.CommandLine() + ")"
		}
		out = append(out, line)
	}
	needs := func(label string, old, now []string) {
		for _, n := range now {
			if !slices.Contains(old, n) {
				line := label + "+ " + plugins.Clean(n)
				if n == allEventsNeed {
					line += allEventsText
				}
				out = append(out, line)
			}
		}
		for _, n := range old {
			if !slices.Contains(now, n) {
				out = append(out, label+"- "+plugins.Clean(n))
			}
		}
	}
	needs("programs  ", old.Needs.Programs, m.Needs.Programs)
	needs("network   ", old.Needs.Network, m.Needs.Network)
	needs("obor      ", old.Needs.Obor, m.Needs.Obor)
	for _, s := range m.Settings {
		was, had := settingByKey(old, s.Key)
		switch {
		case !had:
			out = append(out, "setting   + "+settingText(s))
		case !reflect.DeepEqual(was, s):
			out = append(out, "setting   ~ "+settingText(s), "            was "+settingText(was))
		}
	}
	for _, s := range old.Settings {
		if _, has := settingByKey(m, s.Key); !has {
			out = append(out, "setting   - "+s.Key)
		}
	}
	return out
}

// settingText is all a manifest says of one setting, on one line.
func settingText(s plugins.Setting) string {
	about := []string{string(s.Type)}
	if s.Required {
		about = append(about, "required")
	}
	if s.Default != nil {
		about = append(about, fmt.Sprintf("default %v", s.Default))
	}
	if s.Min != nil {
		about = append(about, "min "+strconv.FormatFloat(*s.Min, 'g', -1, 64))
	}
	if s.Max != nil {
		about = append(about, "max "+strconv.FormatFloat(*s.Max, 'g', -1, 64))
	}
	for _, c := range s.Choices {
		about = append(about, fmt.Sprintf("%s %q", c.Value, c.Title))
	}
	line := fmt.Sprintf("%s (%s) %q", s.Key, strings.Join(about, ", "), s.Title)
	if s.Description != "" {
		line += ": " + s.Description
	}
	return plugins.Clean(line)
}
