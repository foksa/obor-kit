package agents_test

import (
	"encoding/json"
	"testing"

	"obor/internal/agents"
)

// An inbox record that names the socket delivers one user line there, the text whole; a record naming no socket
// delivers nothing.
func TestDeliverInbox(t *testing.T) {
	got, _ := json.Marshal(agents.DeliverInbox("a\nb", `{"OBOR_X_INBOX":"/s"}`, "OBOR_X_INBOX"))
	want := `{"delivery":{"lines":["{\"text\":\"a\\nb\",\"type\":\"user\"}"],"socket":"/s"},"ok":true}`
	if string(got) != want {
		t.Errorf("DeliverInbox = %s, want %s", got, want)
	}
	for _, bad := range []string{"", "{}", `{"socket":"/s"}`, "not json"} {
		reply := agents.DeliverInbox("hi", bad, "OBOR_X_INBOX")
		if len(reply) != 1 || reply["ok"] != false {
			t.Errorf("a record %q: %v; want ok false alone", bad, reply)
		}
	}
}
