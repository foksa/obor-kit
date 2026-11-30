package kind

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"sort"

	"obor/internal/agents"
)

// ProjectMCPFile is the project MCP config pi loads in a trusted project (--approve trusts it for the run,
// docs/research/pi-probes.md), relative to its root.
const ProjectMCPFile = ".pi/mcp.json"

// ProjectConfig is the project's settings file (pi ranks it above the user's), relative to its root.
const ProjectConfig = ".pi/settings.json"

// ProjectWarnings: a server ProjectMCPFile names that the project's committed MCP config (agents.ProjectMCPFile) does
// not declare, so a lane-bound role's guard denies its tools; obor's own server is always allowed. A file that does
// not parse is a warning too, as another tool's server there would be. dir "": none.
func ProjectWarnings(dir string, read func(string) ([]byte, error)) []string {
	if dir == "" {
		return []string{}
	}
	b, err := read(filepath.Join(dir, ProjectMCPFile))
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}
	}
	if err != nil {
		return []string{ProjectMCPFile + ": " + err.Error()}
	}
	var doc struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return []string{ProjectMCPFile + ": does not parse (" + err.Error() + ")"}
	}
	allowed := declaredServers(filepath.Join(dir, agents.ProjectMCPFile), read)
	var denied []string
	for name := range doc.Servers {
		if name != "obor" && !allowed[name] {
			denied = append(denied, name)
		}
	}
	sort.Strings(denied)
	out := make([]string, 0, len(denied))
	for _, name := range denied {
		out = append(out, ProjectMCPFile+`: server "`+name+`" is not in `+agents.ProjectMCPFile+
			`: a lane's guard denies it (declare it there, or remove it from the project's pi servers)`)
	}
	return out
}

// declaredServers are the server names the project's committed MCP config declares, obor's always: a missing or
// unparsable file declares none, as the guard reads it.
func declaredServers(path string, read func(string) ([]byte, error)) map[string]bool {
	allowed := map[string]bool{"obor": true}
	b, err := read(path)
	if err != nil {
		return allowed
	}
	var doc struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return allowed
	}
	for name := range doc.Servers {
		allowed[name] = true
	}
	return allowed
}
