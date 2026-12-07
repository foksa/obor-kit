package agents_test

import (
	"os"
	"path/filepath"
	"testing"

	"obor/internal/agents"
)

// capturedRead is the kind's read of a question probe's capture (tests/conformance/testdata/question).
func capturedRead(t *testing.T, kind, name string) agents.ScreenQuestion {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "tests", "conformance", "testdata", "question", name))
	if err != nil {
		t.Fatal(err)
	}
	k, ok := kinds.Lookup(kind)
	if !ok {
		t.Fatalf("no kind %s", kind)
	}
	q, ok := agents.QuestionOnScreen(k, string(b))
	if !ok {
		t.Fatalf("%s: the %s reader reads no question", name, kind)
	}
	return q
}

// questionFacts is kind's question facts, as its manifest gives them.
func questionFacts(t *testing.T, kind string) agents.DialogFacts {
	t.Helper()
	k, ok := kinds.Lookup(kind)
	if !ok {
		t.Fatalf("no kind %s", kind)
	}
	return k.Caps().Dialog.Question
}

var (
	colourFruits = []agents.AskedQuestion{
		{Question: "Which colour do you prefer?", Labels: []string{"Red", "Green", "Blue"}},
		{Question: "Which fruits do you like?", Labels: []string{"Apple", "Banana", "Cherry"}, Multi: true},
	}
	colourOnly   = colourFruits[:1]
	fruitsColour = []agents.AskedQuestion{colourFruits[1], colourFruits[0]}
	// greenApplesCherriesKiwi is the probes' answers: Green, then Apple and Cherry with the own text Kiwi.
	greenApplesCherriesKiwi = []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}, Text: "Kiwi"}}
)

