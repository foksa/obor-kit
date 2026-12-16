package checks

import (
	"testing"

	"obor/internal/app/port"
)

// the merge's body is the worker report's whole Summary section (an opening sentence and its bullets), on every
// path — the gate's own merge, a moved target, the integrator's resolved merge — while the no-title subject stays its
// first line alone; a squash (merge.style squash) has the same message under the subject "T-xx: …".
func TestMergeMessageSummaryBody(t *testing.T) {
	t.Parallel()
	const summary = "Cut the subject at 100."
	const body = "Cut the subject at 100.\n" +
		"- internal/app/steps.go: the whole section into GateInput.Body\n" +
		"- internal/checks/scratch.go: the message"
	for _, c := range []struct {
		name, title, moved, resolver string
		squash                       bool
		want                         string
	}{
		{"lane, a stored title", "Stored", "", "", false, "Merge T-05: Stored\n\nSummary: " + body},
		{"lane, no title", "", "", "", false, "Merge T-05: Cut the subject at 100.\n\nSummary: " + body},
		{"moved", "", "Merged onto the moved main at abc", "", false,
			"Merge T-05: Cut the subject at 100.\n\nMerged onto the moved main at abc\n\nSummary: " + body},
		{"resolved", "Stored", "", "kept both sides", false, "Merge T-05: Stored\n\nkept both sides\n\nSummary: " + body},
		{"squash, a stored title", "Stored", "", "", true, "T-05: Stored\n\nSummary: " + body},
		{"squash, no title", "", "", "", true, "T-05: Cut the subject at 100.\n\nSummary: " + body},
		{"squash, resolved", "Stored", "", "kept both sides", true, "T-05: Stored\n\nkept both sides\n\nSummary: " + body},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			in := port.GateInput{Task: "T-05", Title: c.title, Summary: summary, Body: body}
			if got := mergeMessage(in, c.moved, c.resolver, c.squash); got != c.want {
				t.Errorf("message\n%s\nwant\n%s", got, c.want)
			}
		})
	}
	// No Body (an old record): the summary's first line is the body.
	if got, want := mergeMessage(port.GateInput{Task: "T-05", Title: "Stored", Summary: summary}, "", "", false),
		"Merge T-05: Stored\n\nSummary: "+summary; got != want {
		t.Errorf("without a Body: message\n%s\nwant\n%s", got, want)
	}
}
