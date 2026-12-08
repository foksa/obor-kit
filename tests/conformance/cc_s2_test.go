package main

// CC-S2 matches each event name as a plain byte string in the claude binary, so the bundle passes whether its packed
// table holds the names unquoted or as quoted strings.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ccS2Hooks is a manifest with three events: no name is a substring of another.
const ccS2Hooks = `{"hooks": {"PreToolUse": [], "SessionStart": [], "StopFailure": []}}`

func ccS2HooksFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(path, []byte(ccS2Hooks), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// ccS2Binary is a fake claude binary of the size the row reads: padding, then the bundle text holding the names.
func ccS2Binary(t *testing.T, bundle string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	pad := bytes.Repeat([]byte{0}, 1<<20)
	if err := os.WriteFile(path, append(pad, bundle...), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCCS2PassesOnUnquotedEventNames(t *testing.T) {
	var buf bytes.Buffer
	r := newRun(&buf)
	bundle := "StopSubagentStopStopFailurePostToolBatchSessionStartPreToolUse"
	ccS2(r, ccS2HooksFile(t), ccS2Binary(t, bundle), "test")
	if r.counts["FAIL"] != 0 || r.counts["PASS"] != 1 {
		t.Fatalf("packed table: %d FAIL(s), %d PASS(es), want one PASS; output:\n%s",
			r.counts["FAIL"], r.counts["PASS"], buf.String())
	}
	if !strings.Contains(buf.String(), "a substring match") {
		t.Errorf("the PASS line does not name the substring match; output:\n%s", buf.String())
	}
}

func TestCCS2PassesOnQuotedEventNames(t *testing.T) {
	var buf bytes.Buffer
	r := newRun(&buf)
	bundle := `"StopFailure","SessionStart","PreToolUse"`
	ccS2(r, ccS2HooksFile(t), ccS2Binary(t, bundle), "test")
	if r.counts["FAIL"] != 0 || r.counts["PASS"] != 1 {
		t.Fatalf("quoted strings: %d FAIL(s), %d PASS(es), want one PASS; output:\n%s",
			r.counts["FAIL"], r.counts["PASS"], buf.String())
	}
}

func TestCCS2FailsWhenAnEventNameIsAbsent(t *testing.T) {
	var buf bytes.Buffer
	r := newRun(&buf)
	ccS2(r, ccS2HooksFile(t), ccS2Binary(t, "StopFailureSessionStart"), "test")
	if r.counts["FAIL"] != 1 || r.counts["PASS"] != 0 {
		t.Fatalf("PreToolUse absent: %d FAIL(s), %d PASS(es), want one FAIL; output:\n%s",
			r.counts["FAIL"], r.counts["PASS"], buf.String())
	}
	if !strings.Contains(buf.String(), "FAIL CC-S2") || !strings.Contains(buf.String(), "PreToolUse") {
		t.Errorf("the FAIL line does not name the absent PreToolUse; output:\n%s", buf.String())
	}
}