// The rule by table: each capture of a probe's walk, read by its kind and given the probe's answers, names the key the
// probe pressed next (the probe's walk replayed as a pure table), and the last step's Enter after every question.
func TestNextKeyOnTheCaptures(t *testing.T) {
	enter, down, tab := agents.KeyAction{Key: "enter"}, agents.KeyAction{Key: "down"}, agents.KeyAction{Key: "tab"}
	key := func(k string) agents.KeyAction { return agents.KeyAction{Key: k} }
	for _, c := range []struct {
		kind, capture string
		asked         []agents.AskedQuestion
		answers       []agents.QuestionAnswer
		i             int
		want          agents.KeyAction
	}{
		{"claude", "claude-keys-0-open.txt", colourFruits, greenApplesCherriesKiwi, 0, key("2")},
		{"claude", "claude-keys-1-2.txt", colourFruits, greenApplesCherriesKiwi, 1, key("1")},
		{"claude", "claude-keys-2-1.txt", colourFruits, greenApplesCherriesKiwi, 1, key("3")},
		{"claude", "claude-keys-3-3.txt", colourFruits, greenApplesCherriesKiwi, 1, agents.KeyAction{Text: "Kiwi"}},
		{"claude", "claude-keys-4-text.txt", colourFruits, greenApplesCherriesKiwi, 1, down},
		{"claude", "claude-keys-5-down.txt", colourFruits, greenApplesCherriesKiwi, 1, enter},
		{"claude", "claude-keys-6-enter.txt", colourFruits, greenApplesCherriesKiwi, 2, enter},
		{"opencode", "opencode-keys-0-open.txt", colourFruits, greenApplesCherriesKiwi, 0, key("2")},
		{"opencode", "opencode-keys-1-2.txt", colourFruits, greenApplesCherriesKiwi, 1, key("1")},
		{"opencode", "opencode-keys-2-1.txt", colourFruits, greenApplesCherriesKiwi, 1, key("3")},
		{"opencode", "opencode-keys-3-3.txt", colourFruits, greenApplesCherriesKiwi, 1, key("4")},
		{"opencode", "opencode-keys-4-4.txt", colourFruits, greenApplesCherriesKiwi, 1, agents.KeyAction{Text: "Kiwi"}},
		{"opencode", "opencode-keys-5-text.txt", colourFruits, greenApplesCherriesKiwi, 1, enter},
		{"opencode", "opencode-keys-6-enter.txt", colourFruits, greenApplesCherriesKiwi, 1, tab},
		{"opencode", "opencode-keys-7-tab.txt", colourFruits, greenApplesCherriesKiwi, 2, enter},
		{"agy", "agy-multi-0-open.txt", colourFruits, []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}}}, 0, key("2")},
		{"agy", "agy-multi-1-2.txt", colourFruits, []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}}}, 1, key("1")},
		{"agy", "agy-multi-2-1.txt", colourFruits, []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}}}, 1, key("3")},
		{"agy", "agy-multi-3-3.txt", colourFruits, []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}}}, 1, enter},
		{"agy", "agy-writein-0-open.txt", colourOnly, []agents.QuestionAnswer{{Text: "Purple"}}, 0, key("4")},
		{"agy", "agy-writein-1-4.txt", colourOnly, []agents.QuestionAnswer{{Text: "Purple"}}, 0, agents.KeyAction{Text: "Purple"}},
		{"agy", "agy-writein-2-text.txt", colourOnly, []agents.QuestionAnswer{{Text: "Purple"}}, 0, enter},
		// the later probes: OpenCode's own text in a single question (its box hint `enter submit  esc close`), agy's
		// multi-select before the last question (left by Right) and its write-in as the last question
		{"opencode", "opencode-textone-0-open.txt", colourOnly, []agents.QuestionAnswer{{Text: "jade"}}, 0, key("4")},
		{"opencode", "opencode-textone-1-4.txt", colourOnly, []agents.QuestionAnswer{{Text: "jade"}}, 0,
			agents.KeyAction{Text: "jade"}},
		{"opencode", "opencode-textone-2-text.txt", colourOnly, []agents.QuestionAnswer{{Text: "jade"}}, 0, enter},
		{"opencode", "opencode-carry-1-4.txt", colourFruits, []agents.QuestionAnswer{{Text: "Purple"}, {Options: []int{0, 2}}}, 0,
			agents.KeyAction{Text: "Purple"}},
		{"agy", "agy-multifirst-2-3.txt", fruitsColour, []agents.QuestionAnswer{{Options: []int{0, 2}}, {Options: []int{1}}}, 0,
			key("right")},
		{"agy", "agy-multiwritein-3-4.txt", colourFruits, []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0}, Text: "Kiwi"}},
			1, agents.KeyAction{Text: "Kiwi"}},
		// the free row's case: Claude's cursor on its free row (a digit there is typed as text) takes Up first, in a
		// single choice and before a multi-select's tick; then the digit (QST-claude-upfree)
		{"claude", "claude-upfree-1-down3.txt", colourOnly, []agents.QuestionAnswer{{Options: []int{1}}}, 0, key("up")},
		{"claude", "claude-upfree-2-up.txt", colourOnly, []agents.QuestionAnswer{{Options: []int{1}}}, 0, key("2")},
		{"claude", "claude-ruletext-rex-6-down.txt", colourFruits, []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 1, 2}}},
			1, key("up")},
	} {
		seen := capturedRead(t, c.kind, c.capture)
		if got := agents.QuestionShown(seen, c.asked); got != c.i {
			t.Errorf("%s: QuestionShown = %d, want %d (read %+v)", c.capture, got, c.i, seen)
			continue
		}
		got, ok := agents.NextKey(questionFacts(t, c.kind), seen, c.asked, c.answers, c.i)
		if !ok || got != c.want {
			t.Errorf("%s: NextKey = %v, %v; want %v", c.capture, got, ok, c.want)
		}
	}
}

