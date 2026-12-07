package agents

import "strings"

// NumberedRead is the keys face's read of a dialog no question reader reads (Codex's, a permission or trust dialog's)
// from its screen's rows: the last run of choices numbered 1, 2, 3… (each choice's digit, label and second line) and
// Cursor, the digit of the one choice a cursor glyph marks (Claude's `❯`, Codex's `›`, agy's `>`; 0: none, or two).
// It reads text only and knows no kind: a highlight drawn in colour alone (OpenCode's) is not told. Between two
// choices a row may be the first one's second line (text indented past its digit's column) or a rule; any other row
// ends the run. ok false: no numbered choice on the rows. The read takes no action (Actions none): a choice is its
// digit, pressed as a key.
func NumberedRead(rows []string) (DialogRead, bool) {
	type choice struct {
		line    numberedLine
		seconds []string
	}
	var run []choice
	open := false    // the run takes a next choice or second line
	inSecond := true // the row before was the last choice or its second line (no rule since)
	for _, r := range rows {
		body := ungutter(r)
		l, isChoice := parseNumbered(body)
		if isChoice && l.digit == 1 {
			run = []choice{{line: l}}
			open, inSecond = true, true
			continue
		}
		if !open {
			continue
		}
		prev := &run[len(run)-1]
		if isChoice && l.digit == prev.line.digit+1 {
			run = append(run, choice{line: l})
			inSecond = true
			continue
		}
		if isRuleRow(r) {
			inSecond = false
			continue
		}
		text := strings.TrimSpace(body)
		indent := len([]rune(body)) - len([]rune(strings.TrimLeft(body, " ")))
		if !isChoice && inSecond && text != "" && indent > prev.line.at {
			prev.seconds = append(prev.seconds, text)
			continue
		}
		open = false
	}
	if len(run) == 0 {
		return DialogRead{}, false
	}
	var read DialogRead
	marked := 0
	for _, c := range run {
		read.Choices = append(read.Choices, ReadChoice{Digit: c.line.digit, Label: c.line.label,
			Second: strings.Join(c.seconds, " ")})
		if c.line.mark {
			marked++
			read.Cursor = c.line.digit
		}
	}
	if marked != 1 {
		read.Cursor = 0
	}
	return read, true
}

// numberedLine is one choice row of a numbered dialog: at, the rune column of its digit; mark, a cursor glyph is
// before it; its digit (1-9) and label.
type numberedLine struct {
	at    int
	mark  bool
	digit int
	label string
}

// parseNumbered is the choice row r (a gutter already blanked): an indent, an optional cursor glyph (`❯`, `›`, `>`)
// and spaces, `N.` with N 1-9, spaces, a label; ok false for any other row.
func parseNumbered(r string) (numberedLine, bool) {
	rest := strings.TrimLeft(r, " ")
	var l numberedLine
	for _, mark := range []string{"❯", "›", ">"} {
		if after, ok := strings.CutPrefix(rest, mark); ok && strings.HasPrefix(after, " ") {
			l.mark, rest = true, strings.TrimLeft(after, " ")
			break
		}
	}
	if len(rest) < 3 || rest[0] < '1' || rest[0] > '9' || rest[1] != '.' || rest[2] != ' ' {
		return numberedLine{}, false
	}
	l.digit = int(rest[0] - '0')
	l.label = strings.TrimRight(strings.TrimLeft(rest[2:], " "), " ")
	if l.label == "" {
		return numberedLine{}, false
	}
	l.at = len([]rune(r)) - len([]rune(rest))
	return l, true
}

// ungutter is r with a leading `┃` gutter (OpenCode's) blanked, so its columns stay the screen's.
func ungutter(r string) string {
	rest := strings.TrimLeft(r, " ")
	if after, ok := strings.CutPrefix(rest, "┃"); ok {
		return r[:len(r)-len(rest)] + " " + after
	}
	return r
}

// ruleGlyphs are the horizontal line glyphs a dialog's rule is drawn with.
const ruleGlyphs = "─━═▀▄╌"

// isRuleRow: r holds a horizontal line glyph and nothing but such glyphs and spaces.
func isRuleRow(r string) bool {
	glyph := false
	for _, ch := range r {
		switch {
		case strings.ContainsRune(ruleGlyphs, ch):
			glyph = true
		case ch != ' ':
			return false
		}
	}
	return glyph
}
