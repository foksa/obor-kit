package agents_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"obor/internal/agents"
)

// none is an action the read does not take (ActionKey ok false).
var none = agents.KeyAction{Key: "none"}

// yes and no are a step's answered state as the read tells it (nil: it does not tell).
var yes, no = func() *bool { b := true; return &b }(), func() *bool { b := false; return &b }()

// The keys face's rule by table: each capture, read by its kind and placed by the question serve holds (or none), names
// each action's next key (none: the read does not take it; text carries the row's own text at its start, typed), and
// QuestionRead offers exactly the actions it names a key for at the action's start (go where the kind has both step
// keys and the step is known), closing those that end the dialog now.
func TestActionKeyOnTheCaptures(t *testing.T) {
	key := func(k string) agents.KeyAction { return agents.KeyAction{Key: k} }
	enter, down, left, right, tab, up := key("enter"), key("down"), key("left"), key("right"), key("tab"), key("up")
	kiwiEnter, kiwiBare := agents.KeyAction{Text: "Kiwi", Enter: true}, agents.KeyAction{Text: "Kiwi"}
	all := []string{"choose", "text", "next", "back", "submit", "go"}
	for _, c := range []struct {
		kind, capture string
		asked         []agents.AskedQuestion
		choose        int    // the option row choose picks
		typed         string // the row's own text at text's start (a read mid-walk: the start's, "")
		// the next key of choose, text (Kiwi), next, back, submit
		keys             [5]agents.KeyAction
		actions, closing []string // QuestionRead's (own true)
	}{
		// Claude: the colour (first of two), the fruits (last), Kiwi typed in its row (text moves on: Down to Submit,
		// Enter; choose and back lift the cursor off the row first), the cursor on Submit, the review; a single question
		// with the cursor on its free row (Up first, no next: no review tab; its choice and text close the dialog); the
		// colour with no record (its step not known: no go)
		{"claude", "claude-keys-0-open.txt", colourFruits, 2, "", [5]agents.KeyAction{key("2"), kiwiEnter, right, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"claude", "claude-keys-1-2.txt", colourFruits, 1, "", [5]agents.KeyAction{key("1"), kiwiBare, down, left, down},
			all, []string{"submit"}},
		{"claude", "claude-keys-4-text.txt", colourFruits, 2, "", [5]agents.KeyAction{up, down, down, up, down},
			all, []string{"submit"}},
		{"claude", "claude-keys-5-down.txt", colourFruits, 2, "", [5]agents.KeyAction{key("2"), enter, enter, left, enter},
			all, []string{"submit"}},
		{"claude", "claude-keys-6-enter.txt", colourFruits, 1, "", [5]agents.KeyAction{none, none, none, left, enter},
			[]string{"back", "submit", "go"}, []string{"submit"}},
		{"claude", "claude-upfree-1-down3.txt", colourOnly, 2, "", [5]agents.KeyAction{up, kiwiEnter, none, none, none},
			[]string{"choose", "text"}, []string{"choose", "text"}},
		{"claude", "claude-upfree-2-up.txt", colourOnly, 2, "", [5]agents.KeyAction{key("2"), kiwiEnter, none, none, none},
			[]string{"choose", "text"}, []string{"choose", "text"}},
		{"claude", "claude-rightleft-1-right.txt", colourFruits, 1, "", [5]agents.KeyAction{key("1"), kiwiBare, down, left, down},
			all, []string{"submit"}},
		{"claude", "claude-keys-0-open.txt", nil, 2, "", [5]agents.KeyAction{key("2"), kiwiEnter, right, none, none},
			[]string{"choose", "text", "next"}, nil},
		// Claude with an own text typed in the terminal's row (live QST-claude-uptext, -upback): Ki in the colour's row,
		// the cursor on it (choose and next Up first; text typed after Ki), then on Blue (the digit, Right); Kiwi in the
		// fruits' row, the cursor on it (choose and back Up first), then on Cherry; back on the fruits with Kiwi in the row
		// and the cursor on Apple (choose and back press their keys); back on the colour answered Green, Ki in its row
		{"claude", "claude-uptext-1-typedKi.txt", colourFruits, 2, "Ki", [5]agents.KeyAction{up, kiwiEnter, up, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"claude", "claude-uptext-2-next-up.txt", colourFruits, 2, "Ki", [5]agents.KeyAction{key("2"), kiwiEnter, right, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"claude", "claude-upback-3-typedKiwi.txt", colourFruits, 3, "Kiwi", [5]agents.KeyAction{up, kiwiBare, down, up, down},
			all, []string{"submit"}},
		{"claude", "claude-upback-4-back-up.txt", colourFruits, 3, "Kiwi", [5]agents.KeyAction{key("3"), kiwiBare, down, left, down},
			all, []string{"submit"}},
		{"claude", "claude-upback-6-next-right.txt", colourFruits, 3, "Kiwi", [5]agents.KeyAction{key("3"), kiwiBare, down, left, down},
			all, []string{"submit"}},
		{"claude", "claude-uptext-7-back-left.txt", colourFruits, 1, "Ki", [5]agents.KeyAction{key("1"), kiwiEnter, right, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		// Claude's multi-select asked first (live QST-claude-actnext): next is Down with the cursor on an option row, Enter
		// with it on the `Next` row (read as on `Submit`: every action keyed); no back on the first step, no submit before
		// the last question
		{"claude", "claude-actnext-2-choose3-3.txt", fruitsColour, 2, "", [5]agents.KeyAction{key("2"), kiwiBare, down, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"claude", "claude-actnext-6-next-down.txt", fruitsColour, 2, "", [5]agents.KeyAction{key("2"), kiwiBare, enter, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		// OpenCode: the colour, the fruits (last), the free row's box open empty, then holding Kiwi (Send stays: text goes
		// after it), Kiwi entered with the box closed (text moves on by Tab; no new text into the closed row), the
		// Submit page; a single question (no tabs: no Submit page, no next; its choice and text close the dialog)
		{"opencode", "opencode-keys-0-open.txt", colourFruits, 2, "", [5]agents.KeyAction{key("2"), key("4"), tab, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"opencode", "opencode-keys-1-2.txt", colourFruits, 1, "", [5]agents.KeyAction{key("1"), key("4"), tab, left, tab},
			all, []string{"submit"}},
		{"opencode", "opencode-keys-4-4.txt", colourFruits, 1, "", [5]agents.KeyAction{none, kiwiBare, none, none, none},
			[]string{"text"}, nil},
		{"opencode", "opencode-keys-5-text.txt", colourFruits, 1, "", [5]agents.KeyAction{none, enter, none, none, none},
			[]string{"text"}, nil},
		{"opencode", "opencode-keys-6-enter.txt", colourFruits, 1, "", [5]agents.KeyAction{key("1"), tab, tab, left, tab},
			[]string{"choose", "next", "back", "submit", "go"}, []string{"submit"}},
		{"opencode", "opencode-keys-7-tab.txt", colourFruits, 1, "", [5]agents.KeyAction{none, none, none, left, enter},
			[]string{"back", "submit", "go"}, []string{"submit"}},
		{"opencode", "opencode-tableft-3-left.txt", colourFruits, 2, "", [5]agents.KeyAction{key("2"), key("4"), tab, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"opencode", "opencode-textone-0-open.txt", colourOnly, 2, "", [5]agents.KeyAction{key("2"), key("4"), none, none, none},
			[]string{"choose", "text"}, []string{"choose", "text"}},
		// agy: the colour (1/2), the fruits (2/2: Enter submits, no next; text and submit close the dialog), the fruits
		// asked first (1/2: no own text before the last question), then the colour as the last question (a single choice
		// with no last step: choose and text close the dialog), a single question, the colour again after Back with Red
		// chosen, the fruits' box open; the fruits with no record (agy numbers its steps)
		{"agy", "agy-multi-0-open.txt", colourFruits, 2, "", [5]agents.KeyAction{key("2"), key("4"), right, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"agy", "agy-multi-1-2.txt", colourFruits, 1, "", [5]agents.KeyAction{key("1"), key("4"), none, left, enter},
			[]string{"choose", "text", "back", "submit", "go"}, []string{"text", "submit"}},
		{"agy", "agy-multifirst-2-3.txt", fruitsColour, 2, "", [5]agents.KeyAction{key("2"), none, right, none, none},
			[]string{"choose", "next", "go"}, nil},
		{"agy", "agy-multifirst-3-right.txt", fruitsColour, 2, "", [5]agents.KeyAction{key("2"), key("4"), none, left, none},
			[]string{"choose", "text", "back", "go"}, []string{"choose", "text"}},
		{"agy", "agy-writein-0-open.txt", colourOnly, 2, "", [5]agents.KeyAction{key("2"), key("4"), none, none, none},
			[]string{"choose", "text"}, []string{"choose", "text"}},
		{"agy", "agy-left-2-left.txt", colourFruits, 2, "", [5]agents.KeyAction{key("2"), key("4"), right, none, none},
			[]string{"choose", "text", "next", "go"}, nil},
		{"agy", "agy-multiwritein-3-4.txt", colourFruits, 1, "", [5]agents.KeyAction{none, kiwiBare, none, none, none},
			[]string{"text"}, []string{"text"}},
		{"agy", "agy-multi-1-2.txt", nil, 1, "", [5]agents.KeyAction{key("1"), key("4"), none, left, enter},
			[]string{"choose", "text", "back", "submit", "go"}, []string{"text", "submit"}},
	} {
		f, seen := questionFacts(t, c.kind), capturedRead(t, c.kind, c.capture)
		name := c.capture
		if c.asked == nil {
			name += " (no record)"
		}
		if c.typed != "" && seen.Typed != c.typed {
			t.Fatalf("precondition: %s's free row holds %q, want %q", name, seen.Typed, c.typed)
		}
		for i, act := range []agents.QuestionAct{{Name: agents.ActionChoose, Digit: c.choose},
			{Name: agents.ActionText, Text: "Kiwi", Typed: c.typed}, {Name: agents.ActionNext}, {Name: agents.ActionBack},
			{Name: agents.ActionSubmit}} {
			got, ok := agents.ActionKey(f, seen, c.asked, act)
			if !ok {
				got = none
			}
			if got != c.keys[i] {
				t.Errorf("%s: %s's next key %v, want %v", name, act.Name, got, c.keys[i])
			}
		}
		r := agents.QuestionRead(f, seen, c.asked, true)
		if !slices.Equal(r.Actions, c.actions) {
			t.Errorf("%s: QuestionRead's actions %v, want %v", name, r.Actions, c.actions)
		}
		if !slices.Equal(r.Closing, c.closing) {
			t.Errorf("%s: QuestionRead's closing %v, want %v", name, r.Closing, c.closing)
		}
	}
}

// choose never presses the free row's digit nor a digit the read has no row for; an own answer is offered only where the
// owner may type one (own) and the kind takes typed text or opens its free row; and a kind with no Next or Back key (its
// live row failed) is offered neither, a multi-select still left by its way out; on Claude, with the cursor's row not
// read, choose and next take none.
func TestActionKeyRefusals(t *testing.T) {
	claude := questionFacts(t, "claude")
	open := capturedRead(t, "claude", "claude-keys-0-open.txt")
	for _, digit := range []int{0, 4, 5, 9} { // none, the free row, Chat about this, no row
		if got, ok := agents.ActionKey(claude, open, colourFruits, agents.QuestionAct{Name: agents.ActionChoose, Digit: digit}); ok {
			t.Errorf("choose %d on Claude's colour: %v, want none", digit, got)
		}
	}
	if got := agents.QuestionRead(claude, open, colourFruits, false).Actions; slices.Contains(got, agents.ActionText) {
		t.Errorf("own false: QuestionRead's actions %v carry text", got)
	}
	noText := claude
	noText.Text = false
	if got, ok := agents.ActionKey(noText, open, colourFruits, agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}); ok {
		t.Errorf("a kind with no text that does not open its free row: text's key %v, want none", got)
	}
	if got, ok := agents.ActionKey(claude, open, colourFruits, agents.QuestionAct{Name: agents.ActionText}); ok {
		t.Errorf("an empty text: text's key %v, want none", got)
	}
	noSteps := claude
	noSteps.Next, noSteps.Back = "", ""
	second := capturedRead(t, "claude", "claude-keys-1-2.txt")
	if got, ok := agents.ActionKey(noSteps, open, colourFruits, agents.QuestionAct{Name: agents.ActionNext}); ok {
		t.Errorf("no Next key: next on a single choice %v, want none", got)
	}
	if got, ok := agents.ActionKey(noSteps, second, colourFruits, agents.QuestionAct{Name: agents.ActionBack}); ok {
		t.Errorf("no Back key: back %v, want none", got)
	}
	if got := agents.QuestionRead(claude, second, colourFruits, true).Actions; !slices.Contains(got, agents.ActionBack) {
		t.Fatalf("precondition: Claude's fruits offer back (%v)", got)
	}
	if got := agents.QuestionRead(noSteps, second, colourFruits, true).Actions; slices.Contains(got, agents.ActionBack) {
		t.Errorf("no Back key (its live row failed): QuestionRead's actions %v carry back", got)
	}
	if got := agents.QuestionRead(noSteps, open, colourFruits, true).Actions; slices.Contains(got, agents.ActionNext) {
		t.Errorf("no Next key (its live row failed): the colour's actions %v carry next", got)
	}
	if got, ok := agents.ActionKey(noSteps, second, colourFruits, agents.QuestionAct{Name: agents.ActionNext}); !ok || got.Key != "down" {
		t.Errorf("no Next key: next on a multi-select %v, %v; want its way out, down", got, ok)
	}
	unread := open // Claude's colour with the cursor on no numbered row: a digit or an arrow might land in the free row
	unread.Cursor = 0
	for _, act := range []agents.QuestionAct{{Name: agents.ActionChoose, Digit: 2}, {Name: agents.ActionNext}} {
		if got, ok := agents.ActionKey(claude, open, colourFruits, act); !ok {
			t.Fatalf("precondition: %s on Claude's colour names %v", act.Name, got)
		}
		if got, ok := agents.ActionKey(claude, unread, colourFruits, act); ok {
			t.Errorf("the cursor's row not read: %s names %v, want none", act.Name, got)
		}
	}
}

// QuestionRead's words: from the record while the read shows one of its questions (each step its header, else its text;
// each option row its asked label, the free row as shown), else from the read (the tab row's labels, the rows as
// shown, unlabelled steps by agy's count); the step shown, the rows' screen rows and the frame's answered marks kept;
// the exits Claude's chat row on a question and its Cancel on the review.
func TestQuestionRead(t *testing.T) {
	claude, agy := questionFacts(t, "claude"), questionFacts(t, "agy")
	headed := []agents.AskedQuestion{
		{Header: "Colour", Question: "Which colour do you prefer?", Labels: []string{"Red wine", "Green tea", "Blue sky"},
			Descriptions: []string{"Warm", "", "Clear"}},
		colourFruits[1]}
	open := capturedRead(t, "claude", "claude-keys-0-open.txt")
	chat := []agents.QuestionRow{{Digit: 5, Label: "Chat about this", Row: open.Exits[0].Row}}
	choices := func(labels ...string) []agents.ReadChoice {
		var out []agents.ReadChoice
		for i, l := range labels {
			out = append(out, agents.ReadChoice{Digit: i + 1, Label: l, Free: i == 3, Row: open.Rows[i].Row})
		}
		return out
	}
	described := choices("Red wine", "Green tea", "Blue sky", "Type something.")
	described[0].Description, described[2].Description = "Warm", "Clear"
	if open.Rows[0].Row == 0 || open.Exits[0].Row <= open.Rows[3].Row {
		t.Fatalf("precondition: the read places its rows (%+v) and its chat row under them (%+v)", open.Rows, open.Exits)
	}
	review := capturedRead(t, "claude", "claude-keys-6-enter.txt")
	agyFruits := capturedRead(t, "agy", "agy-multi-1-2.txt")
	for _, c := range []struct {
		name  string
		f     agents.DialogFacts
		seen  agents.ScreenQuestion
		asked []agents.AskedQuestion
		want  agents.DialogRead
	}{
		{"Claude's colour by the record", claude, open, headed, agents.DialogRead{
			Steps: []agents.ReadStep{{Label: "Colour", Answered: no}, {Label: "Which fruits do you like?", Answered: no},
				{Label: "Submit"}}, Step: 1, Choices: described, Cursor: 1, Question: "Which colour do you prefer?",
			Actions: []string{"choose", "text", "next", "go"}, Exits: chat}},
		{"Claude's colour by the read", claude, open, nil, agents.DialogRead{
			Steps:   []agents.ReadStep{{Label: "Colour", Answered: no}, {Label: "Fruits", Answered: no}, {Label: "Submit"}},
			Choices: choices("Red", "Green", "Blue", "Type something."), Cursor: 1, Question: "Which colour do you prefer?",
			Actions: []string{"choose", "text", "next"}, Exits: chat}},
		{"Claude's review by the record", claude, review, colourFruits, agents.DialogRead{
			Steps: []agents.ReadStep{{Label: "Which colour do you prefer?", Answered: yes},
				{Label: "Which fruits do you like?", Answered: yes}, {Label: "Submit"}}, Step: 3, Cursor: 1, Review: true,
			Actions: []string{"back", "submit", "go"}, Closing: []string{"submit"}, Exits: review.Rows[1:]}},
		{"agy's fruits by the read", agy, agyFruits, nil, agents.DialogRead{
			Steps: []agents.ReadStep{{}, {Answered: no}}, Step: 2, Choices: []agents.ReadChoice{
				{Digit: 1, Label: "Apple", Row: agyFruits.Rows[0].Row}, {Digit: 2, Label: "Banana", Row: agyFruits.Rows[1].Row},
				{Digit: 3, Label: "Cherry", Row: agyFruits.Rows[2].Row},
				{Digit: 4, Label: "Write-in...", Free: true, Row: agyFruits.Rows[3].Row}}, Multi: true, Cursor: 1,
			Question: "Which fruits do you like?",
			Actions:  []string{"choose", "text", "back", "submit", "go"}, Closing: []string{"text", "submit"}}},
	} {
		if got := agents.QuestionRead(c.f, c.seen, c.asked, true); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: QuestionRead =\n%+v\nwant\n%+v", c.name, got, c.want)
		}
	}
	if len(review.Rows) != 2 || review.Rows[1].Label != "Cancel" {
		t.Errorf("precondition: Claude's review rows %+v, want Submit answers and Cancel", review.Rows)
	}
}

// The read's cursor and own text by table on captures: the cursor is the digit of the numbered row the kind's glyph
// marks (Claude's ❯, agy's >), none where the mark is on no numbered row (Claude's `Submit`) or the kind draws it in
// colour alone (OpenCode); typed is the free row's own text and open whether its box is open (agy's `Your answer:`).
func TestQuestionReadCursor(t *testing.T) {
	for _, c := range []struct {
		kind, capture string
		cursor        int
		typed         string
		open          bool
	}{
		{"claude", "claude-keys-0-open.txt", 1, "", false},
		{"claude", "claude-actnext-3-next-down.txt", 2, "", false},
		{"claude", "claude-addtext-4-typedKi.txt", 4, "Ki", false},
		{"claude", "claude-digitmulti-3-down.txt", 0, "3Kiwi", false},
		{"agy", "agy-writein-2-text.txt", 4, "Purple", true},
		{"opencode", "opencode-keys-0-open.txt", 0, "", false},
	} {
		seen := capturedRead(t, c.kind, c.capture)
		if len(seen.Rows) == 0 || seen.Review {
			t.Fatalf("precondition: %s reads a question step with rows: %+v", c.capture, seen)
		}
		r := agents.QuestionRead(questionFacts(t, c.kind), seen, nil, true)
		if r.Cursor != c.cursor || r.Typed != c.typed || r.Open != c.open {
			t.Errorf("%s: read cursor %d typed %q open %v, want %d %q %v", c.capture, r.Cursor, r.Typed, r.Open, c.cursor,
				c.typed, c.open)
		}
	}
}

// A multi-select with no row ticked and no record (RV-354 #4): the read says multi for Claude's, OpenCode's and agy's,
// though nothing on its rows tells it from a single choice; a single choice's read and the last step's do not.
func TestQuestionReadMultiWithNoTickAndNoRecord(t *testing.T) {
	for _, c := range []struct{ kind, capture string }{
		{"claude", "claude-multione-0-open.txt"},
		{"opencode", "opencode-keys-1-2.txt"},
		{"agy", "agy-multifirst-0-open.txt"},
	} {
		seen := capturedRead(t, c.kind, c.capture)
		if !seen.Multi || seen.Review || ticked(seen) || len(seen.Rows) == 0 {
			t.Fatalf("precondition: %s reads a multi-select with rows and none ticked: %+v", c.capture, seen)
		}
		read := agents.QuestionRead(questionFacts(t, c.kind), seen, nil, true)
		if !read.Multi {
			t.Errorf("%s with no record: read multi false, want true", c.capture)
		}
		if slices.ContainsFunc(read.Choices, func(ch agents.ReadChoice) bool { return ch.Ticked }) {
			t.Errorf("%s: the read ticks a choice: %+v", c.capture, read.Choices)
		}
	}
	for _, c := range []struct{ kind, capture string }{
		{"claude", "claude-keys-0-open.txt"},
		{"opencode", "opencode-keys-0-open.txt"},
		{"claude", "claude-keys-6-enter.txt"},
	} {
		seen := capturedRead(t, c.kind, c.capture)
		if seen.Multi {
			t.Fatalf("precondition: %s reads no multi-select: %+v", c.capture, seen)
		}
		if agents.QuestionRead(questionFacts(t, c.kind), seen, nil, true).Multi {
			t.Errorf("%s with no record: read multi true, want false", c.capture)
		}
	}
}

// ticked: a row of seen is ticked.
func ticked(seen agents.ScreenQuestion) bool {
	return slices.ContainsFunc(seen.Rows, func(r agents.QuestionRow) bool { return r.Ticked })
}

// Every read of every capture places its rows: each numbered row's and exit row's Row is the screen row that draws its
// number and label.
func TestQuestionRowsPlaced(t *testing.T) {
	dir := filepath.Join("..", "..", "tests", "conformance", "testdata", "question")
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	for _, path := range files {
		kind, _, _ := strings.Cut(filepath.Base(path), "-")
		k, ok := kinds.Lookup(kind)
		b, err := os.ReadFile(path)
		if !ok || err != nil {
			continue
		}
		q, ok := agents.QuestionOnScreen(k, string(b))
		if !ok {
			continue
		}
		reads++
		rows := agents.ScreenRows(string(b))
		for _, r := range append(append([]agents.QuestionRow(nil), q.Rows...), q.Exits...) {
			if r.Row < 0 || r.Row >= len(rows) || !strings.Contains(rows[r.Row], strconv.Itoa(r.Digit)+". ") ||
				!strings.Contains(rows[r.Row], r.Label) {
				t.Errorf("%s: row %d %q is placed at screen row %d, which draws %q", filepath.Base(path), r.Digit, r.Label, r.Row,
					rows[min(max(r.Row, 0), len(rows)-1)])
			}
		}
	}
	if reads < 150 {
		t.Fatalf("precondition: %d captures read as a question, want the probes' 150 or more", reads)
	}
}

// An action's end by table, on pairs of captures (the read it began on, a read after a key), placed by the question
// serve holds or by none: next and back end when another step shows (with no record, by the frame's title), choose when
// the step moves on or the chosen row's tick changes (not when only the cursor moved off the free row), text only when
// the step moves on (an own answer moves on: not with the box open, nor a multi-select holding the text, nor a single
// choice's text typed and its Enter not yet in), go when the read shows its step, submit never on a read; submit halts at a question other than its own, naming
// it, never at the last step.
func TestActionEnd(t *testing.T) {
	type end struct {
		ended, halt bool
		open        int
	}
	for _, c := range []struct {
		kind, from, cur string
		asked           []agents.AskedQuestion
		act             agents.QuestionAct
		want            end
	}{
		{"claude", "claude-rightleft-0-open.txt", "claude-rightleft-1-right.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionNext}, end{ended: true}},
		{"claude", "claude-rightleft-0-open.txt", "claude-rightleft-1-right.txt", nil,
			agents.QuestionAct{Name: agents.ActionNext}, end{ended: true}},
		{"claude", "claude-rightleft-0-open.txt", "claude-rightleft-0-open.txt", nil,
			agents.QuestionAct{Name: agents.ActionNext}, end{}},
		{"claude", "claude-rightleft-2-1.txt", "claude-rightleft-3-left.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionBack}, end{ended: true}},
		// next from Claude's multi-select asked first: not on its `Next` row (the same step), ended on the colour
		{"claude", "claude-actnext-2-choose3-3.txt", "claude-actnext-6-next-down.txt", fruitsColour,
			agents.QuestionAct{Name: agents.ActionNext}, end{}},
		{"claude", "claude-actnext-2-choose3-3.txt", "claude-actnext-7-next-enter.txt", fruitsColour,
			agents.QuestionAct{Name: agents.ActionNext}, end{ended: true}},
		{"claude", "claude-rightleft-1-right.txt", "claude-rightleft-2-1.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 1}, end{ended: true}},
		{"claude", "claude-rightleft-1-right.txt", "claude-rightleft-2-1.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 3}, end{}},
		{"claude", "claude-upfree-1-down3.txt", "claude-upfree-2-up.txt", colourOnly,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 2}, end{}},
		{"claude", "claude-rightleft-3-left.txt", "claude-rightleft-4-2.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 2}, end{ended: true}},
		// text moves on: Claude's multi-select holding Kiwi, then its review; Claude's single choice (Purple, and ple typed
		// after Pur) on the fruits; OpenCode's multi-select with the box open, then closed holding Kiwi, then its Submit
		// page; OpenCode's and agy's single choice with Purple in the open box, then on the fruits
		{"claude", "claude-keys-3-3.txt", "claude-keys-4-text.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{}},
		{"claude", "claude-keys-3-3.txt", "claude-keys-6-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{ended: true}},
		{"claude", "claude-act-4-back-left.txt", "claude-act-5-text-text6-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}, end{ended: true}},
		{"claude", "claude-addtext-1-typedPur.txt", "claude-addtext-2-text-text3-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "ple", Typed: "Pur"}, end{ended: true}},
		{"opencode", "opencode-keys-3-3.txt", "opencode-keys-5-text.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{}},
		{"opencode", "opencode-keys-3-3.txt", "opencode-keys-6-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{}},
		{"opencode", "opencode-keys-3-3.txt", "opencode-keys-7-tab.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{ended: true}},
		{"opencode", "opencode-act-4-back-left.txt", "opencode-act-6-text-text6.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}, end{}},
		{"opencode", "opencode-act-4-back-left.txt", "opencode-act-7-text-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}, end{ended: true}},
		{"agy", "agy-act-4-back-left.txt", "agy-act-6-text-text6.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}, end{}},
		{"agy", "agy-act-4-back-left.txt", "agy-act-7-text-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Purple"}, end{ended: true}},
		// go: to the fruits from the colour (ended there), to the review (not yet at the fruits), back to the colour
		{"claude", "claude-rightleft-0-open.txt", "claude-rightleft-1-right.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionGo, Step: 2}, end{ended: true}},
		{"claude", "claude-rightleft-0-open.txt", "claude-rightleft-1-right.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionGo, Step: 3}, end{}},
		{"claude", "claude-rightleft-2-1.txt", "claude-rightleft-3-left.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionGo, Step: 1}, end{ended: true}},
		{"opencode", "opencode-textone-0-open.txt", "opencode-textone-2-text.txt", colourOnly,
			agents.QuestionAct{Name: agents.ActionText, Text: "jade"}, end{}},
		{"claude", "claude-keys-4-text.txt", "claude-keys-5-down.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionSubmit}, end{}},
		{"claude", "claude-keys-5-down.txt", "claude-keys-6-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionSubmit}, end{}},
		{"claude", "claude-keys-3-3.txt", "claude-rightleft-3-left.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionSubmit}, end{halt: true, open: 1}},
	} {
		f := questionFacts(t, c.kind)
		from, cur := capturedRead(t, c.kind, c.from), capturedRead(t, c.kind, c.cur)
		var got end
		got.ended, got.halt, got.open = agents.ActionEnd(f, from, cur, c.asked, c.act)
		if got != c.want {
			t.Errorf("%s from %s to %s (record %v): %+v, want %+v", c.act.Name, c.from, c.cur, c.asked != nil, got, c.want)
		}
	}
}

// An action's key took when another step shows, or the same step reads otherwise (a tick, the cursor), not on the same
// read drawn a row lower, nor on a single choice's text typed with its Enter not yet in; with no record the steps are
// told apart by the frame's title.
func TestActionTook(t *testing.T) {
	for _, c := range []struct {
		kind, prev, cur string
		asked           []agents.AskedQuestion
		act             agents.KeyAction
		want            bool
	}{
		{"claude", "claude-rightleft-0-open.txt", "claude-rightleft-1-right.txt", nil, agents.KeyAction{Key: "right"}, true},
		{"claude", "claude-rightleft-1-right.txt", "claude-rightleft-2-1.txt", colourFruits, agents.KeyAction{Key: "1"}, true},
		{"claude", "claude-upfree-1-down3.txt", "claude-upfree-2-up.txt", nil, agents.KeyAction{Key: "up"}, true},
		{"claude", "claude-rightleft-0-open.txt", "claude-rightleft-0-open.txt", nil, agents.KeyAction{Key: "right"}, false},
	} {
		prev, cur := capturedRead(t, c.kind, c.prev), capturedRead(t, c.kind, c.cur)
		if got := agents.ActionTook(prev, cur, c.asked, c.act); got != c.want {
			t.Errorf("%v from %s to %s (record %v): took %v, want %v", c.act, c.prev, c.cur, c.asked != nil, got, c.want)
		}
	}
	open := capturedRead(t, "claude", "claude-rightleft-0-open.txt")
	typed := open // Purple typed in the colour's free row, its Enter not yet in
	typed.Typed = "Purple"
	if agents.ActionTook(open, typed, colourFruits, agents.KeyAction{Text: "Purple", Enter: true}) {
		t.Error("ActionTook: a single choice's text typed, its Enter not yet in, took the text with Enter")
	}
	if !agents.ActionTook(open, typed, colourFruits, agents.KeyAction{Text: "Purple"}) {
		t.Error("ActionTook: a bare text typed did not take")
	}
	pur := capturedRead(t, "claude", "claude-addtext-1-typedPur.txt") // ple typed after Pur, its Enter not yet in
	purple := pur
	purple.Typed = "Purple"
	if pur.Typed != "Pur" {
		t.Fatalf("precondition: the colour's row holds Pur, not %q", pur.Typed)
	}
	if agents.ActionTook(pur, purple, colourFruits, agents.KeyAction{Text: "ple", Enter: true}) {
		t.Error("ActionTook: a text typed after the row's own text, its Enter not yet in, took the text with Enter")
	}
	lower := open
	lower.Rows = append([]agents.QuestionRow(nil), open.Rows...)
	for i := range lower.Rows {
		lower.Rows[i].Row++
	}
	if agents.ActionTook(open, lower, nil, agents.KeyAction{Key: "right"}) {
		t.Error("ActionTook: the same read drawn a row lower took the key")
	}
}

// With no record, Claude's last step is read from its own frame: its steps are the tab row's labels with their
// answered marks (the colour and the fruits, then Submit), the step shown is the last; with the record, the steps carry
// the questions' texts and the same last step.
func TestQuestionReadAtTheReviewWithNoRecord(t *testing.T) {
	f, seen := questionFacts(t, "claude"), capturedRead(t, "claude", "claude-keys-6-enter.txt")
	if !seen.Review || len(seen.Tabs) != 3 {
		t.Fatalf("precondition: claude-keys-6-enter is the review with three tabs: %+v", seen)
	}
	got := agents.QuestionRead(f, seen, nil, true)
	if !seen.Tabs[0].Answered || !seen.Tabs[1].Answered {
		t.Fatalf("precondition: both question tabs read answered (☒): %+v", seen.Tabs)
	}
	want := []agents.ReadStep{{Label: seen.Tabs[0].Label, Answered: yes}, {Label: seen.Tabs[1].Label, Answered: yes},
		{Label: seen.Tabs[2].Label}}
	if !reflect.DeepEqual(got.Steps, want) || got.Step != 3 {
		t.Errorf("no record: steps %+v, step %d; want the tab row's %+v, step 3", got.Steps, got.Step, want)
	}
	held := agents.QuestionRead(f, seen, colourFruits, true)
	if len(held.Steps) != 3 || held.Steps[0].Label != colourFruits[0].Question || held.Step != 3 {
		t.Errorf("held: steps %+v, step %d; want the questions' texts and the last step, step 3", held.Steps, held.Step)
	}
}

// ownOff is an OpenCode capture with its free row's line left out: a question that allows no own answer (custom answers
// off), its last option where the free row would be (a single choice's `4. Type your own answer`, a multi-select's
// `4. [ ] Type your own answer`).
func ownOff(t *testing.T, name string) agents.ScreenQuestion {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "tests", "conformance", "testdata", "question", name))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasSuffix(strings.TrimSpace(l), " Type your own answer") {
			lines = append(lines, l)
		}
	}
	k, _ := kinds.Lookup("opencode")
	q, ok := agents.QuestionOnScreen(k, strings.Join(lines, "\n"))
	if !ok {
		t.Fatalf("%s without its free row: OpenCode's reader reads no question", name)
	}
	return q
}

// noOwn is asked with every question allowing no own answer (OpenCode's custom answers off).
func noOwn(asked []agents.AskedQuestion) []agents.AskedQuestion {
	out := slices.Clone(asked)
	for i := range out {
		out[i].NoOwn = true
	}
	return out
}

// OpenCode with custom answers off, a single question: the reader reads the last option, Blue, as the free row holding
// its label. With a record that allows no own answer, the one match places it (the proof's QuestionShown) and every
// consumer reads it alike: the row's read lists Blue as a choice (no free row) and offers no text, choose 3 presses 3,
// an own text names nothing. A record that allows an own answer does not match the frame; with no record the read
// stays as read and choose refuses the reader's free row.
func TestCustomAnswersOffSingle(t *testing.T) {
	f, seen := questionFacts(t, "opencode"), ownOff(t, "opencode-textone-0-open.txt")
	if len(seen.Rows) != 3 || seen.Free != 3 || seen.Typed != "Blue" {
		t.Fatalf("precondition: the reader reads Blue as the free row holding its label: %+v", seen)
	}
	one := noOwn(colourOnly)
	if got := agents.QuestionShown(seen, one); got != 0 {
		t.Errorf("proof: QuestionShown = %d, want 0", got)
	}
	if got := agents.QuestionShown(seen, colourOnly); got != -1 {
		t.Errorf("a record with an own answer: QuestionShown = %d, want -1 (its frame has a free row)", got)
	}
	r := agents.QuestionRead(f, seen, one, true)
	if len(r.Choices) != 3 || r.Choices[2].Free || r.Choices[2].Label != "Blue" ||
		slices.Contains(r.Actions, agents.ActionText) || !slices.Contains(r.Actions, agents.ActionChoose) {
		t.Errorf("row: the read %+v; want three choices, Blue no free row, choose and no text", r)
	}
	choose3 := agents.QuestionAct{Name: agents.ActionChoose, Digit: 3}
	if key, ok := agents.ActionKey(f, seen, one, choose3); !ok || key.Key != "3" {
		t.Errorf("action: choose 3 names %v (ok %v), want 3", key, ok)
	}
	if key, ok := agents.ActionKey(f, seen, one, agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}); ok {
		t.Errorf("action: text names %v, want none (no own answer)", key)
	}
	if key, ok := agents.ActionKey(f, seen, nil, choose3); ok {
		t.Errorf("no record: choose 3 names %v, want none (the reader's free row)", key)
	}
}

// OpenCode with custom answers off, a two-question call (a single choice, then a multi-select): the one match places
// each step by the record that allows no own answer, the first question and the multi-select; on the multi-select the
// row's read lists Cherry as a ticked choice (no free row), choose 3 presses 3, and next leaves by Tab (no free row to
// check). The ordinary frame with its free row is placed as before by a record with an own answer,
// and not by one without (fail closed).
func TestCustomAnswersOffMultiAndTwoQuestions(t *testing.T) {
	f, both := questionFacts(t, "opencode"), noOwn(colourFruits)
	open, fruits := ownOff(t, "opencode-act-0-open.txt"), ownOff(t, "opencode-act-1-next-tab.txt")
	ticked := ownOff(t, "opencode-act-3-choose3-3.txt")
	if len(fruits.Rows) != 3 || !fruits.Multi || len(ticked.Rows) != 3 || !ticked.Rows[0].Ticked || !ticked.Rows[2].Ticked {
		t.Fatalf("precondition: the fruits' three boxes, Apple and Cherry ticked on the third: %+v / %+v", fruits, ticked)
	}
	if agents.QuestionShown(open, both) != 0 || agents.QuestionShown(fruits, both) != 1 ||
		agents.QuestionShown(ticked, both) != 1 {
		t.Errorf("proof: the colour at %d, fruits at %d and %d; want 0, 1, 1", agents.QuestionShown(open, both),
			agents.QuestionShown(fruits, both), agents.QuestionShown(ticked, both))
	}
	r := agents.QuestionRead(f, ticked, both, true)
	if len(r.Choices) != 3 || r.Choices[2].Free || !r.Choices[2].Ticked || r.Choices[2].Label != "Cherry" || r.Step != 2 ||
		slices.Contains(r.Actions, agents.ActionText) {
		t.Errorf("row: the read %+v; want three choices at step 2, Cherry ticked and no free row, no text", r)
	}
	if key, ok := agents.ActionKey(f, fruits, both, agents.QuestionAct{Name: agents.ActionChoose, Digit: 3}); !ok ||
		key.Key != "3" {
		t.Errorf("action: choose 3 names %v (ok %v), want 3", key, ok)
	}
	if key, ok := agents.ActionKey(f, ticked, both, agents.QuestionAct{Name: agents.ActionNext}); !ok || key.Key != "tab" {
		t.Errorf("action: next with the ticks right names %v (ok %v), want tab", key, ok)
	}
	ordinary := capturedRead(t, "opencode", "opencode-act-0-open.txt")
	if got := agents.QuestionShown(ordinary, colourFruits); got != 0 || !agents.QuestionRead(f, ordinary, colourFruits, true).Choices[3].Free {
		t.Errorf("the ordinary frame: QuestionShown = %d, want 0 with its fourth row free", got)
	}
	if got := agents.QuestionShown(ordinary, both); got != -1 {
		t.Errorf("the ordinary frame, a record with no own answer: QuestionShown = %d, want -1", got)
	}
}

// go by table: Back's key while the read shows a later step, Next's while it shows an earlier one (each by the cursor
// rule: Up first off Claude's free row), none at its own step, past the dialog's steps, at no step, with the step not
// known, or on a kind missing a step key.
func TestActionKeyGo(t *testing.T) {
	claude := questionFacts(t, "claude")
	noBack := claude
	noBack.Back = ""
	for _, c := range []struct {
		kind, capture string
		f             *agents.DialogFacts
		asked         []agents.AskedQuestion
		step          int
		want          agents.KeyAction
	}{
		{"claude", "claude-keys-6-enter.txt", nil, colourFruits, 1, agents.KeyAction{Key: "left"}},
		{"claude", "claude-keys-6-enter.txt", nil, colourFruits, 2, agents.KeyAction{Key: "left"}},
		{"claude", "claude-keys-6-enter.txt", nil, colourFruits, 3, none},
		{"claude", "claude-keys-0-open.txt", nil, colourFruits, 3, agents.KeyAction{Key: "right"}},
		{"claude", "claude-keys-0-open.txt", nil, colourFruits, 4, none},
		{"claude", "claude-keys-0-open.txt", nil, colourFruits, 0, none},
		{"claude", "claude-keys-0-open.txt", nil, nil, 2, none}, // no record: Claude's frame numbers no step
		{"claude", "claude-uptext-1-typedKi.txt", nil, colourFruits, 2, agents.KeyAction{Key: "up"}},
		{"claude", "claude-upback-3-typedKiwi.txt", nil, colourFruits, 1, agents.KeyAction{Key: "up"}},
		{"claude", "claude-upback-3-typedKiwi.txt", nil, colourFruits, 3, agents.KeyAction{Key: "down"}},
		{"claude", "claude-keys-6-enter.txt", &noBack, colourFruits, 1, none},
		{"opencode", "opencode-keys-0-open.txt", nil, colourFruits, 3, agents.KeyAction{Key: "tab"}},
		{"opencode", "opencode-keys-4-4.txt", nil, colourFruits, 1, none}, // its box open: no Back
		{"agy", "agy-multi-1-2.txt", nil, nil, 1, agents.KeyAction{Key: "left"}},
	} {
		f := questionFacts(t, c.kind)
		if c.f != nil {
			f = *c.f
		}
		got, ok := agents.ActionKey(f, capturedRead(t, c.kind, c.capture), c.asked, agents.QuestionAct{Name: agents.ActionGo, Step: c.step})
		if !ok {
			got = none
		}
		if got != c.want {
			t.Errorf("%s: go %d (record %v) names %v, want %v", c.capture, c.step, c.asked != nil, got, c.want)
		}
	}
	if got := agents.QuestionRead(noBack, capturedRead(t, "claude", "claude-keys-1-2.txt"), colourFruits, true).Actions; slices.Contains(got, agents.ActionGo) {
		t.Errorf("a kind with no Back key: QuestionRead's actions %v carry go", got)
	}
}

// A text sent into a row that holds text (live QST-claude-addtext) is typed after it, then moves on: on Claude's
// single choice ple after Pur with its Enter; on its multi-select wi after Ki, bare, then (the row holding Kiwi) Down to
// Submit and Enter there. A row that holds neither the start's text nor the whole takes none.
func TestActionKeyTextAfterTheRowsText(t *testing.T) {
	f := questionFacts(t, "claude")
	ple := agents.QuestionAct{Name: agents.ActionText, Text: "ple", Typed: "Pur"}
	wi := agents.QuestionAct{Name: agents.ActionText, Text: "wi", Typed: "Ki"}
	for _, c := range []struct {
		capture string
		act     agents.QuestionAct
		want    agents.KeyAction
	}{
		{"claude-addtext-1-typedPur.txt", ple, agents.KeyAction{Text: "ple", Enter: true}},
		{"claude-addtext-4-typedKi.txt", wi, agents.KeyAction{Text: "wi"}},
		{"claude-addtext-5-text-text2.txt", wi, agents.KeyAction{Key: "down"}},
		{"claude-addtext-6-text-down.txt", wi, agents.KeyAction{Key: "enter"}},
		{"claude-addtext-4-typedKi.txt", agents.QuestionAct{Name: agents.ActionText, Text: "wi", Typed: "Ba"}, none},
		{"claude-addtext-4-typedKi.txt", agents.QuestionAct{Name: agents.ActionText, Text: "wi"}, none},
	} {
		got, ok := agents.ActionKey(f, capturedRead(t, "claude", c.capture), colourFruits, c.act)
		if !ok {
			got = none
		}
		if got != c.want {
			t.Errorf("%s: text %q after %q names %v, want %v", c.capture, c.act.Text, c.act.Typed, got, c.want)
		}
	}
	if seen := capturedRead(t, "claude", "claude-addtext-5-text-text2.txt"); seen.Typed != "Kiwi" {
		t.Errorf("precondition: wi typed after Ki holds Kiwi, not %q", seen.Typed)
	}
}

// The read's answered state per step, three-valued, by kind: Claude's by its tab marks (false on a fresh dialog, true
// on the review), the step shown by its own rows (a tick counts though its tab still read `☐`; the answered colour's
// chosen row; a single choice's own text in the terminal's row is no answer); OpenCode's and agy's frames mark no step,
// so every step but the shown one is absent, the shown one by its rows (a multi-select's ticks, none ticked false; a
// single choice not known); the last step always absent. Serve's record (AskedQuestion.Answered) fills only a step the
// screen tells nothing of: agy's colour recorded false beside its ticked fruits, OpenCode's shown colour recorded true;
// Claude's marks and a multi-select's own rows win over it.
func TestQuestionReadAnswered(t *testing.T) {
	ticked := capturedRead(t, "claude", "claude-keys-3-3.txt")
	if !ticked.Rows[0].Ticked || len(ticked.Tabs) != 3 {
		t.Fatalf("precondition: Claude's fruits with Apple ticked and three tabs: %+v", ticked)
	}
	ticked.Tabs[1].Answered = false // its tab still `☐`
	recorded := func(colour, fruits *bool) []agents.AskedQuestion {
		asked := slices.Clone(colourFruits)
		asked[0].Answered, asked[1].Answered = colour, fruits
		return asked
	}
	for _, c := range []struct {
		name, kind string
		seen       agents.ScreenQuestion
		want       []*bool
		asked      []agents.AskedQuestion // nil: colourFruits, no record
	}{
		{name: "agy's colour recorded false, its fruits ticked", kind: "agy",
			seen: capturedRead(t, "agy", "agy-act-7-text-enter.txt"), want: []*bool{no, yes}, asked: recorded(no, nil)},
		{name: "OpenCode's colour shown, recorded true", kind: "opencode",
			seen: capturedRead(t, "opencode", "opencode-keys-0-open.txt"), want: []*bool{yes, nil, nil},
			asked: recorded(yes, nil)},
		{name: "Claude's fresh colour, recorded true: the marks win", kind: "claude",
			seen: capturedRead(t, "claude", "claude-keys-0-open.txt"), want: []*bool{no, no, nil},
			asked: recorded(yes, yes)},
		{name: "OpenCode's fruits untouched, recorded true: its rows win", kind: "opencode",
			seen: capturedRead(t, "opencode", "opencode-keys-1-2.txt"), want: []*bool{nil, no, nil},
			asked: recorded(nil, yes)},
	} {
		asked := c.asked
		if asked == nil {
			asked = colourFruits
		}
		steps := agents.QuestionRead(questionFacts(t, c.kind), c.seen, asked, true).Steps
		got := make([]*bool, len(steps))
		for i, s := range steps {
			got[i] = s.Answered
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: answered %s, want %s", c.name, answeredOf(got), answeredOf(c.want))
		}
	}
	for _, c := range []struct {
		name, kind string
		seen       agents.ScreenQuestion
		want       []*bool
	}{
		{"Claude's fresh colour", "claude", capturedRead(t, "claude", "claude-keys-0-open.txt"), []*bool{no, no, nil}},
		{"Claude's review", "claude", capturedRead(t, "claude", "claude-keys-6-enter.txt"), []*bool{yes, yes, nil}},
		{"Claude's fruits ticked, its tab `☐`", "claude", ticked, []*bool{yes, yes, nil}},
		{"Claude's colour answered Green", "claude", capturedRead(t, "claude", "claude-uptext-7-back-left.txt"),
			[]*bool{yes, yes, nil}},
		{"Claude's colour holding Ki", "claude", capturedRead(t, "claude", "claude-uptext-5-back-left.txt"),
			[]*bool{no, yes, nil}},
		{"OpenCode's fruits untouched", "opencode", capturedRead(t, "opencode", "opencode-keys-1-2.txt"),
			[]*bool{nil, no, nil}},
		{"OpenCode's fruits ticked", "opencode", capturedRead(t, "opencode", "opencode-keys-3-3.txt"),
			[]*bool{nil, yes, nil}},
		{"OpenCode's colour", "opencode", capturedRead(t, "opencode", "opencode-keys-0-open.txt"), []*bool{nil, nil, nil}},
		{"agy's colour", "agy", capturedRead(t, "agy", "agy-multi-0-open.txt"), []*bool{nil, nil}},
		{"agy's fruits ticked", "agy", capturedRead(t, "agy", "agy-act-7-text-enter.txt"), []*bool{nil, yes}},
	} {
		steps := agents.QuestionRead(questionFacts(t, c.kind), c.seen, colourFruits, true).Steps
		got := make([]*bool, len(steps))
		for i, s := range steps {
			got[i] = s.Answered
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: answered %s, want %s", c.name, answeredOf(got), answeredOf(c.want))
		}
	}
}

// answeredOf is a list of answered states as a test names it (true, false, absent).
func answeredOf(states []*bool) string {
	var out []string
	for _, s := range states {
		switch {
		case s == nil:
			out = append(out, "absent")
		default:
			out = append(out, strconv.FormatBool(*s))
		}
	}
	return "[" + strings.Join(out, " ") + "]"
}

// Unanswered is the first step that reads answered false for the closing action: none on a read with every step
// answered or not known; the shown step false counts for submit, not for a closing choose or text (they answer it); a
// step before it counts for each; the first of two.
func TestDialogReadUnanswered(t *testing.T) {
	shownFalse := agents.DialogRead{Step: 2, Steps: []agents.ReadStep{{Answered: yes}, {Answered: no}}}
	for _, c := range []struct {
		name, act string
		read      agents.DialogRead
		want      int
	}{
		{"every step answered, submit", agents.ActionSubmit, agents.DialogRead{Step: 3,
			Steps: []agents.ReadStep{{Answered: yes}, {Answered: yes}, {}}}, 0},
		{"the others not known, submit", agents.ActionSubmit, agents.DialogRead{Step: 2,
			Steps: []agents.ReadStep{{}, {Answered: yes}}}, 0},
		{"the shown step false, submit", agents.ActionSubmit, shownFalse, 2},
		{"the shown step false, choose", agents.ActionChoose, shownFalse, 0},
		{"the shown step false, text", agents.ActionText, shownFalse, 0},
		{"one before the shown step, submit", agents.ActionSubmit, agents.DialogRead{Step: 2,
			Steps: []agents.ReadStep{{Answered: no}, {}}}, 1},
		{"one before the shown step, choose", agents.ActionChoose, agents.DialogRead{Step: 2,
			Steps: []agents.ReadStep{{Answered: no}, {Answered: no}}}, 1},
		{"one before the shown step, text", agents.ActionText, agents.DialogRead{Step: 2,
			Steps: []agents.ReadStep{{Answered: no}, {}}}, 1},
		{"the first of two", agents.ActionSubmit, agents.DialogRead{Step: 4, Steps: []agents.ReadStep{{Answered: yes},
			{Answered: no}, {Answered: no}, {}}}, 2},
	} {
		if got := c.read.Unanswered(c.act); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
