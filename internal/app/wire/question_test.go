package wire

import (
	"testing"

	"obor/internal/agents"
)

// OwnAnswer by table: a lead's own answer goes to any question of a kind whose walk can type it; never to a lane worker;
// not to Claude's multi-select (its text bare) on an Enter-only terminal.
func TestOwnAnswer(t *testing.T) {
	claude := agents.DialogFacts{Digits: true, Text: true, MultiTextBare: true, MultiLeave: agents.MultiLeaveSubmit}
	agy := agents.DialogFacts{Digits: true, FreeOpens: true, MultiLeave: agents.MultiLeaveEnter}
	for _, c := range []struct {
		name             string
		class            string
		facts            agents.DialogFacts
		multi, enterOnly bool
		own              bool
	}{
		{"a lead, Claude's single choice", RoleLead, claude, false, false, true},
		{"a lead, Claude's multi-select", RoleLead, claude, true, false, true},
		{"a worker", RoleWorker, claude, false, false, false},
		{"Claude's multi-select on an Enter-only terminal", RoleLead, claude, true, true, false},
		{"Claude's single choice on an Enter-only terminal", RoleLead, claude, false, true, true},
		{"agy's multi-select on an Enter-only terminal", RoleLead, agy, true, true, true},
	} {
		if got := OwnAnswer(c.class, c.facts, c.multi, c.enterOnly); got != c.own {
			t.Errorf("%s: OwnAnswer = %v, want %v", c.name, got, c.own)
		}
	}
}

// QuestionState reads an action walk's two replies back: ActionPartial's state and its why, ActionAnswered's done.
func TestQuestionState(t *testing.T) {
	if state, why := QuestionState(ActionAnswered("pj-rev", "submit", 3)); state != AnswerDone || why != "" {
		t.Errorf("a done reply: %q %q, want done with no why", state, why)
	}
	state, why := QuestionState(ActionPartial("pj-rev", "submit", "submit stopped: question 1 is still open"))
	if state != AnswerPartial || why != "submit stopped: question 1 is still open" {
		t.Errorf("a partial reply: %q %q, want partial with its why", state, why)
	}
}
