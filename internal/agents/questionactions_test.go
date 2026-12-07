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

// The keys face's rule by table: each capture, read by its kind and placed by the question serve holds (or none), names
// each action's next key (none: the read does not take it), and QuestionRead offers exactly the actions it names a key
// for at the action's start.
func TestActionKeyOnTheCaptures(t *testing.T) {
	key := func(k string) agents.KeyAction { return agents.KeyAction{Key: k} }
	enter, down, left, right, tab, up := key("enter"), key("down"), key("left"), key("right"), key("tab"), key("up")
	kiwiEnter, kiwiBare := agents.KeyAction{Text: "Kiwi", Enter: true}, agents.KeyAction{Text: "Kiwi"}
	for _, c := range []struct {
		kind, capture string
		asked         []agents.AskedQuestion
		choose        int // the option row choose picks
		// the next key of choose, text (Kiwi), next, back, submit
		keys    [5]agents.KeyAction
		actions []string // QuestionRead's actions (own true)
	}{
		// Claude: the colour (first of two), the fruits (last), Kiwi typed in its row, the cursor on Submit, the review;
		// a single question with the cursor on its free row (Up first, no next: no review tab); the colour with no record
		{"claude", "claude-keys-0-open.txt", colourFruits, 2, [5]agents.KeyAction{key("2"), kiwiEnter, right, none, none},
			[]string{"choose", "text", "next"}},
		{"claude", "claude-keys-1-2.txt", colourFruits, 1, [5]agents.KeyAction{key("1"), kiwiBare, down, left, down},
			[]string{"choose", "text", "next", "back", "submit"}},
		{"claude", "claude-keys-4-text.txt", colourFruits, 2, [5]agents.KeyAction{none, none, down, none, down},
			[]string{"next", "submit"}},
		{"claude", "claude-keys-5-down.txt", colourFruits, 2, [5]agents.KeyAction{none, none, enter, none, enter},
			[]string{"next", "submit"}},
		{"claude", "claude-keys-6-enter.txt", colourFruits, 1, [5]agents.KeyAction{none, none, none, left, enter},
			[]string{"back", "submit"}},
		{"claude", "claude-upfree-1-down3.txt", colourOnly, 2, [5]agents.KeyAction{up, kiwiEnter, none, none, none},
			[]string{"choose", "text"}},
		{"claude", "claude-upfree-2-up.txt", colourOnly, 2, [5]agents.KeyAction{key("2"), kiwiEnter, none, none, none},
			[]string{"choose", "text"}},
		{"claude", "claude-rightleft-1-right.txt", colourFruits, 1, [5]agents.KeyAction{key("1"), kiwiBare, down, left, down},
			[]string{"choose", "text", "next", "back", "submit"}},
		{"claude", "claude-keys-0-open.txt", nil, 2, [5]agents.KeyAction{key("2"), kiwiEnter, right, none, none},
			[]string{"choose", "text", "next"}},
		// OpenCode: the colour, the fruits (last), the free row's box open empty, then holding Kiwi, the Submit page; a
		// single question (no tabs: no Submit page, no next)
		{"opencode", "opencode-keys-0-open.txt", colourFruits, 2, [5]agents.KeyAction{key("2"), key("4"), tab, none, none},
			[]string{"choose", "text", "next"}},
		{"opencode", "opencode-keys-1-2.txt", colourFruits, 1, [5]agents.KeyAction{key("1"), key("4"), tab, left, tab},
			[]string{"choose", "text", "next", "back", "submit"}},
		{"opencode", "opencode-keys-4-4.txt", colourFruits, 1, [5]agents.KeyAction{none, kiwiBare, none, none, none},
			[]string{"text"}},
		{"opencode", "opencode-keys-5-text.txt", colourFruits, 1, [5]agents.KeyAction{none, enter, none, none, none}, nil},
		{"opencode", "opencode-keys-7-tab.txt", colourFruits, 1, [5]agents.KeyAction{none, none, none, left, enter},
			[]string{"back", "submit"}},
		{"opencode", "opencode-tableft-3-left.txt", colourFruits, 2, [5]agents.KeyAction{key("2"), key("4"), tab, none, none},
			[]string{"choose", "text", "next"}},
		{"opencode", "opencode-textone-0-open.txt", colourOnly, 2, [5]agents.KeyAction{key("2"), key("4"), none, none, none},
			[]string{"choose", "text"}},
		// agy: the colour (1/2), the fruits (2/2: Enter submits, no next), the fruits asked first (1/2: no own text
		// before the last question), a single question, the colour again after Back with Red chosen, the fruits' box
		// open; the fruits with no record (agy numbers its steps)
		{"agy", "agy-multi-0-open.txt", colourFruits, 2, [5]agents.KeyAction{key("2"), key("4"), right, none, none},
			[]string{"choose", "text", "next"}},
		{"agy", "agy-multi-1-2.txt", colourFruits, 1, [5]agents.KeyAction{key("1"), key("4"), none, left, enter},
			[]string{"choose", "text", "back", "submit"}},
		{"agy", "agy-multifirst-2-3.txt", fruitsColour, 2, [5]agents.KeyAction{key("2"), none, right, none, none},
			[]string{"choose", "next"}},
		{"agy", "agy-writein-0-open.txt", colourOnly, 2, [5]agents.KeyAction{key("2"), key("4"), none, none, none},
			[]string{"choose", "text"}},
		{"agy", "agy-left-2-left.txt", colourFruits, 2, [5]agents.KeyAction{key("2"), key("4"), right, none, none},
			[]string{"choose", "text", "next"}},
		{"agy", "agy-multiwritein-3-4.txt", colourFruits, 1, [5]agents.KeyAction{none, kiwiBare, none, none, none},
			[]string{"text"}},
		{"agy", "agy-multi-1-2.txt", nil, 1, [5]agents.KeyAction{key("1"), key("4"), none, left, enter},
			[]string{"choose", "text", "back", "submit"}},
	} {
		f, seen := questionFacts(t, c.kind), capturedRead(t, c.kind, c.capture)
		name := c.capture
		if c.asked == nil {
			name += " (no record)"
		}
		for i, act := range []agents.QuestionAct{{Name: agents.ActionChoose, Digit: c.choose}, {Name: agents.ActionText, Text: "Kiwi"},
			{Name: agents.ActionNext}, {Name: agents.ActionBack}, {Name: agents.ActionSubmit}} {
			got, ok := agents.ActionKey(f, seen, c.asked, act)
			if !ok {
				got = none
			}
			if got != c.keys[i] {
				t.Errorf("%s: %s's next key %v, want %v", name, act.Name, got, c.keys[i])
			}
		}
		if got := agents.QuestionRead(f, seen, c.asked, true).Actions; !slices.Equal(got, c.actions) {
			t.Errorf("%s: QuestionRead's actions %v, want %v", name, got, c.actions)
		}
	}
}

