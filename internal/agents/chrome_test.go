package agents_test

import (
	"slices"
	"testing"

	"obor/internal/agents"
)

// frameKind is a kind whose Chrome answers c, ok as given, noting the rows it was asked with.
type frameKind struct {
	agents.Kind
	caps  agents.Caps
	c     agents.Chrome
	ok    bool
	asked []string
}

func (k *frameKind) Caps() agents.Caps { return k.caps }
func (k *frameKind) Chrome(rows []string) (agents.Chrome, bool) {
	k.asked = rows
	return k.c, k.ok
}

// ChromeOf asks the kind with the screen's rows as the page counts them (a "\r" dropped, a final "\n" an empty last
// row) and keeps an area within them; a kind without Caps.Chrome is never asked, and an area the kind does not find
// or that is no rows of the screen is none.
func TestChromeOf(t *testing.T) {
	const text = "top\r\n─\n❯ hi\n─\n"
	rows := []string{"top", "─", "❯ hi", "─", ""}
	for _, c := range []struct {
		name string
		caps bool
		c    agents.Chrome
		ok   bool
		want bool
	}{
		{"an area of the screen", true, agents.Chrome{From: 1, To: 5, Draft: "hi"}, true, true},
		{"a kind without the call", false, agents.Chrome{From: 1, To: 5}, true, false},
		{"no frame found", true, agents.Chrome{}, false, false},
		{"past the screen's end", true, agents.Chrome{From: 1, To: 6}, true, false},
		{"an empty area", true, agents.Chrome{From: 3, To: 3}, true, false},
		{"a negative top", true, agents.Chrome{From: -1, To: 2}, true, false},
	} {
		k := &frameKind{caps: agents.Caps{Chrome: c.caps}, c: c.c, ok: c.ok}
		got, ok := agents.ChromeOf(k, text)
		if !c.caps {
			if k.asked != nil {
				t.Errorf("%s: the kind was asked", c.name)
			}
		} else if !slices.Equal(k.asked, rows) {
			t.Errorf("%s: asked with %q, want %q", c.name, k.asked, rows)
		}
		if c.want && (!ok || got != c.c) || !c.want && (ok || got != agents.Chrome{}) {
			t.Errorf("%s: ChromeOf = %+v, %v; want ok %v", c.name, got, ok, c.want)
		}
	}
}
