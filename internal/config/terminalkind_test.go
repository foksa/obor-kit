package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The terminal kind is the recorded one (terminal-kind); none recorded, or an empty record, is the default terminal's.
// A record that is there but cannot be read fails Load with its path; Fallback on the same project loads with the
// default kind.
func TestTerminalKindIsTheRecordedOneOrTheDefault(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file, kind string // file "-": no terminal-kind
		recorded         bool
		dir              bool // a directory at the record's path
	}{
		{name: "none recorded", file: "-", kind: "herdr"},
		{name: "hc recorded", file: "hc\n", kind: "hc", recorded: true},
		{name: "an empty record", file: "", kind: "herdr", recorded: true},
		{name: "a directory at the record's path", file: "-", kind: "herdr", dir: true},
	} {
		root := writeProject(t, `{"version":2,"project":{"agent_prefix":"pj"}}`, "")
		if c.dir {
			if err := os.MkdirAll(KindFile(root), 0o755); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(root)
			if err == nil {
				t.Fatalf("%s: Load = %+v, want an error naming %s", c.name, cfg, KindFile(root))
			}
			if !strings.Contains(err.Error(), KindFile(root)) {
				t.Errorf("%s: Load error %q, want it naming %s", c.name, err, KindFile(root))
			}
			if fb := Fallback(root); fb.TerminalKind() != c.kind || fb.KindRecorded() {
				t.Errorf("%s: Fallback TerminalKind %q (recorded %v), want %q (unrecorded)", c.name,
					fb.TerminalKind(), fb.KindRecorded(), c.kind)
			}
			continue
		}
		if c.file != "-" {
			if err := os.MkdirAll(filepath.Join(root, ".obor", "state"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(KindFile(root), []byte(c.file), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := Load(root)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := cfg.TerminalKind(); got != c.kind {
			t.Errorf("%s: TerminalKind %q, want %q", c.name, got, c.kind)
		}
		if got := cfg.KindRecorded(); got != c.recorded {
			t.Errorf("%s: KindRecorded %v, want %v", c.name, got, c.recorded)
		}
	}
}
