package shellpane

import (
	"strconv"
	"strings"
	"unicode"

	"obor/internal/app/port"
)

// Strip is a styled read of format with its escapes removed: the text the terminal's own text read shows, row for row
// (a text read is answered as it is). Rows are split by "\n" (a "\r" is dropped), a cursor-forward (CSI n C) is that
// many spaces, every other control sequence (CSI, OSC, DCS and the two-byte escapes, a charset selection's three) is
// dropped, never shown as text. Each row's end is trimmed as that terminal's text read trims it: herdr's (ansi) of
// every white space, a no-break space too; Rex's (vt) of spaces.
func Strip(styled, format string) string {
	if format == port.FormatText {
		return styled
	}
	trim := func(r string) string { return strings.TrimRight(r, " ") }
	if format == port.FormatANSI {
		trim = func(r string) string { return strings.TrimRightFunc(r, unicode.IsSpace) }
	}
	var b strings.Builder
	b.Grow(len(styled))
	for i := 0; i < len(styled); {
		c := styled[i]
		switch {
		case c == '\r':
			i++
		case c == 0x1b:
			n, spaces := escape(styled[i:])
			b.WriteString(strings.Repeat(" ", spaces))
			i += n
		default:
			b.WriteByte(c)
			i++
		}
	}
	rows := strings.Split(b.String(), "\n")
	for i, r := range rows {
		rows[i] = trim(r)
	}
	return strings.Join(rows, "\n")
}

// escape is the length of the escape sequence s starts with (s[0] is ESC) and the spaces it stands for (a CSI n C's n,
// else 0). An unterminated sequence runs to the end of s.
func escape(s string) (n, spaces int) {
	if len(s) < 2 {
		return len(s), 0
	}
	switch s[1] {
	case '[':
		end := csiEnd(s)
		if end < len(s) && s[end] == 'C' {
			return end + 1, cursorForward(s[2:end])
		}
		return min(end+1, len(s)), 0
	case ']', 'P', 'X', '^', '_':
		return stringEnd(s), 0
	case '(', ')', '*', '+':
		return min(3, len(s)), 0
	}
	return 2, 0
}

// csiEnd is the index of the final byte of the CSI sequence s starts with (ESC [, then parameter and intermediate bytes
// 0x20-0x3F), len(s) when it has none.
func csiEnd(s string) int {
	i := 2
	for i < len(s) && s[i] >= 0x20 && s[i] <= 0x3f {
		i++
	}
	return i
}

// cursorForward is the count of a CSI n C's parameter: 1 when it is empty or not a number.
func cursorForward(p string) int {
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// stringEnd is the length of the string sequence s starts with (OSC, DCS, SOS, PM, APC): up to its terminator, BEL or
// ESC \ (ST), included.
func stringEnd(s string) int {
	for i := 2; i < len(s); i++ {
		switch {
		case s[i] == 0x07:
			return i + 1
		case s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\':
			return i + 2
		}
	}
	return len(s)
}

// CutVT is a vt read's last n rows (n ≤ 0: all), each split at "\n", with what the rows above the cut left open carried
// into the first kept row: the SGR sequences since the last reset (a CSI m whose first parameter is 0 or empty) and
// the open OSC 8 link (one whose URI is not empty and no later OSC 8 closed), in that order before its text. The rows
// themselves are kept byte for byte.
func CutVT(vt string, n int) string {
	if n <= 0 {
		return vt
	}
	rows := strings.Split(vt, "\n")
	if len(rows) <= n {
		return vt
	}
	cut := len(rows) - n
	carry := openAt(strings.Join(rows[:cut], "\n"))
	return carry + strings.Join(rows[cut:], "\n")
}

// openAt is what s leaves open at its end: its SGR sequences since the last reset, then its open OSC 8 link's sequence.
func openAt(s string) string {
	var sgr []string
	link := ""
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			i++
			continue
		}
		n, _ := escape(s[i:])
		seq := s[i : i+n]
		switch {
		case isSGR(seq):
			params := seq[2 : len(seq)-1]
			first, rest, _ := strings.Cut(params, ";")
			if first == "" || first == "0" {
				sgr = sgr[:0]
				if rest != "" {
					sgr = append(sgr, seq)
				}
			} else {
				sgr = append(sgr, seq)
			}
		case strings.HasPrefix(seq, "\x1b]8;"):
			link = ""
			if linkURI(seq) != "" {
				link = seq
			}
		}
		i += n
	}
	return strings.Join(sgr, "") + link
}

// isSGR: seq is a complete CSI m (SGR) sequence with numeric parameters only.
func isSGR(seq string) bool {
	if len(seq) < 3 || seq[1] != '[' || seq[len(seq)-1] != 'm' {
		return false
	}
	return strings.Trim(seq[2:len(seq)-1], "0123456789;:") == ""
}

// linkURI is the URI of an OSC 8 sequence (ESC ] 8 ; params ; URI ST), "" when it closes a link.
func linkURI(seq string) string {
	body := strings.TrimPrefix(seq, "\x1b]8;")
	body = strings.TrimSuffix(strings.TrimSuffix(body, "\x07"), "\x1b\\")
	_, uri, _ := strings.Cut(body, ";")
	return uri
}
