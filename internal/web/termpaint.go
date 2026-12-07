package web

// termpaint.go: the text a stream's first paint draws, so the scrollback replayed before it leaves out the lines the
// paint already shows.

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"obor/internal/app/port"
	"obor/internal/app/shellpane"
)

// unpainted is the scrollback's lines less its last ones the first paint already shows: the longest run of its last
// lines, at most the paint's rows, whose text is the text of the paint's top rows (the pane moved them off its screen
// between the paint and the scrollback's read; the paint's next bytes move them into the view's scrollback). A line's
// text is shellpane.Strip's of a styled read: a terminal whose read is text alone is compared the same way.
func unpainted(lines, top []string) []string {
	for k := min(len(lines), len(top)); k > 0; k-- {
		tail, same := lines[len(lines)-k:], true
		for i, l := range tail {
			if shellpane.Strip(l, port.FormatANSI) != top[i] {
				same = false
				break
			}
		}
		if same {
			return lines[:len(lines)-k]
		}
	}
	return lines
}

// paintRows is the text of each row a first paint draws on a blank screen of cols×rows: text, CR, LF, BS, TAB, the
// cursor's moves, positions, save and restore, and the erases, with every other control sequence (styles, modes, OSC
// and DCS strings, charsets) dropped. A rune is one cell. A row's end is trimmed of white space, as shellpane.Strip
// trims a styled read's. Nothing when the size is not known.
func paintRows(paint []byte, cols, rows int) []string {
	if cols < 1 || rows < 1 {
		return nil
	}
	s := &screen{cols: cols, cells: make([][]rune, rows)}
	for i := range s.cells {
		s.cells[i] = s.blank()
	}
	for i := 0; i < len(paint); {
		b := paint[i]
		switch {
		case b == 0x1b:
			i += s.escape(paint[i:])
			continue
		case b == '\r':
			s.c = 0
		case b == '\n' || b == '\v' || b == '\f':
			s.lf()
		case b == '\b':
			s.c = max(0, min(s.c, cols-1)-1)
		case b == '\t':
			s.c = min(cols-1, (s.c/8+1)*8)
		case b < 0x20 || b == 0x7f:
		default:
			r, n := utf8.DecodeRune(paint[i:])
			if r < 0x80 || r >= 0xa0 { // a C1 control is no text
				s.put(r)
			}
			i += n
			continue
		}
		i++
	}
	out := make([]string, rows)
	for i, row := range s.cells {
		out[i] = strings.TrimRightFunc(string(row), unicode.IsSpace)
	}
	return out
}

// screen is paintRows' screen: its cells, the cursor's row and column (cols: past the last column, the next rune wraps
// the line) and the saved cursor.
type screen struct {
	cols  int
	cells [][]rune
	r, c  int
	saved [2]int
}

func (s *screen) blank() []rune { return []rune(strings.Repeat(" ", s.cols)) }

// put writes r at the cursor and moves it right, wrapping the line first when the cursor is past the last column.
func (s *screen) put(r rune) {
	if s.c >= s.cols {
		s.c = 0
		s.lf()
	}
	s.cells[s.r][s.c] = r
	s.c++
}

// lf moves the cursor down a row, the screen up one at the last row.
func (s *screen) lf() {
	if s.r < len(s.cells)-1 {
		s.r++
		return
	}
	copy(s.cells, s.cells[1:])
	s.cells[len(s.cells)-1] = s.blank()
}

// to puts the cursor at row r, column c, each kept on the screen.
func (s *screen) to(r, c int) {
	s.r, s.c = max(0, min(r, len(s.cells)-1)), max(0, min(c, s.cols-1))
}

// erase blanks row r's cells from column from up to column to (not included).
func (s *screen) erase(r, from, to int) {
	for c := max(0, from); c < min(to, s.cols); c++ {
		s.cells[r][c] = ' '
	}
}

// escape takes the escape sequence b starts with (b[0] is ESC): its length. An unterminated one runs to the end of b.
func (s *screen) escape(b []byte) int {
	if len(b) < 2 {
		return len(b)
	}
	switch b[1] {
	case '[':
		return s.csi(b)
	case ']', 'P', 'X', '^', '_': // a string, ended by ST (ESC \) or, for OSC, BEL
		for i := 2; i < len(b); i++ {
			if b[i] == 0x07 {
				return i + 1
			}
			if b[i] == 0x1b && i+1 < len(b) && b[i+1] == '\\' {
				return i + 2
			}
		}
		return len(b)
	case '(', ')', '*', '+':
		return min(3, len(b))
	case '7':
		s.saved = [2]int{s.r, s.c}
	case '8':
		s.to(s.saved[0], s.saved[1])
	case 'D':
		s.lf()
	case 'E':
		s.c = 0
		s.lf()
	case 'M':
		if s.r > 0 {
			s.r--
		} else {
			copy(s.cells[1:], s.cells)
			s.cells[0] = s.blank()
		}
	case 'c':
		for i := range s.cells {
			s.cells[i] = s.blank()
		}
		s.r, s.c = 0, 0
	}
	return 2
}

// csi takes the CSI sequence b starts with (ESC [, parameter bytes, intermediate bytes, a final byte): its length.
// A private one (its parameters start with ?, <, = or >) changes no cell.
func (s *screen) csi(b []byte) int {
	i := 2
	for i < len(b) && b[i] >= 0x20 && b[i] <= 0x3f {
		i++
	}
	if i >= len(b) {
		return len(b)
	}
	params, final := string(b[2:i]), b[i]
	if params != "" && strings.ContainsRune("?<=>", rune(params[0])) {
		return i + 1
	}
	ps := strings.Split(params, ";")
	p := func(n, def int) int {
		if n >= len(ps) {
			return def
		}
		v, err := strconv.Atoi(ps[n])
		if err != nil {
			return def
		}
		return v
	}
	move := max(1, p(0, 1))
	switch final {
	case 'H', 'f':
		s.to(max(1, p(0, 1))-1, max(1, p(1, 1))-1)
	case 'A':
		s.to(s.r-move, s.c)
	case 'B', 'e':
		s.to(s.r+move, s.c)
	case 'C', 'a':
		s.to(s.r, s.c+move)
	case 'D':
		s.to(s.r, min(s.c, s.cols-1)-move)
	case 'E':
		s.to(s.r+move, 0)
	case 'F':
		s.to(s.r-move, 0)
	case 'G', '`':
		s.to(s.r, move-1)
	case 'd':
		s.to(move-1, s.c)
	case 'J':
		switch p(0, 0) {
		case 0:
			s.erase(s.r, s.c, s.cols)
			for r := s.r + 1; r < len(s.cells); r++ {
				s.cells[r] = s.blank()
			}
		case 1:
			s.erase(s.r, 0, s.c+1)
			for r := 0; r < s.r; r++ {
				s.cells[r] = s.blank()
			}
		case 2, 3:
			for r := range s.cells {
				s.cells[r] = s.blank()
			}
		}
	case 'K':
		switch p(0, 0) {
		case 0:
			s.erase(s.r, s.c, s.cols)
		case 1:
			s.erase(s.r, 0, s.c+1)
		case 2:
			s.erase(s.r, 0, s.cols)
		}
	case 'X':
		s.erase(s.r, s.c, s.c+move)
	case 's':
		s.saved = [2]int{s.r, s.c}
	case 'u':
		s.to(s.saved[0], s.saved[1])
	}
	return i + 1
}
