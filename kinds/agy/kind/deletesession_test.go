package kind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/kinds/agy/kind"
)

// delete-session runs `agy conversations clean --yes <id>` (a fake agy on PATH records its argv and env), the request's env over the
// process's own; its reply says the command. An empty id or one that reads as a flag is refused and runs nothing
// (agy's clean with no id cleans every conversation).
func TestDeleteSessionArgv(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "argv")
	script := "#!/bin/sh\necho \"$HOME|$*\" >" + out + "\necho done\n"
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	req := `{"version":1,"env":{"HOME":"/h"},"id":"0c1d2e3f-4a5b-4c6d-8e7f-9a0b1c2d3e4f"}`
	b, err := kind.Handle("delete-session", []byte(req))
	if err != nil {
		t.Fatalf("delete-session: %v", err)
	}
	var r struct {
		Said string `json:"said"`
	}
	if err := json.Unmarshal(b, &r); err != nil || !strings.HasSuffix(r.Said, ": done") {
		t.Errorf("reply %s (%v), want the command's said line", b, err)
	}
	if got, _ := os.ReadFile(out); strings.TrimSpace(string(got)) != "/h|conversations clean --yes 0c1d2e3f-4a5b-4c6d-8e7f-9a0b1c2d3e4f" {
		t.Errorf("the CLI ran as %q, want HOME /h and argv %q", got, "conversations clean --yes 0c1d2e3f-4a5b-4c6d-8e7f-9a0b1c2d3e4f")
	}
	os.Remove(out)
	for _, id := range []string{"", "--yes"} {
		if _, err := kind.Handle("delete-session", []byte(`{"version":1,"env":{"HOME":"/h"},"id":"`+id+`"}`)); err == nil {
			t.Errorf("id %q: a delete ran", id)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a refused id ran the CLI")
	}
}
