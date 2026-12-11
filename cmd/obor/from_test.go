package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/help"
)

// `obor from <kit> <args…>` (launchd's entry: ~/.obor/bin/obor runs it) execs the kit's shim with the given
// arguments: the stub kit's bin/obor prints its arguments and the process is replaced by it.
func TestFromExecsTheKitsShim(t *testing.T) {
	t.Parallel()
	kit := t.TempDir()
	if err := os.MkdirAll(filepath.Join(kit, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(kit, "bin", "obor")
	if err := os.WriteFile(shim, []byte("#!/bin/sh\necho \"stub kit: $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(shim); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatalf("precondition: the stub shim is executable: %v %v", fi, err)
	}
	rc, stdout, stderr := run(t, t.TempDir(), nil, "from", kit, "serve", "extra")
	if rc != 0 || stdout != "stub kit: serve extra\n" || stderr != "" {
		t.Errorf("obor from: exit %d, stdout %q, stderr %q; want the stub shim run with serve extra", rc, stdout, stderr)
	}
}

// `obor from` with no executable shim at <kit>/bin/obor (missing, or not executable) refuses: exit 1, nothing
// on stdout, one line on stderr naming the shim's path. With no kit at all: the usage line, exit 2.
func TestFromRefusesMissingShim(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		kit  func(t *testing.T) string
	}{
		{"no shim", func(t *testing.T) string { return t.TempDir() }},
		{"a shim that is not executable", func(t *testing.T) string {
			kit := t.TempDir()
			if err := os.MkdirAll(filepath.Join(kit, "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			shim := filepath.Join(kit, "bin", "obor")
			if err := os.WriteFile(shim, []byte("#!/bin/sh\necho run\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if fi, err := os.Stat(shim); err != nil || fi.Mode()&0o111 != 0 {
				t.Fatalf("precondition: the shim is not executable: %v %v", fi, err)
			}
			return kit
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			kit := c.kit(t)
			shim := filepath.Join(kit, "bin", "obor")
			rc, stdout, stderr := run(t, t.TempDir(), nil, "from", kit, "serve")
			want := "obor: no executable " + shim + " to exec\n"
			if rc != 1 || stdout != "" || stderr != want {
				t.Errorf("obor from %s: exit %d, stdout %q, stderr %q; want exit 1, no stdout and %q", shim, rc, stdout, stderr, want)
			}
			if strings.Count(stderr, "\n") != 1 {
				t.Errorf("stderr %q: want one line", stderr)
			}
		})
	}
	if rc, stdout, stderr := run(t, t.TempDir(), nil, "from"); rc != 2 || stdout != "" || stderr != help.Usage("from")+"\n" {
		t.Errorf("obor from with no kit: exit %d, stdout %q, stderr %q; want exit 2 and the usage line", rc, stdout, stderr)
	}
}