// choose never presses the free row's digit nor a digit the read has no row for; an own answer is offered only where the
// owner may type one (own) and the kind takes typed text or opens its free row; and a kind with no Next or Back key (its
// live row failed) is offered neither, a multi-select still left by its way out.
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
}

// QuestionRead's words: from the record while the read shows one of its questions (each step its header, else its text;
// each option row its asked label, the free row as shown), else from the read (the tab row's labels, the rows as
// shown, unlabelled steps by agy's count); the step shown, the rows' screen rows and the frame's answered marks kept;
// the exits Claude's chat row on a question and its Cancel on the review.
func TestQuestionRead(t *testing.T) {
	claude, agy := questionFacts(t, "claude"), questionFacts(t, "agy")
	headed := []agents.AskedQuestion{
		{Header: "Colour", Question: "Which colour do you prefer?", Labels: []string{"Red wine", "Green tea", "Blue sky"}},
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
			Steps: []agents.ReadStep{{Label: "Colour"}, {Label: "Which fruits do you like?"}, {Label: "Submit"}}, Step: 1,
			Choices: choices("Red wine", "Green tea", "Blue sky", "Type something."),
			Actions: []string{"choose", "text", "next"}, Exits: chat}},
		{"Claude's colour by the read", claude, open, nil, agents.DialogRead{
			Steps:   []agents.ReadStep{{Label: "Colour"}, {Label: "Fruits"}, {Label: "Submit"}},
			Choices: choices("Red", "Green", "Blue", "Type something."),
			Actions: []string{"choose", "text", "next"}, Exits: chat}},
		{"Claude's review by the record", claude, review, colourFruits, agents.DialogRead{
			Steps: []agents.ReadStep{{Label: "Which colour do you prefer?", Answered: true},
				{Label: "Which fruits do you like?", Answered: true}, {Label: "Submit"}}, Step: 3,
			Actions: []string{"back", "submit"}, Exits: review.Rows[1:]}},
		{"agy's fruits by the read", agy, agyFruits, nil, agents.DialogRead{
			Steps: []agents.ReadStep{{}, {}}, Step: 2, Choices: []agents.ReadChoice{
				{Digit: 1, Label: "Apple", Row: agyFruits.Rows[0].Row}, {Digit: 2, Label: "Banana", Row: agyFruits.Rows[1].Row},
				{Digit: 3, Label: "Cherry", Row: agyFruits.Rows[2].Row},
				{Digit: 4, Label: "Write-in...", Free: true, Row: agyFruits.Rows[3].Row}},
			Actions: []string{"choose", "text", "back", "submit"}}},
	} {
		if got := agents.QuestionRead(c.f, c.seen, c.asked, true); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: QuestionRead =\n%+v\nwant\n%+v", c.name, got, c.want)
		}
	}
	if len(review.Rows) != 2 || review.Rows[1].Label != "Cancel" {
		t.Errorf("precondition: Claude's review rows %+v, want Submit answers and Cancel", review.Rows)
	}
}

