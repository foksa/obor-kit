package plugins

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Every way a checkout can differ from its commit counts once per file, also where git status is silent: an ignored
// file and a .git inside a directory. The checkout's own .git and an empty directory count for nothing.
func TestCompareCheckout(t *testing.T) {
	t.Parallel()
	sum := func(text string) string {
		return fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(text), text))))
	}
	tree := []TreeEntry{
		{ModeFile, sum("*.log\n"), ".gitignore"},
		{ModeExec, sum("run\n"), "run.sh"},
		{ModeTree, sum(""), "lib"},
		{ModeFile, sum("lib\n"), "lib/a.ts"},
		{ModeSymlink, sum("lib/a.ts"), "link"},
		{ModeModule, sum("x"), "module"},
	}
	for _, c := range []struct {
		name string
		edit func(dir string) error
		want int
	}{
		{"as committed", func(string) error { return nil }, 0},
		{"a changed file", func(dir string) error { return os.WriteFile(filepath.Join(dir, "lib/a.ts"), []byte("LIB\n"), 0o644) }, 1},
		{"an added file", func(dir string) error { return os.WriteFile(filepath.Join(dir, "lib/b.ts"), nil, 0o644) }, 1},
		{"an ignored file", func(dir string) error { return os.WriteFile(filepath.Join(dir, "x.log"), nil, 0o644) }, 1},
		{"a missing file", func(dir string) error { return os.Remove(filepath.Join(dir, "lib/a.ts")) }, 1},
		{"the execute bit", func(dir string) error { return os.Chmod(filepath.Join(dir, "lib/a.ts"), 0o755) }, 1},
		{"a link to the same bytes", func(dir string) error {
			if err := os.Rename(filepath.Join(dir, "lib/a.ts"), filepath.Join(dir, ".git/a.ts")); err != nil {
				return err
			}
			return os.Symlink("../.git/a.ts", filepath.Join(dir, "lib/a.ts"))
		}, 1},
		{"a linked directory", func(dir string) error {
			if err := os.Rename(filepath.Join(dir, "lib"), filepath.Join(dir, ".git/lib")); err != nil {
				return err
			}
			return os.Symlink(".git/lib", filepath.Join(dir, "lib"))
		}, 2}, // the link is there, its file is not
		{"a .git in a directory", func(dir string) error { return os.WriteFile(filepath.Join(dir, "lib/.git"), nil, 0o644) }, 1},
		{"a file in a submodule", func(dir string) error {
			if err := os.Mkdir(filepath.Join(dir, "module"), 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "module/x"), nil, 0o644)
		}, 1},
		{"an empty directory", func(dir string) error { return os.Mkdir(filepath.Join(dir, "module"), 0o755) }, 0},
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, ".git/config"), "not compared", 0o644)
		write(t, filepath.Join(dir, ".gitignore"), "*.log\n", 0o644)
		write(t, filepath.Join(dir, "run.sh"), "run\n", 0o755)
		write(t, filepath.Join(dir, "lib/a.ts"), "lib\n", 0o644)
		write(t, filepath.Join(dir, "link"), "lib/a.ts", 0o644)
		if n, err := CompareCheckout(context.Background(), dir, tree); n != 0 || err != nil {
			t.Fatalf("%s: precondition: %d files differ, %v", c.name, n, err)
		}
		if err := c.edit(dir); err != nil {
			t.Fatal(err)
		}
		if n, err := CompareCheckout(context.Background(), dir, tree); n != c.want || err != nil {
			t.Errorf("%s: %d files differ, %v; want %d", c.name, n, err, c.want)
		}
	}

	dir := t.TempDir()
	write(t, filepath.Join(dir, "a"), "a", 0o644)
	long := []TreeEntry{{ModeFile, fmt.Sprintf("%x", sha256.Sum256([]byte("blob 1\x00a"))), "a"}}
	if n, err := CompareCheckout(context.Background(), dir, long); n != 0 || err != nil {
		t.Errorf("a sha256 repository: %d files differ, %v", n, err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CompareCheckout(ended, dir, long); err == nil {
		t.Error("a comparison that was cut off says that it is done")
	}
}
