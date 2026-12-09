package setup

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/terminal"
)

// initArgs parses [--name N] [--prefix P] [--terminal <one of terminal.All>]; kind "": the default terminal.
func initArgs(args []string) (name, prefix, kind string, err error) {
	for len(args) > 0 {
		if len(args) < 2 || args[1] == "" {
			return "", "", "", errUsage
		}
		switch args[0] {
		case "--name":
			name = args[1]
		case "--prefix":
			prefix = args[1]
		case "--terminal":
			if _, ok := terminal.Of(args[1]); !ok {
				return "", "", "", errUsage
			}
			kind = args[1]
		default:
			return "", "", "", errUsage
		}
		args = args[2:]
	}
	return name, prefix, kind, nil
}

// initTerminal is the terminal kind init writes into a new config: the --terminal's, else herdr.
func (s *Setup) initTerminal() string {
	if s.terminal == "" {
		return terminal.Default.Name
	}
	return s.terminal
}

// reviewsIgnore is the .gitignore line for the reviews dir, a directory line: a broad `git add -A` never stages an open
// review, which `obor review close` refuses.
func (s *Setup) reviewsIgnore() string { return s.cfg.ReviewsDir() + "/" }

// initProject writes what init writes (config, .gitignore lines, the docs; each only when missing) and loads the
// config; wrote: a file was created or appended to. name "": the root's base with each "," as "-"; prefix "":
// defaultPrefix of the name. An explicit name holding a "," is refused, as config validate refuses it.
func (s *Setup) initProject(name, prefix string) (wrote bool, err error) {
	if strings.Contains(name, ",") {
		return false, project.Failf("bad project name %s (project.name holds no comma)", name)
	}
	if name == "" {
		name = strings.ReplaceAll(filepath.Base(s.root), ",", "-")
	}
	if prefix == "" {
		prefix = defaultPrefix(name)
	}
	if !config.PrefixRe.MatchString(prefix) {
		return false, project.Failf("bad prefix %s (must match %s)", prefix, config.PrefixRe)
	}
	step := func(w bool, err error) error {
		wrote = wrote || w
		return err
	}
	if err := step(s.writeConfig(name, prefix)); err != nil {
		return wrote, err
	}
	if err := step(s.fillProject(name, prefix)); err != nil {
		return wrote, err
	}
	if err := s.load(); err != nil {
		return wrote, err
	}
	if err := step(s.gitignore()); err != nil {
		return wrote, err
	}
	for _, t := range s.initTemplates(s.cfg.AgentsDir()) {
		if err := step(s.copyTemplate(t.src, t.rel, t.stub)); err != nil {
			return wrote, err
		}
	}
	return wrote, nil
}

// initTemplate is one doc init copies: the kit's template src to rel under the root, stub as copyTemplate's.
type initTemplate struct {
	src, rel string
	stub     bool
}

// initTemplates are the docs init copies: BACKLOG.md, docs/decisions.md and the agents dir's (README.md is the kit's
// overview, read in place).
func (s *Setup) initTemplates(agents string) []initTemplate {
	tpl := filepath.Join(s.Kit, "templates")
	var out []initTemplate
	for _, c := range [][2]string{{"BACKLOG.md", "BACKLOG.md"}, {"decisions.md", "docs/decisions.md"},
		{"task-spec.md", agents + "/task-spec.md"}} {
		out = append(out, initTemplate{filepath.Join(tpl, c[0]), c[1], false})
	}
	entries, _ := os.ReadDir(filepath.Join(tpl, "agents"))
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".md") && n != "README.md" {
			out = append(out, initTemplate{filepath.Join(tpl, "agents", n), agents + "/" + n, true})
		}
	}
	return out
}

// defaultPrefix is the name lower-cased, letters and digits only, no leading digits, at most 4 characters; else obor.
func defaultPrefix(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9' && b.Len() > 0) {
			b.WriteRune(r)
		}
	}
	if p := b.String(); p != "" {
		return p[:min(4, len(p))]
	}
	return "obor"
}

// writeConfig writes .obor/config.json from the kit's example unless it exists; wrote: it did.
func (s *Setup) writeConfig(name, prefix string) (wrote bool, err error) {
	path := filepath.Join(s.root, ".obor", "config.json")
	if _, err := os.Stat(path); err == nil {
		s.say("skip .obor/config.json (exists)")
		return false, nil
	}
	doc, err := s.configJSON(name, prefix)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, project.Failf("cannot create %s", filepath.Dir(path))
	}
	if err := project.WriteAtomic(path, doc); err != nil {
		return false, project.Failf("cannot write %s", path)
	}
	// the terminal kind is state, not config
	if err := project.RecordKind(s.root, s.initTerminal()); err != nil {
		return false, project.Failf("cannot write %s: %v", config.KindFile(s.root), err)
	}
	s.say("created .obor/config.json (name %s, prefix %s, no lanes); terminal %s in .obor/state/terminal-kind", name,
		prefix, s.initTerminal())
	return true, nil
}

