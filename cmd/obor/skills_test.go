package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const pluginRoot = "../.."

var (
	// Skills of the kit: only lead is model-discoverable; setup is user-invoked only.
	selfChosenSkills  = []string{"lead"}
	userInvokedSkills = []string{"setup"}
	removedSkills     = []string{"worker", "integrator", "review-brief", "night-shift", "role"}

	// A mention is `obor <word>` in code text. A bracketed line tag (`[obor answer] <text>`) is not a command.
	oborMentionRe = regexp.MustCompile(`(^|[^A-Za-z0-9_/:.\[-])obor ([a-z][a-z0-9-]*)`)
	skillFileRe   = regexp.MustCompile(`^[a-z][a-z0-9-]*\.md$`)
)

// frontmatterField is the field's value from a leading "---" … "---" block ("" if no block or field).
func frontmatterField(text, field string) string {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return ""
	}
	for _, l := range lines[1:] {
		if l == "---" {
			return ""
		}
		if v, ok := strings.CutPrefix(l, field+":"); ok {
			return strings.TrimLeft(v, " \t")
		}
	}
	return ""
}

// codeText is the text inside backtick spans and fenced code blocks, one chunk per element. A span that crosses a
// line is code on each line it covers, and the prose after the line that closes it stays prose.
func codeText(text string) []string {
	var out []string
	fence, span := false, false
	for _, l := range strings.Split(text, "\n") {
		if !span && strings.HasPrefix(strings.TrimLeft(l, " \t"), "```") {
			fence = !fence
			continue
		}
		if fence {
			out = append(out, l)
			continue
		}
		parts := strings.Split(l, "`")
		for i, p := range parts {
			if (i%2 == 0) == span { // a span between two backticks, or the tail of one opened on an earlier line
				out = append(out, p)
			}
		}
		if len(parts)%2 == 0 { // an odd count of backticks on the line: a span opens or closes here
			span = !span
		}
	}
	return out
}

