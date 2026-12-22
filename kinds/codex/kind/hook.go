package kind

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"obor/internal/agents"
)

// Codex's hooks of obor's (docs/research/dialog-waits-by-hook.md, "Results (P5 Codex)"): each start registers waitHooks as
// -c options, with the hash Codex trusts each by, so Codex asks nothing and the user's config.toml is not written. Each
// runs `obor kind codex hook`, which posts the waits WaitEvents reads from the event. They report a wait on the owner
// and nothing else: no guard, no lead's lines, no turn.

// The question tools of Codex: asyncTool returns at once and its question waits while the agent works on (a background
// question); blockingTool holds the turn until the answer.
const (
	asyncTool    = "request_user_input_async"
	blockingTool = "request_user_input"
)

// waitHook is one hook group of a start: Codex's event, the matcher on its tool ("": none) and the timeout in seconds.
type waitHook struct {
	event, matcher string
	timeout        int
}

// waitHooks are the groups a start registers, one per event. Interrupt's timeout is Codex's cap for it: Codex hashes
// the capped value.
var waitHooks = []waitHook{
	{"PreToolUse", asyncTool + "|" + blockingTool, 10},
	{"PermissionRequest", "", 10},
	{"PostToolUse", blockingTool, 10},
	{"UserPromptSubmit", "", 10},
	{"Interrupt", "", 3},
	{"Stop", "", 10},
}

// hookCommand is the shell command of every group: the starting kit's obor. A failure is no opinion (`|| true`): Codex
// blocks the tool call of a hook that exits 2.
func hookCommand(kit string) string {
	path := strings.ReplaceAll(filepath.Join(kit, "bin", "obor"), "'", `'\''`)
	return agents.Pin + "=1 bash '" + path + "' kind " + Name + " hook || true"
}

// HookArgs are the -c options that register waitHooks for a start from kit: one hooks.<Event> per event, then one
// hooks.state with each group's hash. A key the args set (left) stays theirs.
func HookArgs(kit string, left func(toml.Key) bool) []string {
	command := hookCommand(kit)
	var out, state []string
	for _, h := range waitHooks {
		key := toml.Key{"hooks", h.event}
		if left(key) {
			continue
		}
		matcher := ""
		if h.matcher != "" {
			matcher = "matcher=" + tomlString(h.matcher) + ","
		}
		out = append(out, "-c", fmt.Sprintf(`%s=[{%shooks=[{type="command",command=%s,timeout=%d}]}]`, dottedKey(key),
			matcher, tomlString(command), h.timeout))
		state = append(state, fmt.Sprintf(`%s={trusted_hash="%s"}`, tomlString(HookKey(h.event, 0)),
			HookHash(h.event, h.matcher, command, h.timeout)))
	}
	if key := (toml.Key{"hooks", "state"}); len(state) > 0 && !left(key) {
		out = append(out, "-c", dottedKey(key)+"={"+strings.Join(state, ",")+"}")
	}
	return out
}

// tomlString is s as a TOML basic string.
func tomlString(s string) string { return strings.TrimSpace(string(plainJSON(s))) }

// plainJSON is v as compact JSON with sorted keys and no HTML escapes.
func plainJSON(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v) // strings, numbers and maps of them: it cannot fail
	return bytes.TrimSpace(b.Bytes())
}

var upper = regexp.MustCompile(`([a-z])([A-Z])`)

// snake is a hook event's name as Codex's hook keys and hashes spell it (PreToolUse: pre_tool_use).
func snake(event string) string { return strings.ToLower(upper.ReplaceAllString(event, "${1}_${2}")) }

// HookKey is the key Codex keeps the trust of a command-line hook under in hooks.state: event's group number group (from
// 0), its first handler.
func HookKey(event string, group int) string {
	return fmt.Sprintf("/<session-flags>/config.toml:%s:%d:0", snake(event), group)
}

// HookHash is the trusted_hash Codex computes for a hook group of one command (codex-cli 0.177.1, undocumented): the
// SHA-256 of the group as compact JSON with sorted keys, every default written out (async), no matcher key when it has
// none. A hash Codex does not compute itself makes the start stop at "Hooks need review" (Dialog).
func HookHash(event, matcher, command string, timeout int) string {
	group := map[string]any{"event_name": snake(event), "hooks": []any{map[string]any{"type": "command",
		"command": command, "timeout": timeout, "async": false}}}
	if matcher != "" {
		group["matcher"] = matcher
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(plainJSON(group)))
}

