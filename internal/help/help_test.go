package help

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"obor/internal/config"
)

// `obor kind` is a row like any other: it runs a kit kind's binary whatever kind.
func TestKindHasARow(t *testing.T) {
	t.Parallel()
	if !slices.ContainsFunc(Commands, func(c Command) bool { return c.Name == "kind" && c.Usage == "obor kind <kit kind> [args…]" }) {
		t.Errorf("Commands has no kind row, or not its usage line: %v", Commands)
	}
}

// No row's description names one agent CLI where any kind applies: obor's commands reach every kind, so a description
// naming one kind's CLI or hooks file would read as theirs alone. A kind's name is matched as a word: a short one (pi)
// is part of other words (plugin).
func TestRowsNameNoOneAgentCLI(t *testing.T) {
	t.Parallel()
	names := slices.Sorted(maps.Keys(config.KitKinds))
	if len(names) < 4 {
		t.Fatalf("precondition: the kind names %v", names)
	}
	for _, c := range Commands {
		for _, name := range names {
			if regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(name) + `\b`).MatchString(c.Desc + " " + c.Usage) {
				t.Errorf("%s: names the kind %q: %q, %q", c.Name, name, c.Usage, c.Desc)
			}
		}
	}
}

// The kit's README "First steps" has exactly the five step headings, in order (the start page and Help show them by
// position), and every fenced block in it is a command (`sh`) or a text to paste (`text`).
func TestFirstStepsHeadingsAndFences(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	sections, err := Sections(string(b))
	if err != nil {
		t.Fatalf("precondition: the kit's README sections: %v", err)
	}
	var body string
	for _, s := range sections {
		if s.Title == "First steps" {
			body = s.Body
		}
	}
	if body == "" {
		t.Fatalf("precondition: no First steps section in %q", sections)
	}
	var heads []string
	fences, inCode := 0, false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "### ") {
			heads = append(heads, strings.TrimSpace(strings.TrimPrefix(l, "### ")))
		}
		if strings.HasPrefix(l, "```") {
			if !inCode {
				fences++
				if lang := strings.TrimSpace(strings.TrimPrefix(l, "```")); lang != "sh" && lang != "text" {
					t.Errorf("First steps: a fenced block opening with %q, want sh or text:\n%s", lang, body)
				}
			}
			inCode = !inCode
		}
	}
	if fences == 0 {
		t.Fatalf("precondition: First steps has no fenced block:\n%s", body)
	}
	if inCode {
		t.Errorf("First steps: a fenced block is not closed:\n%s", body)
	}
	want := []string{
		"Install what obor needs",
		"Open your project in herdr",
		"Set up the project",
		"Answer the lead's first questions",
		"Ask for a first change",
	}
	if !slices.Equal(heads, want) {
		t.Errorf("First steps headings: %q, want %q", heads, want)
	}
}

// Intro is the first paragraph under the title: a README with no title, or a heading right after the title, has none.
func TestIntro(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, readme, want string }{
		{"the paragraph", "# obor\n\nFirst para\nsecond line.\n\n## Next\n\nx\n", "First para\nsecond line."},
		{"no title", "No title here.\n\nA paragraph.\n", ""},
		{"a heading after the title", "# obor\n\n## Install\n\nx\n", ""},
	} {
		if got := Intro(c.readme); got != c.want {
			t.Errorf("%s: Intro = %q, want %q", c.name, got, c.want)
		}
	}
}
