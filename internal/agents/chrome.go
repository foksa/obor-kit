package agents

import (
	"slices"
	"strings"
)

// Chrome is a TUI's input area on a screen (Kind.Chrome): its rows From..To (0-based, To exclusive: from the area's
// top to the screen's end, its status rows included) and Draft, the text typed in the box and not sent, the frame and
// the kind's placeholder left out ("" an empty box). It is the wire's chrome too (the page's Chrome interface).
type Chrome struct {
	From  int    `json:"from"`
	To    int    `json:"to"`
	Draft string `json:"draft"`
}

// ScreenRows are a screen text's rows as the page counts them: split at "\n", a "\r" dropped, so row i is the page's
// row i (a text that ends in "\n" has an empty last row).
func ScreenRows(text string) []string {
	rows := strings.Split(text, "\n")
	for i, r := range rows {
		rows[i] = strings.ReplaceAll(r, "\r", "")
	}
	return rows
}

// BottomRows are the last n rows of rows that are not blank, each trimmed of space at both ends, the screen's bottom
// row last: the rows a kind's Dialog rule reads (a dialog's hint row at the bottom, its title and choices above).
func BottomRows(rows []string, n int) []string {
	var out []string
	for i := len(rows) - 1; i >= 0 && len(out) < n; i-- {
		if r := strings.TrimSpace(rows[i]); r != "" {
			out = append(out, r)
		}
	}
	slices.Reverse(out)
	return out
}

// ChromeOf is k's input area on the screen text: the one call every caller uses. ok false when k has no Caps.Chrome
// (such a kind is never asked), its rule finds no frame, or the area it answers is not rows of the screen (From below
// To, both within it): no rule ever fails a screen, it only finds nothing.
func ChromeOf(k Kind, text string) (c Chrome, ok bool) {
	if !k.Caps().Chrome {
		return Chrome{}, false
	}
	rows := ScreenRows(text)
	c, ok = k.Chrome(rows)
	if !ok || c.From < 0 || c.From >= c.To || c.To > len(rows) {
		return Chrome{}, false
	}
	return c, true
}
