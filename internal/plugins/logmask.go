package plugins

import (
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"obor/internal/project"
)

// A plugin can print its own token, so pluginLog writes its output through a mask: the log files and state.json hold
// text with every stored secret as dots.

// mask finds secrets in a plugin's output.
type mask struct {
	forms   [256][]string // what is hidden, by its first byte
	longest int           // the longest form's bytes
	all     bool          // the secrets are not known, so all text is hidden
}

// newMask hides each of secrets, each of its lines by itself: as it is, as a URL or a quoted string holds it, and all of
// these as cleaned text.
func newMask(secrets []string) *mask {
	m := &mask{}
	seen := map[string]bool{"": true}
	add := func(form string) {
		if !seen[form] {
			seen[form] = true
			m.forms[form[0]] = append(m.forms[form[0]], form)
			m.longest = max(m.longest, len(form))
		}
	}
	for _, secret := range secrets {
		for line := range strings.Lines(secret) {
			for _, part := range []string{strings.TrimSpace(line), strings.TrimSpace(plain(line))} {
				quoted := strconv.Quote(part)
				add(spaced(part))
				add(url.QueryEscape(part))
				add(url.PathEscape(part))
				add(quoted[1 : len(quoted)-1])
			}
		}
	}
	return m
}

// hide is the text s of one line as the log holds it: plain, each secret in it as dots. Its first hidden bytes are
// dots too. open: the line goes on after s. rest is then the end of s that is not in shown, because a secret or an
// escape sequence can begin there, and the next call's s begins with it and has the first next bytes hidden.
func (m *mask) hide(s string, hidden int, open bool) (shown, rest string, next int) {
	if open {
		s, rest = cutRune(s)
	}
	s = spaced(s)
	// Two views are searched: s itself, as an escape sequence can swallow a secret's first character, and s cleaned, as
	// one can stand inside a secret.
	dots := make([]bool, len(s))
	cover(dots, 0, min(hidden, len(s)))
	m.find(s, func(from, to int) { cover(dots, from, to) })
	var rs []rune
	var at []int // where each rune begins
	for i, r := range s {
		rs, at = append(rs, r), append(at, i)
	}
	at = append(at, len(s))
	kept, unended := cleanRunes(rs)
	end := len(s) // of what is shown
	if open && unended < len(rs) {
		end = at[unended]
		kept, _ = cleanRunes(rs[:unended])
	}
	var text strings.Builder
	var from []int // where each byte of text is in s
	for _, i := range kept {
		for k := at[i]; k < at[i+1]; k++ {
			text.WriteByte(s[k])
			from = append(from, k)
		}
	}
	clean := text.String()
	m.find(clean, func(a, b int) { cover(dots, from[a], from[b-1]+1) })
	if open {
		end = min(end, m.begins(s))
		if i := m.begins(clean); i < len(clean) {
			end = min(end, from[i])
		}
	}

	var out strings.Builder
	was := false
	for i, k := range from {
		if k >= end {
			break
		}
		if dots[k] && !was {
			out.WriteString("•••")
		} else if !dots[k] {
			out.WriteByte(clean[i])
		}
		was = dots[k]
	}
	for next = max(0, hidden-end); end+next < len(s) && dots[end+next]; {
		next++
	}
	held := s[end:]
	if len(held) > maxHeld/2 { // escape sequences alone could make it any length
		held = plain(held)
		next = min(next, len(held))
	}
	rest = held + rest
	if m.all {
		next = math.MaxInt // a secret can go on in the rest of the line
	}
	return out.String(), rest, next
}

// find calls found with each place in s that holds a secret.
func (m *mask) find(s string, found func(from, to int)) {
	if m.all {
		if s != "" {
			found(0, len(s))
		}
		return
	}
	for i := range len(s) {
		longest := 0
		for _, form := range m.forms[s[i]] {
			if len(form) > longest && strings.HasPrefix(s[i:], form) {
				longest = len(form)
			}
		}
		if longest > 0 {
			found(i, i+longest)
		}
	}
}

// begins is where the end of s starts that can be the beginning of a secret: len(s) for none.
func (m *mask) begins(s string) int {
	for i := max(0, len(s)-m.longest+1); i < len(s); i++ {
		for _, form := range m.forms[s[i]] {
			if len(form) > len(s)-i && strings.HasPrefix(form, s[i:]) {
				return i
			}
		}
	}
	return len(s)
}

// cover sets dots from from to to.
func cover(dots []bool, from, to int) {
	for i := from; i < to; i++ {
		dots[i] = true
	}
}

// cutRune is s without the bytes at its end that begin a character, and these.
func cutRune(s string) (whole, begun string) {
	for i := len(s) - 1; i >= max(0, len(s)-utf8.UTFMax); i-- {
		if utf8.RuneStart(s[i]) {
			if !utf8.FullRuneInString(s[i:]) {
				return s[:i], s[i:]
			}
			break
		}
	}
	return s, ""
}

// secretsIn is the secrets in values.
func secretsIn(values Values) []string {
	var secrets []string
	for _, v := range values {
		if s, ok := v.(Secret); ok {
			secrets = append(secrets, s.Reveal())
		}
	}
	return secrets
}

// storedSecrets is the secrets in raw, e's settings file. A key that the manifest does not declare can have been a
// secret in another version of it, so its text counts, and without a manifest every text does.
func storedSecrets(env project.Env, e Entry, raw map[string]json.RawMessage) []string {
	m, _, err := EntryManifest(env, e, "")
	if err != nil {
		m = Manifest{}
	}
	decl := settingsByKey(m)
	var secrets []string
	for key, value := range raw {
		s, declared := decl[key]
		if declared && s.Type != TypeSecret {
			continue
		}
		var text string
		if json.Unmarshal(value, &text) == nil {
			secrets = append(secrets, text)
		} else if declared { // written by hand as another type
			secrets = append(secrets, string(value))
		}
	}
	return secrets
}

// spaced is s as valid text, its tabs as spaces.
func spaced(s string) string { return strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\t", "  ") }

// plain is a line of a plugin's output as text to show: spaced and cleaned.
func plain(s string) string { return Clean(spaced(s)) }
