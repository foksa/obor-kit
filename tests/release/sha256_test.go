//go:build release

package release

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"path/filepath"
	"testing"

	"obor/internal/testkit"
)

// sha256 is scripts/release-lib.sh's one hashing helper: the file's hex digest alone, from shasum -a 256 when
// present and from sha256sum when it is not, and one FAIL line naming both when neither is on PATH. Each case runs
// it with a PATH holding only the one stub (or nothing), so the digest cannot come from the host's tools and the
// helper needs no other program (no awk, no cut) to print it.
func TestReleaseLibSha256(t *testing.T) {
	t.Parallel()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatalf("no sh to run the helper with: %v", err)
	}
	dir := testkit.Dir(t)
	writeFile(t, filepath.Join(dir, "release-lib.sh"), string(treeFile(t, "scripts/release-lib.sh")))
	input := filepath.Join(dir, "input")
	writeFile(t, input, "sha256 input\n")
	sum := sha256.Sum256([]byte("sha256 input\n"))
	want := hex.EncodeToString(sum[:])

	stub := func(name string) string {
		bin := filepath.Join(t.TempDir(), name)
		writeExec(t, bin, "#!/bin/sh\nfor last; do :; done\nprintf '%s  %s\\n' '"+want+"' \"$last\"\n")
		return filepath.Dir(bin)
	}
	run := func(path string) (string, string, error) {
		t.Helper()
		cmd := exec.Command(sh, "-c", `. "$1/release-lib.sh"; sha256 "$2"`, "sh", dir, input)
		cmd.Env = []string{"PATH=" + path}
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{"only shasum", stub("shasum")},
		{"only sha256sum", stub("sha256sum")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := run(tc.path)
			if err != nil || stdout != want+"\n" || stderr != "" {
				t.Errorf("sha256 with %s: err %v, stdout %q, stderr %q; want %q alone", tc.name, err, stdout, stderr, want+"\n")
			}
		})
	}
	t.Run("neither", func(t *testing.T) {
		stdout, stderr, err := run(t.TempDir())
		wantFail := "FAIL sha256: neither shasum nor sha256sum on PATH: install one to hash " + input + "\n"
		if err == nil || stdout != "" || stderr != wantFail {
			t.Errorf("sha256 with neither tool: err %v, stdout %q, stderr %q; want a failure, no digest, and %q", err, stdout, stderr, wantFail)
		}
	})
}
