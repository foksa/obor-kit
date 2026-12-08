package launch_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"obor/internal/agents/plugin"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/testkit"
)

// A start's complete input carries the probe dir of the agent it starts (project.ProbeDir): the reviewer's and the
// deep dive's role starts, whose probes go outside every checkout, and a lane worker's too.
func TestBuildStartCarriesTheProbeDir(t *testing.T) {
	dir := t.TempDir()
	cmd, manifest, reqFile := filepath.Join(dir, "obor-kind-stub"), filepath.Join(dir, "describe"), filepath.Join(dir, "request")
	if err := os.WriteFile(manifest, []byte(`{"version":1,"name":"stub","status":"terminal","caps":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncase \"$1\" in\n" +
		"describe) cat >/dev/null; cat '" + manifest + "' ;;\n" +
		"start) cat >'" + reqFile + "'; echo '{\"version\":1,\"args\":[\"--go\"]}' ;;\n" +
		"*) echo \"no call $1\" >&2; exit 2 ;;\nesac\n"
	if err := os.WriteFile(cmd, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	x := setup(t, testkit.Set("agents.kinds", `{"stub":{"plugin":"`+cmd+`"}}`),
		testkit.AddModels(`{"st":{"kind":"stub","id":""}}`))
	if _, err := plugin.Cache("stub", cmd, filepath.Join(x.p.Root, ".obor", "state")); err != nil { // obor setup agents' cache
		t.Fatal(err)
	}
	cfg, err := config.Load(x.p.Root)
	if err != nil {
		t.Fatal(err)
	}
	l := &launch.Launcher{Cfg: cfg, Env: x.p.Env(), Kit: "/kit"}
	probe := func(agent, role string) string {
		t.Helper()
		os.Remove(reqFile)
		if _, err := l.Build(launch.Build{Agent: agent, Kind: "stub", Role: role, Args: []string{"--base"}}); err != nil {
			t.Fatalf("%s's start: %v", role, err)
		}
		raw, err := os.ReadFile(reqFile)
		if err != nil {
			t.Fatalf("%s's start request: %v", role, err)
		}
		var req struct {
			ProbeDir string `json:"probe_dir"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatalf("%s's start request %q: %v", role, raw, err)
		}
		return req.ProbeDir
	}
	for _, c := range []struct{ name, agent, role string }{
		{"the reviewer's start", "pj-rev", "reviewer"},
		{"the deep dive's start", "pj-deep-dive", "deep_dive"},
		{"a lane worker's start", "pj-l-01", "worker"},
	} {
		got, want := probe(c.agent, c.role), project.ProbeDir(cfg, c.agent)
		if want == "" || got != want {
			t.Errorf("%s: probe_dir = %q, want %q", c.name, got, want)
		}
	}
}
