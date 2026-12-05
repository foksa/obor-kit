//go:build conformance

// SC-L0 and SC-L1 (SCREEN=1 with TERMINAL=herdr|hc|rex, informational: docs/research/console-probes-screen.md): what a
// screen read carries besides the text, per terminal and kind, for obor web's agent console. Each form of read the
// terminal's API offers (herdr pane.read text and ansi, hc terminal.read, Rex's format text, html and vt) is read
// through the transport obor's adapter uses (herdr's socket, hc's socket, the rex CLI's api call against the scratch
// server) and saved as it came, one file per terminal, kind, state and form, under scScreens. SC-L0 reads a shell line
// that prints every style and an OSC 8 link, so what a form keeps is known from a fixed input; SC-L1 reads an agent
// idle (after a turn that prints a link and a file path, with TURN=1), working and at a dialog (TURN=1): bytes raw and
// gzipped against the text, the SGR forms and styles, OSC 8 links, cursor sequences, the read's time, the bottom rows
// where the TUI's input area sits (its frame, prompt marker and the cursor's row), and whether the dialog's selected
// choice shows by a glyph in the text or by style alone. With SCREEN=1 a tier runs these rows in place of
// WW-L1, and the start drops the flag that keeps a kind from asking (scArgs), so its dialog can be reached.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/shellpane"
	"obor/internal/rex"
)

const scPlan = "docs/research/console-probes-screen.md"

// scScreens is where the samples go, relative to the repo root (the page's test data).
const scScreens = "web/src/lib/testdata/screens"

// screenProbe: the run asks for the screen rows (SCREEN=1).
func screenProbe() bool { return os.Getenv("SCREEN") == "1" }

// scForm is one form of a terminal's screen read: its name, the saved file's extension, and the read (the content as
// the API returned it, decoded from its JSON string).
type scForm struct {
	name, ext string
	read      func() (string, error)
}

// herdrForms are pane.read's formats on the visible screen: text (obor's read, strip_ansi true) and ansi.
func herdrForms(l *lab, pane string) []scForm {
	read := func(format string, strip bool) func() (string, error) {
		return func() (string, error) {
			r, err := l.call("pane.read", map[string]any{"pane_id": pane, "source": "visible", "format": format, "strip_ansi": strip}, 10*time.Second)
			if err != nil {
				return "", err
			}
			var text string
			if !get(r, "read.text", &text) {
				return "", fmt.Errorf("pane.read: no read.text")
			}
			return text, nil
		}
	}
	return []scForm{{"text", "txt", read("text", true)}, {"ansi", "ansi", read("ansi", false)}}
}

// hcForms is terminal.read of the screen (lines 0): text, its only form.
func hcForms(hl *hcLab, pane string) []scForm {
	return []scForm{{"text", "txt", func() (string, error) {
		r, err := hl.call("terminal.read", map[string]any{"terminal": pane, "lines": 0})
		if err != nil {
			return "", err
		}
		var text string
		if !get(r, "text", &text) {
			return "", fmt.Errorf("terminal.read: no text")
		}
		return text, nil
	}}}
}

// rexForms are the terminal block's format method (the call obor's Recent makes) in its three formats: the screen and
// the whole scrollback, trimmed; vt with the cursor and the hyperlink at it.
func rexForms(rl *rexLab, pane string) []scForm {
	read := func(args map[string]any) func() (string, error) {
		return func() (string, error) {
			o, err := rexBlockCall(rl, pane, "com.superlogical.terminal.format", args)
			if err != nil {
				return "", err
			}
			var r struct {
				Content *string `json:"content"`
			}
			if json.Unmarshal([]byte(o), &r) != nil || r.Content == nil {
				return "", fmt.Errorf("format: no content in %q", firstLine(o))
			}
			return *r.Content, nil
		}
	}
	return []scForm{
		{"text", "txt", read(map[string]any{"format": "text", "trim": true})},
		{"html", "html", read(map[string]any{"format": "html", "trim": true})},
		{"vt", "vt", read(map[string]any{"format": "vt", "trim": true, "extra_cursor": true, "extra_hyperlink": true})},
	}
}

