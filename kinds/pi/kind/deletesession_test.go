package kind_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/kinds/pi/kind"
)

// delSession runs the delete-session call with HOME home for id and its recorded transcript.
func delSession(home, id, transcript string) (string, error) {
	req, _ := json.Marshal(map[string]any{"version": 1, "env": map[string]string{"HOME": home}, "id": id,
		"transcript": transcript})
	b, err := kind.Handle("delete-session", req)
	var r struct {
		Said string `json:"said"`
	}
	_ = json.Unmarshal(b, &r)
	return r.Said, err
}

// writeSessionFile creates path (and its dir) as a session file with minimal content.
func writeSessionFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A recorded transcript under a custom session dir (pi started with --session-dir or
// PI_CODING_AGENT_SESSION_DIR, outside the default dir) is unlinked: the reported transcript's own
// directory is the base. Deleted again, nothing is removed and the reply names the default dir the
// session was not found under, never that nothing of it is left.
func TestDeleteSessionRecordedCustomDir(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	custom := t.TempDir()
	const id = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	file := filepath.Join(custom, "2026-12-09T10-00-00-000Z_"+id+".jsonl")
	writeSessionFile(t, file)
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("precondition: the recorded file: %v", err)
	}
	said, err := delSession(home, id, file)
	if err != nil || !strings.HasPrefix(said, "removed ") || !strings.Contains(said, filepath.Base(file)) {
		t.Fatalf("delete-session = %q, %v; want removed naming the recorded file", said, err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the recorded file under the custom dir is still there")
	}
	dir := filepath.Join(home, ".pi", "agent", "sessions")
	said, err = delSession(home, id, file)
	if err != nil || said != "session "+id+" not found under "+dir {
		t.Errorf("again: %q, %v; want not found under the default dir, no error", said, err)
	}
}

// A recorded path whose base name names another id is refused: the file is kept, and when nothing
// was removed the reply names the default dir, never that nothing of the session is left. A
// recorded path that is not a regular file (a directory of the session's name) is likewise kept.
func TestDeleteSessionRecordedOtherID(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	custom := t.TempDir()
	const id, other = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "11111111-2222-4333-8444-555555555555"
	dir := filepath.Join(home, ".pi", "agent", "sessions")
	otherFile := filepath.Join(custom, "2026-12-09T10-00-00-000Z_"+other+".jsonl")
	writeSessionFile(t, otherFile)
	if _, err := os.Stat(otherFile); err != nil {
		t.Fatalf("precondition: the other session's file: %v", err)
	}
	said, err := delSession(home, id, otherFile)
	if err != nil || said != "session "+id+" not found under "+dir {
		t.Errorf("delete-session = %q, %v; want not found under the default dir, no error", said, err)
	}
	if _, err := os.Stat(otherFile); err != nil {
		t.Errorf("a recorded path naming another id was removed: %v", err)
	}
	notFile := filepath.Join(custom, "2026-12-09T10-00-00-000Z_"+id+".jsonl")
	if err := os.MkdirAll(notFile, 0o755); err != nil {
		t.Fatal(err)
	}
	said, err = delSession(home, id, notFile)
	if err != nil || said != "session "+id+" not found under "+dir {
		t.Errorf("a directory as the recorded transcript: %q, %v; want not found under the default dir", said, err)
	}
	if info, err := os.Stat(notFile); err != nil || !info.IsDir() {
		t.Errorf("a directory of the session's name was removed: %v", err)
	}
}

// delete-session unlinks the session's file under pi's sessions dir (the recorded one, else found
// by id); another session's file stays; a file already gone is no failure.
func TestDeleteSessionFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir := filepath.Join(home, ".pi", "agent", "sessions", "--Users-me-work-proj-wt-L-01--")
	const id, other = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "11111111-2222-4333-8444-555555555555"
	file := filepath.Join(dir, "2026-12-09T10-00-00-000Z_"+id+".jsonl")
	keep := filepath.Join(dir, "2026-12-09T11-00-00-000Z_"+other+".jsonl")
	for _, f := range []string{file, keep} {
		writeSessionFile(t, f)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("precondition: the session's file: %v", err)
	}
	if said, err := delSession(home, id, file); err != nil || !strings.HasPrefix(said, "removed ") {
		t.Fatalf("delete-session = %q, %v; want removed", said, err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the session's file is still there")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("another session's file removed: %v", err)
	}
	if said, err := delSession(home, id, ""); err != nil || said != "nothing of session "+id+" left" {
		t.Errorf("again: %q, %v; want nothing left, no error", said, err)
	}
	if said, err := delSession(home, other, ""); err != nil || !strings.HasPrefix(said, "removed ") {
		t.Fatalf("with no recorded transcript: %q, %v; want removed by id", said, err)
	}
	if _, err := os.Stat(keep); err == nil {
		t.Error("with no recorded transcript the session's file was not found by id")
	}
}
