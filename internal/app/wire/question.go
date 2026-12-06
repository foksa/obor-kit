package wire

import (
	"fmt"
	"strings"
	"time"

	"obor/internal/agents"
)

// MethodQuestion is the question request's method (QuestionReq): an agent's question hook posting the structured
// question its CLI is about to show.
const MethodQuestion = "question"

// Question is the structured question an agent's CLI shows in a dialog, as its question hook posts it (obor hook
// question; one shape for every kind: Claude's, which OpenCode's plugin and agy's transport rewrite theirs to): ID is
// the CLI's call id (Claude's tool_use_id, OpenCode's and agy's call id), Questions in the dialog's order.
type Question struct {
	ID        string         `json:"id"`
	Questions []QuestionItem `json:"questions"`
}

// QuestionItem is one question of a Question: its header (the tab's label: "" for agy), its text, its options in the
// dialog's order and whether more than one may be chosen (Multi).
type QuestionItem struct {
	Header   string           `json:"header,omitempty"`
	Question string           `json:"question"`
	Options  []QuestionOption `json:"options"`
	Multi    bool             `json:"multi,omitempty"`
}

// QuestionOption is one option of a QuestionItem: its label and description ("" for agy).
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Asked is q's questions as the agree rule compares them with a screen's read (agents.QuestionAgrees): each one's text,
// its options' labels and Multi, and its header (the keys face's step label); nil for a nil q.
func (q *Question) Asked() []agents.AskedQuestion {
	if q == nil {
		return nil
	}
	out := make([]agents.AskedQuestion, 0, len(q.Questions))
	for _, item := range q.Questions {
		a := agents.AskedQuestion{Header: item.Header, Question: item.Question, Multi: item.Multi}
		for _, o := range item.Options {
			a.Labels = append(a.Labels, o.Label)
		}
		out = append(out, a)
	}
	return out
}

// QuestionReq is an agent's question hook (obor hook question): the envelope's agent, in session Session (the CLI's
// session id: serve holds the question only for the agent's current recorded session), is about to show Question.
// Serve holds it in memory for the agent (never in the event log), keyed by its id, until the agent answers it, its
// turn begins or ends, its session starts, its pane goes or a newer question replaces it; its status entry carries it
// while its pane is blocked (AgentStatus.Question). Reply: HELD <agent> <id>; refused: no agent, no question, no served
// project, a session that is not the agent's current one, an agent no pane proves.
type QuestionReq struct {
	Envelope
	Session  string    `json:"session,omitempty"`
	Question *Question `json:"question"`
}

func (QuestionReq) Method() string { return MethodQuestion }

// AnswerWalkBound is how long serve's walk of a question's dialog may take (AnswerReq with Question): under the answer
// verb's deadline, and obor web's route waits past it (its caller deadline covers the walk).
const AnswerWalkBound = 10 * time.Second

// The states of a question walk's reply (QuestionState): every answer went in and the dialog ended, or keys went out
// and the walk stopped before that.
const (
	AnswerDone    = "done"
	AnswerPartial = "partial"
)

// QuestionAnswered is a done walk's reply: the agent, the question's id and how many actions went out.
func QuestionAnswered(agent, id string, actions int) string {
	return fmt.Sprintf("ANSWERED %s (question %s: %d actions)", agent, id, actions)
}

// QuestionPartial is a partial walk's reply: the agent, the question's id and why it stopped (a sentence the page shows).
func QuestionPartial(agent, id, why string) string {
	return fmt.Sprintf("PARTIAL %s (question %s): %s", agent, id, why)
}

// QuestionState is a question walk's reply read back: AnswerPartial and its why for QuestionPartial's, else AnswerDone.
func QuestionState(reply string) (state, why string) {
	if !strings.HasPrefix(reply, "PARTIAL ") {
		return AnswerDone, ""
	}
	if _, why, ok := strings.Cut(reply, "): "); ok {
		return AnswerPartial, why
	}
	return AnswerPartial, reply
}

// OwnAnswer is whether an own answer (a typed text) can be sent to a question: never to a lane worker (keys only); not
// to a multi-select whose own text goes in without Enter (facts.MultiTextBare) on a terminal that types text only with
// Enter (enterOnly); not to a multi-select before the last question (last false) of a kind where Enter in a
// multi-select submits the whole dialog (facts.MultiLeave enter: its own-answer box's Enter too). The row's own flag and
// serve's walk read it alike.
func OwnAnswer(class string, facts agents.DialogFacts, multi, last, enterOnly bool) bool {
	return class != RoleWorker && !(multi && facts.MultiTextBare && enterOnly) &&
		!(multi && facts.MultiLeave == agents.MultiLeaveEnter && !last)
}
