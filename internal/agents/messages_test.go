package agents_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"obor/internal/agents"
)

// chatKind is a kind whose Messages returns msgs as given (an external kind that cuts nothing), noting it was asked.
type chatKind struct {
	agents.Kind
	caps  agents.Caps
	msgs  []agents.Message
	asked bool
}

func (k *chatKind) Caps() agents.Caps { return k.caps }
func (k *chatKind) Messages([]byte) ([]agents.Message, bool) {
	k.asked = true
	return k.msgs, true
}

// MessagesOf cuts a tool's and a result's text to MessageCut at a rune boundary and marks it Cut, whatever the kind
// returned; a short result, user and assistant text stay whole and unmarked.
func TestMessagesOfCutsToolAndResultText(t *testing.T) {
	// a two-byte rune straddles MessageCut: a cut at MessageCut bytes would split it.
	long := strings.Repeat("a", agents.MessageCut-1) + "é" + strings.Repeat("b", 100)
	if len(long) <= agents.MessageCut || utf8.RuneStart(long[agents.MessageCut]) {
		t.Fatalf("precondition: %d bytes, a rune's middle at MessageCut", len(long))
	}
	want := strings.Repeat("a", agents.MessageCut-1)
	k := &chatKind{caps: agents.Caps{Messages: true}, msgs: []agents.Message{
		{Role: agents.RoleUser, Text: long},
		{Role: agents.RoleAssistant, Text: long},
		{Role: agents.RoleTool, Text: long, ID: "t1", Name: "Bash"},
		{Role: agents.RoleResult, Text: long, ID: "t1"},
		{Role: agents.RoleResult, Text: "short", ID: "t2"},
	}}
	msgs, known := agents.MessagesOf(k, []byte("x\n"))
	if !known || len(msgs) != 5 {
		t.Fatalf("MessagesOf = %d rows, known %v; want the kind's 5", len(msgs), known)
	}
	for _, m := range msgs[:2] {
		if m.Text != long || m.Cut {
			t.Errorf("%s: %d bytes, Cut %v; want the whole %d, not cut", m.Role, len(m.Text), m.Cut, len(long))
		}
	}
	for _, m := range msgs[2:4] {
		if m.Text != want || !m.Cut || !utf8.ValidString(m.Text) {
			t.Errorf("%s: %d bytes, Cut %v; want %d (the rune left out), Cut", m.Role, len(m.Text), m.Cut, len(want))
		}
	}
	if m := msgs[4]; m.Text != "short" || m.Cut {
		t.Errorf("a short result: %q, Cut %v", m.Text, m.Cut)
	}
}

// A kind without Caps.Messages is never asked: no rows, not known.
func TestMessagesOfAsksOnlyAKindWithTheFact(t *testing.T) {
	k := &chatKind{msgs: []agents.Message{{Role: agents.RoleUser, Text: "hi"}}}
	if msgs, known := agents.MessagesOf(k, []byte("x\n")); known || msgs != nil || k.asked {
		t.Errorf("MessagesOf = %v, %v (asked %v); want none, the kind not asked", msgs, known, k.asked)
	}
}
