package config

import (
	"encoding/json"
	"path/filepath"
)

// Fallback is the config of root with every default and nothing from its files: what a hook guards with when
// .obor/config.json exists but does not load. Its kinds are the kit's and its own plugin kinds (Kinds). A terminal
// record that does not read leaves the kind unset, so TerminalKind is the default terminal's.
func Fallback(root string) *Config {
	kind, _ := readKind(root)
	c := &Config{Root: root, Data: Defaults(), kind: kind}
	c.Data.derive(filepath.Base(root))
	c.json, _ = json.Marshal(c.Data)
	c.kinds = c.buildKinds()
	return c
}
