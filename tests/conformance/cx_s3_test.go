package main

// CX-S3 reads the newest cli rollout: a child's or another session's rollout written last (the approvals guardian's,
// a spawn_agent subagent's, Codex Desktop's) is passed over for the agent's own older one, a broken first line or
// another source shape is read and FAILs, and with no cli rollout SKIP. No build tag, like report.go, so
// `go test ./...` runs it; the readers under test are the codex kind's own.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	codexkind "obor/kinds/codex/kind"
)

// cxOwnRollout is a rollout of an agent's own session (source "cli"): a session_meta, a token_count whose
// rate_limits window has used_percent and resets_at, and a completed turn.
func cxOwnRollout(id string) string {
	return `{"timestamp":"2026-12-13T09:00:00Z","type":"session_meta","payload":{"id":"` + id +
		`","timestamp":"2026-12-13T09:00:00Z","cwd":"/w","source":"cli"}}` + "\n" +
		`{"timestamp":"2026-12-13T09:01:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":12.5,"resets_at":1796826304}}}}` + "\n" +
		`{"timestamp":"2026-12-13T09:02:00Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1"}}` + "\n"
}

const (
	// cxGuardianFirst is the approvals guardian's first line: a source object with subagent, no parent_thread_id.
	cxGuardianFirst = `{"timestamp":"2026-12-13T11:00:00Z","type":"session_meta","payload":{"id":"cx-guardian","cwd":"/w","source":{"subagent":{"other":"guardian"}}}}`
	// cxParentFirst is a subagent child's first line with a plain "cli" source: only its parent_thread_id names it a child.
	cxParentFirst = `{"timestamp":"2026-12-13T11:00:00Z","type":"session_meta","payload":{"id":"cx-child","cwd":"/w","source":"cli","parent_thread_id":"cx-parent"}}`
	// cxDesktopFirst is a Codex Desktop thread's first line: its source is the plain string "vscode".
	cxDesktopFirst = `{"timestamp":"2026-12-13T11:00:00Z","type":"session_meta","payload":{"id":"cx-desktop","cwd":"/w","source":"vscode","originator":"Codex Desktop"}}`
	// cxOddSourceFirst is a session_meta whose source is an object with no subagent key.
	cxOddSourceFirst = `{"timestamp":"2026-12-13T11:00:00Z","type":"session_meta","payload":{"id":"cx-odd","cwd":"/w","source":{"other":"desktop"}}}`
)

// cxFile is one rollout of a table row: its name and body under the temp sessions dir, at a real file time.
type cxFile struct {
	name, body string
	at         time.Time
}

