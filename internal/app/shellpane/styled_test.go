package shellpane_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/app/port"
	"obor/internal/app/shellpane"
)

// screens is the probe's saved reads (docs/research/console-probes-screen.md): each terminal's styled form beside its
// text form of the same screen.
var screens = filepath.Join("..", "..", "..", "web", "src", "lib", "testdata", "screens")

// spinnerRows are the sample rows whose two reads (styled, then text) caught the agent's spinner at another frame:
// such a row may differ from its text in that one glyph, nothing else.
var spinnerRows = map[string][]int{
	"rex-claude-working.vt":   {16},
	"rex-opencode-working.vt": {1, 13},
	"rex-pi-working.vt":       {20},
}

// spinner holds the spinner frames seen in the samples: Claude's stars and the braille dots of OpenCode and pi.
func spinner(r rune) bool {
	return strings.ContainsRune("✻✽✶✳✢·*", r) || (r >= 0x2800 && r <= 0x28ff)
}

// oneFrameApart: a and b differ in one rune only, a spinner frame on both sides.
func oneFrameApart(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if len(ra) != len(rb) {
		return false
	}
	diff := 0
	for i := range ra {
		if ra[i] != rb[i] {
			if !spinner(ra[i]) || !spinner(rb[i]) {
				return false
			}
			diff++
		}
	}
	return diff == 1
}

// Every styled sample (herdr's .ansi, Rex's .vt) stripped of its escapes is its .txt, row for row. herdr's text read
// ends each row with "\n" where its ansi read separates rows by "\r\n", so the rows compared end at the last non-blank
// one on both sides.
func TestStripEverySampleIsItsText(t *testing.T) {
	formats := map[string]string{".ansi": port.FormatANSI, ".vt": port.FormatVT}
	var styled []string
	for ext := range formats {
		m, err := filepath.Glob(filepath.Join(screens, "*"+ext))
		if err != nil {
			t.Fatal(err)
		}
		styled = append(styled, m...)
	}
	// At least the probe's 33 (SC-L1's 24, Q9's Claude, Codex, OpenCode and pi drafts, and OpenCode's home screen): a
	// sample added later, with its .txt, is checked as they are.
	if len(styled) < 33 {
		t.Fatalf("found %d styled samples in %s, want at least the probe's 33", len(styled), screens)
	}
	for _, path := range styled {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(strings.TrimSuffix(path, filepath.Ext(path)) + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), "\x1b[") {
				t.Fatalf("%s carries no escape", name)
			}
			got := strings.Split(strings.TrimRight(shellpane.Strip(string(raw), formats[filepath.Ext(path)]), "\n"), "\n")
			rows := strings.Split(strings.TrimRight(string(want), "\n"), "\n")
			if len(got) != len(rows) {
				t.Errorf("%d rows, the text has %d", len(got), len(rows))
			}
			for i := range min(len(got), len(rows)) {
				switch {
				case got[i] == rows[i]:
				case containsRow(spinnerRows[name], i+1) && oneFrameApart(got[i], rows[i]):
				default:
					t.Errorf("row %d:\n got %q\nwant %q", i+1, got[i], rows[i])
				}
			}
		})
	}
}

func containsRow(rows []int, n int) bool {
	for _, r := range rows {
		if r == n {
			return true
		}
	}
	return false
}

func TestStrip(t *testing.T) {
	for _, tc := range []struct{ name, in, format, want string }{
		{"a CSI n C row: cursor forward is that many spaces", "a\x1b[3Cb\x1b[Cc", "vt", "a   b c"},
		{"SGR and OSC 8 dropped", "\x1b[0m\x1b[38;2;1;2;3m\x1b]8;id=x;https://e.com\x1b\\link\x1b]8;;\x07 x", "vt", "link x"},
		{"a cursor position dropped", "row\x1b[21;3H", "vt", "row"},
		{"a charset selection dropped", "\x1b(Bab\x1b=", "ansi", "ab"},
		{"rows end at CR LF, trailing spaces trimmed", "a  \r\nb\x1b[48;5;1m   \x1b[0m\r\n", "ansi", "a\nb\n"},
		{"ansi trims a trailing no-break space", "❯\u00a0\r\nx", "ansi", "❯\nx"},
		{"vt keeps a trailing no-break space", "❯\u00a0\r\nx", "vt", "❯\u00a0\nx"},
		{"an unterminated escape is dropped", "a\x1b]8;;https://e", "vt", "a"},
		{"a text read is answered as it is", "a  \nb", "text", "a  \nb"},
	} {
		if got := shellpane.Strip(tc.in, tc.format); got != tc.want {
			t.Errorf("%s: Strip(%q, %s) = %q, want %q", tc.name, tc.in, tc.format, got, tc.want)
		}
	}
}

// A cut below an open colour and an open link carries both into its first row; rows below a reset and a closed link
// carry nothing; the kept rows are unchanged.
func TestCutVTCarriesOpenColourAndLink(t *testing.T) {
	const link = "\x1b]8;id=1;https://example.com/a\x1b\\"
	vt := "\x1b[1mtop\x1b[0m\r\n" +
		"\x1b[38;5;1mred " + link + "start\r\n" +
		"still red and linked\r\n" +
		"end\x1b]8;;\x1b\\\x1b[0m"
	if got, want := shellpane.CutVT(vt, 2), "\x1b[38;5;1m"+link+"still red and linked\r\nend\x1b]8;;\x1b\\\x1b[0m"; got != want {
		t.Errorf("cut to 2 rows:\n got %q\nwant %q", got, want)
	}
	if got, want := shellpane.CutVT(vt, 3), "\x1b[38;5;1mred "+link+"start\r\nstill red and linked\r\nend\x1b]8;;\x1b\\\x1b[0m"; got != want {
		t.Errorf("cut below a reset carries nothing:\n got %q\nwant %q", got, want)
	}
	if got := shellpane.CutVT(vt, 0); got != vt {
		t.Errorf("no cut (0) = %q, want the read whole", got)
	}
	closed := "\x1b[1m\x1b]8;;https://e.com\x07a\x1b]8;;\x07\x1b[0;3mb\r\nc"
	if got, want := shellpane.CutVT(closed, 1), "\x1b[0;3mc"; got != want {
		t.Errorf("a closed link and a reset with a new style: got %q, want %q", got, want)
	}
}

// Every Rex sample cut at every row strips to its text's last rows: the carried sequences add no text.
func TestCutVTKeepsTheTextOfTheLastRows(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join(screens, "rex-*.vt"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no Rex samples in %s (%v)", screens, err)
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		vt := strings.TrimRight(string(raw), "\r\n")
		text := shellpane.Strip(vt, port.FormatVT)
		rows := strings.Count(text, "\n") + 1
		for n := 1; n <= rows; n++ {
			if got, want := shellpane.Strip(shellpane.CutVT(vt, n), port.FormatVT), shellpane.LastLines(text, n); got != want {
				t.Fatalf("%s cut to %d rows strips to\n%q\nwant\n%q", filepath.Base(path), n, got, want)
			}
		}
	}
}
