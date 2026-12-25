package kind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/kinds/claude/kind"
)

// delete-session removes the session's own files under Claude's config dir: its transcript, its tool-results dir
// beside it and its file history; another session's files, history.jsonl and ~/.claude.json stay. With no recorded
// transcript it finds the session's dir by id; a session already gone is no failure; an id that is no session id is
// refused, nothing removed.
func TestDeleteSessionFiles(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	conf := filepath.Join(home, ".claude")
	const id, other = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "11111111-2222-4333-8444-555555555555"
	proj := filepath.Join(conf, "projects", "-Users-me-work-proj-wt-L-01")
	gone := []string{filepath.Join(proj, id+".jsonl"), filepath.Join(proj, id, "tool-results", "r.txt"),
		filepath.Join(conf, "file-history", id, "f@v1")}
	kept := []string{filepath.Join(proj, other+".jsonl"), filepath.Join(proj, other, "tool-results", "r.txt"),
		filepath.Join(conf, "file-history", other, "f@v1"), filepath.Join(conf, "history.jsonl"),
		filepath.Join(home, ".claude.json")}
	for _, f := range append(append([]string{}, gone...), kept...) {
		write(t, f, "x")
	}
	del := func(id, transcript string) (string, error) {
		req, _ := json.Marshal(map[string]any{"version": 1, "env": map[string]string{"HOME": home}, "id": id,
			"transcript": transcript})
		b, err := kind.Handle("delete-session", req)
		var r struct {
			Said string `json:"said"`
		}
		_ = json.Unmarshal(b, &r)
		return r.Said, err
	}
	if said, err := del(id, filepath.Join(proj, id+".jsonl")); err != nil || !strings.HasPrefix(said, "removed ") {
		t.Fatalf("delete-session = %q, %v; want removed", said, err)
	}
	for _, f := range append(gone, filepath.Join(proj, id), filepath.Join(conf, "file-history", id)) {
		if _, err := os.Lstat(f); err == nil {
			t.Errorf("%s still there", f)
		}
	}
	for _, f := range kept {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s removed: %v", f, err)
		}
	}
	if said, err := del(id, ""); err != nil || said != "nothing of session "+id+" left; nothing of its file history left; its scratch folder not removed: no scratch path" {
		t.Errorf("again: %q, %v; want nothing left, no error", said, err)
	}
	if _, err := del(other, ""); err != nil {
		t.Fatalf("by id: %v", err)
	}
	if _, err := os.Stat(filepath.Join(proj, other+".jsonl")); err == nil {
		t.Error("with no recorded transcript the session's file was not found by id")
	}
	if _, err := del("../projects", ""); err == nil {
		t.Error("a path as the id: a delete ran")
	}
	if _, err := os.Stat(filepath.Join(conf, "history.jsonl")); err != nil {
		t.Errorf("history.jsonl removed: %v", err)
	}
}
