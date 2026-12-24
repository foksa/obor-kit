package treescan

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// survey is one surveyed path of the Makefile's -reads map (AFFECTED_READS, passed to tools/affected): the roots its
// packages live under, the regexps that find a package reading the path in its .go files, the packages matched only by
// a mention (dir → why), and whether this test itself is a reader (readers_test.go is skipped by the walk).
type survey struct {
	glob    string
	roots   []string
	markers []string
	exempt  map[string]string
	self    bool
}

// The surveyed paths: skills, templates, hooks and .claude-plugin, the shared captures and testdata, and the docs,
// config and kit files packages read by path. The map names each per path; a package that reads one and is in none of
// their lines would run no test on a change to it, and a listed package with no reader is dead weight. This file is
// skipped, its tables name the paths without reading them. README.md, bin/**, githooks/**, opencode/** and pi/** are
// named by too many packages as plain words to survey by grep: their lines are the map's own.
var surveys = []survey{
	{"skills/**", []string{"cmd", "internal"}, []string{`"skills"`, `"skills/`}, map[string]string{
		"internal/agents": "agents.go names the user's skills dir (UserSkills), not the kit's skills/",
		"internal/config": "validate_test.go's merge fixture names a skills rule; it reads no skill file",
		"internal/checks": "classify_test.go lists the kit's paths for the classifier; it reads no skill file",
	}, false},
	{"templates/**", []string{"cmd", "internal"}, []string{`"templates"`, `"templates/`}, map[string]string{
		"internal/checks": "classify_test.go lists the kit's paths for the classifier; it reads no template",
	}, false},
	{"hooks/**", []string{"cmd", "internal"}, []string{`"hooks"`, `"hooks/`}, map[string]string{
		"internal/config": "validate_test.go's fixture settings file names hooks; it reads no kit hooks file",
		"internal/setup":  "plugin.go reads the project repo's .git/hooks and mcp.go the hooks registration label; no kit hooks/hooks.json read",
	}, false},
	{".claude-plugin/**", []string{"cmd", "internal"}, []string{`\.claude-plugin`}, map[string]string{
		"internal/checks": "classify_test.go lists the plugin paths for the classifier; it reads no plugin file",
	}, false},
	{"tests/conformance/testdata/waits/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`conformance[^\n]*testdata[^\n]*waits`}, map[string]string{
		"tools/affected": "main_test.go names a waits capture as test input; it opens no file there",
	}, false},
	{"tests/conformance/testdata/question/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`conformance[^\n]*testdata[^\n]*question`}, nil, false},
	{"tests/conformance/testdata/guard/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`conformance[^\n]*testdata[^\n]*guard`}, nil, false},
	{"web/src/lib/testdata/dialogs/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`lib[^\n]*testdata[^\n]*dialogs`}, map[string]string{
		"tools/affected": "main_test.go names a dialog capture as test input; it opens no file there",
	}, false},
	{"web/src/lib/testdata/questions/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`lib[^\n]*testdata[^\n]*questions`}, map[string]string{
		"internal/checks": "classify_test.go lists a capture path for the classifier; it reads no capture",
	}, false},
	{"web/src/lib/testdata/screens/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`lib[^\n]*testdata[^\n]*screens`}, nil, false},
	{"web/**", []string{"cmd", "internal", "kinds", "tools"}, []string{
		`webSource`,
		`"\.\.", "\.\.", "web"\)`,
		`"web", "src", "lib"\)`,
		`"web", "src", "(client|pages)"`,
		`"web", "src", "app\.css"`,
	}, nil, false},
	{"internal/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`pluginRoot, "internal"`}, nil, false},
	{"docs/agents/**", []string{"cmd", "internal", "kinds", "tools"}, []string{`"docs", "agents"`}, nil, false},
	{"docs/state-model.md", []string{"cmd", "internal", "kinds", "tools"}, []string{`"state-model\.md"`}, nil, false},
	{"docs/module-map.md", []string{"cmd", "internal", "kinds", "tools"}, []string{`"module-map\.md"`}, nil, false},
	{"docs/UPGRADE-v*.md", []string{"cmd", "internal", "kinds", "tools"}, []string{`"UPGRADE-v`}, nil, false},
	{"AGENTS.md", []string{"cmd", "internal", "kinds", "tools"}, []string{`"docs/agents", "AGENTS\.md"`}, nil, false},
	{"VERSION", []string{"cmd", "internal", "kinds", "tools"}, []string{`filepath\.Join\([^)]*"VERSION"\)|"bin/\*", "VERSION"`}, nil, false},
	{"Makefile", []string{"cmd", "internal", "kinds", "tools"}, []string{
		`treeFile\(t, "Makefile"\)`,
		`readerMap\(filepath\.Join\(repo, "Makefile"\)\)`,
		`filepath\.Join\("\.\.", "\.\.", "Makefile"\)`,
	}, nil, true},
	{".agents/hooks.json", []string{"cmd", "internal", "kinds", "tools"}, []string{`"\.\.", "\.\.", "\.\.", kind\.HooksFile`}, nil, false},
	{".obor/config.json", []string{"cmd", "internal", "kinds", "tools"}, []string{`config\.Load\(repo\)`}, nil, false},
	{"macos/obor.app/Contents/Info.plist", []string{"cmd", "internal", "kinds", "tools"}, []string{`"macos", "obor\.app"`}, nil, false},
	{"tests/budget.json", []string{"tests"}, []string{`"tests", "budget\.json"`}, nil, false},
}

func TestOborKitReaders(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("../../..")
	reads, err := readerMap(filepath.Join(repo, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range surveys {
		listed, ok := reads[s.glob]
		if !ok {
			t.Fatalf("precondition: no -reads %s in the Makefile's AFFECTED_READS", s.glob)
		}
		matched, err := surveyReaders(repo, s)
		if err != nil {
			t.Fatal(err)
		}
		for p := range matched {
			if why, ok := s.exempt[p]; ok {
				if slices.Contains(listed, p) {
					t.Errorf("%s: %s is in that -reads line and exempt (%s): drop one", s.glob, p, why)
				}
				continue
			}
			if !slices.Contains(listed, p) {
				t.Errorf("%s: %s reads it: add it to that -reads line in the Makefile's AFFECTED_READS, with its note in the comment above", s.glob, p)
			}
		}
		for p, why := range s.exempt {
			if !matched[p] {
				t.Errorf("%s: %s is exempt (%s) but no Go file names it: drop the exemption", s.glob, p, why)
			}
		}
		for _, p := range listed {
			if !matched[p] {
				t.Errorf("%s: %s is in that -reads line of the Makefile but no Go file names it: drop it", s.glob, p)
			}
		}
	}
}

// surveyReaders is the package dirs whose .go files s's markers match under its roots.
func surveyReaders(repo string, s survey) (map[string]bool, error) {
	res := make([]*regexp.Regexp, len(s.markers))
	for i, m := range s.markers {
		re, err := regexp.Compile(m)
		if err != nil {
			return nil, err
		}
		res[i] = re
	}
	found := map[string]bool{}
	for _, root := range s.roots {
		err := filepath.WalkDir(filepath.Join(repo, root), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || d.Name() == "readers_test.go" {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			text := string(b)
			for _, re := range res {
				if !re.MatchString(text) {
					continue
				}
				rel, err := filepath.Rel(repo, filepath.Dir(p))
				if err != nil {
					return err
				}
				found[filepath.ToSlash(rel)] = true
				break
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if s.self {
		found["internal/checks/treescan"] = true
	}
	return found, nil
}

// readerMap is the Makefile's -reads entries: glob → the packages (module-relative dirs) named for it. An empty map
// when the Makefile has none.
func readerMap(path string) (map[string][]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string][]string{}
	for _, f := range regexp.MustCompile(`-reads '([^'=]+)=([^']+)'`).FindAllStringSubmatch(string(b), -1) {
		m[f[1]] = append(m[f[1]], strings.Split(f[2], ",")...)
	}
	return m, nil
}