// configJSON is the .obor/config.json init writes: the kit's example with name, prefix, the lanes dir beside the root
// and no lanes, commands, lane links or protected files; the example's difficulty, models and kinds go (initDifficulty
// writes the levels from the kinds it detected, initModels their models; a kit kind needs no agents.kinds entry:
// KindCommand answers it in process).
func (s *Setup) configJSON(name, prefix string) ([]byte, error) {
	example, err := os.ReadFile(filepath.Join(s.Kit, "templates", "config.example.json"))
	if err != nil {
		return nil, project.Failf("cannot read %s", filepath.Join(s.Kit, "templates", "config.example.json"))
	}
	example, err = config.ProjectDoc(example, name, prefix, "../"+filepath.Base(s.root)+"-wt")
	if err != nil {
		return nil, project.Failf("cannot read templates/config.example.json: %v", err)
	}
	doc, err := indentJSON(example)
	if err != nil {
		return nil, project.Failf("cannot read templates/config.example.json: %v", err)
	}
	return doc, nil
}

// gitignore appends the lines obor needs, each once (.obor/drafts/: the lead's spec drafts; reviews.dir: an
// open review). Not the paths obor links into a worktree: a lane's steps tell its links from its work
// (project.LaneDirt), and the main checkout's own untracked files stay visible to git.
func (s *Setup) gitignore() (wrote bool, err error) { return s.ignoreLines(s.gitignoreLines()...) }

// ignoreLines appends lines to .gitignore, each once. A line already there with or without its trailing slash (git
// ignores the directory either way) is not added again; wrote: it added some.
func (s *Setup) ignoreLines(lines ...string) (wrote bool, err error) {
	path := filepath.Join(s.root, ".gitignore")
	text, _ := os.ReadFile(path)
	have := map[string]bool{}
	for _, l := range strings.Split(string(text), "\n") {
		have[strings.TrimRight(l, "/")] = true
	}
	var add []string
	for _, l := range lines {
		if k := strings.TrimRight(l, "/"); l != "" && !have[k] {
			have[k] = true
			add = append(add, l)
		}
	}
	if len(add) == 0 {
		return false, nil
	}
	if len(text) > 0 && text[len(text)-1] != '\n' {
		text = append(text, '\n')
	}
	text = append(text, strings.Join(add, "\n")+"\n"...)
	if err := os.WriteFile(path, text, 0o644); err != nil {
		return false, project.Failf("cannot write %s", path)
	}
	for _, l := range add {
		s.say(".gitignore += %s", l)
	}
	return true, nil
}

// gitignoreLines are the lines init puts in .gitignore.
func (s *Setup) gitignoreLines() []string {
	return []string{".obor/state/", ".obor/drafts/", ".obor/local.json", ".task-run", s.reviewsIgnore()}
}

// initBranch is the branch gitInit makes: merge.target_branch from a config in dir, else main.
func (s *Setup) initBranch() string {
	if cfg, err := config.Load(s.Dir); err == nil {
		return cfg.MainBranch()
	}
	return "main"
}

// gitInit makes dir a repository when it is in none: branch is merge.target_branch from a config already there, else main
func (s *Setup) gitInit() error {
	branch := s.initBranch()
	if _, err := s.git().Git(s.Dir, "init", "-q", "-b", branch); err != nil {
		return project.Failf("git init -b %s in %s", branch, s.Dir)
	}
	s.say("git init -b %s in %s", branch, s.Dir)
	return nil
}

// autoCommit reports whether this init makes the "obor init" commit: root has no commit yet. A repository with a
// commit: false. initCommit commits init's own paths only; any other path in root stays uncommitted and untouched.
// repo: root is a git repository (else a plain directory, which gitInit makes one).
func (s *Setup) autoCommit(root string, repo bool) bool {
	if !repo {
		return true
	}
	_, err := s.git().Git(root, "rev-parse", "-q", "--verify", "HEAD")
	return err != nil
}

// defaultBranch is the project repository's default branch (config.DefaultBranch), read through the git seam.
func (s *Setup) defaultBranch() string {
	return config.DefaultBranch(func(args ...string) (string, error) { return s.git().Git(s.root, args...) })
}

// initPaths are init's own paths in root, relative to it: the config, .gitignore, the docs initTemplates copies and the
// plugin's .claude/settings.json. The agents dir is the config's there, else the default.
func (s *Setup) initPaths(root string) []string {
	agents := (&config.Config{}).AgentsDir()
	if cfg, err := config.Load(root); err == nil {
		agents = cfg.AgentsDir()
	}
	paths := []string{".obor/config.json", ".gitignore", project.PluginSettings}
	for _, t := range s.initTemplates(agents) {
		paths = append(paths, t.rel)
	}
	return paths
}

// initCommit makes the "obor init" commit when auto (autoCommit): init's own paths that exist, the commit the lanes
// branch from. committed is what it committed, nil when it made no commit.
func (s *Setup) initCommit(auto bool) (committed []string, err error) {
	if !auto {
		return nil, nil
	}
	for _, rel := range s.initPaths(s.root) {
		if _, err := os.Stat(filepath.Join(s.root, rel)); err == nil {
			committed = append(committed, rel)
		}
	}
	if len(committed) == 0 {
		return nil, nil
	}
	sort.Strings(committed)
	if err := s.git().Commit(s.root, "obor init", committed); err != nil {
		return nil, err
	}
	return committed, nil
}

