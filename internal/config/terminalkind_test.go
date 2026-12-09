package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The terminal kind is the recorded one (terminal-kind); none recorded, or an empty record, is the default terminal's.
func TestTerminalKindIsTheRecordedOneOrTheDefault(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file, kind string // file "-": no terminal-kind
		recorded         bool
	}{
		{name: "none recorded", file: "-", kind: "herdr"},
		{name: "hc recorded", file: "hc\n", kind: "hc", recorded: true},
		{name: "an empty record", file: "", kind: "herdr", recorded: true},
	} {
		root := writeProject(t, `{"version":2,"project":{"agent_prefix":"pj"}}`, "")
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
