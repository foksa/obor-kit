package wire

import (
	"testing"
)

// OwnAnswer by table: a lead's own answer goes to a question; never a lane worker's.
func TestOwnAnswer(t *testing.T) {
	for class, own := range map[string]bool{RoleLead: true, RoleWorker: false} {
		if got := OwnAnswer(class); got != own {
			t.Errorf("OwnAnswer(%s) = %v, want %v", class, got, own)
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