// rexSessionOf is the session that holds block pane (target.resolve).
func rexSessionOf(rl *rexLab, pane string) (string, error) {
	q, _ := json.Marshal(map[string]any{"kinds": []string{"block"}, "queries": []string{pane}})
	o, err := rl.rex("api", "call", "target.resolve", string(q))
	if err != nil {
		return "", err
	}
	var r struct {
		Results []struct {
			Target *struct {
				SessionID string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	if json.Unmarshal([]byte(o), &r) != nil || len(r.Results) != 1 || r.Results[0].Target == nil {
		return "", fmt.Errorf("target.resolve: no session for %s", pane)
	}
	return r.Results[0].Target.SessionID, nil
}

// rexBlockCall is one block method on pane with args, its answer as the CLI printed it; pre are rex's flags before
// `api call` (a client to act as: -C <id>).
func rexBlockCall(rl *rexLab, pane, method string, args map[string]any, pre ...string) (string, error) {
	sid, err := rexSessionOf(rl, pane)
	if err != nil {
		return "", err
	}
	p, _ := json.Marshal(map[string]any{"session_id": sid, "block_id": pane, "args": args})
	return rl.rex(append(pre, "api", "call", method, string(p))...)
}

// scLine is the shell line SC-L0 types: bold, italic, underline, inverse, a 16-colour, a 256-colour and a truecolour
// word, an OSC 8 link, then the mark the row waits for (SC42, from $((40+2)), so only the output matches).
const scLine = `printf '\033[1mBOLD\033[0m \033[3mITAL\033[0m \033[4mUNDER\033[0m \033[7mINV\033[0m \033[31mC16\033[0m ` +
	`\033[38;5;208mC256\033[0m \033[38;2;10;200;120mTRUE\033[0m \033]8;;https://example.com/sc\033\\LINK\033]8;;\033\\ SC%s\n' "$((40+2))"`

// scShellDone holds the terminals whose SC-L0 ran: the shell sample is the same for every kind.
var scShellDone = map[string]bool{}

// scShell is SC-L0 on term's pane at its shell: the line above typed, then every form read and saved as <term>-shell,
// extra's facts read on that screen (nil: none), and the adapter's styled read.
func scShell(ctl port.PaneControl, term, pane string, forms []scForm, extra func() string) {
	if scShellDone[term] {
		return
	}
	scShellDone[term] = true
	ctx := context.Background()
	where := scPlan
	if err := ctl.Write(ctx, pane, scLine, true); err != nil {
		report("WARN", "SC-L0", term+": the sample line could not be typed: "+err.Error(), where)
		return
	}
	if !poll(10*time.Second, func() bool { s, _ := forms[0].read(); return strings.Contains(s, "SC42") }) {
		report("WARN", "SC-L0", term+": the sample line's output did not show in 10 s", where)
		return
	}
	for _, f := range forms {
		report("PASS", "SC-L0", term+" shell, "+scRead(term, "shell", "", f), where)
	}
	if extra != nil {
		report("PASS", "SC-L0", term+": "+extra(), where)
	}
	verdict, styled := scStyled(ctx, ctl, term, pane, forms[0])
	report(verdict, "SC-L0", term+" shell, the adapter's "+styled, where)
	if term == "rex" {
		scLong(ctx, ctl, pane, forms)
	}
}

// scFormats is the format each terminal's adapter answers a styled read in (port.PaneOps.Styled).
var scFormats = map[string]string{"herdr": port.FormatANSI, "hc": port.FormatText, "rex": port.FormatVT}

// scStyled is the adapter's styled read of pane (port.PaneOps.Styled, 60 lines): its format, size, rows and time,
// whether it keeps escapes and OSC 8 links, and whether its text (shellpane.Strip) is the last rows of the terminal's
// text read (text). PASS when the format is the terminal's (scFormats) and the rows match, else WARN.
func scStyled(ctx context.Context, ctl port.PaneControl, term, pane string, text scForm) (string, string) {
	t0 := time.Now()
	s, format, err := ctl.Styled(ctx, pane, 60)
	took := time.Since(t0)
	if err != nil {
		return "WARN", "Styled failed: " + err.Error()
	}
	plain, err := text.read()
	if err != nil {
		return "WARN", "Styled: the text read to compare failed: " + err.Error()
	}
	got := strings.TrimRight(shellpane.Strip(s, format), "\n")
	want := shellpane.LastLines(strings.TrimRight(plain, "\n"), strings.Count(got, "\n")+1)
	same := got == want
	verdict := "PASS"
	if format != scFormats[term] || !same {
		verdict = "WARN"
	}
	line := fmt.Sprintf("Styled: format %s (want %s), %d bytes, %d rows, read %dms, escapes %v, OSC 8 %v; its text is the "+
		"text read's last rows: %v", format, scFormats[term], len(s), strings.Count(got, "\n")+1, took.Milliseconds(),
		strings.Contains(s, "\x1b["), strings.Contains(s, "\x1b]8;"), same)
	if !same {
		line += fmt.Sprintf("; its last row %s, the text read's %s", tail(got, 1), tail(want, 1))
	}
	return verdict, line
}

// scLongRows are the rows SC-L0's long session on Rex has printed at each measure, cumulative.
var scLongRows = []int{1000, 4000, 20000}

// scLong is Rex's long session at its shell: rows printed in colour up to each count of scLongRows, then the vt read
// (the whole scrollback) and the text read measured, and the adapter's styled read (its format: vt under the budget,
// text over it); the scrollback is cleared after, so SC-L1 reads a short one.
func scLong(ctx context.Context, ctl port.PaneControl, pane string, forms []scForm) {
	where := scPlan + ", internal/rex/control.go (VTBudget)"
	text, vt := forms[0], forms[len(forms)-1]
	printed := 0
	for _, n := range scLongRows {
		line := fmt.Sprintf(`i=%d; while [ $i -lt %d ]; do printf '\033[38;5;%%dmrow %%05d of a long session, in colour\033[0m\n' $((i%%256)) $i; i=$((i+1)); done; echo SCLONG$((%d+0))`, printed, n, n)
		if err := ctl.Write(ctx, pane, line, true); err != nil {
			report("WARN", "SC-L0", "rex long session: the rows could not be typed: "+err.Error(), where)
			return
		}
		mark := fmt.Sprintf("SCLONG%d", n)
		if !poll(60*time.Second, func() bool { s, _ := ctl.Screen(ctx, pane, 5); return strings.Contains(s, mark) }) {
			report("WARN", "SC-L0", fmt.Sprintf("rex long session: %s did not show in 60 s", mark), where)
			return
		}
		printed = n
		measure := func(f scForm) string {
			t0 := time.Now()
			s, err := f.read()
			if err != nil {
				return fmt.Sprintf("%s read failed in %dms: %s", f.name, time.Since(t0).Milliseconds(), firstLine(err.Error()))
			}
			return fmt.Sprintf("%s %d bytes in %dms", f.name, len(s), time.Since(t0).Milliseconds())
		}
		t0 := time.Now()
		s, format, err := ctl.Styled(ctx, pane, 60)
		styled := fmt.Sprintf("Styled: format %s, %d bytes in %dms", format, len(s), time.Since(t0).Milliseconds())
		if err != nil {
			styled = "Styled failed: " + err.Error()
		}
		report("PASS", "SC-L0", fmt.Sprintf("rex long session, %d rows: %s, %s; %s (budget %d bytes)", n, measure(vt),
			measure(text), styled, rex.VTBudget), where)
	}
	_ = ctl.Write(ctx, pane, `clear; printf '\033[3J'`, true)
	time.Sleep(time.Second)
	s, _ := text.read()
	report("PASS", "SC-L0", fmt.Sprintf("rex long session: the scrollback cleared, the text read is %d bytes", len(s)), where)
}

// scRead reads form f once, saves it as <term>-<who>[-<state>].<ext> and returns the fact: its size raw and gzipped,
// the read's time, and what it carries (scCarries).
func scRead(term, who, state string, f scForm) string {
	t0 := time.Now()
	s, err := f.read()
	took := time.Since(t0)
	if err != nil {
		return fmt.Sprintf("%s: the read failed: %v", f.name, err)
	}
	name := term + "-" + who
	if state != "" {
		name += "-" + state
	}
	name += "." + f.ext
	saved := filepath.Join(scScreens, name)
	if err := os.MkdirAll(scScreens, 0o755); err == nil {
		err = os.WriteFile(saved, []byte(s), 0o644)
		if err != nil {
			saved = "not saved: " + err.Error()
		}
	}
	return fmt.Sprintf("%s: %d bytes, gzip %d, %d lines, read %dms; %s; saved %s", f.name, len(s), gzipped(s),
		strings.Count(s, "\n")+1, took.Milliseconds(), scCarries(s), saved)
}

// gzipped is s's size gzipped.
func gzipped(s string) int {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.Len()
}

var (
	scCSI   = regexp.MustCompile("\x1b\\[([0-9;:?<=>]*)[ -/]*([@-~])")
	scOSC   = regexp.MustCompile("\x1b\\]([^\x07\x1b]*)(\x07|\x1b\\\\)")
	scOther = regexp.MustCompile("\x1b[()][0-9A-Za-z]|\x1b[=>78DEHMNOZc]")
	scHTML  = regexp.MustCompile(`<[^>]*>`)
)

// scCarries is what s carries: escape sequences (SGR colour forms and styles, OSC 8 links, cursor moves and shows) or
// HTML (colour styles, bold, underline, links); "plain text" when neither.
func scCarries(s string) string {
	if strings.Contains(s, "\x1b") {
		st := sgrStats(s)
		osc8, other := 0, 0
		for _, m := range scOSC.FindAllStringSubmatch(s, -1) {
			if strings.HasPrefix(m[1], "8;") {
				if !strings.HasSuffix(m[1], ";") { // the opening of a link, not its close (an empty URI)
					osc8++
				}
			} else {
				other++
			}
		}
		moves, cursor := 0, 0
		for _, m := range scCSI.FindAllStringSubmatch(s, -1) {
			switch {
			case m[2] == "H" || m[2] == "f" || m[2] == "A" || m[2] == "B" || m[2] == "C" || m[2] == "D" || m[2] == "G" || m[2] == "d":
				moves++
			case (m[2] == "h" || m[2] == "l") && m[1] == "?25":
				cursor++
			}
		}
		return fmt.Sprintf("SGR %s; OSC 8 links %d, other OSC %d; cursor moves %d, cursor show/hide %d", st, osc8, other, moves, cursor)
	}
	if strings.Contains(s, "<span") || strings.Contains(s, "<pre") || strings.Contains(s, "<div") {
		return fmt.Sprintf("HTML: tags %d, colour styles %d, bold %d, underline %d, italic %d, links <a %d",
			len(scHTML.FindAllString(s, -1)), strings.Count(s, "color:"), strings.Count(s, "bold"),
			strings.Count(s, "underline"), strings.Count(s, "italic"), strings.Count(s, "<a "))
	}
	return "plain text"
}

// sgrStats counts s's SGR sequences by what they set: 16-colour, 256-colour and truecolour fore- and background, bold,
// dim, italic, underline, inverse, and the sequences in all.
func sgrStats(s string) string {
	var n, c16, c256, tc, bold, dim, ital, under, inv int
	for _, m := range scCSI.FindAllStringSubmatch(s, -1) {
		if m[2] != "m" {
			continue
		}
		n++
		ps := strings.FieldsFunc(m[1], func(r rune) bool { return r == ';' || r == ':' })
		for i := 0; i < len(ps); i++ {
			v, _ := strconv.Atoi(ps[i])
			switch {
			case (v == 38 || v == 48 || v == 58) && i+1 < len(ps) && ps[i+1] == "5":
				c256++
				i += 2
			case (v == 38 || v == 48 || v == 58) && i+1 < len(ps) && ps[i+1] == "2":
				tc++
				i += 4
			case v >= 30 && v <= 37, v >= 40 && v <= 47, v >= 90 && v <= 97, v >= 100 && v <= 107:
				c16++
			case v == 1:
				bold++
			case v == 2:
				dim++
			case v == 3:
				ital++
			case v == 4:
				under++
			case v == 7:
				inv++
			}
		}
	}
	return fmt.Sprintf("%d sequences: 16-colour %d, 256-colour %d, truecolour %d, bold %d, dim %d, italic %d, underline %d, inverse %d",
		n, c16, c256, tc, bold, dim, ital, under, inv)
}

// scPlain is s without escape sequences.
func scPlain(s string) string {
	s = scOSC.ReplaceAllString(s, "")
	s = scCSI.ReplaceAllString(s, "")
	return scOther.ReplaceAllString(s, "")
}

// scChoiceLine is a numbered choice of a dialog: an optional border (a box's vertical line), an optional glyph, the
// number, a dot or parenthesis, the label.
var scChoiceLine = regexp.MustCompile(`^\s*(?:[│┃|]\s*)?([^\sA-Za-z0-9]{1,2}\s+)?(\d)[.)]\s+\S`)

// scChoice is how a dialog's selected choice shows in s (a form with escapes, or plain text): the choice lines found,
// the glyph that marks one of them in the text, and whether one line's SGR differs from the others' (the selection by
// style). Lines are split as the read gives them; a form that draws with cursor moves has no lines to compare.
func scChoice(s string) string {
	var lines, glyphs []string
	var styles []string
	for _, raw := range strings.Split(s, "\n") {
		plain := strings.TrimRight(scPlain(raw), "\r")
		m := scChoiceLine.FindStringSubmatch(plain)
		if m == nil {
			continue
		}
		lines = append(lines, strings.TrimSpace(plain))
		glyphs = append(glyphs, strings.TrimSpace(m[1]))
		var sgr []string
		for _, c := range scCSI.FindAllStringSubmatch(raw, -1) {
			if c[2] == "m" {
				sgr = append(sgr, c[1])
			}
		}
		styles = append(styles, strings.Join(sgr, "|"))
	}
	if len(lines) == 0 {
		return "no numbered choice lines"
	}
	marked := []string{}
	for i, g := range glyphs {
		if g != "" {
			marked = append(marked, fmt.Sprintf("%q on %q", g, lines[i]))
		}
	}
	byStyle := "the choice lines carry no SGR"
	if strings.Contains(s, "\x1b") {
		count := map[string]int{}
		for _, st := range styles {
			count[st]++
		}
		odd := []string{}
		for i, st := range styles {
			if count[st] == 1 && len(styles) > 1 {
				odd = append(odd, fmt.Sprintf("%q (SGR %s)", lines[i], orNone(st)))
			}
		}
		switch {
		case len(odd) == 0:
			byStyle = "every choice line has the same SGR"
		case len(odd) == len(styles):
			byStyle = "every choice line's SGR differs: " + strings.Join(odd, ", ")
		default:
			byStyle = "a line's SGR differs from the others': " + strings.Join(odd, ", ")
		}
	}
	glyph := "no glyph marks a choice in the text"
	if len(marked) > 0 {
		glyph = "glyph " + strings.Join(marked, ", ")
	}
	return fmt.Sprintf("%d choice lines; %s; %s", len(lines), glyph, byStyle)
}

// scArgs are args with the flag that keeps kind from asking dropped, so the dialog turn reaches a dialog: Codex's
// approval policy never becomes on-request and its sandbox read-only (its dialog turn asks to write outside it),
// OpenCode's --auto goes. Claude's dialog is its question tool, which its auto
// mode still shows; pi has no dialog.
func scArgs(kind string, args []string) []string {
	out := []string{}
	if kind == "codex" { // a person's config can hand approvals to Codex's own reviewer (approvals_reviewer): the person asks here
		out = append(out, "-c", `approvals_reviewer="user"`)
	}
	for i := 0; i < len(args); i++ {
		switch {
		case kind == "codex" && (args[i] == "-a" || args[i] == "--ask-for-approval") && i+1 < len(args):
			out = append(out, args[i], "on-request")
			i++
		case kind == "codex" && (args[i] == "-s" || args[i] == "--sandbox") && i+1 < len(args):
			out = append(out, args[i], "read-only")
			i++
		case kind == "opencode" && args[i] == "--auto":
		default:
			out = append(out, args[i])
		}
	}
	return out
}

// scDialogs is each kind's dialog turn and the text cue that shows its dialog on screen (herdr can read a selection
// dialog as idle): Claude's and OpenCode's question tools (OpenCode 2.2 runs a command unasked even without --auto),
// Codex's command approval.
var scDialogs = map[string]struct {
	prompt string
	cue    *regexp.Regexp
}{
	"claude": {"Use your AskUserQuestion tool to ask me one question: which colour I want, with the options Red, Green and Blue. Do nothing else.",
		regexp.MustCompile(`(?m)^\W*1\.\s*Red`)},
	"codex": {"Run this shell command and nothing else, asking me for approval to run it outside the sandbox: touch sc-probe-file",
		regexp.MustCompile(`(?i)would you like to run|yes, proceed`)},
	"opencode": {"Use your question tool to ask me one question: which colour I want, with the options Red, Green and Blue. Do nothing else.",
		regexp.MustCompile(`(?m)^\W*1\.\s*Red`)},
}

// scRow is SC-L1 on the idle agent of kind in pane on term: the idle screen (with TURN=1 after a turn that prints a
// link and a file path), then (TURN=1) the screen while a turn sleeps and at the kind's dialog, each in every form, the
// input area's rows in each state (scInput) and the dialog's choice lines (scChoice). The dialog is dismissed with
// Escape before the row returns.
func scRow(ctl port.PaneControl, kind, term, pane string, forms []scForm, turn bool) {
	ctx := context.Background()
	who := kind + " on " + term
	where := scPlan
	state := func() string {
		p, err := ctl.Pane(ctx, pane)
		if err != nil {
			return "error"
		}
		return orNone(p.Status)
	}
	plain := func() string { s, _ := forms[0].read(); return scPlain(s) }
	if !poll(90*time.Second, func() bool { p, err := ctl.Pane(ctx, pane); return err == nil && p.Ready() }) {
		report("WARN", "SC-L1", who+": the agent is not idle (status "+state()+")", where)
		return
	}
	idle := "idle at start"
	if turn {
		link := "Reply with only this, as Markdown: the letters SCL followed by the result of 2+3, then the link " +
			"[probe](https://example.com/sc-probe), then the file path .obor/config.json"
		if ok, err := ctl.Prompt(ctx, pane, link, false); err != nil || !ok {
			report("WARN", "SC-L1", fmt.Sprintf("%s: the link turn's prompt: began %v, %v", who, ok, err), where)
		} else if !poll(120*time.Second, func() bool {
			p, err := ctl.Pane(ctx, pane)
			return err == nil && p.Ready() && strings.Contains(plain(), "SCL5")
		}) {
			report("WARN", "SC-L1", who+": the link turn's answer SCL5 did not show in 120 s (status "+state()+")", where)
		} else {
			idle = "idle after a turn that printed a link and a file path"
		}
	}
	time.Sleep(2 * time.Second) // a TUI repaints its screen at the turn's end
	if turn && !strings.Contains(plain(), "SCL5") {
		idle += " (its answer is no longer on the visible screen)"
	}
	for _, f := range forms {
		report("PASS", "SC-L1", who+", "+idle+", "+scRead(term, kind, "idle", f), where)
	}
	scInputRow(who, "idle", forms)
	idleFrom := scChrome(kind, term, who, "idle", forms, true, "")
	scDraft(ctl, kind, term, pane, forms, idleFrom)
	if !turn {
		report("SKIP", "SC-L1", who+": the working and dialog screens need TURN=1 (model calls)", where)
		return
	}
	work := "Run the shell command `sleep 20` and wait for it to finish. Then reply with only the letters SCW followed by the result of 3+4."
	if ok, err := ctl.Prompt(ctx, pane, work, false); err != nil || !ok {
		report("WARN", "SC-L1", fmt.Sprintf("%s: the working turn's prompt: began %v, %v", who, ok, err), where)
	} else if !poll(60*time.Second, func() bool { s := state(); return s == "working" || s == "blocked" }) {
		report("WARN", "SC-L1", who+": the working turn never read working in 60 s (status "+state()+")", where)
	} else {
		time.Sleep(6 * time.Second) // into the sleep: the TUI shows its working line
		st := state()
		verdict := "PASS"
		if st != "working" && st != "blocked" {
			verdict = "WARN" // the turn ended before the read: the sample is no working screen
		}
		for _, f := range forms {
			report(verdict, "SC-L1", who+", working (status "+st+"), "+scRead(term, kind, "working", f), where)
		}
		scInputRow(who, "working", forms)
		scChrome(kind, term, who, "working", forms, true, "")
		if st == "blocked" {
			_ = ctl.SendKeys(ctx, pane, port.KeyEsc)
		}
		if !poll(120*time.Second, func() bool {
			p, err := ctl.Pane(ctx, pane)
			return err == nil && p.Ready() && strings.Contains(plain(), "SCW7")
		}) {
			report("WARN", "SC-L1", who+": the working turn's answer SCW7 did not show in 120 s (status "+state()+")", where)
			wwCleanup(ctl, pane)
		}
	}
	d, ok := scDialogs[kind]
	if !ok {
		report("SKIP", "SC-L1", who+": no dialog to reach (pi has no permission or question dialog of its own)", where)
		return
	}
	if ok, err := ctl.Prompt(ctx, pane, d.prompt, false); err != nil || !ok {
		report("WARN", "SC-L1", fmt.Sprintf("%s: the dialog turn's prompt: began %v, %v", who, ok, err), where)
		return
	}
	status := ""
	if !poll(120*time.Second, func() bool {
		status = state()
		return status == "blocked" || d.cue.MatchString(plain())
	}) {
		report("WARN", "SC-L1", who+": no dialog in 120 s (status "+state()+"); screen: "+tail(worded(plain()), 6), where)
		wwCleanup(ctl, pane)
		return
	}
	time.Sleep(time.Second) // the dialog's first paint settles
	status = state()
	for _, f := range forms {
		report("PASS", "SC-L1", who+", at the dialog (status "+status+"), "+scRead(term, kind, "dialog", f), where)
	}
	for _, f := range forms {
		s, err := f.read()
		if err != nil || f.ext == "html" {
			continue
		}
		report("PASS", "SC-L1", who+", the dialog's choice in "+f.name+": "+scChoice(s), where)
	}
	scInputRow(who, "dialog", forms)
	scChrome(kind, term, who, "dialog", forms, false, "")
	_ = ctl.SendKeys(ctx, pane, port.KeyEsc)
	if !poll(60*time.Second, func() bool { p, err := ctl.Pane(ctx, pane); return err == nil && p.Ready() }) {
		_ = ctl.SendKeys(ctx, pane, port.KeyEsc)
	}
	wwCleanup(ctl, pane)
}

// scInputRow reports where the TUI's input area can be told on screen in state: scInput of the last form that is
// not HTML (the styled one where the terminal has one, and Rex's vt with its cursor).
func scInputRow(who, state string, forms []scForm) {
	f := forms[0]
	for _, g := range forms {
		if g.ext != "html" {
			f = g
		}
	}
	s, err := f.read()
	if err != nil {
		report("WARN", "SC-L1", who+", "+state+", the input area: the "+f.name+" read failed: "+err.Error(), scPlan)
		return
	}
	report("PASS", "SC-L1", who+", "+state+", the input area in "+f.name+": "+scInput(s), scPlan)
}

// scChrome is the kind's input area (agents.ChromeOf) on the text read of the screen now, against what the state
// expects: found (idle, working, a draft) with draft as the box's text, or none (at a dialog). A miss is a FAIL on
// herdr and a WARN on the other terminals; a kind without the call is a SKIP. It returns the area's top row (-1: none).
func scChrome(kind, term, who, state string, forms []scForm, found bool, draft string) int {
	where := scPlan + ", " + at("kinds/"+kind+"/kind/chrome.go", "func Chrome")
	k := kindOf(kind)
	if !k.Caps().Chrome {
		report("SKIP", "SC-L1", who+", "+state+": the kind has no Chrome rule (its screen shows whole)", scPlan)
		return -1
	}
	s, err := forms[0].read()
	if err != nil {
		report("WARN", "SC-L1", who+", "+state+", chrome: the "+forms[0].name+" read failed: "+err.Error(), where)
		return -1
	}
	text := scPlain(s)
	c, ok := agents.ChromeOf(k, text)
	rows := len(agents.ScreenRows(text))
	fact := fmt.Sprintf("%s, %s, chrome: none on %d rows", who, state, rows)
	if ok {
		fact = fmt.Sprintf("%s, %s, chrome: rows %d..%d of %d, draft %q", who, state, c.From, c.To, rows, c.Draft)
	}
	verdict := "PASS"
	if ok != found || ok && c.Draft != draft {
		verdict = "WARN"
		if term == "herdr" {
			verdict = "FAIL"
		}
		want := "none"
		if found {
			want = fmt.Sprintf("an area with draft %q", draft)
		}
		fact += "; want " + want + "; last rows: " + tail(text, 6)
	}
	report(verdict, "SC-L1", fact, where)
	if !ok {
		return -1
	}
	return c.From
}

// scDrafts are the keys that type a newline into a kind's input box without sending it and that clear the box:
// Claude's Ctrl+J (a line feed) and Ctrl+C (with text in the box it clears it, and only arms the quit on an empty one);
// Codex's Ctrl+J (a line feed) and Ctrl+C (with text in the box it clears it, and only quits on an empty one);
// OpenCode's Ctrl+J and Ctrl+C (its own input.newline and prompt.clear); pi's Ctrl+J (its newLine binding) and Ctrl+C
// (it clears the editor, and a second press within half a second exits).
var scDrafts = map[string]struct{ newline, clear string }{
	"claude":   {"ctrl+j", "ctrl+c"},
	"codex":    {"ctrl+j", "ctrl+c"},
	"opencode": {"ctrl+j", "ctrl+c"},
	"pi":       {"ctrl+j", "ctrl+c"},
}

// scDraftRows are Q9's typed and unsent draft: its first row alone, then all three.
var scDraftRows = []string{"SCD draft one", "SCD row two", "SCD row three"}

// scDraft is Q9 on the idle agent (no model call): a draft of one row typed into the input box and not sent, every
// form read and saved as <term>-<kind>-draft-1, then two more rows (the kind's newline key) and saved as draft-3, each
// with its input area (scInputRow) and chrome (scChrome: the draft's text, and how far the area's top rose from the
// empty box's, idleFrom); the box is cleared after. A kind with no recipe in scDrafts is a SKIP.
func scDraft(ctl port.PaneControl, kind, term, pane string, forms []scForm, idleFrom int) {
	ctx := context.Background()
	who := kind + " on " + term
	keys, ok := scDrafts[kind]
	if !ok {
		report("SKIP", "SC-L1", who+": no draft recipe (a newline and a clear key) for this kind", scPlan)
		return
	}
	shows := func(s string) bool {
		return poll(10*time.Second, func() bool { t, _ := forms[0].read(); return strings.Contains(scPlain(t), s) })
	}
	moved := func(from int) string {
		if from < 0 || idleFrom < 0 {
			return "the top cannot be compared"
		}
		return fmt.Sprintf("the top rose %d rows from the empty box's %d", idleFrom-from, idleFrom)
	}
	if err := ctl.Write(ctx, pane, scDraftRows[0], false); err != nil || !shows(scDraftRows[0]) {
		report("WARN", "SC-L1", fmt.Sprintf("%s: the one-row draft did not show in 10 s (%v)", who, err), scPlan)
		return
	}
	time.Sleep(time.Second) // the box's repaint settles
	for _, f := range forms {
		report("PASS", "SC-L1", who+", a one-row draft, "+scRead(term, kind, "draft-1", f), scPlan)
	}
	scInputRow(who, "draft-1", forms)
	from := scChrome(kind, term, who, "draft-1", forms, true, scDraftRows[0])
	report("PASS", "SC-L1", who+", draft-1: "+moved(from), scPlan)
	for _, r := range scDraftRows[1:] {
		if err := ctl.SendKeys(ctx, pane, keys.newline); err != nil {
			report("WARN", "SC-L1", who+": the newline key failed: "+err.Error(), scPlan)
			return
		}
		time.Sleep(500 * time.Millisecond) // the TUI applies the key before the next row is typed
		if err := ctl.Write(ctx, pane, r, false); err != nil {
			report("WARN", "SC-L1", who+": a draft row could not be typed: "+err.Error(), scPlan)
			return
		}
		time.Sleep(300 * time.Millisecond) // and the row before the next key
	}
	if !shows(scDraftRows[2]) {
		report("WARN", "SC-L1", who+": the three-row draft did not show in 10 s; screen: "+tail(scPlainRead(forms[0]), 8), scPlan)
	} else {
		time.Sleep(time.Second)
		for _, f := range forms {
			report("PASS", "SC-L1", who+", a three-row draft, "+scRead(term, kind, "draft-3", f), scPlan)
		}
		scInputRow(who, "draft-3", forms)
		from = scChrome(kind, term, who, "draft-3", forms, true, strings.Join(scDraftRows, "\n"))
		report("PASS", "SC-L1", who+", draft-3: "+moved(from), scPlan)
	}
	_ = ctl.SendKeys(ctx, pane, keys.clear)
	if !poll(10*time.Second, func() bool { t, _ := forms[0].read(); return !strings.Contains(scPlain(t), scDraftRows[0]) }) {
		report("WARN", "SC-L1", who+": the draft was not cleared in 10 s; screen: "+tail(scPlainRead(forms[0]), 8), scPlan)
	}
	time.Sleep(time.Second)
}

// scPlainRead is f's read without escapes ("" when it fails).
func scPlainRead(f scForm) string {
	s, _ := f.read()
	return scPlain(s)
}

// scCUP is a cursor position at the end of a read (Rex's vt with extra_cursor).
var scCUP = regexp.MustCompile("\x1b\\[(\\d+);(\\d+)H\\s*$")

// scInput is the bottom of the screen s as rows counted from the last (-1), the trailing blank rows dropped: each row's
// text cut to 60 characters and, where it has escapes, its first SGR, so a frame, a prompt marker and their styles
// show; and the cursor's row and column when the read ends with one.
func scInput(s string) string {
	cursor := "no cursor in the read"
	if m := scCUP.FindStringSubmatch(s); m != nil {
		cursor = "cursor at row " + m[1] + ", column " + m[2] + " of the screen"
	}
	raw := strings.Split(scCUP.ReplaceAllString(s, ""), "\n")
	for len(raw) > 0 && strings.TrimSpace(scPlain(raw[len(raw)-1])) == "" {
		raw = raw[:len(raw)-1]
	}
	var rows []string
	for i := len(raw) - 1; i >= 0 && len(rows) < 10; i-- {
		line := strings.TrimRight(scPlain(raw[i]), "\r ")
		if r := []rune(line); len(r) > 60 {
			line = string(r[:60]) + "…"
		}
		sgr := ""
		for _, m := range scCSI.FindAllStringSubmatch(raw[i], -1) {
			if m[2] == "m" && m[1] != "0" && m[1] != "" {
				sgr = " [" + m[1] + "]"
				break
			}
		}
		rows = append([]string{fmt.Sprintf("%d: %q%s", i-len(raw), line, sgr)}, rows...)
	}
	return fmt.Sprintf("%d rows in the read; %s; last rows: %s", len(raw), cursor, strings.Join(rows, " / "))
}

// scHerdrExtra is what herdr's two switches do apart: format ansi with strip_ansi left at its default, and format text
// with strip_ansi false; whether each answer still carries escapes; and whether the recent_unwrapped source (the web
// Screen's text read) keeps escapes with both switches, as visible does.
func scHerdrExtra(l *lab, pane string) string {
	esc := func(p map[string]any) string {
		p["pane_id"] = pane
		if p["source"] == nil {
			p["source"] = "visible"
		}
		r, err := l.call("pane.read", p, 10*time.Second)
		if err != nil {
			return "error " + err.Error()
		}
		var text, format string
		get(r, "read.text", &text)
		get(r, "read.format", &format)
		return fmt.Sprintf("escapes %v (format %q)", strings.Contains(text, "\x1b"), format)
	}
	return "pane.read format ansi, strip_ansi left out: " + esc(map[string]any{"format": "ansi"}) +
		"; format text, strip_ansi false: " + esc(map[string]any{"format": "text", "strip_ansi": false}) +
		"; source recent_unwrapped, format ansi, strip_ansi false: " +
		esc(map[string]any{"source": "recent_unwrapped", "lines": 60, "format": "ansi", "strip_ansi": false})
}

// scHCExtra is the live core's terminal.read and terminal.attach params (rpc.discover) and its answer to a read that
// asks for format ansi.
func scHCExtra(hl *hcLab, pane string) string {
	params := map[string][]string{}
	if r, err := hl.call("rpc.discover", map[string]any{}); err == nil {
		var d struct {
			Methods []struct {
				Name   string `json:"name"`
				Params []struct {
					Name string `json:"name"`
				} `json:"params"`
			} `json:"methods"`
		}
		_ = json.Unmarshal(r, &d)
		for _, m := range d.Methods {
			if m.Name == "terminal.read" || m.Name == "terminal.attach" {
				for _, p := range m.Params {
					params[m.Name] = append(params[m.Name], p.Name)
				}
			}
		}
	}
	asked := "answered"
	r, err := hl.call("terminal.read", map[string]any{"terminal": pane, "lines": 0, "format": "ansi"})
	if err != nil {
		asked = "refused: " + err.Error()
	} else {
		var text string
		get(r, "text", &text)
		asked = fmt.Sprintf("answered, escapes %v", strings.Contains(text, "\x1b"))
	}
	return fmt.Sprintf("rpc.discover: terminal.read params %v, terminal.attach params %v; terminal.read with format ansi %s",
		params["terminal.read"], params["terminal.attach"], asked)
}

// scRexExtra is the scratch server's version, the format method's format argument as it describes it, and the
// server's method names (is there an output stream).
func scRexExtra(rl *rexLab) string {
	v, _ := rl.rex("api", "call", "server.version", "{}")
	d, err := rl.rex("api", "describe", "--json", "com.superlogical.terminal.format")
	desc := "describe failed: " + firstLine(d)
	if err == nil {
		i := strings.Index(d, `"format": {`)
		if i < 0 {
			i = strings.Index(d, `"format":{`)
		}
		if i >= 0 {
			desc = strings.Join(strings.Fields(d[i:min(i+400, len(d))]), " ")
		} else {
			desc = "no format argument in the description"
		}
	}
	methods, err := rl.rex("api", "list", "--quiet")
	if err != nil {
		methods = "api list failed: " + firstLine(methods)
	}
	attach := ""
	for _, m := range []string{"session.attach", "data.connect"} { // the client's attach path: is it an output stream
		d, err := rl.rex("api", "describe", "--json", m)
		if err != nil {
			d = "describe failed: " + firstLine(d)
		}
		var r struct {
			Methods []struct {
				Description string `json:"description"`
			} `json:"methods"`
		}
		if json.Unmarshal([]byte(d), &r) == nil && len(r.Methods) == 1 {
			d = r.Methods[0].Description
		}
		attach += "; " + m + ": " + strings.Join(strings.Fields(d), " ")
	}
	return "server.version " + strings.Join(strings.Fields(v), " ") + "; format's argument: " + desc + "; methods: " +
		strings.Join(strings.Fields(methods), " ") + attach
}
