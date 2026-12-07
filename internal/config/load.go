package config

import (
	"encoding/json"
	"path/filepath"
)

// Fallback is the config of root with every default and nothing from its files: what a hook guards with when
// .obor/config.json exists but does not load. Its kinds are the kit's and its own plugin kinds (Kinds).
func Fallback(root string) *Config {
	c := &Config{Root: root, Data: Defaults(), terminal: readKind(root)}
	c.Data.derive(filepath.Base(root))
	c.json, _ = json.Marshal(c.Data)
	c.kinds = c.buildKinds()
	return c
}
