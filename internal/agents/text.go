package agents

import (
	"regexp"
	"strings"
)

const showLineUsage = `obor: show the owner a file (an image, markdown, text, one self-contained HTML page) with obor show <file> [--title "<text>"]; several images go in one call (obor show <file> <file> …), one page that names them by letter, the first is A.`

const showLineLead = showLineUsage + ` Show only what the owner has to see or compare to decide: a prototype, a design, a choice of looks, or what they ask for. Not a task's result, a report, a review, or a screenshot that proves a change: say those in chat. Give the owner the link it prints, not the path. Not code, logs or work between agents.`

const showLineAsked = showLineUsage + ` Use it only when your spec, your brief, your role text or the owner asks for it, and put the link it prints in your report, not the path. Pictures you make to check your own work stay out. Not code, logs or work between agents.`

// ShowLine is the line an agent's session carries about obor show: the SessionStart hook's context prints it
// (guard.SessionStart), and Codex's own SessionStart hook answers with it alone (cmd/obor, codexHook). The lead alone
// may show the owner what they have to see or compare; every other role shows only when asked.
func ShowLine(role string) string {
	if role == "lead" {
		return showLineLead
	}
	return showLineAsked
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

// LastLine is text's last non-blank line, trimmed ("" none): a CLI prints a notice before the line that says what
// failed, or before the list it answered.
func LastLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

// HelpText is a --help listing read from a successful run's stdout and stderr: stdout's text, then stderr's on its own
// line when stdout did not end one (a CLI may print its listing on either stream: agy 1.5.23 prints it on stderr). Each
// empty stream is left out.
func HelpText(stdout, stderr []byte) []byte {
	if len(stdout) == 0 {
		return stderr
	}
	if len(stderr) == 0 {
		return stdout
	}
	out := make([]byte, 0, len(stdout)+len(stderr)+1)
	out = append(out, stdout...)
	if out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return append(out, stderr...)
}

// HelpOption is the text of the option flag in a --help listing: its line and the indented lines after it, up to the
// next option, joined by spaces; "" when no line starts with the flag.
func HelpOption(help, flag string) string {
	lines := strings.Split(help, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if !strings.HasPrefix(t, flag+" ") && !strings.HasPrefix(t, flag+",") && t != flag {
			continue
		}
		text := t
		for _, next := range lines[i+1:] {
			n := strings.TrimSpace(next)
			if n == "" || strings.HasPrefix(n, "-") {
				break
			}
			text += " " + n
		}
		return text
	}
	return ""
}

// helpParens is a parenthesized list in an option's text: its inside.
var helpParens = regexp.MustCompile(`\(([^()]*)\)`)

// HelpValues are the values the option flag of a --help listing names (HelpOption): its parenthesized list split on
// "," or "|" (claude's `(low, medium, high)`, agy's `(low|medium|high)`), else the text after its last colon split on
// "," (pi's `Set thinking level: off, minimal, low`); nil when the option is not listed or names no list.
func HelpValues(help, flag string) []string {
	text := HelpOption(help, flag)
	list := ""
	if m := helpParens.FindAllStringSubmatch(text, -1); m != nil {
		list = m[len(m)-1][1]
	} else if i := strings.LastIndex(text, ":"); i >= 0 {
		list = text[i+1:]
	}
	var out []string
	for _, v := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == '|' }) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
