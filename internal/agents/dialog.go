package agents

import "strings"

// The dialog types a terminal reports an agent blocked at (its note's first word, DialogOf, or the kind's rule on its
// screen, DialogOnScreen): a permission to run a
// tool, a question to the user, and the trust of a folder at the start.
const (
	DialogPermission = "permission"
	DialogQuestion   = "question"
	DialogTrust      = "trust"
)

// DialogFacts are what a kind's dialog of one type takes: Digits, a digit alone chooses and confirms a numbered choice;
// Text, text typed with Enter reaches a free-text choice (a permission dialog never has one: Enter there approves).
type DialogFacts struct {
	Digits bool
	Text   bool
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
// for a note that names none, and for no note (herdr reports blocked with none: DialogType then reads the screen). A
// trust dialog may report itself as a permission ("permission: trust this folder").
func DialogOf(note string) string {
	word, _, _ := strings.Cut(note, ":")
	switch word = strings.ToLower(strings.TrimSpace(word)); word {
	case DialogPermission, DialogQuestion, DialogTrust:
		return word
	}
	return ""
}

// DialogOnScreen is the type of the dialog k's rule finds at the bottom of the screen text (Kind.Dialog): "" when k is
// nil or has no Caps.DialogCall (such a kind is never asked), its rule finds none, or it answers a word that is none of
// the dialog types.
func DialogOnScreen(k Kind, text string) string {
	if k == nil || !k.Caps().DialogCall {
		return ""
	}
	dialog, ok := k.Dialog(ScreenRows(text))
	if !ok {
		return ""
	}
	switch dialog {
	case DialogPermission, DialogQuestion, DialogTrust:
		return dialog
	}
	return ""
}

// DialogType is the type of the dialog a blocked agent of kind k waits at: the one its terminal's note names
// (DialogOf) wins; a note that names none (herdr's blocked status) reads the pane's screen once through screen and
// takes the type k's rule finds there (DialogOnScreen). "" when neither names one, screen is nil or its read fails:
// fail closed, no type.
func DialogType(k Kind, note string, screen func() (string, error)) string {
	if dialog := DialogOf(note); dialog != "" {
		return dialog
	}
	if screen == nil || k == nil || !k.Caps().DialogCall {
		return ""
	}
	text, err := screen()
	if err != nil {
		return ""
	}
	return DialogOnScreen(k, text)
}