// walkFiles is every regular file under the dirs, sorted.
func walkFiles(t *testing.T, dirs ...string) []string {
	t.Helper()
	var files []string
	for _, d := range dirs {
		err := filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.Type().IsRegular() {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(files)
	return files
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// oborMentions is the sorted unique subcommand names mentioned as `obor <sub>` in the dirs' files.
func oborMentions(t *testing.T, dirs ...string) []string {
	t.Helper()
	set := map[string]bool{}
	for _, f := range walkFiles(t, dirs...) {
		for _, chunk := range codeText(readFile(t, f)) {
			for _, m := range oborMentionRe.FindAllStringSubmatch(chunk, -1) {
				set[m[2]] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// missingSubs is the mentioned subcommands the binary does not implement (skills, templates and the project's role
// docs in docs/agents).
func missingSubs(t *testing.T, root string) []string {
	t.Helper()
	var dirs []string
	for _, d := range []string{"skills", "templates", "docs/agents"} {
		if fi, err := os.Stat(filepath.Join(root, d)); err == nil && fi.IsDir() {
			dirs = append(dirs, filepath.Join(root, d))
		}
	}
	var out []string
	for _, s := range oborMentions(t, dirs...) {
		if _, ok := commands[s]; !ok {
			out = append(out, s)
		}
	}
	return out
}

// skillFileRefs is the bare `<name>.md` files a skill names in backticks (files beside its SKILL.md).
func skillFileRefs(skillMD string) []string {
	set := map[string]bool{}
	for _, c := range codeText(skillMD) {
		if skillFileRe.MatchString(c) {
			set[c] = true
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// skillDirs is the sorted skill names in dir: its directories whose name does not start with ".".
func skillDirs(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// skillDirs lists real skill directories and ignores dot entries (.DS_Store, hidden dirs)
func TestSkillDirsIgnoresDotEntries(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"skills/.DS_Store":     "finder",
		"skills/.hidden/x":     "hidden",
		"skills/lead/SKILL.md": "---\nname: lead\n---\n",
	})
	dir := filepath.Join(root, "skills")
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 3 {
		t.Fatalf("precondition: %d entries in skills/, want 3", len(es))
	}
	eqStrings(t, []string{"lead"}, skillDirs(t, dir), "skill dirs: dot entries ignored")
}

func skillMD(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join(pluginRoot, "skills", name, "SKILL.md"))
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func eqStrings(t *testing.T, want, got []string, what string) {
	t.Helper()
	if strings.Join(want, "\n") != strings.Join(got, "\n") {
		t.Errorf("%s: want %q, got %q", what, want, got)
	}
}

// Every skill file has frontmatter name and description, the lead's too
func TestSkillFrontmatter(t *testing.T) {
	names := skillDirs(t, filepath.Join(pluginRoot, "skills"))
	if len(names) == 0 {
		t.Fatal("precondition: no skills")
	}
	for _, n := range names {
		md := skillMD(t, n)
		if got := frontmatterField(md, "name"); got != n {
			t.Errorf("%s: name = %q, want %q", n, got, n)
		}
		if frontmatterField(md, "description") == "" {
			t.Errorf("%s: empty description", n)
		}
	}
	if d := frontmatterField(skillMD(t, "lead"), "description"); len(d) < 40 {
		t.Errorf("lead description too short: %q", d)
	}
}

// frontmatter check rejects a missing block and fields after it
func TestFrontmatterFieldRejectsMissingBlockAndLateFields(t *testing.T) {
	tests := []struct{ name, text, field, want string }{
		{"no block", "# no frontmatter\nname: x\n", "name", ""},
		{"field after the block", "---\nname: x\n---\ndescription: late\n", "description", ""},
		{"name", "---\nname: x\ndescription: when to use x\n---\n", "name", "x"},
		{"description", "---\nname: x\ndescription: when to use x\n---\n", "description", "when to use x"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := frontmatterField(tc.text, tc.field); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// mentions count backticks and fences, not prose
func TestMentionsCountBackticksAndFencesNotProse(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"r/skills/x/SKILL.md": "Run `obor dispatch L-01 T-1` and `obor ghost`; `[obor answer] a line`; the obor hooks deny; `/obor:lead`; `herdr agent list`.\n",
		"r/templates/a.md":    "text\n```\nobor fenced --flag\n```\nobor prose here\na span `git status` split as `--short\n--branch` and obor itself stays prose\n",
	})
	r := filepath.Join(root, "r")
	eqStrings(t, []string{"dispatch", "fenced", "ghost"},
		oborMentions(t, filepath.Join(r, "skills"), filepath.Join(r, "templates")),
		"mentions: no bracketed tag, no prose, no prose after a span that crosses a line")
	eqStrings(t, []string{"fenced", "ghost"}, missingSubs(t, r), "missing: dispatch is a Go command")
}

// every obor subcommand in skills and templates exists
func TestEveryOborSubcommandInSkillsAndTemplatesExists(t *testing.T) {
	found := oborMentions(t, filepath.Join(pluginRoot, "skills"), filepath.Join(pluginRoot, "templates"),
		filepath.Join(pluginRoot, "docs", "agents"))
	for _, want := range []string{"dispatch", "review"} {
		if !contains(found, want) {
			t.Fatalf("precondition: mentions %v lack %q", found, want)
		}
	}
	if missing := missingSubs(t, pluginRoot); len(missing) > 0 {
		t.Errorf("obor subcommands the binary does not implement: %v", missing)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// skills are exactly lead and setup; the removed ones are absent
func TestSkillsAreExactlyLeadAndSetup(t *testing.T) {
	eqStrings(t, []string{"lead", "setup"}, skillDirs(t, filepath.Join(pluginRoot, "skills")), "skill dirs")
	for _, s := range removedSkills {
		if _, err := os.Stat(filepath.Join(pluginRoot, "skills", s)); err == nil {
			t.Errorf("removed skill %s still exists", s)
		}
	}
}

// every skill is declared self-chosen or user-invoked
func TestEverySkillIsDeclaredSelfChosenOrUserInvoked(t *testing.T) {
	names := skillDirs(t, filepath.Join(pluginRoot, "skills"))
	if len(names) == 0 {
		t.Fatal("precondition: no skills")
	}
	for _, n := range names {
		if !contains(selfChosenSkills, n) && !contains(userInvokedSkills, n) {
			t.Errorf("%s is not classified", n)
		}
	}
}

// self-chosen skills say when to use them and stay model-invocable
func TestSelfChosenSkillsSayWhenToUseThem(t *testing.T) {
	for _, s := range selfChosenSkills {
		md := skillMD(t, s)
		if d := frontmatterField(md, "description"); !strings.Contains(d, "Use when") {
			t.Errorf("%s: description lacks %q: %q", s, "Use when", d)
		}
		if v := frontmatterField(md, "disable-model-invocation"); v != "" {
			t.Errorf("%s: disable-model-invocation = %q, want unset", s, v)
		}
	}
}

// user-invoked skills set disable-model-invocation and keep a description
func TestUserInvokedSkillsSetDisableModelInvocation(t *testing.T) {
	for _, s := range userInvokedSkills {
		md := skillMD(t, s)
		if v := frontmatterField(md, "disable-model-invocation"); v != "true" {
			t.Errorf("%s: disable-model-invocation = %q, want true", s, v)
		}
		if frontmatterField(md, "description") == "" {
			t.Errorf("%s: empty description (the menu needs one)", s)
		}
	}
}

// every file a skill points to exists beside it
func TestEveryFileASkillPointsToExists(t *testing.T) {
	refs := skillFileRefs(skillMD(t, "lead"))
	for _, want := range []string{"review-brief.md"} {
		if !contains(refs, want) {
			t.Errorf("precondition: the lead skill does not name %s (refs %v)", want, refs)
		}
	}
	for _, d := range skillDirs(t, filepath.Join(pluginRoot, "skills")) {
		for _, ref := range skillFileRefs(skillMD(t, d)) {
			if _, err := os.Stat(filepath.Join(pluginRoot, "skills", d, ref)); err != nil {
				t.Errorf("%s/%s named by the skill does not exist beside it", d, ref)
			}
		}
	}
	got := skillFileRefs("Read `ghost.md` and `templates/agents/x.md`.\n")
	eqStrings(t, []string{"ghost.md"}, got, "refs: bare names only")
}

var removedSkillRe = regexp.MustCompile(`(obor:|skills/)(` + strings.Join(removedSkills, "|") + `)([^a-z0-9-]|$)`)

// removedRefs is the "file:line" of every line under the paths naming a removed skill (`/obor:<name>`, `obor:<name>`,
// `skills/<name>`). Go tests are skipped: they use `/obor:worker` as a sample slash command for the wrong-tab guard.
func removedRefs(t *testing.T, paths ...string) []string {
	t.Helper()
	var hits []string
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		files := []string{p}
		if fi.IsDir() {
			files = walkFiles(t, p)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			for i, l := range strings.Split(string(b), "\n") {
				if removedSkillRe.MatchString(l) {
					hits = append(hits, f+":"+strconv.Itoa(i+1)+":"+l)
				}
			}
		}
	}
	return hits
}

// no reference to a removed skill in skills, templates, docs/agents, AGENTS.md, README, bin, internal, hooks
func TestNoReferenceToARemovedSkill(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"r/skills/a.md": "run `/obor:integrator` per task\nthe obor:lead skill, skills/lead/x.md, obor:worker-ish\n",
	})
	probe := strings.Join(removedRefs(t, filepath.Join(root, "r")), "\n")
	if !strings.Contains(probe, "/obor:integrator") {
		t.Fatalf("precondition: the grep finds a removed name, got %q", probe)
	}
	if strings.Contains(probe, "obor:lead") {
		t.Fatalf("precondition: kept skills are no hit, got %q", probe)
	}
	var paths []string
	for _, p := range []string{"skills", "templates", "docs/agents", "AGENTS.md", "README.md", "bin", "internal", "hooks"} {
		if _, err := os.Stat(filepath.Join(pluginRoot, p)); err == nil {
			paths = append(paths, filepath.Join(pluginRoot, p))
		}
	}
	if !contains(paths, filepath.Join(pluginRoot, "internal")) {
		t.Fatalf("precondition: paths found, got %v", paths)
	}
	if hits := removedRefs(t, paths...); len(hits) > 0 {
		t.Errorf("references to removed skills:\n%s", strings.Join(hits, "\n"))
	}
}

var (
	roleDocRefRe = regexp.MustCompile(`templates/agents/[a-z][a-z0-9-]*\.md`)
	readmeRowRe  = regexp.MustCompile(`\]\(([a-z][a-z0-9-]*\.md)\)`)
)

// every referenced role doc exists
func TestEveryReferencedRoleDocExists(t *testing.T) {
	for _, f := range []string{"advisor.md", "triage.md"} {
		if _, err := os.Stat(filepath.Join(pluginRoot, "templates/agents", f)); err != nil {
			t.Errorf("%s stub missing", f)
		}
	}
	set := map[string]bool{}
	for _, f := range walkFiles(t, filepath.Join(pluginRoot, "skills"), filepath.Join(pluginRoot, "docs/agents"),
		filepath.Join(pluginRoot, "templates")) {
		for _, m := range roleDocRefRe.FindAllString(readFile(t, f), -1) {
			set[m] = true
		}
	}
	for _, m := range readmeRowRe.FindAllStringSubmatch(readFile(t, filepath.Join(pluginRoot, "templates/agents/README.md")), -1) {
		set["templates/agents/"+m[1]] = true
	}
	if !set["templates/agents/advisor.md"] {
		t.Fatalf("precondition: README rows found, got %v", set)
	}
	for ref := range set {
		if _, err := os.Stat(filepath.Join(pluginRoot, ref)); err != nil {
			t.Errorf("referenced role doc does not exist: %s", ref)
		}
	}
}

// role texts have no tuning log
func TestRoleTextsHaveNoTuningLog(t *testing.T) {
	var files []string
	for _, g := range []string{"templates/agents/*.md", "docs/agents/*.md", "skills/*/*.md"} {
		m, err := filepath.Glob(filepath.Join(pluginRoot, g))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	if len(files) == 0 {
		t.Fatal("precondition: no role texts")
	}
	for _, f := range files {
		for _, l := range strings.Split(readFile(t, f), "\n") {
			if strings.HasPrefix(l, "## Tuning log") {
				t.Errorf("%s has a Tuning log section", f)
				break
			}
		}
	}
}
