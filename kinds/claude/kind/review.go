package kind

import (
	"strings"

	"obor/internal/agents"
)

// questionRead is the question call's read of a screen's rows: Claude's question dialog (Question) and, on its review
// tab, the question texts that tab lists (Reviewed).
func questionRead(rows []string) (agents.ScreenQuestion, bool) {
	q, ok := Question(rows)
	if ok && q.Review {
		q.Reviewed = reviewed(rows)
	}
	return q, ok
}

// reviewed is the question texts the review tab lists on rows, from its last `Review your answers` row down to its
// `1. Submit answers` choice: each from its `● ` row through the rows under it up to its answer's `→` row, joined by one
// space, a `│` gutter aside (web/src/lib/testdata/questions/claude-question-last.txt).
func reviewed(rows []string) []string {
	from := -1
	for i, r := range rows {
		if strings.TrimSpace(r) == "Review your answers" {
			from = i + 1
		}
	}
	if from < 0 {
		return nil
	}
	var texts []string
	open := false
	for _, r := range rows[from:] {
		if c, ok := agents.ParseChoice(r, "❯"); ok && c.Digit == 1 && c.Label == "Submit answers" {
			break
		}
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r), "│"))
		switch {
		case strings.HasPrefix(t, "●"):
			texts, open = append(texts, strings.TrimSpace(strings.TrimPrefix(t, "●"))), true
		case strings.HasPrefix(t, "→"):
			open = false
		case open && t != "":
			texts[len(texts)-1] += " " + t
		}
	}
	return texts
}