// The rule names nothing on a read it does not know: another question than i, the last step before every question is
// done or on a kind with no last step, Claude's review with the cursor on Cancel, an own text where the answer has none,
// a single choice's text the owner typed, answers that do not fit the question, a multi-select a kind cannot leave,
// Claude's multi-select with the cursor on no row, and agy's own text in a multi-select before the last question (its
// box's Enter would submit the whole dialog).
func TestNextKeyNone(t *testing.T) {
	claude, opencode := questionFacts(t, "claude"), questionFacts(t, "opencode")
	open := capturedRead(t, "claude", "claude-keys-0-open.txt")
	fruits := capturedRead(t, "claude", "claude-keys-4-text.txt") // Apple and Cherry ticked, Kiwi typed
	review := capturedRead(t, "claude", "claude-keys-6-enter.txt")
	onCancel := review
	onCancel.Cursor = 2
	typedColour := open
	typedColour.Rows = append([]agents.QuestionRow(nil), open.Rows...)
	typedColour.Typed, typedColour.Rows[3].Label = "Pur", "Pur"
	noCursor := capturedRead(t, "claude", "claude-keys-3-3.txt")
	noCursor.Cursor = 0
	noLeave := opencode
	noLeave.MultiLeave = ""
	noLast := claude
	noLast.LastStep = false
	applesCherries := []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}}}
	for _, c := range []struct {
		name    string
		f       agents.DialogFacts
		seen    agents.ScreenQuestion
		answers []agents.QuestionAnswer
		i       int
	}{
		{"question 0 shown, question 1 asked for", claude, open, greenApplesCherriesKiwi, 1},
		{"the last step before every question is done", claude, review, greenApplesCherriesKiwi, 1},
		{"the last step on a kind with none", noLast, review, greenApplesCherriesKiwi, 2},
		{"the review's cursor on Cancel", claude, onCancel, greenApplesCherriesKiwi, 2},
		{"an own text the answer does not have", claude, fruits, applesCherries, 1},
		{"a single choice's text typed in the terminal", claude, typedColour, greenApplesCherriesKiwi, 0},
		{"an option past the question's", claude, open, []agents.QuestionAnswer{{Options: []int{3}}, {}}, 0},
		{"a single choice with two options", claude, open, []agents.QuestionAnswer{{Options: []int{0, 1}}, {}}, 0},
		{"a single choice with an option and a text", claude, open, []agents.QuestionAnswer{{Options: []int{0}, Text: "x"}, {}}, 0},
		{"answers for fewer questions", claude, open, greenApplesCherriesKiwi[:1], 0},
		{"a multi-select the kind cannot leave", noLeave, capturedRead(t, "opencode", "opencode-keys-6-enter.txt"),
			greenApplesCherriesKiwi, 1},
		{"the cursor on no row before Submit", claude, noCursor, applesCherries, 1},
	} {
		if got, ok := agents.NextKey(c.f, c.seen, colourFruits, c.answers, c.i); ok {
			t.Errorf("%s: NextKey = %v, want none", c.name, got)
		}
	}
	agy, agyFirst := questionFacts(t, "agy"), capturedRead(t, "agy", "agy-multifirst-2-3.txt")
	if got, ok := agents.NextKey(agy, agyFirst, fruitsColour, []agents.QuestionAnswer{{Options: []int{0, 2}}, {Options: []int{1}}},
		0); !ok || got.Key != "right" {
		t.Fatalf("precondition: agy's answered multi-select before the last question: NextKey = %v, %v; want right", got, ok)
	}
	withText := []agents.QuestionAnswer{{Options: []int{0, 2}, Text: "Kiwi"}, {Options: []int{1}}}
	if got, ok := agents.NextKey(agy, agyFirst, fruitsColour, withText, 0); ok {
		t.Errorf("agy's own text in a multi-select before the last question: NextKey = %v, want none", got)
	}
}

// The free row's case is only a kind whose free row takes typed text: agy's cursor on its write-in row (which opens a box
// by its digit, FreeOpens) leaves the digit as it is.
func TestNextKeyFreeRowOpens(t *testing.T) {
	agy := questionFacts(t, "agy")
	seen := capturedRead(t, "agy", "agy-multi-0-open.txt")
	if !agy.FreeOpens || seen.Free != 4 {
		t.Fatalf("precondition: agy opens its free row (%v), the read's free row 4 (%d)", agy.FreeOpens, seen.Free)
	}
	seen.Cursor = 4
	if got, ok := agents.NextKey(agy, seen, colourFruits, []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0}}}, 0); !ok ||
		got.Key != "2" {
		t.Errorf("agy's cursor on its write-in row: NextKey = %v, %v; want 2", got, ok)
	}
}