// Every read of every capture places its rows: each numbered row's and exit row's Row is the screen row that draws its
// number and label; a dialog drawn a row lower is the same read for the walk (KeyTook), its places aside.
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
	open := capturedRead(t, "claude", "claude-keys-0-open.txt")
	lower := open
	lower.Rows = append([]agents.QuestionRow(nil), open.Rows...)
	for i := range lower.Rows {
		lower.Rows[i].Row++
	}
	if agents.KeyTook(open, lower, colourFruits, 0, agents.KeyAction{Key: "2"}) {
		t.Error("KeyTook: the same read drawn a row lower took the key")
	}
}

// An action's end by table, on pairs of captures (the read it began on, a read after a key), placed by the question
// serve holds or by none: next and back end when another step shows (with no record, by the frame's title), choose when
// the step moves on or the chosen row's tick changes (not when only the cursor moved off the free row), text when a
// multi-select holds the text with no box open or the step moves on (not with the box open, nor with a single choice's
// text typed and its Enter not yet in), submit never on a read; submit halts at a question other than its own, naming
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
		{"claude", "claude-rightleft-1-right.txt", "claude-rightleft-2-1.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 1}, end{ended: true}},
		{"claude", "claude-rightleft-1-right.txt", "claude-rightleft-2-1.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 3}, end{}},
		{"claude", "claude-upfree-1-down3.txt", "claude-upfree-2-up.txt", colourOnly,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 2}, end{}},
		{"claude", "claude-rightleft-3-left.txt", "claude-rightleft-4-2.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionChoose, Digit: 2}, end{ended: true}},
		{"claude", "claude-keys-3-3.txt", "claude-keys-4-text.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{ended: true}},
		{"opencode", "opencode-keys-3-3.txt", "opencode-keys-5-text.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{}},
		{"opencode", "opencode-keys-3-3.txt", "opencode-keys-6-enter.txt", colourFruits,
			agents.QuestionAct{Name: agents.ActionText, Text: "Kiwi"}, end{ended: true}},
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
	want := []agents.ReadStep{{Label: seen.Tabs[0].Label, Answered: seen.Tabs[0].Answered},
		{Label: seen.Tabs[1].Label, Answered: seen.Tabs[1].Answered}, {Label: seen.Tabs[2].Label}}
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
// its label. With a record that allows no own answer, the one match places it (the proof's QuestionShown, the agree
// rule) and every consumer reads it alike: the row's read lists Blue as a choice (no free row) and offers no text,
// choose 3 and the form's third option press 3, an own text names nothing. A record that allows an own answer does not
// match the frame; with no record the read stays as read and choose refuses the reader's free row.
func TestCustomAnswersOffSingle(t *testing.T) {
	f, seen := questionFacts(t, "opencode"), ownOff(t, "opencode-textone-0-open.txt")
	if len(seen.Rows) != 3 || seen.Free != 3 || seen.Typed != "Blue" {
		t.Fatalf("precondition: the reader reads Blue as the free row holding its label: %+v", seen)
	}
	one := noOwn(colourOnly)
	if got := agents.QuestionShown(seen, one); got != 0 || !agents.QuestionAgrees(seen, one) {
		t.Errorf("proof: QuestionShown = %d, agrees %v; want 0, true", got, agents.QuestionAgrees(seen, one))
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
	if key, ok := agents.NextKey(f, seen, one, []agents.QuestionAnswer{{Options: []int{2}}}, 0); !ok || key.Key != "3" {
		t.Errorf("form: Blue names %v (ok %v), want 3", key, ok)
	}
	if key, ok := agents.NextKey(f, seen, one, []agents.QuestionAnswer{{Text: "Kiwi"}}, 0); ok {
		t.Errorf("form: an own text names %v, want none", key)
	}
	if key, ok := agents.ActionKey(f, seen, nil, choose3); ok {
		t.Errorf("no record: choose 3 names %v, want none (the reader's free row)", key)
	}
}

// OpenCode with custom answers off, a two-question call (a single choice, then a multi-select): the one match places
// each step by the record that allows no own answer. The first question agrees untouched; on the multi-select the row's
// read lists Cherry as a ticked choice (no free row), choose 3 presses 3, and the form with its ticks right leaves by
// Tab (no free row to check). The ordinary frame with its free row is placed as before by a record with an own answer,
// and not by one without (fail closed).
func TestCustomAnswersOffMultiAndTwoQuestions(t *testing.T) {
	f, both := questionFacts(t, "opencode"), noOwn(colourFruits)
	open, fruits := ownOff(t, "opencode-act-0-open.txt"), ownOff(t, "opencode-act-1-next-tab.txt")
	ticked := ownOff(t, "opencode-act-3-choose3-3.txt")
	if len(fruits.Rows) != 3 || !fruits.Multi || len(ticked.Rows) != 3 || !ticked.Rows[0].Ticked || !ticked.Rows[2].Ticked {
		t.Fatalf("precondition: the fruits' three boxes, Apple and Cherry ticked on the third: %+v / %+v", fruits, ticked)
	}
	if !agents.QuestionAgrees(open, both) || agents.QuestionShown(fruits, both) != 1 || agents.QuestionShown(ticked, both) != 1 {
		t.Errorf("proof: agrees %v on the colour, fruits at %d and %d; want true, 1, 1", agents.QuestionAgrees(open, both),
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
	answers := []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}}}
	if key, ok := agents.NextKey(f, open, both, answers, 0); !ok || key.Key != "2" {
		t.Errorf("form: Green names %v (ok %v), want 2", key, ok)
	}
	if key, ok := agents.NextKey(f, ticked, both, answers, 1); !ok || key.Key != "tab" {
		t.Errorf("form: the ticks right names %v (ok %v), want tab", key, ok)
	}
	ordinary := capturedRead(t, "opencode", "opencode-act-0-open.txt")
	if got := agents.QuestionShown(ordinary, colourFruits); got != 0 || !agents.QuestionRead(f, ordinary, colourFruits, true).Choices[3].Free {
		t.Errorf("the ordinary frame: QuestionShown = %d, want 0 with its fourth row free", got)
	}
	if got := agents.QuestionShown(ordinary, both); got != -1 {
		t.Errorf("the ordinary frame, a record with no own answer: QuestionShown = %d, want -1", got)
	}
}
