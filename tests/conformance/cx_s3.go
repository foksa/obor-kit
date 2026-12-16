package main

// CX-S3's check. This file carries no build tag, so its tests run in `go test ./...`; the static tier that feeds it
// the sessions dir and the codex kind's readers is behind the conformance tag (static.go).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
)

// cxS3: the newest rollout of a session obor runs (a cli one): its first line is a session for the driver (session
// reads it), lastTurn finds a turn in it, and a token_count's rate_limits window has the fields the driver reads.
// session and lastTurn are the codex kind's readers.
func cxS3(r *run, sessions, where string, session func(first []byte) (agents.Session, bool), lastTurn func(tail []byte) (agents.Turn, bool)) {
	chosen, any := newestCLIRollout(sessions)
	switch {
	case !any:
		r.report("SKIP", "CX-S3", "no rollout under "+sessions, where)
		return
	case chosen == "":
		r.report("SKIP", "CX-S3", "no cli rollout under "+sessions, where)
		return
	}
	b, err := os.ReadFile(chosen)
	if err != nil {
		r.report("FAIL", "CX-S3", err.Error(), where)
		return
	}
	first, _, _ := bytes.Cut(b, []byte("\n"))
	s, okSession := session(first)
	_, okTurn := lastTurn(b)
	window := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() && !window {
		var l struct {
			Type    string `json:"type"`
			Payload struct {
				Type       string `json:"type"`
				RateLimits *struct {
					Primary *struct {
						UsedPercent *float64 `json:"used_percent"`
						ResetsAt    *int64   `json:"resets_at"`
					} `json:"primary"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Type != "event_msg" || l.Payload.Type != "token_count" {
			continue
		}
		if rl := l.Payload.RateLimits; rl != nil && rl.Primary != nil && rl.Primary.UsedPercent != nil && rl.Primary.ResetsAt != nil {
			window = true
		}
	}
	name := filepath.Base(chosen)
	var bad []string
	if !okSession {
		bad = append(bad, "line 1 is no session_meta Session reads")
	}
	if !okTurn {
		bad = append(bad, "LastTurn finds no turn")
	}
	if !window {
		bad = append(bad, "no token_count rate_limits.primary {used_percent, resets_at}")
	}
	if len(bad) > 0 {
		r.report("FAIL", "CX-S3", "newest rollout "+name+": "+strings.Join(bad, "; "), where)
		return
	}
	r.report("PASS", "CX-S3", "newest rollout "+name+": session "+s.ID+", a last turn, a rate_limits window", where)
}

// newestCLIRollout is sessions' newest rollout of a session obor runs (source "cli", no parent_thread_id), newest
// first by file time, reading only a candidate's first line and stopping at the first such rollout. any reports
// whether sessions holds a rollout at all: "" with any true means every rollout there is a child's or another
// session's (Codex Desktop's, say).
func newestCLIRollout(sessions string) (chosen string, any bool) {
	type candidate struct {
		path string
		at   time.Time
	}
	var cands []candidate
	_ = filepath.WalkDir(sessions, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			cands = append(cands, candidate{p, fi.ModTime()})
		}
		return nil
	})
	slices.SortFunc(cands, func(a, b candidate) int {
		if c := b.at.Compare(a.at); c != 0 {
			return c
		}
		return strings.Compare(a.path, b.path)
	})
	for _, c := range cands {
		first, ok := agents.FirstLine(c.path)
		if ok && skipRollout(first) {
			continue
		}
		return c.path, true
	}
	return "", len(cands) > 0
}

// skipRollout reports whether a rollout first line is a session obor does not run: a child's (its source is an
// object with subagent, a spawn_agent subagent's or the approvals guardian's, or its payload names a
// parent_thread_id) or another session's (its source is a plain string other than "cli", as Codex Desktop's
// "vscode" is). A line that is no session_meta, or whose source has another shape, is not skipped: the check reads
// that rollout and FAILs it.
func skipRollout(first string) bool {
	var l struct {
		Type    string `json:"type"`
		Payload struct {
			Source         json.RawMessage `json:"source"`
			ParentThreadID string          `json:"parent_thread_id"`
		} `json:"payload"`
	}
	if json.Unmarshal([]byte(first), &l) != nil || l.Type != "session_meta" {
		return false
	}
	if l.Payload.ParentThreadID != "" {
		return true
	}
	var source string
	if json.Unmarshal(l.Payload.Source, &source) == nil {
		return source != "cli"
	}
	var subagent map[string]json.RawMessage
	if json.Unmarshal(l.Payload.Source, &subagent) != nil {
		return false
	}
	_, ok := subagent["subagent"]
	return ok
}
