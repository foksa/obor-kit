package guard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"obor/internal/plugins"
)

// obor's plugins are the owner's: a plugin is code that runs as the owner, outside every lane and review. These rows
// deny every agent with a role, the lead included, the obor plugin verbs that write, a write to the plugin list or the
// plugins' directory, and a read of any file directly in a plugin's directory (its settings and its log hold the
// owner's secrets; obor plugin logs shows the log). It is the accident guard of the package comment: an interpreter or
// a script file is not seen.

// pluginAsk is what an agent does instead.
const pluginAsk = "give the owner the command to run in a plain terminal tab (obor plugin list and obor plugin logs are yours to run)"

// maxPath is the longest word read as a path: no system opens a longer one.
const maxPath = 4096

// pluginCLI denies `obor plugin <args>` but its reads (list, logs, the help): a verb the guard cannot read, or does not
// know, counts as a write.
func (g *guard) pluginCLI(args []string) {
	if len(args) == 0 || oneOf(args[0], "list", "logs", "help", "-h", "--help") ||
		len(args) == 2 && oneOf(args[1], "-h", "--help") {
		return
	}
	deny("obor plugin " + args[0] + " is the owner's: a plugin is code that runs as the owner, so no obor agent (the lead " +
		"included) adds or changes one; " + pluginAsk)
}

// pluginPaths is where obor keeps its plugins, in every spelling a checked path can have: the list and the directory.
// Empty for the owner's role-less session in the main checkout, which no row below binds.
func (g *guard) pluginPaths() (list, dir []string) {
	if g.pluginsRead {
		return g.pluginList, g.pluginDir
	}
	g.pluginsRead = true
	if (g.role == "" || g.role == "none") && g.top == g.root {
		return nil, nil
	}
	if p, err := plugins.ListPath(g.env); err == nil {
		g.pluginList = g.spellings(p, "/")
	}
	if p, err := plugins.PluginsDir(g.env); err == nil {
		g.pluginDir = g.spellings(p, "/")
	}
	return g.pluginList, g.pluginDir
}

// checkPluginWrite denies a write to arg (relative to dir) when it is the plugin list, the plugins' directory or
// anything under it, or a directory that holds one of them (rm -rf ~/.obor).
func (g *guard) checkPluginWrite(arg, dir string) {
	list, plugs := g.pluginPaths()
	if len(list)+len(plugs) == 0 {
		return
	}
	for _, p := range g.spellings(arg, dir) {
		for _, want := range slices.Concat(list, plugs) {
			_, above, ok := under(p, want)
			if !ok || above && !exists(want) {
				continue
			}
			deny(p + " holds obor's plugins (" + want + "): code that runs as the owner, so no obor agent (the lead " +
				"included) writes there; " + pluginAsk)
		}
	}
}

// checkPluginRead denies a read of arg (relative to dir) when it is a file directly in a plugin's directory; src/ and
// data/ below it stay readable. A plugin's log (and the one moved aside) keeps its own refusal. tree: the reader walks
// a directory, so one that holds such files counts too.
func (g *guard) checkPluginRead(arg, dir string, tree bool) {
	_, plugs := g.pluginPaths()
	if len(arg) > maxPath || !slices.ContainsFunc(plugs, exists) || !isPathWord(arg, dir) {
		return
	}
	for _, p := range g.spellings(arg, dir) {
		for _, want := range plugs {
			below, above, ok := under(p, want)
			if !ok {
				continue
			}
			if len(below) == 2 && (matches(below[1], plugins.LogFile) || matches(below[1], plugins.LogPrevFile)) {
				deny(p + " is a plugin's log file: no obor agent (the lead included) reads it as a file; run " +
					"obor plugin logs <name>, which is yours to run")
			}
			direct := len(below) == 2 && !isDir(p) &&
				!strings.EqualFold(below[1], "src") && !strings.EqualFold(below[1], "data")
			if direct || tree && (above || len(below) < 2) && !isFile(p) {
				deny(p + " is or holds a plugin's file: a plugin's settings and its files are the owner's, so no obor " +
					"agent (the lead included) reads it; " + pluginAsk)
			}
		}
	}
}