func TestCXS3ReadsTheNewestCLIRollout(t *testing.T) {
	base := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	own := cxOwnRollout("cx-own")
	for _, c := range []struct {
		name     string
		files    []cxFile
		status   string
		want     []string
		unwanted []string
	}{
		{
			name: "a guardian's rollout newest and a cli rollout older: the cli rollout is read",
			files: []cxFile{
				{"rollout-guardian.jsonl", cxGuardianFirst + "\n", base.Add(2 * time.Hour)},
				{"rollout-own.jsonl", own, base.Add(time.Hour)},
			},
			status:   "PASS",
			want:     []string{"PASS CX-S3", "rollout-own.jsonl", "cx-own"},
			unwanted: []string{"rollout-guardian.jsonl", "cx-guardian"},
		},
		{
			name: "a parent_thread_id rollout newest and a cli rollout older: the cli rollout is read",
			files: []cxFile{
				{"rollout-child.jsonl", cxParentFirst + "\n", base.Add(2 * time.Hour)},
				{"rollout-own.jsonl", own, base.Add(time.Hour)},
			},
			status:   "PASS",
			want:     []string{"PASS CX-S3", "rollout-own.jsonl", "cx-own"},
			unwanted: []string{"rollout-child.jsonl", "cx-child"},
		},
		{
			name: "a Codex Desktop rollout newest and a cli rollout older: the cli rollout is read",
			files: []cxFile{
				{"rollout-desktop.jsonl", cxDesktopFirst + "\n", base.Add(2 * time.Hour)},
				{"rollout-own.jsonl", own, base.Add(time.Hour)},
			},
			status:   "PASS",
			want:     []string{"PASS CX-S3", "rollout-own.jsonl", "cx-own"},
			unwanted: []string{"rollout-desktop.jsonl", "cx-desktop"},
		},
		{
			name: "a newest rollout with a broken first line: FAIL, and the older cli rollout is not read instead",
			files: []cxFile{
				{"rollout-broken.jsonl", "not json\n", base.Add(2 * time.Hour)},
				{"rollout-own.jsonl", own, base.Add(time.Hour)},
			},
			status:   "FAIL",
			want:     []string{"FAIL CX-S3", "rollout-broken.jsonl", "line 1 is no session_meta Session reads"},
			unwanted: []string{"rollout-own.jsonl"},
		},
		{
			name: "a newest first line that is no session_meta: FAIL, and the older cli rollout is not read instead",
			files: []cxFile{
				{"rollout-other.jsonl", `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n", base.Add(2 * time.Hour)},
				{"rollout-own.jsonl", own, base.Add(time.Hour)},
			},
			status:   "FAIL",
			want:     []string{"FAIL CX-S3", "rollout-other.jsonl", "line 1 is no session_meta Session reads"},
			unwanted: []string{"rollout-own.jsonl"},
		},
		{
			name: "a newest session_meta whose source is an object without subagent: FAIL, and the older cli rollout is not read instead",
			files: []cxFile{
				{"rollout-odd.jsonl", cxOddSourceFirst + "\n", base.Add(2 * time.Hour)},
				{"rollout-own.jsonl", own, base.Add(time.Hour)},
			},
			status:   "FAIL",
			want:     []string{"FAIL CX-S3", "rollout-odd.jsonl", "line 1 is no session_meta Session reads"},
			unwanted: []string{"rollout-own.jsonl"},
		},
		{
			name: "only Codex Desktop and children's rollouts: SKIP",
			files: []cxFile{
				{"rollout-desktop.jsonl", cxDesktopFirst + "\n", base.Add(3 * time.Hour)},
				{"rollout-guardian.jsonl", cxGuardianFirst + "\n", base.Add(2 * time.Hour)},
				{"rollout-child.jsonl", cxParentFirst + "\n", base.Add(time.Hour)},
			},
			status: "SKIP",
			want:   []string{"SKIP CX-S3", "no cli rollout"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "sessions")
			sessions := filepath.Join(root, "2026", "12", "13")
			if err := os.MkdirAll(sessions, 0o755); err != nil {
				t.Fatal(err)
			}
			for _, f := range c.files {
				path := filepath.Join(sessions, f.name)
				if err := os.WriteFile(path, []byte(f.body), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, f.at, f.at); err != nil {
					t.Fatalf("Chtimes %s: %v", path, err)
				}
				if fi, err := os.Stat(path); err != nil || !fi.ModTime().Equal(f.at) {
					t.Fatalf("precondition: %s at %v, want %v", path, fi, f.at)
				}
			}
			var buf bytes.Buffer
			r := newRun(&buf)
			cxS3(r, root, "test", codexkind.Session, codexkind.LastTurn)
			if total := r.counts["PASS"] + r.counts["FAIL"] + r.counts["SKIP"] + r.counts["WARN"]; total != 1 || r.counts[c.status] != 1 {
				t.Fatalf("%s: counts %v, want exactly one %s; output:\n%s", c.name, r.counts, c.status, buf.String())
			}
			if !strings.HasPrefix(buf.String(), c.status+" CX-S3 ") {
				t.Errorf("the %s line: %q", c.status, buf.String())
			}
			for _, want := range c.want {
				if !strings.Contains(buf.String(), want) {
					t.Errorf("output lacks %q:\n%s", want, buf.String())
				}
			}
			for _, unwanted := range c.unwanted {
				if strings.Contains(buf.String(), unwanted) {
					t.Errorf("output names %q, which the check does not read:\n%s", unwanted, buf.String())
				}
			}
		})
	}
}
