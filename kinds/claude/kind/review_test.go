package kind_test

import (
	"path/filepath"
	"slices"
	"testing"

	"obor/internal/agents"
)

// The question call's read of the review tab lists the question texts the tab shows, in order: the probe's two short
// ones, and a wrapped one under a `│` gutter with its rows joined by one space beside a short one. A question step lists
// none.
func TestQuestionReviewed(t *testing.T) {
	k := claude(t)
	long := "Apart from (3), which is being fixed (the input box isn't hidden), keep the other 7 trial defaults as " +
		"owner decisions? (1) the page answers a blocked integrator, (2) `obor restart` is the CLI version of " +
		"Start, (4) the dark terminal and the link sheet, (5) the row model with one scroller, (6) the 1 s poll, " +
		"(7) your web prompt typed into the pane, (8) two-tap Interrupt and a hidden top bar on the phone."
	for _, c := range []struct {
		path   string
		review bool
		want   []string
	}{
		{filepath.Join(captures, "claude-keys-6-enter.txt"), true,
			[]string{"Which colour do you prefer?", "Which fruits do you like?"}},
		{filepath.Join(questions, "claude-question-last.txt"), true, []string{long, "After the three dialog fixes " +
			"(input box hidden, faster answers, free text in dialogs), is the console ready for release prep?"}},
		{filepath.Join(captures, "claude-keys-1-2.txt"), false, nil},
	} {
		got, ok := agents.QuestionOnScreen(k, read(t, c.path))
		name := filepath.Base(c.path)
		if !ok || got.Review != c.review {
			t.Errorf("%s: precondition: a question read %v with review %v; want review %v", name, ok, got.Review, c.review)
			continue
		}
		if !slices.Equal(got.Reviewed, c.want) {
			t.Errorf("%s: Reviewed = %q, want %q", name, got.Reviewed, c.want)
		}
	}
}