// headHoldsOnlyInitPaths is whether HEAD's tree lists no file but init's own (initPaths): the repository has nothing
// of the owner's committed yet, so a lane branched from HEAD lacks their files. A HEAD git cannot read (no commit) is
// no such tree: false, and lane setup runs as it did before.
func (s *Setup) headHoldsOnlyInitPaths() bool {
	out, err := s.git().Git(s.root, "ls-tree", "-r", "--name-only", "HEAD")
	if err != nil {
		return false
	}
	own := map[string]bool{}
	for _, rel := range s.initPaths(s.root) {
		own[rel] = true
	}
	for _, name := range strings.Split(out, "\n") {
		if name != "" && !own[name] {
			return false
		}
	}
	return true
}

// uncommittedCount is how many paths under root git reports as uncommitted (0 when git cannot say): every entry of
// status --porcelain -z --untracked-files=all after init's commit, untracked and staged alike (all are the owner's),
// one per path. -z keeps a path as git wrote it; a rename or copy entry carries its original path in the next NUL
// field, which is not counted again.
func (s *Setup) uncommittedCount() int {
	out, err := s.git().Git(s.root, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return 0
	}
	n := 0
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		if e := entries[i]; len(e) < 4 || e[2] != ' ' { // "XY path": an entry's original path has no status letters
			continue
		}
		n++
		if e := entries[i][0]; e == 'R' || e == 'C' { // the next field is the rename's or copy's original path
			i++
		}
	}
	return n
}

// lastLine is the last non-empty line of out, else err.
func lastLine(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return err.Error()
}

// copyTemplate writes the template file to rel under the root (renderTemplate), unless rel exists; wrote: it did.
func (s *Setup) copyTemplate(src, rel string, stub bool) (wrote bool, err error) {
	dest := filepath.Join(s.root, rel)
	if _, err := os.Stat(dest); err == nil {
		s.say("skip %s (exists)", rel)
		return false, nil
	}
	text, err := s.renderTemplate(src, stub)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return false, project.Failf("cannot create %s", filepath.Dir(dest))
	}
	if err := os.WriteFile(dest, text, 0o644); err != nil {
		return false, project.Failf("cannot write %s", dest)
	}
	s.say("created %s", rel)
	return true, nil
}

// renderTemplate is the text copyTemplate writes for the template src: placeholders filled from the loaded config;
// stub: only the project's short role doc: the kit text's title, a pointer line to it and its "## This
// project" section.
func (s *Setup) renderTemplate(src string, stub bool) ([]byte, error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return nil, project.Failf("cannot read %s", src)
	}
	text := string(b)
	if stub {
		title, _, _ := strings.Cut(text, "\n")
		text = title + " — {{project}} specifics\n\nRole text: `templates/agents/" + filepath.Base(src) +
			"` in the obor kit, read in place (the session start names its path). This file\nholds only what differs " +
			"in this project.\n\n" + section(text, "## This project")
	}
	d := s.cfg
	text = strings.NewReplacer("{{project}}", d.Name(), "{{prefix}}", d.Prefix(), "{{lanes.dir}}", d.LanesDirSetting()).Replace(text)
	return []byte(strings.TrimRight(text, "\n") + "\n"), nil
}

// section is the markdown section starting at the line heading, up to the next "## " heading.
func section(text, heading string) string {
	var out []string
	on := false
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "## ") {
			on = l == heading
		}
		if on {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// indentJSON is the JSON document indented by 2 (as jq --indent 2), with a final newline.
func indentJSON(doc []byte) ([]byte, error) {
	var b bytes.Buffer
	if err := json.Indent(&b, doc, "", "  "); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// writeJSON writes the JSON document indented by 2 (indentJSON), atomically.
func writeJSON(path string, doc []byte) error {
	b, err := indentJSON(doc)
	if err != nil {
		return err
	}
	return project.WriteAtomic(path, b)
}

// fillProject writes the project keys a config init finds lacks (writeConfig writes both into a new one): project.name
// and project.agent_prefix, each from the arguments as for a new config. A key the config has is kept.
func (s *Setup) fillProject(name, prefix string) (wrote bool, err error) {
	cfg, err := config.Load(s.root)
	if err != nil {
		return false, project.Failf("%v", err)
	}
	if cfg.Prefix() == "" {
		if err := s.editConfig(func(doc []byte) (config.Write, error) { return config.SetProjectPrefix(doc, prefix) }); err != nil {
			return wrote, err
		}
		wrote = true
	}
	if cfg.Name() == "" {
		if err := s.editConfig(func(doc []byte) (config.Write, error) { return config.SetProjectName(doc, name) }); err != nil {
			return wrote, err
		}
		wrote = true
	}
	return wrote, nil
}