// isPathWord is whether a word of a command is a path: an absolute path, a ~ path, a word with a slash or . / .., or a
// bare word that names a known plugin file or an entry of dir (a shell pattern included). A search word or a number in
// a plugin's directory is not a path.
func isPathWord(arg, dir string) bool {
	if arg == "." || arg == ".." || strings.HasPrefix(arg, "/") || strings.HasPrefix(arg, "~") ||
		strings.Contains(arg, "/") {
		return true
	}
	for _, name := range []string{plugins.SettingsFile, plugins.EffectiveSettingsFile, plugins.LogFile, plugins.LogPrevFile} {
		if matches(arg, name) {
			return true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool { return matches(arg, e.Name()) })
}

// pluginReads checks every word of the command W, run in dir, as a file it reads: which commands read a file is an open
// list, so a word that names a settings or log file is enough. A word also names what follows its = or @ (--file=<path>,
// curl's -d @<path>).
func (g *guard) pluginReads(W []string, dir string) {
	tree := readsTree(base(W[0]), W[1:])
	for _, w := range W[1:] {
		g.checkPluginRead(w, dir, tree)
		for _, sep := range []string{"=", "@"} {
			if _, v, ok := strings.Cut(w, sep); ok && v != "" {
				g.checkPluginRead(v, dir, tree)
			}
		}
	}
}

// readsTree is whether the command reads the files under a directory it is given.
func readsTree(name string, args []string) bool {
	flags := "rR"
	switch name {
	case "rg", "ag", "tar", "rsync", "zip", "ditto":
		return true
	case "cp":
		flags = "rRa"
	case "grep", "egrep", "fgrep", "scp", "diff":
	default:
		return false
	}
	for _, a := range args {
		if oneOf(a, "--recursive", "--dereference-recursive", "--archive") ||
			len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.ContainsAny(a[1:], flags) {
			return true
		}
	}
	return false
}

// spellings is every absolute path arg (relative to dir) can mean: as written with its .. removed, with its directories
// resolved (phys), the destination of a final symlink, and as the system walks it (a .. after a symlink leaves the
// link's target, not the link).
func (g *guard) spellings(arg, dir string) []string {
	abs := arg
	switch {
	case arg == "" || len(arg) > maxPath:
		return nil
	case arg == "~" || strings.HasPrefix(arg, "~/"):
		home := g.env.Get("HOME")
		if home == "" {
			return nil
		}
		abs = home + arg[1:]
	case !strings.HasPrefix(arg, "/"):
		abs = dir + "/" + arg
	}
	out := []string{norm(abs)}
	add := func(p string) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if p, ok := g.phys(abs, dir); ok {
		add(p)
		if t, ok := g.linkDest(p); ok {
			add(t)
		}
	}
	if strings.Contains(abs, "..") {
		if p, err := filepath.EvalSymlinks(abs); err == nil {
			add(p)
		} else if parent, err := filepath.EvalSymlinks(abs[:strings.LastIndexByte(abs, '/')+1]); err == nil {
			add(norm(parent + "/" + base(abs)))
		}
	}
	return out
}

// under compares p, whose components may be shell patterns, with the directory dir: below is p's components under it
// (none: dir itself), above that p is a directory holding dir; ok false when p is neither.
func under(p, dir string) (below []string, above, ok bool) {
	ps, ds := strings.Split(p[1:], "/"), strings.Split(dir[1:], "/")
	for i := range min(len(ps), len(ds)) {
		if !matches(ps[i], ds[i]) {
			return nil, false, false
		}
	}
	if len(ps) < len(ds) {
		return nil, true, true
	}
	return ps[len(ds):], false, true
}

// matches is whether the path component pattern names name, as the shell expands it, on a case-insensitive volume: a
// leading dot is matched only by a dot, and letters compare without case.
func matches(pattern, name string) bool {
	if pattern == name {
		return true
	}
	if strings.HasPrefix(name, ".") && !strings.HasPrefix(pattern, ".") {
		return false
	}
	m, err := filepath.Match(strings.ToLower(pattern), strings.ToLower(name))
	return err == nil && m
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
