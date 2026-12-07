package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The terminal kind is the recorded one (terminal-kind); while none is recorded, a project.terminal naming a terminal
// obor knows is the kind and the one to record (the upgrade); else herdr's. The key's WARN says, per state: recorded
// (delete the key), the kind until recorded, or not read (no terminal obor knows).
func TestTerminalKindReadsTheKeyUntilRecorded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		key, file string // file "-": no terminal-kind
		kind      string
		toRecord  string
		warn      string
	}{
		{name: "no key, none recorded", file: "-", kind: "herdr"},
		{name: "no key, hc recorded", file: "hc\n", kind: "hc"},
		{name: "rex in the key, none recorded", key: "rex", file: "-", kind: "rex", toRecord: "rex",
			warn: `WARN project.terminal ("rex") is the terminal kind until it is recorded: serve's start or obor lead ` +
				`records it in .obor/state/terminal-kind; delete the key after that`},
		{name: "rex in the key, hc recorded", key: "rex", file: "hc\n", kind: "hc",
			warn: `WARN project.terminal ("rex") is not read: the terminal kind is recorded (.obor/state/terminal-kind: ` +
				`hc), and a project runs in the terminal obor lead is called from; delete the key`},
		{name: "rex in the key, an empty record", key: "rex", file: "", kind: "herdr",
			warn: `WARN project.terminal ("rex") is not read: the terminal kind is recorded (.obor/state/terminal-kind: ` +
				`herdr), and a project runs in the terminal obor lead is called from; delete the key`},
		{name: "an unknown key, none recorded", key: "x", file: "-", kind: "herdr",
			warn: `WARN project.terminal ("x") is not read: no terminal obor knows (herdr, hc, rex); delete the key`},
	} {
		doc := `{"version":2,"project":{"agent_prefix":"pj"}}`
		if c.key != "" {
			doc = `{"version":2,"project":{"agent_prefix":"pj","terminal":"` + c.key + `"}}`
		}
		root := writeProject(t, doc, "")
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
		if cfg.Data.Project.Terminal != c.key {
			t.Fatalf("%s: precondition: project.terminal %q, want %q", c.name, cfg.Data.Project.Terminal, c.key)
		}
		if got := cfg.TerminalKind(); got != c.kind {
			t.Errorf("%s: TerminalKind %q, want %q", c.name, got, c.kind)
		}
		if got := cfg.KindToRecord(); got != c.toRecord {
			t.Errorf("%s: KindToRecord %q, want %q", c.name, got, c.toRecord)
		}
		if got := cfg.KindRecorded(); got != (c.file != "-") {
			t.Errorf("%s: KindRecorded %v, want %v", c.name, got, c.file != "-")
		}
		if got := cfg.TerminalKeyWarning(); got != c.warn {
			t.Errorf("%s: warning\n %q, want\n %q", c.name, got, c.warn)
		}
	}
}
