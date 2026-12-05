package agents

import (
	"time"
	"unicode/utf8"
)

// The roles of a Message.
const (
	RoleUser      = "user"      // a prompt: a person's, or obor's own `[obor …]` line
	RoleAssistant = "assistant" // one text block of the agent's reply
	RoleTool      = "tool"      // a tool call: Name, ID, Text a one-line summary of its input
	RoleResult    = "result"    // a tool call's result: ID the call's, Error, Text its text
)

// MessageCut bounds the Text of a tool or result row (MessagesOf): longer text is cut at a UTF-8 boundary at or
// below it and marked Cut. User and assistant text is not cut.
const MessageCut = 4 << 10

// Message is one chat row a kind reads from a part of its session's transcript (Kind.Messages): who (Role), what (Text)
// and when (At, the line's time), and Off, the byte offset of its line in the part read, so a caller pages by file
// offset. A tool call and its result are two rows linked by ID (each from one line; a pair may straddle two parts).
type Message struct {
	Role  string
	Text  string
	At    time.Time
	Off   int
	ID    string // tool, result: the call's id
	Name  string // tool: the tool's name
	Error bool   // result: the tool failed
	Cut   bool   // Text was cut to MessageCut (MessagesOf)
}

// MessagesOf is k's chat rows of chunk (whole lines), every tool and result Text cut to MessageCut whatever the kind
// returned: the one call every caller uses. known false: no line of chunk is of k's format, or k has no Caps.Messages
// (such a kind is never asked).
func MessagesOf(k Kind, chunk []byte) (msgs []Message, known bool) {
	if !k.Caps().Messages {
		return nil, false
	}
	msgs, known = k.Messages(chunk)
	for i := range msgs {
		if r := msgs[i].Role; r == RoleTool || r == RoleResult {
			msgs[i].Text, msgs[i].Cut = cutText(msgs[i].Text, MessageCut)
		}
	}
	return msgs, known
}

// cutText is s cut to at most max bytes at a UTF-8 boundary, and whether it was cut.
func cutText(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	i := max
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i], true
}
