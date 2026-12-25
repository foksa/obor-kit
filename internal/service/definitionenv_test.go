package service

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The installed serve definition's variables: a launchd plist's EnvironmentVariables and a systemd unit's
// Environment lines, with several variables and an escaped value, unescaped; no definition, or one naming none, is
// empty.
func TestDefinitionEnv(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	s := Service{Name: "pj", Root: "/work/pj", Kit: "/kit", Home: home, GOOS: "darwin", Path: "/opt/bin:/usr/bin"}
	if got := s.DefinitionEnv(); len(got) != 0 {
		t.Errorf("no definition: %+v; want none", got)
	}
	s.Path = "/opt/a&b/bin:/usr/bin"
	s.Env = []EnvVar{
		{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h&<s>.sock"},
		{Name: "HC_SOCKET", Value: "/tmp/hc.sock"},
	}
	dir := filepath.Dir(s.File())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.File(), launchdBackend{}.agent(s.job()).plist(), 0o644); err != nil {
		t.Fatal(err)
	}
	wantPlist := []EnvVar{
		{Name: "PATH", Value: "/opt/a&b/bin:/usr/bin"},
		{Name: "HERDR_SOCKET_PATH", Value: "/tmp/h&<s>.sock"},
		{Name: "HC_SOCKET", Value: "/tmp/hc.sock"},
	}
	if got := s.DefinitionEnv(); !reflect.DeepEqual(got, wantPlist) {
		t.Errorf("launchd definition env = %+v; want %+v", got, wantPlist)
	}
	// A plist with no EnvironmentVariables dict names none.
	if err := os.WriteFile(s.File(), []byte("<plist version=\"1.0\">\n<dict>\n<key>Label</key>\n<string>obor.serve.pj</string>\n</dict>\n</plist>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.DefinitionEnv(); len(got) != 0 {
		t.Errorf("plist with no EnvironmentVariables: %+v; want none", got)
	}

	unitDir := t.TempDir()
	b, err := unitDef{description: "obor serve", prog: "/kit/bin/obor", verb: "serve", dir: "/work/pj", log: "/tmp/serve.log",
		path: "/home/pj/.local/bin:/usr/bin",
		env: []EnvVar{
			{Name: "HERDR_SOCKET_PATH", Value: `/tmp/a b/%$"\sock`},
			{Name: "HC_SOCKET", Value: "/tmp/hc.sock"},
		}}.bytes()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unitDir, "obor-serve-pj.service"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	sb := systemdBackend{dir: unitDir}
	wantUnit := []EnvVar{
		{Name: "PATH", Value: "/home/pj/.local/bin:/usr/bin"},
		{Name: "HERDR_SOCKET_PATH", Value: `/tmp/a b/%$"\sock`},
		{Name: "HC_SOCKET", Value: "/tmp/hc.sock"},
	}
	if got := sb.definitionEnv(job{name: "pj", verb: "serve"}); !reflect.DeepEqual(got, wantUnit) {
		t.Errorf("systemd definition env = %+v; want %+v", got, wantUnit)
	}
	if got := sb.definitionEnv(job{name: "other", verb: "serve"}); len(got) != 0 {
		t.Errorf("systemd unit missing: %+v; want none", got)
	}
	bare := unitMarker + "[Unit]\nDescription=obor serve\n\n[Service]\nType=exec\nExecStart=\"/kit/bin/obor\" serve\nWorkingDirectory=/work/pj\n"
	if err := os.WriteFile(filepath.Join(unitDir, "obor-serve-bare.service"), []byte(bare), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := sb.definitionEnv(job{name: "bare", verb: "serve"}); len(got) != 0 {
		t.Errorf("unit with no Environment lines: %+v; want none", got)
	}
}