// KeyTook by table: a read of another question or the last step took; the same read did not (a stale read, a lost or
// doubled key); a changed read of the same question took (a tick, the cursor, a text); after a text with Enter, the read
// holding the text in the same box state did not (its Enter not yet), the box closed did; a read of no asked question
// took nothing.
func TestKeyTook(t *testing.T) {
	open := capturedRead(t, "claude", "claude-keys-0-open.txt")
	ticked := capturedRead(t, "claude", "claude-keys-2-1.txt")
	toggled := capturedRead(t, "claude", "claude-keys-3-3.txt")
	review := capturedRead(t, "claude", "claude-keys-6-enter.txt")
	boxOpen := capturedRead(t, "opencode", "opencode-keys-4-4.txt")
	typedOpen := capturedRead(t, "opencode", "opencode-keys-5-text.txt")
	closed := capturedRead(t, "opencode", "opencode-keys-6-enter.txt")
	kiwiEnter := agents.KeyAction{Text: "Kiwi", Enter: true}
	for _, c := range []struct {
		name      string
		prev, cur agents.ScreenQuestion
		i         int
		act       agents.KeyAction
		took      bool
	}{
		{"the next question", open, ticked, 0, agents.KeyAction{Key: "2"}, true},
		{"the last step", toggled, review, 1, agents.KeyAction{Key: "enter"}, true},
		{"the same read", ticked, ticked, 1, agents.KeyAction{Key: "3"}, false},
		{"a tick changed", ticked, toggled, 1, agents.KeyAction{Key: "3"}, true},
		{"the text landed, its Enter not yet", boxOpen, typedOpen, 1, kiwiEnter, false},
		{"the text and its Enter landed", boxOpen, closed, 1, kiwiEnter, true},
		{"the text landed, typed bare", boxOpen, typedOpen, 1, agents.KeyAction{Text: "Kiwi"}, true},
		{"a read of no asked question", ticked, agents.ScreenQuestion{Title: "Other?"}, 1, agents.KeyAction{Key: "3"}, false},
	} {
		if got := agents.KeyTook(c.prev, c.cur, colourFruits, c.i, c.act); got != c.took {
			t.Errorf("%s: KeyTook = %v, want %v", c.name, got, c.took)
		}
	}
}

// QuestionShown tells the shown question by its step where the frame numbers one (agy), else by its words; the last
// step is len(asked); a frame whose step and words disagree, or that shows no asked question, is -1.
func TestQuestionShown(t *testing.T) {
	agyFirst := capturedRead(t, "agy", "agy-multi-0-open.txt")
	wrongStep := agyFirst
	wrongStep.Step = 2
	for _, c := range []struct {
		name string
		seen agents.ScreenQuestion
		want int
	}{
		{"agy's step 1", agyFirst, 0},
		{"Claude's second tab by its words", capturedRead(t, "claude", "claude-keys-1-2.txt"), 1},
		{"OpenCode's Submit page", capturedRead(t, "opencode", "opencode-keys-7-tab.txt"), 2},
		{"a step whose words are another question's", wrongStep, -1},
		{"no asked question", agents.ScreenQuestion{Title: "Other?", Free: 1, Rows: []agents.QuestionRow{{Digit: 1}}}, -1},
	} {
		if got := agents.QuestionShown(c.seen, colourFruits); got != c.want {
			t.Errorf("%s: QuestionShown = %d, want %d", c.name, got, c.want)
		}
	}
}

// ReviewNames: Claude's review tab lists the asked texts in order (yes); the same tab against other texts, fewer or
// more asked questions, a question step, and OpenCode's Submit page, which lists none, are no.
func TestReviewNames(t *testing.T) {
	claudeReview := capturedRead(t, "claude", "claude-keys-6-enter.txt")
	other := []agents.AskedQuestion{{Question: "Which tea do you drink?"}, colourFruits[1]}
	for _, c := range []struct {
		name  string
		seen  agents.ScreenQuestion
		asked []agents.AskedQuestion
		want  bool
	}{
		{"Claude's review of its own texts", claudeReview, colourFruits, true},
		{"Claude's review of other texts", claudeReview, other, false},
		{"Claude's review of the first question alone", claudeReview, colourFruits[:1], false},
		{"Claude's question step", capturedRead(t, "claude", "claude-keys-1-2.txt"), colourFruits, false},
		{"OpenCode's Submit page", capturedRead(t, "opencode", "opencode-keys-7-tab.txt"), colourFruits, false},
	} {
		if got := agents.ReviewNames(c.seen, c.asked); got != c.want {
			t.Errorf("%s: ReviewNames = %v, want %v", c.name, got, c.want)
		}
	}
}

