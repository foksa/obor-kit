package main

// PI-S3's script (tests/conformance/pi_paths.mjs) and its verdict: a resolveToCwd that only resolves the path against
// cwd fails the row naming the forms it resolves otherwise (the point of the row is catching a pi that moved a path
// rule), and the installed pi's passes. No build tag, like report.go, so `go test ./...` runs them.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// piPaths runs tests/conformance/pi_paths.mjs (this package's dir) with args and reads its JSON.
func piPaths(t *testing.T, node string, args ...string) (piPathsResult, error) {
	t.Helper()
	o, err := exec.Command(node, append([]string{"pi_paths.mjs"}, args...)...).Output()
	if err != nil {
		return piPathsResult{}, err
	}
	var r piPathsResult
	if err := json.Unmarshal(o, &r); err != nil {
		t.Fatalf("pi_paths.mjs printed no rows: %v\n%s", err, o)
	}
	return r, nil
}

// TestPiPathsFailsAResolveToCwdThatDiffers: a resolveToCwd that only resolves the path reports the forms it resolves
// otherwise, and the row's verdict is FAIL naming them.
func TestPiPathsFailsAResolveToCwdThatDiffers(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("no node to run pi_paths.mjs: %v", err)
	}
	stub := filepath.Join(t.TempDir(), "path-utils.mjs")
	text := "import path from \"node:path\";\n" +
		"export function resolveToCwd(p, cwd) { return path.resolve(cwd, String(p)); }\n"
	if err := os.WriteFile(stub, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := piPaths(t, node, "--resolve", stub)
	if err != nil {
		t.Fatalf("pi_paths.mjs --resolve %s: %v", stub, err)
	}
	if len(r.Rows) == 0 {
		t.Fatalf("precondition: the script ran no path case: %+v", r)
	}
	status, fact := piPathsVerdict(r, "stub", "1.11.0")
	if status != "FAIL" {
		t.Fatalf("a resolveToCwd that only resolves the path against cwd: %s %q, want a FAIL", status, fact)
	}
	for _, form := range []string{"\"~\"", "\"~/.zshrc\"", "\"file:///w/other/a.md\""} {
		if !strings.Contains(fact, form) {
			t.Errorf("the FAIL line does not name %s: %q", form, fact)
		}
	}
}

// TestPiPathsPassesTheInstalledPi: the installed pi resolves every form toolEvent maps as the guard checks it, which is
// the row's PASS. No pi installed (or one whose package cannot be read) is a SKIP, not a failure.
func TestPiPathsPassesTheInstalledPi(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skipf("no node to run pi_paths.mjs: %v", err)
	}
	pi, err := exec.LookPath("pi")
	if err != nil {
		t.Skip("pi is not installed")
	}
	r, err := piPaths(t, node, pi)
	if err != nil {
		t.Skipf("pi at %s: %v", pi, err)
	}
	status, fact := piPathsVerdict(r, "installed", "1.11.0")
	if status != "PASS" || len(r.Diffs) > 0 {
		t.Fatalf("the installed pi: %s %q (diffs %q), want a PASS", status, fact, r.Diffs)
	}
}
