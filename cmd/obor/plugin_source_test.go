package main

import (
	"os"
	"path/filepath"
	"testing"

	"obor/internal/plugins"
)

// TestPluginCheckCommitTree checks the commit-tree refusals and the --path rule from tree entries alone, with no git:
// a symlink or submodule under the plugin root (or on the way to it) is refused, a symlink elsewhere is allowed,
// and --path must be a tree entry in the commit.
func TestPluginCheckCommitTree(t *testing.T) {
	tree := []plugins.TreeEntry{
		{Mode: plugins.ModeTree, Path: "plugin"},
		{Mode: plugins.ModeFile, Path: "plugin/obor-plugin.json"},
		{Mode: plugins.ModeTree, Path: "plugins/subdemo"},
		{Mode: plugins.ModeFile, Path: "plugins/subdemo/obor-plugin.json"},
	}
	withLink := append([]plugins.TreeEntry{{Mode: plugins.ModeSymlink, Path: "plugins/linkdir"}}, tree...)
	for _, c := range []struct {
		name     string
		entries  []plugins.TreeEntry
		rootPath string
		want     string // "" when it passes
	}{
		{"root plugin", tree, "", ""},
		{"path in the tree", tree, "plugins/subdemo", ""},
		{"path is another case", tree, "Plugin", `obor: --path "Plugin" is not a directory in the commit`},
		{"path is a file", tree, "plugin/obor-plugin.json", `obor: --path "plugin/obor-plugin.json" is not a directory in the commit`},
		{"symlink under root", append([]plugins.TreeEntry{{Mode: plugins.ModeSymlink, Path: "link"}}, tree...), "",
			`obor: the commit has a symlink "link": a git plugin holds no symlinks`},
		{"manifest symlink", []plugins.TreeEntry{{Mode: plugins.ModeSymlink, Path: "obor-plugin.json"}}, "",
			`obor: the commit has a symlink "obor-plugin.json": a git plugin holds no symlinks`},
		{"symlink on the way to --path", withLink, "plugins/linkdir/sub",
			`obor: the commit has a symlink "plugins/linkdir": a git plugin holds no symlinks`},
		{"symlink elsewhere is allowed", withLink, "plugin", ""},
		{"submodule under root", []plugins.TreeEntry{{Mode: plugins.ModeModule, Path: "sub"}}, "",
			`obor: the commit has a submodule "sub": a git plugin holds no symlinks or submodules`},
		{"submodule under --path", []plugins.TreeEntry{{Mode: plugins.ModeModule, Path: "sub"}}, "sub",
			`obor: the commit has a submodule "sub": a git plugin holds no symlinks or submodules`},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := checkCommitTree(c.entries, c.rootPath)
			if c.want == "" {
				if err != nil {
					t.Errorf("checkCommitTree = %v; want it to pass", err)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Errorf("checkCommitTree = %v; want %q", err, c.want)
			}
		})
	}
}

// TestPluginResolveCheckoutRoot checks --path resolves inside a checkout directory and refuses an escaping or
// non-directory path, with no git.
func TestPluginResolveCheckoutRoot(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(repo, "plugins", "subdemo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, sub, want string // want: the result, or with !wantOK the error
		wantOK          bool
	}{
		{"no path", "", root, true},
		{"subdirectory", "plugins/subdemo", filepath.Join(root, "plugins", "subdemo"), true},
		{"a file is not a directory", "file.txt", `obor: --path "file.txt" is not a directory`, false},
		{"missing directory", "missing", `obor: --path "missing" is not a directory`, false},
		{"path leaves the checkout", "../outside", `obor: --path "../outside" must be a relative path inside the checkout`, false},
		{"absolute path", "/abs", `obor: --path "/abs" must be a relative path inside the checkout`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolveCheckoutPluginRoot(repo, c.sub)
			if c.wantOK {
				if err != nil || got != c.want {
					t.Errorf("resolveCheckoutPluginRoot(%q) = %q, %v; want %q", c.sub, got, err, c.want)
				}
				return
			}
			if err == nil || err.Error() != c.want {
				t.Errorf("resolveCheckoutPluginRoot(%q) = %q, %v; want %q", c.sub, got, err, c.want)
			}
		})
	}
}
