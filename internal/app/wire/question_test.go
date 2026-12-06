package wire

import (
	"testing"

	"obor/internal/agents"
)

// OwnAnswer by table: a lead's own answer goes to any question of a kind whose walk can type it; never to a lane worker;
// not to Claude's multi-select (its text bare) on an Enter-only terminal; not to agy's multi-select before the last
// question (Enter there submits the whole dialog), yet to the last.
func TestOwnAnswer(t *testing.T) {
	claude := agents.DialogFacts{Digits: true, Text: true, MultiTextBare: true, MultiLeave: agents.MultiLeaveSubmit}
	agy := agents.DialogFacts{Digits: true, FreeOpens: true, MultiLeave: agents.MultiLeaveEnter}
	for _, c := range []struct {
		name                   string
		class                  string
		facts                  agents.DialogFacts
		multi, last, enterOnly bool
		own                    bool
	}{
		{"a lead, Claude's single choice", RoleLead, claude, false, false, false, true},
		{"a lead, Claude's multi-select", RoleLead, claude, true, true, false, true},
		{"a worker", RoleWorker, claude, false, true, false, false},
		{"Claude's multi-select on an Enter-only terminal", RoleLead, claude, true, true, true, false},
		{"Claude's single choice on an Enter-only terminal", RoleLead, claude, false, true, true, true},
		{"agy's multi-select before the last question", RoleLead, agy, true, false, false, false},
		{"agy's multi-select as the last question", RoleLead, agy, true, true, false, true},
		{"agy's single choice before the last question", RoleLead, agy, false, false, false, true},
	} {
		if got := OwnAnswer(c.class, c.facts, c.multi, c.last, c.enterOnly); got != c.own {
			t.Errorf("%s: OwnAnswer = %v, want %v", c.name, got, c.own)
		}
	}
}

// QuestionState reads the walk's two replies back: QuestionPartial's state and its why, QuestionAnswered's done.
func TestQuestionState(t *testing.T) {
	if state, why := QuestionState(QuestionAnswered("pj-rev", "toolu_1", 3)); state != AnswerDone || why != "" {
		t.Errorf("a done reply: %q %q, want done with no why", state, why)
	}
	state, why := QuestionState(QuestionPartial("pj-rev", "toolu_1", "not all answers went in: the dialog closed"))
	if state != AnswerPartial || why != "not all answers went in: the dialog closed" {
		t.Errorf("a partial reply: %q %q, want partial with its why", state, why)
	}
}
