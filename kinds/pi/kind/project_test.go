package kind_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/kinds/pi/kind"
)

// obor config validate notes a project .pi/mcp.json server the project's committed MCP config does not declare (a
// lane's guard denies its calls), and a file that does not parse; none for a clean project. Through the protocol the
// kind reads the files of the dir itself.
func TestProjectWarnings(t *testing.T) {
	pc, ok := pi(t, t.TempDir()).(agents.ProjectChecker)
	if !ok {
		t.Fatal("pi reads no project file")
	}
	declared := `{"mcpServers":{"obor":{"command":"obor"},"mine":{"command":"x"}}}`
	for _, c := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"none", nil, nil},
		{"clean", map[string]string{kind.ProjectMCPFile: `{"mcpServers":{"mine":{}}}`,
			agents.ProjectMCPFile: declared}, nil},
		{"obor's own server is allowed", map[string]string{kind.ProjectMCPFile: `{"mcpServers":{"obor":{}}}`}, nil},
		{"a server the project does not declare", map[string]string{kind.ProjectMCPFile: `{"mcpServers":{"web":{}}}`},
			[]string{kind.ProjectMCPFile + `: server "web" is not in ` + agents.ProjectMCPFile}},
		{"two, in name order", map[string]string{
			kind.ProjectMCPFile:   `{"mcpServers":{"b":{},"a":{}}}`,
			agents.ProjectMCPFile: declared},
			[]string{kind.ProjectMCPFile + `: server "a" is not in `, kind.ProjectMCPFile + `: server "b" is not in `}},
		{"does not parse", map[string]string{kind.ProjectMCPFile: `{"mcpServers": `},
			[]string{kind.ProjectMCPFile + ": does not parse"}},
	} {
		dir := t.TempDir()
		for rel, text := range c.files {
			p := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		got := pc.ProjectWarnings(dir, nil)
		if len(got) != len(c.want) {
			t.Errorf("%s: warnings %q, want %q", c.name, got, c.want)
			continue
		}
		for i := range got {
			if !strings.HasPrefix(got[i], c.want[i]) {
				t.Errorf("%s: warning %q, want %q…", c.name, got[i], c.want[i])
			}
		}
	}
}