// WaitInput is the input `obor hook wait` reads (guard.Wait): one event of a wait on the owner. Background: the question
// waits while the agent works on.
type WaitInput struct {
	Cwd        string `json:"cwd"`
	SessionID  string `json:"session_id"`
	Event      string `json:"event"`
	ID         string `json:"id,omitempty"`
	Type       string `json:"type,omitempty"`
	Text       string `json:"text,omitempty"`
	Background bool   `json:"background,omitempty"`
}

// hookEvent is the part of a Codex hook event WaitEvents reads. A question's text is the async tool's title, the
// blocking one's question.
type hookEvent struct {
	Name      string `json:"hook_event_name"`
	Cwd       string `json:"cwd"`
	SessionID string `json:"session_id"`
	Prompt    string `json:"prompt"`
	Tool      string `json:"tool_name"`
	ToolUseID string `json:"tool_use_id"`
	ToolInput struct {
		Command     string `json:"command"`
		Description string `json:"description"`
		Questions   []struct {
			Title    string `json:"title"`
			Question string `json:"question"`
		} `json:"questions"`
	} `json:"tool_input"`
}

// WaitEvents are the inputs of obor hook wait a Codex hook event gives, in order (nil: none, an unreadable event too):
//   - PreToolUse of a question tool starts a question, by its tool_use_id, with its questions as text; asyncTool's is a
//     background one;
//   - PermissionRequest starts a permission, with no id (Codex gives none), with its command and description as text;
//   - PostToolUse of blockingTool ends its question. asyncTool's comes before its question shows and ends nothing;
//   - UserPromptSubmit with the answers to background questions ends each one answered. That prompt is no turn event: a
//     newer question of the session stays open. Any other prompt is a turn event;
//   - Interrupt ends the session's wait, with no id;
//   - Stop is a turn event.
func WaitEvents(input []byte) []WaitInput {
	var ev hookEvent
	if json.Unmarshal(input, &ev) != nil {
		return nil
	}
	w := WaitInput{Cwd: ev.Cwd, SessionID: ev.SessionID}
	question := ev.Tool == asyncTool || ev.Tool == blockingTool
	switch {
	case ev.Name == "PreToolUse" && question:
		w.Event, w.ID, w.Type, w.Background = "start", ev.ToolUseID, agents.DialogQuestion, ev.Tool == asyncTool
		var texts []string
		for _, q := range ev.ToolInput.Questions {
			if t := strings.TrimSpace(q.Title + q.Question); t != "" {
				texts = append(texts, t)
			}
		}
		w.Text = strings.Join(texts, "; ")
	case ev.Name == "PermissionRequest":
		w.Event, w.Type, w.Text = "start", agents.DialogPermission, permissionText(ev)
	case ev.Name == "PostToolUse" && ev.Tool == blockingTool:
		w.Event, w.ID = "end", ev.ToolUseID
	case ev.Name == "Interrupt":
		w.Event = "end"
	case ev.Name == "UserPromptSubmit":
		if ids := answeredIDs(ev.Prompt); len(ids) > 0 {
			var out []WaitInput
			for _, id := range ids {
				w.Event, w.ID = "end", id
				out = append(out, w)
			}
			return out
		}
		w.Event = "turn"
	case ev.Name == "Stop":
		w.Event = "turn"
	default:
		return nil
	}
	return []WaitInput{w}
}

// permissionText is a permission's text: its command (the tool's name when it has none), then the description in
// parentheses.
func permissionText(ev hookEvent) string {
	text := ev.ToolInput.Command
	if text == "" {
		text = ev.Tool
	}
	if ev.ToolInput.Description != "" {
		text += " (" + ev.ToolInput.Description + ")"
	}
	return text
}

// answeredIDs are the tool_use_ids of the background questions prompt answers, each once; nil for any other prompt.
// Codex submits the answers as a JSON array between two tags, each item's questionItemId itself a JSON array
// [tool, tool_use_id, index].
func answeredIDs(prompt string) []string {
	const open, end = "<send_user_message_question_reply>", "</send_user_message_question_reply>"
	body, ok := strings.CutPrefix(strings.TrimSpace(prompt), open)
	if !ok {
		return nil
	}
	body, _, _ = strings.Cut(body, end)
	var answers []struct {
		Item string `json:"questionItemId"`
	}
	if json.Unmarshal([]byte(body), &answers) != nil {
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	for _, a := range answers {
		var item []any
		if json.Unmarshal([]byte(a.Item), &item) != nil || len(item) < 2 {
			continue
		}
		if id, _ := item[1].(string); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}
