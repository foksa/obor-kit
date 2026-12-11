package treescan

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Makefile's -reads map (AFFECTED_READS, passed to tools/affected) names, per path, the packages that read it. The
// survey is a grep over the .go files under cmd/ and internal/ for the four paths the readers class always had (skills/,
// templates/, hooks/, .claude-plugin/), the same one the map's comment records: a package that starts
// reading one and is in none of their lines would run no test on a change to it, and a listed package that stopped is
// dead weight. This file is skipped, its tables name the paths without reading them. README.md, bin/obor, githooks/
// and opencode/ are named by too many packages as plain words to survey by grep: their lines are the map's own.
func TestOborKitReaders(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("../../..")
	reads, err := readerMap(filepath.Join(repo, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	var listed []string // the packages of the four surveyed paths' lines
	for _, glob := range []string{"skills/**", "templates/**", "hooks/**", ".claude-plugin/**"} {
		pkgs, ok := reads[glob]
		if !ok {
			t.Fatalf("precondition: no -reads %s in the Makefile's AFFECTED_READS", glob)
		}
		listed = append(listed, pkgs...)
	}
	markers := []string{`"skills"`, `"skills/`, `"templates"`, `"templates/`, `"hooks"`, `"hooks/`, `.claude-plugin`}
	found := map[string]bool{}
	for _, root := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(repo, root), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || d.Name() == "readers_test.go" {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			text := string(b)
			for _, m := range markers {
				if !strings.Contains(text, m) {
					continue
				}
				rel, err := filepath.Rel(repo, filepath.Dir(p))
				if err != nil {
					return err
				}
				found[filepath.ToSlash(rel)] = true
				break
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for p := range found {
		if !slices.Contains(listed, p) {
			t.Errorf("%s names a readers path: add it to the -reads line of that path in the Makefile's AFFECTED_READS, with its note in the comment above", p)
		}
	}
	for _, p := range listed {
		if !found[p] {
			t.Errorf("%s is in a -reads line of the Makefile but no Go file under it names a readers path: drop it", p)
		}
	}
}

// readerMap is the Makefile's -reads entries: glob → the packages (module-relative dirs) named for it. An empty map
// when the Makefile has none.
func readerMap(path string) (map[string][]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m := map[string][]string{}
	for _, f := range regexp.MustCompile(`-reads '([^'=]+)=([^']+)'`).FindAllStringSubmatch(string(b), -1) {
		m[f[1]] = append(m[f[1]], strings.Split(f[2], ",")...)
	}
	return m, nil
}
