package kind

import (
	"encoding/json"
	"strings"

	"obor/internal/agents"
)

// WaitInput is the input `obor hook wait` reads (guard.Wait): the wait on the owner a Claude Code hook reports as
// {cwd, session_id, event, id, type, text, subagent}. Event is start, end or turn; a start names the dialog type
// (question or permission) and its text (a question's text, or a permission's tool and command), and Subagent when a
// subagent asks; an end names the ask's id, or none to close its session's wait.
type WaitInput struct {
	Cwd       string `json:"cwd"`
	SessionID string `json:"session_id"`
	Event     string `json:"event,omitempty"`
	ID        string `json:"id,omitempty"`
	Type      string `json:"type,omitempty"`
	Text      string `json:"text,omitempty"`
	Subagent  bool   `json:"subagent,omitempty"`
}

// waitEvent is the part of a Claude Code hook event WaitEvent reads.
type waitEvent struct {
	HookEventName string `json:"hook_event_name"`
	Cwd           string `json:"cwd"`
	SessionID     string `json:"session_id"`
	AgentID       string `json:"agent_id"` // the subagent the event is from ("": the agent itself)
	ToolName      string `json:"tool_name"`
	ToolInput     struct {
		Command   string `json:"command"`
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	} `json:"tool_input"`
	Message       string `json:"message"`        // Elicitation's message
	ElicitationID string `json:"elicitation_id"` // Elicitation's and ElicitationResult's id (URL mode)
}

// WaitEvent maps one Claude Code hook event in input to obor hook wait's input, ok false for another event. A
// PermissionRequest starts a wait: AskUserQuestion is a question with its questions as text, any other tool
// (ExitPlanMode among them) a permission with the tool and its command; one with an agent_id is a subagent's, whose
// session_id is its parent's. PostToolUse on AskUserQuestion or ExitPlanMode
// ends it, as do Interrupt and ElicitationResult; those end an ask without an id unless Elicitation names one
// (PermissionRequest carries no tool_use_id; an end with no id closes the session's wait). An MCP Elicitation starts a
// question with its message as text. Stop, StopFailure, UserPromptSubmit and SessionStart are turn events.
func WaitEvent(input []byte) (WaitInput, bool) {
	var ev waitEvent
	if json.Unmarshal(input, &ev) != nil {
		return WaitInput{}, false
	}
	w := WaitInput{Cwd: ev.Cwd, SessionID: ev.SessionID}
	switch ev.HookEventName {
	case "PermissionRequest":
		w.Event, w.Subagent = "start", ev.AgentID != ""
		if ev.ToolName == "AskUserQuestion" {
			w.Type, w.Text = agents.DialogQuestion, questionsText(ev.ToolInput.Questions)
		} else {
			w.Type, w.Text = agents.DialogPermission, permissionText(ev.ToolName, ev.ToolInput.Command)
		}
		return w, true
	case "Elicitation":
		w.Event, w.ID, w.Type, w.Text = "start", ev.ElicitationID, agents.DialogQuestion, ev.Message
		return w, true
	case "PostToolUse":
		if ev.ToolName != "AskUserQuestion" && ev.ToolName != "ExitPlanMode" {
			return WaitInput{}, false
		}
		w.Event = "end"
		return w, true
	case "Interrupt":
		w.Event = "end"
		return w, true
	case "ElicitationResult":
		w.Event, w.ID = "end", ev.ElicitationID
		return w, true
	case "Stop", "StopFailure", "UserPromptSubmit", "SessionStart":
		w.Event = "turn"
		return w, true
	}
	return WaitInput{}, false
}

// questionsText is an AskUserQuestion call's questions as one text: each question's text, in order, separated by "; ".
func questionsText(qs []struct {
	Question string `json:"question"`
}) string {
	var parts []string
	for _, q := range qs {
		if q := strings.TrimSpace(q.Question); q != "" {
			parts = append(parts, q)
		}
	}
	return strings.Join(parts, "; ")
}

// permissionText is a permission request's text: its tool and its command when it has one, else whichever is named.
func permissionText(tool, command string) string {
	switch {
	case tool != "" && command != "":
		return tool + ": " + command
	case tool != "":
		return tool
	}
	return command
}
