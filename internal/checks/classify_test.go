package checks

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/config"
)

// the fixture: classes ui (checks), core (full), tools (checks), notes (no checks), guard
// check_imports, default merge.by_path.no_check (docs/**).
func classes(t *testing.T, edit string) config.ByPath {
	t.Helper()
	m := config.ByPath{Guard: "check_imports"}
	text := `[{"name": "ui", "paths": ["src/ui/**", "e2e/**", "*.md"], "run": ["check_ui"]},
		{"name": "core", "paths": ["src/engine/**", "src/ai/**"], "full": true},
		{"name": "tools", "paths": ["tools/**"], "run": ["check_tools"]},
		{"name": "notes", "paths": ["notes/**"]}]`
	if edit != "" {
		text = edit
	}
	if err := json.Unmarshal([]byte(text), &m.Rules); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestClassify(t *testing.T) {
	t.Parallel()
	noMD := `[{"name": "ui", "paths": ["src/ui/**", "e2e/**"], "run": ["check_ui"]},
		{"name": "tools", "paths": ["tools/**"], "run": ["check_tools"]}]`
	for _, c := range []struct {
		classes string // "" the fixture's
		edit    func(*config.ByPath)
		forced  bool
		files   string
		want    string
	}{
		{"", nil, false, "src/ui/a.ts e2e/flow.spec.ts README.md", "partial:ui"},
		{"", nil, false, "tools/x.sh", "partial:tools"},
		{"", nil, false, "src/ui/a.ts tools/x.sh", "partial:ui+tools"},
		{"", nil, false, "tools/x.sh src/ui/a.ts", "partial:ui+tools"}, // config order, not the files'
		{"", nil, false, "src/ui/a.ts package.json", "full:unmatched package.json"},
		{"", nil, false, "src/ui/a.ts src/engine/e.ts", "full:full-class core (src/engine/e.ts)"},
		{"", nil, false, "notes/x.txt", "full:full-class notes (notes/x.txt)"},
		{"", func(m *config.ByPath) { m.Guard = "" }, false, "src/ui/a.ts", "full:no-guard"},
		{"", nil, true, "src/ui/a.ts", "full:forced"},
		{"", nil, false, "", "full:no-changes"},
		{`[{"name": "first", "paths": ["src/**"], "run": ["c1"]},
			{"name": "ui", "paths": ["*.md"], "run": ["check_ui"]}, {"name": "notes", "paths": ["notes/**"]}]`,
			func(m *config.ByPath) { m.NoCheck = []string{} }, false, "src/ui/a.ts src/engine/e.ts", "partial:first"},
		{`[{"name": "ui", "paths": ["*.md"], "run": ["check_ui"]}, {"name": "notes", "paths": ["notes/**"]}]`,
			func(m *config.ByPath) { m.NoCheck = []string{} }, false, "notes/a.md", "partial:ui"},
		{"", nil, false, "docs/a.md tools/x.sh", "partial:tools"},
		{"", nil, false, "tools/x.sh docs/sub/b.txt docs/a.md", "partial:tools"},
		{"", nil, false, "skills/x/SKILL.md", "partial:ui"},
		{"", nil, false, "tools/x.sh STATUS.md", "partial:ui+tools"},
		{noMD, nil, false, "skills/x/SKILL.md", "full:unmatched skills/x/SKILL.md"},
		{noMD, nil, false, "docs/a.md src/content/help.md", "full:unmatched src/content/help.md"},
		{noMD, nil, false, "docs/a.md", "partial:neutral"},
		{"", nil, false, "docs/a.md docs/b.txt docs/sub/c.md", "partial:neutral"},
		{"", nil, true, "docs/a.md", "full:forced"},
		{"", func(m *config.ByPath) { m.Guard = "" }, false, "docs/a.md", "full:no-guard"},
		{"", nil, false, "docs/a.md src/ui/a.ts README.md tools/x.sh docs/b.md", "partial:ui+tools"},
		{"", nil, false, "docs/a.md src/engine/e.ts", "full:full-class core (src/engine/e.ts)"},
		{"", nil, false, "README.md package.json", "full:unmatched package.json"},
		{"", func(m *config.ByPath) { m.NoCheck = []string{"tools/**"} }, false, "src/ui/a.ts tools/x.sh", "partial:ui"},
		{"", func(m *config.ByPath) { m.NoCheck = []string{"tools/**"} }, false, "docs/x.txt", "full:unmatched docs/x.txt"},
		{"", func(m *config.ByPath) { m.NoCheck = []string{"tools/**"} }, false, "tools/x.sh", "partial:neutral"},
		{"", func(m *config.ByPath) { m.NoCheck = []string{} }, false, "docs/x.txt", "full:unmatched docs/x.txt"},
		{"", func(m *config.ByPath) { m.NoCheck = []string{} }, false, "README.md tools/x.sh", "partial:ui+tools"},
		{`[{"name": "neutral", "paths": ["n/**"], "run": ["c"]}, {"name": "ui", "paths": ["src/ui/**"], "run": ["u"]}]`,
			nil, false, "n/a.sh", "full:full-class neutral (n/a.sh)"},
		{"", nil, false, "src/engine/a.ts src/ui/a.ts", "full:full-class core (src/engine/a.ts)"},
		{"", nil, false, "src/ui/a.ts src/engine/a.ts", "full:full-class core (src/engine/a.ts)"},
		{"", nil, false, "src/ui/a.ts tools/a.sh", "partial:ui+tools"},
		{"", nil, false, "src/ui/a.ts src/ui/b.ts", "partial:ui"},
		// entries are told apart by index
		{`[{"name": "same", "paths": ["src/core/**"], "full": true}, {"name": "same", "paths": ["src/ui/**"], "run": ["ui"]},
			{"name": "same", "paths": ["lib/**"], "run": ["lib"]}]`, nil, false, "src/ui/a.ts src/core/a.ts", "full:full-class same (src/core/a.ts)"},
		{`[{"name": "same", "paths": ["src/core/**"], "full": true}, {"name": "same", "paths": ["src/ui/**"], "run": ["ui"]},
			{"name": "same", "paths": ["lib/**"], "run": ["lib"]}]`, nil, false, "src/ui/a.ts src/ui/b.ts", "partial:same"},
		{`[{"name": "same", "paths": ["src/core/**"], "full": true}, {"name": "same", "paths": ["src/ui/**"], "run": ["ui"]},
			{"name": "same", "paths": ["lib/**"], "run": ["lib"]}]`, nil, false, "src/ui/a.ts lib/a.sh", "partial:same"},
	} {
		m := classes(t, c.classes)
		if c.edit != nil {
			c.edit(&m)
		}
		if got := Classify(m, strings.Fields(c.files), c.forced).Mode(); got != c.want {
			t.Errorf("Classify(%q) = %q, want %q", c.files, got, c.want)
		}
	}
	// a forced or no-guard full records its reason and still scans the files, so it carries every
	// class it matched (their also_on_full checks run) and a later unmatched file does not replace the reason.
	for _, c := range []struct {
		name   string
		edit   func(*config.ByPath)
		forced bool
		files  string
		reason string
		names  string
	}{
		{"forced", nil, true, "src/ui/a.ts tools/x.sh", "forced", "ui+tools"},
		{"no-guard", func(m *config.ByPath) { m.Guard = "" }, false, "src/ui/a.ts tools/x.sh", "no-guard", "ui+tools"},
		{"forced keeps its reason beside an unmatched file", nil, true, "src/ui/a.ts package.json", "forced", "ui"},
		{"forced with no files", nil, true, "", "forced", ""},
		{"no-changes", nil, false, "", "no-changes", ""},
	} {
		m := classes(t, "")
		if c.edit != nil {
			c.edit(&m)
		}
		got := Classify(m, strings.Fields(c.files), c.forced)
		if got.Partial || got.Reason != c.reason {
			t.Errorf("%s: %s (want full:%s)", c.name, got.Mode(), c.reason)
		}
		if n := strings.Join(got.Names, "+"); n != c.names {
			t.Errorf("%s: names %q, want %q", c.name, n, c.names)
		}
	}

	// a partial class's checks: exactly one entry of that name
	m := classes(t, `[{"name": "same", "paths": ["a/**"], "run": ["x"]}, {"name": "same", "paths": ["b/**"], "run": ["y"]},
		{"name": "one", "paths": ["c/**"], "run": ["z", "w"]}, {"name": "empty", "paths": ["d/**"], "run": [""]}]`)
	for name, want := range map[string]string{"same": "", "one": "z w", "empty": "", "nope": ""} {
		got, ok := classChecks(m, name)
		if strings.Join(got, " ") != want || ok != (want != "") {
			t.Errorf("classChecks(%s) = %q %v, want %q", name, got, ok, want)
		}
	}
}

// counts: each top-level alternative of checks.output.summary, summed over the parts of a chained command (axis: a RED
// with only the last part's '3290 pass, 1 fail' hid the others).
func TestCounts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ re, out, want string }{
		{"[0-9]+ pass|[0-9]+ fail", "1 pass\n9 pass\n0 fail\n", "10 pass, 0 fail"},
		{"[0-9]+ pass|[0-9]+ fail", "3290 pass\n1 fail\ntypecheck ok\n12 pass\n0 fail\n", "3302 pass, 1 fail"},
		{"[0-9]+ pass|[0-9]+ fail", "no counts\n", "rc=5"},
		{"", "7 pass\n", "rc=5"},
		{`(ok|done) \(([0-9]+)\)|[0-9]+ skipped`, "ok (2)\ndone (3)\n4 skipped\n", "done (5), 4 skipped"},
		{`Tests: +[0-9]+ passed`, "Tests:  4 passed\n", "Tests:  4 passed"},
	} {
		s := &session{Options: Options{Cfg: &config.Config{Data: config.Data{Checks: config.Checks{Output: config.Output{Summary: c.re}}}}}}
		if got := s.counts(output{text: c.out, rc: 5}); got != c.want {
			t.Errorf("counts(%q, %q) = %q, want %q", c.re, c.out, got, c.want)
		}
	}
}

