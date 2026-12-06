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
