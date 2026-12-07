package web

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// A pane of output lines L1..L12 on a 4-row screen: its first paint drew L5..L8, then the pane moved k lines off its
// screen before the scrollback's read (L1..L4+k). The scrollback replayed before the paint is L1..L4 for every k up to
// the paint's height (the paint and its next bytes bring the rest); with no overlap it is replayed as read.
func TestUnpaintedAdvancedPane(t *testing.T) {
	line := func(n int) string { return fmt.Sprintf("\x1b[3%dmL%d\x1b[0m output", n%8, n) } // styled as herdr's read
	lines := func(from, to int) []string {
		var ls []string
		for n := from; n <= to; n++ {
			ls = append(ls, line(n))
		}
		return ls
	}
	var paint strings.Builder
	paint.WriteString("\x1b[?25l\x1b[H\x1b[2J")
	for r, n := range []int{5, 6, 7, 8} {
		fmt.Fprintf(&paint, "\x1b[%d;1H\x1b[1mL%d\x1b[0m output\x1b[K", r+1, n)
	}
	top := paintRows([]byte(paint.String()), 20, 4)
	if want := []string{"L5 output", "L6 output", "L7 output", "L8 output"}; !reflect.DeepEqual(top, want) {
		t.Fatalf("the paint's rows %q, want %q", top, want)
	}
	for _, k := range []int{0, 1, 3, 4} {
		history := lines(1, 4+k)
		if got, want := unpainted(history, top), lines(1, 4); !reflect.DeepEqual(got, want) {
			t.Errorf("advanced by %d: replayed %q, want %q (no line the paint shows)", k, got, want)
		}
	}
	other := paintRows([]byte("\x1b[H\x1b[2J  menu\r\n> choice"), 20, 4) // a full-screen program's paint
	if got := unpainted(lines(1, 6), other); !reflect.DeepEqual(got, lines(1, 6)) {
		t.Errorf("no overlap: replayed %q, want the scrollback unchanged", got)
	}
	if got := unpainted(lines(5, 6), top); len(got) != 0 {
		t.Errorf("a scrollback the paint shows all of: replayed %q, want nothing", got)
	}
}

// paintRows: the text of each row a paint draws, from the sequences a full frame uses.
func TestPaintRows(t *testing.T) {
	for _, c := range []struct {
		name, paint string
		cols, rows  int
		want        []string
	}{
		{"rows by CR LF, styles dropped", "\x1b[1;31mone\x1b[0m\r\ntwo\r\n", 10, 3, []string{"one", "two", ""}},
		{"rows by position", "\x1b[3;2Hc\x1b[1;1Ha\x1b[2Hb", 10, 3, []string{"a", "b", " c"}},
		{"a cursor forward is spaces", "a\x1b[3Cb", 10, 1, []string{"a   b"}},
		{"a line erased to its end", "abcdef\x1b[1;3H\x1b[K", 10, 1, []string{"ab"}},
		{"the screen cleared", "old\x1b[2J\x1b[Hnew", 10, 1, []string{"new"}},
		{"a long line wraps", "abcdefg", 4, 2, []string{"abcd", "efg"}},
		{"more lines than rows scroll the screen", "1\r\n2\r\n3\r\n4", 4, 2, []string{"3", "4"}},
		{"strings and modes dropped", "\x1b]0;title\x07\x1b[?2004h\x1b(Bx\x1bP1$r\x1b\\y", 10, 1, []string{"xy"}},
		{"a saved cursor restored", "\x1b7ab\r\ncd\x1b8X", 10, 2, []string{"Xb", "cd"}},
		{"runes are cells", "héllo─", 10, 1, []string{"héllo─"}},
		{"no size", "x", 0, 0, nil},
	} {
		if got := paintRows([]byte(c.paint), c.cols, c.rows); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