// obor-kit's own merge.by_path.rules: docs-only merges are
// partial neutral (guard only); Go-only merges partial go and run check_affected (the same heavy gate on the affected
// packages); skills/, templates/, hooks/, .claude-plugin/, README.md, bin/obor, githooks/ and
// opencode/ partial readers and run check_affected (tools/affected adds the packages that read them); web/src/lib/testdata/
// partial captures and run check_web and check_affected; web/src/ and the committed internal/web/dist partial web and
// run check_web; the kit's release tooling (Makefile, scripts/, install.sh, RELEASING.md, the marketplace,
// tests/release/) partial release and runs check_release; two of them in one merge are partial with both names (config
// order) and run both checks; every other file still runs the full check, which then runs captures', web's and
// release's checks too (also_on_full).
func TestOborKitConfig(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("../..")
	cfg, err := config.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.ByPath()
	if got := Classify(m, []string{"docs/tasks/T-75.md", "CLAUDE.md", "AGENTS.md", "BACKLOG.md"}, false).Mode(); got != "partial:neutral" {
		t.Errorf("docs-only merge: %s", got)
	}
	for _, c := range []struct {
		class, checks string
		files         [][]string
	}{
		{"go", "check_affected", [][]string{
			{"internal/app/loop.go", "internal/app/loop_test.go"},
			{"internal/app/loop.go", "cmd/obor/main.go", "internal/checks/merge.go", "docs/tasks/T-75.md"},
			{"tools/affected/main.go"}, // the kit's Go tool is Go code the gate tests
			// the kit's test trees that run through go test: class go, no full suite (tests/release is class release)
			{"tests/budget.json"}, {"tests/budget/budget.go"}, {"tests/conformance/live.go"}, {"tests/upgrade/upgrade_test.go"},
		}},
		{"readers", "check_affected", [][]string{
			{"skills/lead/SKILL.md"}, {"templates/agents/worker.md"}, {"hooks/hooks.json"},
			{".claude-plugin/plugin.json"}, {"README.md"}, {"bin/obor"}, {"githooks/pre-commit"}, {"opencode/obor.js"},
			{"skills/lead/SKILL.md", "templates/agents/worker.md", "docs/tasks/T-75.md"},
		}},
		{"web", "check_web", [][]string{
			{"web/src/lib/format.ts"}, {"internal/web/dist/index.html"},
			{"web/src/pages/Project.svelte", "internal/web/dist/source.sha256"},
		}},
		{"captures", "check_web check_affected", [][]string{
			{"web/src/lib/testdata/questions/claude-question-last.txt"},
		}},
		{"release", "check_release", [][]string{
			{"Makefile"}, {"scripts/release"}, {"install.sh"}, {"RELEASING.md"},
			{".claude-plugin/marketplace.json"}, {"tests/release/release_test.go"},
			{"Makefile", "docs/tasks/T-75.md"},
		}},
	} {
		for _, files := range c.files {
			got := Classify(m, files, false)
			if got.Mode() != "partial:"+c.class {
				t.Errorf("%v: %s (want partial:%s)", files, got.Mode(), c.class)
				continue
			}
			if checks, ok := classChecks(m, got.String()); !ok || strings.Join(checks, " ") != c.checks {
				t.Errorf("%v: class checks %v ok %v (want %s)", files, checks, ok, c.checks)
			}
		}
	}
	// A merge in two classes is partial, named in config order, and runs both classes' checks.
	for _, c := range []struct{ files, class, checks string }{
		{"internal/app/loop.go Makefile", "go+release", "check_affected check_release"},
		{"Makefile skills/lead/SKILL.md", "release+readers", "check_release check_affected"},
		{"internal/app/loop.go web/src/lib/format.ts", "web+go", "check_web check_affected"},
	} {
		files := strings.Fields(c.files)
		got := Classify(m, files, false)
		if got.Mode() != "partial:"+c.class {
			t.Errorf("%v: %s (want partial:%s)", files, got.Mode(), c.class)
			continue
		}
		var checks []string
		for _, name := range got.Names {
			cs, ok := classChecks(m, name)
			if !ok {
				t.Errorf("%v: class %s has no unique checks entry", files, name)
				continue
			}
			checks = append(checks, cs...)
		}
		if got := strings.Join(checks, " "); got != c.checks {
			t.Errorf("%v: checks %q, want %q", files, got, c.checks)
		}
	}
	// Anything no class names still runs the full suite, alone and beside a class's file.
	for _, f := range []string{"go.mod", "go.sum", "web/package.json", "tests/README.md"} {
		if c := Classify(m, []string{f}, false); c.Partial {
			t.Errorf("%s: %s (want a full merge)", f, c.Mode())
		}
		if c := Classify(m, []string{"internal/app/loop.go", f, "docs/tasks/T-75.md"}, false); c.Partial {
			t.Errorf("%s beside Go files: %s (want a full merge)", f, c.Mode())
		}
	}
	// A full merge keeps the classes it matched, and captures, web and release mark themselves also_on_full: the
	// kit's own capture, web or release files still run their checks beside an unmatched one or a forced full; go's
	// do not.
	for _, c := range []struct {
		files, name, checks, mode string
		forced                    bool
	}{
		{"Makefile go.mod", "release", "check_release", "full:unmatched go.mod", false},
		{"web/src/lib/format.ts go.mod", "web", "check_web", "full:unmatched go.mod", false},
		{"internal/app/loop.go go.mod", "go", "", "full:unmatched go.mod", false},
		{"web/src/lib/testdata/questions/claude-question-last.txt go.mod", "captures", "check_web check_affected", "full:unmatched go.mod", false},
		{"web/src/lib/testdata/questions/claude-question-last.txt", "captures", "check_web check_affected", "full:forced", true},
	} {
		files := strings.Fields(c.files)
		got := Classify(m, files, c.forced)
		if got.Partial || got.Mode() != c.mode {
			t.Errorf("%v: %s (want %s)", files, got.Mode(), c.mode)
			continue
		}
		if n := strings.Join(got.Names, "+"); n != c.name {
			t.Errorf("%v: full names %q, want %q", files, n, c.name)
		}
		if cs := withFullChecks(m, c.name); strings.Join(cs, " ") != c.checks {
			t.Errorf("%v: also_on_full checks %q, want %q", files, cs, c.checks)
		}
	}
}
