package service

import (
	"os"
	"path/filepath"
	"testing"
)

// The installed serve definition's PATH: a launchd plist's pathValue is unescaped, a systemd unit's Environment PATH
// line is unquoted; no definition, or one naming no PATH, is "".
func TestDefinitionPATH(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	s := Service{Name: "pj", Root: "/work/pj", Kit: "/kit", Home: home, GOOS: "darwin", Path: "/opt/bin:/usr/bin"}
	if got := s.DefinitionPATH(); got != "" {
		t.Errorf("no definition: %q; want empty", got)
	}
	s.Path = "/opt/a&b/bin:/usr/bin"
	dir := filepath.Dir(s.File())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.File(), launchdBackend{}.agent(s.job()).plist(), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.DefinitionPATH(); got != "/opt/a&b/bin:/usr/bin" {
		t.Errorf("launchd definition PATH = %q; want the plist's unescaped PATH", got)
	}
	// A plist with no PATH entry names none.
	if err := os.WriteFile(s.File(), []byte("<plist><dict/></plist>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.DefinitionPATH(); got != "" {
		t.Errorf("plist with no PATH: %q; want empty", got)
	}

	unitDir := t.TempDir()
	b, err := unitDef{description: "obor serve", prog: "/kit/bin/obor", verb: "serve", dir: "/work/pj", log: "/tmp/serve.log",
		path: "/home/pj/.local/bin:/usr/bin"}.bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unitDir, "obor-serve-pj.service"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	sb := systemdBackend{dir: unitDir}
	if got := sb.definitionPATH(job{name: "pj", verb: "serve"}); got != "/home/pj/.local/bin:/usr/bin" {
		t.Errorf("systemd definition PATH = %q; want the unit's PATH line", got)
	}
	if got := sb.definitionPATH(job{name: "other", verb: "serve"}); got != "" {
		t.Errorf("systemd unit missing: %q; want empty", got)
	}
}
