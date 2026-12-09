package kind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/kinds/pi/kind"
)

// delete-session unlinks the session's file under pi's sessions dir (the recorded one, else found by id); another
// session's file stays; a file already gone is no failure; a recorded path outside the sessions dir is not touched.
func TestDeleteSessionFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir := filepath.Join(home, ".pi", "agent", "sessions", "--Users-me-work-proj-wt-L-01--")
	const id, other = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "11111111-2222-4333-8444-555555555555"
	file := filepath.Join(dir, "2026-12-09T10-00-00-000Z_"+id+".jsonl")
	keep := filepath.Join(dir, "2026-12-09T11-00-00-000Z_"+other+".jsonl")
	outside := filepath.Join(t.TempDir(), "x_"+other+".jsonl")
	for _, f := range []string{file, keep, outside} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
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
	if said, err := del(id, file); err != nil || !strings.HasPrefix(said, "removed ") {
		t.Fatalf("delete-session = %q, %v; want removed", said, err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the session's file is still there")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("another session's file removed: %v", err)
	}
	if said, err := del(id, ""); err != nil || said != "nothing of session "+id+" left" {
		t.Errorf("again: %q, %v; want nothing left, no error", said, err)
	}
	if _, err := del(other, outside); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("a recorded path outside the sessions dir was removed: %v", err)
	}
	if _, err := os.Stat(keep); err == nil {
		t.Error("the session's file under the sessions dir was not found by id")
	}
}
