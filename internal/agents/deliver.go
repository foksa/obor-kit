package agents

import "encoding/json"

// DeliverInbox is a plugin kind's deliver reply for a record whose inbox socket is the variable name: one
// {"type":"user","text":text} line posted to the socket, the text whole. ok false: the record names no socket.
func DeliverInbox(text, record, name string) map[string]any {
	var rec map[string]string
	if json.Unmarshal([]byte(record), &rec) != nil || rec[name] == "" {
		return map[string]any{"ok": false}
	}
	line, _ := json.Marshal(map[string]string{"type": "user", "text": text})
	return map[string]any{"ok": true, "delivery": map[string]any{"socket": rec[name], "lines": []string{string(line)}}}
}