// QuestionWalkable by facts: the three kinds' walk their two questions; a kind with no digits walks none, and one with
// no way out of a multi-select walks a single choice only.
func TestQuestionWalkable(t *testing.T) {
	for _, kind := range []string{"claude", "opencode", "agy"} {
		if !agents.QuestionWalkable(questionFacts(t, kind), colourFruits) {
			t.Errorf("%s: its facts do not walk the colour and the fruits", kind)
		}
	}
	noLeave := agents.DialogFacts{Digits: true, Text: true}
	for _, c := range []struct {
		name  string
		f     agents.DialogFacts
		asked []agents.AskedQuestion
		want  bool
	}{
		{"no digits", agents.DialogFacts{Text: true, MultiLeave: agents.MultiLeaveTab}, colourFruits[:1], false},
		{"no way out, a single choice", noLeave, colourFruits[:1], true},
		{"no way out, a multi-select", noLeave, colourFruits, false},
	} {
		if got := agents.QuestionWalkable(c.f, c.asked); got != c.want {
			t.Errorf("%s: QuestionWalkable = %v, want %v", c.name, got, c.want)
		}
	}
}

// SameDecision ignores the cursor, the rows' screen places and a narrow pane's cut, and sees a step, a tick, an own
// text, the box, a row's label and a tab's mark change.
func TestSameDecision(t *testing.T) {
	t.Parallel()
	was := agents.ScreenQuestion{Step: 2, Steps: 2, Title: "Which fruits do you like?", Multi: true, Free: 4, Cursor: 1,
		Rows: []agents.QuestionRow{{Digit: 1, Label: "Apple", Ticked: true, Row: 3}, {Digit: 2, Label: "Banana", Row: 5},
			{Digit: 3, Label: "Cherry", Row: 7}, {Digit: 4, Label: "Type something", Row: 9}},
		Tabs: []agents.QuestionTab{{Label: "Colour", Answered: true}, {Label: "Fruits"}, {Label: "Submit", Review: true}}}
	if !agents.SameDecision(was, was) {
		t.Fatal("precondition: a read is not the same decision as itself")
	}
	edit := func(fn func(*agents.ScreenQuestion)) agents.ScreenQuestion {
		q := was
		q.Rows = append([]agents.QuestionRow(nil), was.Rows...)
		q.Tabs = append([]agents.QuestionTab(nil), was.Tabs...)
		fn(&q)
		return q
	}
	for _, c := range []struct {
		name string
		edit func(*agents.ScreenQuestion)
		same bool
	}{
		{"the cursor moved", func(q *agents.ScreenQuestion) { q.Cursor = 0; q.AtSubmit = true }, true},
		{"drawn a row lower", func(q *agents.ScreenQuestion) {
			for i := range q.Rows {
				q.Rows[i].Row++
			}
		}, true},
		{"a narrow pane's cut", func(q *agents.ScreenQuestion) { q.Title = "Which fruits do…"; q.Rows[1].Label = "Ban…" },
			true},
		{"another step", func(q *agents.ScreenQuestion) { q.Step = 1 }, false},
		{"a tick toggled", func(q *agents.ScreenQuestion) { q.Rows[1].Ticked = true }, false},
		{"the free row's tick", func(q *agents.ScreenQuestion) { q.Rows[3].Ticked = true }, false},
		{"an own text typed", func(q *agents.ScreenQuestion) { q.Typed = "Kiwi"; q.Rows[3].Label = "Kiwi" }, false},
		{"the box opened", func(q *agents.ScreenQuestion) { q.Open = true }, false},
		{"a cut that is not a prefix", func(q *agents.ScreenQuestion) { q.Rows[1].Label = "Bla…" }, false},
		{"a tab marked answered", func(q *agents.ScreenQuestion) { q.Tabs[1].Answered = true }, false},
	} {
		if got := agents.SameDecision(was, edit(c.edit)); got != c.same {
			t.Errorf("%s: SameDecision = %v, want %v", c.name, got, c.same)
		}
	}
}
