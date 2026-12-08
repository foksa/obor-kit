package agents

import (
	"slices"
	"strings"
)

// The dialog types a terminal reports an agent blocked at (its note's first word, DialogOf, or the kind's rule on its
// screen, DialogOnScreen): a permission to run a
// tool, a question to the user, and the trust of a folder at the start.
const (
	DialogPermission = "permission"
	DialogQuestion   = "question"
	DialogTrust      = "trust"
)

// DialogFacts are what a kind's dialog of one type takes: Digits, a digit alone chooses and confirms a numbered choice;
// Text, text typed with Enter reaches a free-text choice (a permission dialog never has one: Enter there approves);
// MultiTextBare, a question's: in a multi-select the own text is typed into the free row without Enter (Claude's: Enter
// there acts on the row).
// The action rule's three question facts (ActionKey): FreeOpens, the free row opens its text box by its digit (OpenCode,
// agy); MultiLeave, how a multi-select is left once answered (MultiLeaveTab, MultiLeaveEnter, MultiLeaveSubmit; "":
// the actions cannot leave one); LastStep, the dialog ends at a last step that a last Enter submits (Claude's review tab,
// OpenCode's Submit page). The keys face's two step keys (ActionKey, docs/research/question-hooks.md's live rows):
// Next, the key that moves a single choice on to the next step unanswered (Claude's and agy's right, OpenCode's tab);
// Back, the key that returns to the step before (left); "": the action is not offered.
type DialogFacts struct {
	Digits        bool
	Text          bool
	MultiTextBare bool
	FreeOpens     bool
	MultiLeave    string
	LastStep      bool
	Next          string
	Back          string
}

// Dialogs are a kind's dialog facts per dialog type (Caps.Dialog); a kind with no dialogs of a type takes neither.
type Dialogs struct {
	Permission DialogFacts
	Question   DialogFacts
	Trust      DialogFacts
}

// Of is the facts of dialog type dialog (DialogPermission, DialogQuestion, DialogTrust); any other type, or "", takes
// neither.
func (d Dialogs) Of(dialog string) DialogFacts {
	switch dialog {
	case DialogPermission:
		return d.Permission
	case DialogQuestion:
		return d.Question
	case DialogTrust:
		return d.Trust
	}
	return DialogFacts{}
}

// DialogOf is the dialog type a blocked pane's note names (port.Pane.Note): its first word before a colon, when that
// is one of the dialog types (hc's and Rex's "question: answer: Which colour …", "permission: approve Bash: ls"); ""
// for a note that names none, and for no note (herdr reports blocked with none: DialogAt then takes the screen's). A
// trust dialog may report itself as a permission ("permission: trust this folder").
func DialogOf(note string) string {
	word, _, _ := strings.Cut(note, ":")
	switch word = strings.ToLower(strings.TrimSpace(word)); word {
	case DialogPermission, DialogQuestion, DialogTrust:
		return word
	}
	return ""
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

// ScreenDialog is a dialog as a kind's rule reads it at the bottom of a screen (Kind.Dialog): its type, the digit that
// picks its free-text choice (Free; 0: the screen shows none, as on every permission and trust dialog and a question
// without one), and whether that choice holds text typed in the terminal (Typed: its row shows that text in place of
// its label).
type ScreenDialog struct {
	Type  string
	Free  int
	Typed bool
}

// freeLabels are the labels of a question's free-text choice: Claude's, OpenCode's, Codex's.
var freeLabels = []string{"Type something.", "Type something", "Type your own answer", "Other"}

// FreeChoice is the digit of the free-text choice among a question's rows by its label (freeLabels): the last numbered
// choice row (`4. Other`, `› 4. Other`, `❯ 4. Type something.`, `4. Type your own answer`: a digit 1-9, its selection
// mark aside) whose label is one of them; 0 for none. rows are a kind's dialog rows, a gutter already stripped.
func FreeChoice(rows []string) int {
	for i := len(rows) - 1; i >= 0; i-- {
		r := strings.TrimSpace(rows[i])
		for _, mark := range []string{"❯", "›", ">"} {
			r = strings.TrimSpace(strings.TrimPrefix(r, mark))
		}
		if len(r) < 3 || r[0] < '1' || r[0] > '9' || r[1:3] != ". " {
			continue
		}
		if slices.Contains(freeLabels, strings.TrimSpace(r[3:])) {
			return int(r[0] - '0')
		}
	}
	return 0
}

// DialogOnScreen is the dialog k's rule finds at the bottom of the screen text (Kind.Dialog): no type when k is nil or
// has no Caps.DialogCall (such a kind is never asked), its rule finds none, or it answers a word that is none of the
// dialog types. Its free-text choice is kept only on a question, as a digit 1-9 (Typed only with it): fail closed.
func DialogOnScreen(k Kind, text string) ScreenDialog {
	if k == nil || !k.Caps().DialogCall {
		return ScreenDialog{}
	}
	d, ok := k.Dialog(ScreenRows(text))
	if !ok {
		return ScreenDialog{}
	}
	switch d.Type {
	case DialogPermission, DialogTrust:
		return ScreenDialog{Type: d.Type}
	case DialogQuestion:
		if d.Free < 1 || d.Free > 9 {
			return ScreenDialog{Type: d.Type}
		}
		return d
	}
	return ScreenDialog{}
}

// DialogShown: the screen text shows a dialog of the kind named kind among kinds (DialogOnScreen: the kind's own rule
// at the screen's bottom, any dialog type); false for a kind kinds does not hold or one without Caps.DialogCall. It is
// the rule the port's screen correction of a terminal's idle or done reads (port.AtDialog).
func DialogShown(kinds Kinds, kind, text string) bool {
	k, ok := kinds.Lookup(kind)
	return ok && DialogOnScreen(k, text).Type != ""
}

// DialogAt is the dialog a blocked agent of kind k waits at: its type is the one its terminal's note names (DialogOf),
// else the one k's rule finds on the pane's screen (DialogOnScreen); its free-text choice is always the screen's (the
// note names a type, never a choice), kept only on a question. The screen is read once through screen, also under a note that names the type
// (hc, Rex). No screen read (screen nil, k nil or without Caps.DialogCall, or a failed read): the note's type alone, no
// free-text choice; neither: no type (fail closed).
func DialogAt(k Kind, note string, screen func() (string, error)) ScreenDialog {
	d := ScreenDialog{Type: DialogOf(note)}
	if screen == nil || k == nil || !k.Caps().DialogCall {
		return d
	}
	text, err := screen()
	if err != nil {
		return d
	}
	seen := DialogOnScreen(k, text)
	if d.Type == "" {
		return seen
	}
	if d.Type == DialogQuestion {
		d.Free, d.Typed = seen.Free, seen.Typed
	}
	return d
}
