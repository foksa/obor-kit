package guard

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"obor/internal/project"
)

// unparsed is root's recorded unparsed Bash calls, oldest first.
func unparsed(t *testing.T, root string) []project.UnparsedCall {
	t.Helper()
	b, err := os.ReadFile(project.UnparsedFile(root))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []project.UnparsedCall
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		var c project.UnparsedCall
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatalf("record line %q: %v", line, err)
		}
		out = append(out, c)
	}
	return out
}

// a Bash call the parser rejects is denied for every restricted role with the parser's error and recorded once; the
// lead's call is allowed and recorded; a parsable call is unchanged and leaves no record.
func TestUnparsedBashCallRecorded(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	const want = "rewrite it as a command bash parses (split it, or put it in a file under the probe/scratch dir)"
	if b, err := os.ReadFile(project.UnparsedFile(f.P)); err == nil {
		t.Fatalf("precondition: no record yet, got %q", b)
	}
	if code, reason := runAs(f.Project, "worker w1", bgInput(f.L, "go test ./internal/guard", "test", false)); code != 0 || reason != "" {
		t.Fatalf("parsable call: code %d, reason %q, want allow", code, reason)
	}
	if b, err := os.ReadFile(project.UnparsedFile(f.P)); err == nil {
		t.Fatalf("a parsable call was recorded: %q", b)
	}
	unclosed := `echo "unclosed`
	for i, c := range []struct{ who, cwd string }{
		{"worker w1", f.L}, {"reviewer", f.P}, {"researcher", f.P}, {"integrator", f.P},
	} {
		role, _, _ := strings.Cut(c.who, " ")
		code, reason := runAs(f.Project, c.who, bgInput(c.cwd, unclosed, "grep", false))
		if code != 2 {
			t.Fatalf("%s: code %d, reason %q, want deny", c.who, code, reason)
		}
		if !strings.Contains(reason, "reached EOF without closing quote") || !strings.Contains(reason, want) {
			t.Errorf("%s: reason %q, want the parser's error and %q", c.who, reason, want)
		}
		calls := unparsed(t, f.P)
		if len(calls) != i+1 {
			t.Fatalf("%s: calls = %+v, want %d", c.who, calls, i+1)
		}
		if got := calls[i]; got.Role != role || role == "worker" && got.Agent != "pj-l-01" || got.At == 0 ||
			!strings.Contains(got.Error, "reached EOF without closing quote") || got.Command != unclosed {
			t.Errorf("%s: call = %+v", c.who, got)
		}
	}
	// The lead's call is unchanged: allowed and recorded, its command cut to 200 characters.
	cmd := "echo ${(U)foo}; " + strings.Repeat("echo a; ", 30) + "ls"
	if code, reason := runAs(f.Project, "lead", bgInput(f.P, cmd, "zsh", false)); code != 0 || reason != "" {
		t.Fatalf("lead's call: code %d, reason %q, want allow", code, reason)
	}
	calls := unparsed(t, f.P)
	if len(calls) != 5 {
		t.Fatalf("calls = %+v, want five", calls)
	}
	if c := calls[4]; c.Role != "lead" || c.At == 0 || c.Error == "" || c.Command != cmd[:200] {
		t.Errorf("lead's call = %+v", c)
	}
	// A zsh-only form is a parser reject too: denied for a worker, recorded.
	if code, reason := runAs(f.Project, "worker w1", bgInput(f.L, "echo ${(U)foo}", "zsh", false)); code != 2 ||
		!strings.Contains(reason, want) {
		t.Fatalf("zsh-only call: code %d, reason %q, want deny %q", code, reason, want)
	}
	calls = unparsed(t, f.P)
	if len(calls) != 6 {
		t.Fatalf("calls = %+v, want six", calls)
	}
	if c := calls[5]; c.Role != "worker" || c.Command != "echo ${(U)foo}" {
		t.Errorf("zsh-only call = %+v", c)
	}
}
