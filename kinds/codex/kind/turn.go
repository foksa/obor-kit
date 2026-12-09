package kind

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"obor/internal/agents"
)

// Session is the session a rollout names: its first line is its session_meta {payload: {id, cwd, timestamp, source,
// parent_thread_id}}; the line's own timestamp when the payload has none. Only the agent's own session names one: a
// child's rollout (a spawn_agent subagent's, the approvals guardian's) has a source that is no plain "cli"
// ({"subagent": …}) or a parent_thread_id, and names none.
func Session(first []byte) (agents.Session, bool) {
	var l struct {
		Timestamp string `json:"timestamp"`
		Type      string `json:"type"`
		Payload   struct {
			ID             string          `json:"id"`
			Cwd            string          `json:"cwd"`
			Timestamp      string          `json:"timestamp"`
			Source         json.RawMessage `json:"source"`
			ParentThreadID string          `json:"parent_thread_id"`
		} `json:"payload"`
	}
	var source string
	if json.Unmarshal(bytes.TrimSpace(first), &l) != nil || l.Type != "session_meta" || l.Payload.ID == "" ||
		json.Unmarshal(l.Payload.Source, &source) != nil || source != "cli" || l.Payload.ParentThreadID != "" {
		return agents.Session{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, l.Payload.Timestamp)
	if err != nil {
		at, _ = time.Parse(time.RFC3339Nano, l.Timestamp)
	}
	return agents.Session{ID: l.Payload.ID, Cwd: l.Payload.Cwd, Started: at}, true
}

// rolloutLine is the part of a rollout line LastTurn and Context read: an event_msg's turn events and its token
// counts' rate limits and usage, with the line's time.
type rolloutLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type   string `json:"type"`
		TurnID string `json:"turn_id"`
		Error  *struct {
			Message string          `json:"message"`
			Info    json.RawMessage `json:"codex_error_info"`
		} `json:"error"`
		RateLimits *struct {
			Primary, Secondary *rateWindow
		} `json:"rate_limits"`
		Info *struct {
			LastTokenUsage *struct {
				Input int `json:"input_tokens"`
			} `json:"last_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

// Context is a rollout tail's context size: the last token_count event's input tokens, that line's time and its cache
// TTL ("30m": a Codex event names none).
func Context(tail []byte) (agents.Context, bool) {
	ts, found := "", false
	var c agents.Context
	for _, line := range strings.Split(string(tail), "\n") {
		var l rolloutLine
		if json.Unmarshal([]byte(line), &l) != nil || l.Type != "event_msg" || l.Payload.Type != "token_count" ||
			l.Payload.Info == nil || l.Payload.Info.LastTokenUsage == nil {
			continue
		}
		c = agents.Context{Tokens: l.Payload.Info.LastTokenUsage.Input, TTL: "30m"}
		ts, found = l.Timestamp, true
	}
	at, err := time.Parse(time.RFC3339, ts)
	if !found || err != nil || c.Tokens < 0 {
		return agents.Context{}, false
	}
	c.At = at
	return c, true
}

// rateWindow is one rate-limit window of a token_count event: how much of it is used, when it resets (Unix seconds).
type rateWindow struct {
	UsedPercent float64 `json:"used_percent"`
	ResetsAt    int64   `json:"resets_at"`
}

// LastTurn is the rollout's last turn event, read back from the end: task_started (running: Ended false), turn_aborted
// (ended, no error) or task_complete (ended), its error {message, codex_error_info} when the turn ended on one (seen
// 2026-10-15: "usage_limit_exceeded", "You've hit your usage limit … try again at 6:30 PM"). Error is
// codex_error_info as given: a string, or the one key of an object (a variant with data); "unknown" when it is
// neither. A line that is not JSON (the partial last one, a cut first one) is skipped. An ended turn's End is its
// line's timestamp (zero: none).
//
// A turn ended on an error has its Reset from the turn's last token_count whose rate_limits has a window at
// 100% (seen 2026-10-28: {"primary":{"used_percent":100.0,"window_minutes":300,"resets_at":<epoch>}, …}; a later
// one of another limit with no windows is passed over): that window's resets_at, the later of two; else the time the
// message names ("try again at 6:00 PM", the clock of the line's time in the local zone; seen 2026-12-09: "try again
// at Dec 10th, 2026 9:00 AM", that date; agents.ResetIn); else zero.
func LastTurn(tail []byte) (agents.Turn, bool) {
	end := bytes.LastIndexByte(tail, '\n')
	if end < 0 {
		return agents.Turn{}, false
	}
	tail = tail[:end] // the bytes after the last newline are a line still being written
	var (
		t     agents.Turn
		ended bool      // t is a turn ended on an error: read on for its rate limits
		at    time.Time // its line's time
	)
	for len(tail) > 0 {
		line := tail
		if i := bytes.LastIndexByte(tail, '\n'); i >= 0 {
			line, tail = tail[i+1:], tail[:i]
		} else {
			tail = nil
		}
		var l rolloutLine
		if json.Unmarshal(line, &l) != nil || l.Type != "event_msg" {
			continue
		}
		if ended {
			if ty := l.Payload.Type; ty == "task_started" || ty == "turn_aborted" || ty == "task_complete" {
				break // the turn's start, or an earlier turn
			}
			if r := full(l.Payload.RateLimits); r > 0 {
				t.Reset = time.Unix(r, 0)
				return t, true
			}
			continue
		}
		t = agents.Turn{ID: l.Payload.TurnID, Ended: l.Payload.Type != "task_started"}
		if t.Ended {
			t.End, _ = time.Parse(time.RFC3339, l.Timestamp) // its fraction kept
		}
		switch l.Payload.Type {
		case "task_started", "turn_aborted":
			return t, true
		case "task_complete":
			e := l.Payload.Error
			if e == nil {
				return t, true
			}
			t.Error, t.Details = errorInfo(e.Info), e.Message
			at = t.End
			ended = true
		}
	}
	if !ended {
		return agents.Turn{}, false
	}
	if !at.IsZero() {
		t.Reset = agents.ResetIn(t.Details, at.In(time.Local))
	}
	return t, true
}

// full is the reset (Unix seconds) of the rate limits' windows at 100%, the later of two; 0: none is full.
func full(r *struct{ Primary, Secondary *rateWindow }) int64 {
	var reset int64
	if r == nil {
		return 0
	}
	for _, w := range []*rateWindow{r.Primary, r.Secondary} {
		if w != nil && w.UsedPercent >= 100 && w.ResetsAt > 0 {
			reset = max(reset, w.ResetsAt)
		}
	}
	return reset
}

// Reset: usage_limit_exceeded is the limit (the others, a failed connection or an overload, are not); its message
// names the reset as a clock time ("try again at 6:30 PM"; agents.ResetIn). LastTurn reads the rollout's own first.
func Reset(errText, details string, at time.Time) (time.Time, bool) {
	if errText != "usage_limit_exceeded" {
		return time.Time{}, false
	}
	return agents.ResetIn(details, at), true
}

// errorInfo is codex_error_info as given: a string, or the one key of an object; "unknown" otherwise.
func errorInfo(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) == nil && len(m) == 1 {
		for k := range m {
			return k
		}
	}
	return "unknown"
}
