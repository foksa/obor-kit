package guard

// The question hook (`obor hook question`): the agent's CLI is about to show its own structured question in a
// dialog. One shape at the door, Claude Code's PreToolUse event on AskUserQuestion (tool_use_id, tool_input.questions[]
// with header, question, options[{label, description}] and multiSelect, and custom false where a question allows no
// own answer); OpenCode's plugin and agy's transport rewrite theirs to it. cmd/obor posts what Question reads to the project's serve (wire.QuestionReq) and prints nothing:
// the hook never blocks or fails the agent's call.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"obor/internal/app/wire"
	"obor/internal/project"
)

// The caps at the hook's door: a question set over any of them is not posted. Eight questions, eight options each
// (the dialog's digits end at 9 and its free row takes one), and a byte cap on each text.
const (
	maxQuestions   = 8
	maxOptions     = 8
	maxCallID      = 256
	maxHeaderBytes = 120
	maxTextBytes   = 2000 // a question's text
	maxLabelBytes  = 300
	maxDescBytes   = 1000
)

// questionEvent is the part of the hook's event the question hook reads. AgentID is set when the call runs in a
// subagent (Claude Code's agent_id): its question is never the agent's.
type questionEvent struct {
	Cwd       string `json:"cwd"`
	SessionID string `json:"session_id"`
	AgentID   string `json:"agent_id"`
	ToolUseID string `json:"tool_use_id"`
	ToolInput struct {
		Questions []struct {
			Header   string `json:"header"`
			Question string `json:"question"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
			MultiSelect bool `json:"multiSelect"`
			// Custom false: the question allows no own answer (OpenCode's custom answers off, as its plugin passes
			// it); absent: it allows one (Claude's and agy's always do).
			Custom *bool `json:"custom"`
		} `json:"questions"`
	} `json:"tool_input"`
}

// parseQuestion is the structured question on the hook's event input (the neutral shape above), with the event it
// read (its session id, its cwd); an error says why it is not posted: an unreadable event, a subagent's call, no call
// id, no question, a cap passed, a question or an option with no text, or two questions equal in text and options (the
// screen could not tell which of the two it shows).
func parseQuestion(input []byte) (wire.Question, questionEvent, error) {
	var ev questionEvent
	if err := json.Unmarshal(input, &ev); err != nil {
		return wire.Question{}, ev, fmt.Errorf("unreadable event: %v", err)
	}
	switch qs := ev.ToolInput.Questions; {
	case ev.AgentID != "":
		return wire.Question{}, ev, errors.New("a subagent's question")
	case ev.ToolUseID == "":
		return wire.Question{}, ev, errors.New("no call id")
	case len(ev.ToolUseID) > maxCallID:
		return wire.Question{}, ev, fmt.Errorf("a call id over %d bytes", maxCallID)
	case len(qs) == 0:
		return wire.Question{}, ev, errors.New("no question")
	case len(qs) > maxQuestions:
		return wire.Question{}, ev, fmt.Errorf("%d questions, over %d", len(qs), maxQuestions)
	}
	q := wire.Question{ID: ev.ToolUseID}
	for i, in := range ev.ToolInput.Questions {
		n := i + 1
		switch {
		case in.Question == "":
			return wire.Question{}, ev, fmt.Errorf("question %d has no text", n)
		case len(in.Question) > maxTextBytes:
			return wire.Question{}, ev, fmt.Errorf("question %d's text is over %d bytes", n, maxTextBytes)
		case len(in.Header) > maxHeaderBytes:
			return wire.Question{}, ev, fmt.Errorf("question %d's header is over %d bytes", n, maxHeaderBytes)
		case len(in.Options) == 0:
			return wire.Question{}, ev, fmt.Errorf("question %d has no option", n)
		case len(in.Options) > maxOptions:
			return wire.Question{}, ev, fmt.Errorf("question %d has %d options, over %d", n, len(in.Options), maxOptions)
		}
		item := wire.QuestionItem{Header: in.Header, Question: in.Question, Multi: in.MultiSelect,
			NoOwn: in.Custom != nil && !*in.Custom}
		for j, o := range in.Options {
			switch {
			case o.Label == "":
				return wire.Question{}, ev, fmt.Errorf("question %d's option %d has no label", n, j+1)
			case len(o.Label) > maxLabelBytes:
				return wire.Question{}, ev, fmt.Errorf("question %d's option %d's label is over %d bytes", n, j+1, maxLabelBytes)
			case len(o.Description) > maxDescBytes:
				return wire.Question{}, ev, fmt.Errorf("question %d's option %d's description is over %d bytes", n, j+1, maxDescBytes)
			}
			item.Options = append(item.Options, wire.QuestionOption{Label: o.Label, Description: o.Description})
		}
		for k, prev := range q.Questions {
			if prev.Question == item.Question && slices.Equal(prev.Options, item.Options) {
				return wire.Question{}, ev, fmt.Errorf("questions %d and %d are equal in text and options", k+1, n)
			}
		}
		q.Questions = append(q.Questions, item)
	}
	return q, ev, nil
}

// QuestionPost is what the question hook posts to the serve of the project at Root: the session's agent
// (project.SelfAgent: derived) and role, its session id and the question.
type QuestionPost struct {
	Root, Agent, Role, Session string
	Question                   wire.Question
}

// Question is the question hook's post for the event input. ok false: outside an obor project, a config that does not
// load, no agent name, or a question parseQuestion does not post.
func Question(input []byte, env project.Env) (QuestionPost, bool) {
	q, ev, err := parseQuestion(input)
	if err != nil {
		return QuestionPost{}, false
	}
	if ev.Cwd == "" {
		ev.Cwd, _ = os.Getwd()
	}
	repo, cfg, _, err := loadAt(ev.Cwd)
	if repo == nil || err != nil {
		return QuestionPost{}, false
	}
	role := project.DetectRole(repo, cfg, env)
	p := QuestionPost{Root: cfg.Root, Agent: project.SelfAgent(cfg, role), Role: role.Role, Session: ev.SessionID, Question: q}
	return p, recordable(p.Agent)
}
