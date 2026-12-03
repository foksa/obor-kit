package launch_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/config"
	"obor/internal/launch"
	clkind "obor/kinds/claude/kind"
	cxkind "obor/kinds/codex/kind"
)

// strictMCP is the --mcp-config pair obor adds: this kit's server, as the plugin manifest declares it with the kit's
// path spelled out and the pin.
const strictMCP = `--mcp-config {"mcpServers":{"obor":{"args":["mcp"],"command":"/kit/bin/obor","env":{"OBOR_NO_SELF_HOST":"1"}}}}`

// jsonStr is s as a JSON string (config.Model.Args holds the words as the config writes them).
func jsonStr(s string) string { return config.Compact(s) }

// MCPArgs is the pair a start adds, from the kind, the kit and the args alone: the --mcp-config value may be inline JSON
// or a file, in either spelling, and only an obor server in one of them counts as explicit.
func TestMCPArgs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(file, []byte(`{"mcpServers":{"obor":{"command":"`+filepath.Join(dir, "bin", "obor")+`"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	otherFile := filepath.Join(dir, "other.json")
	if err := os.WriteFile(otherFile, []byte(`{"mcpServers":{"other":{"command":"/bin/other"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	const obor = `{"mcpServers":{"obor":{"command":"/x/bin/obor"}}}`
	const other = `{"mcpServers":{"other":{"command":"/bin/other"}}}`
	want := []string{"--mcp-config", clkind.MCPConfig("/kit")}
	for _, c := range []struct {
		name, kind, kit string
		args            []string
		want            []string
	}{
		{"strict Claude", "claude", "/kit", []string{"--model", "opus", "--strict-mcp-config"}, want},
		{"no strict flag", "claude", "/kit", []string{"--model", "opus"}, nil},
		{"strict, an inline obor entry", "claude", "/kit", []string{"--strict-mcp-config", "--mcp-config", obor}, nil},
		{"strict, an inline obor entry after =", "claude", "/kit", []string{"--strict-mcp-config", "--mcp-config=" + obor}, nil},
		{"strict, a file naming obor", "claude", "/kit", []string{"--strict-mcp-config", "--mcp-config", file}, nil},
		{"strict, a file naming no obor server", "claude", "/kit",
			[]string{"--strict-mcp-config", "--mcp-config", filepath.Join(dir, "nope.json")}, want},
		{"strict, obor in a repeated flag after =", "claude", "/kit",
			[]string{"--mcp-config=" + other, "--mcp-config=" + obor, "--strict-mcp-config"}, nil},
		{"strict, no obor in any of several values", "claude", "/kit",
			[]string{"--mcp-config", other, otherFile, "--strict-mcp-config"}, want},
		{"strict, no obor in a repeated flag", "claude", "/kit",
			[]string{"--mcp-config", other, "--mcp-config", otherFile, "--strict-mcp-config"}, want},
		{"strict codex: its own registration", "codex", "/kit", []string{"--strict-mcp-config"}, nil},
		{"strict, no kit to point at", "claude", "", []string{"--strict-mcp-config"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := launch.MCPArgs(c.kind, c.kit, c.args)
			if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
				t.Errorf("MCPArgs(%s, %q, %q) = %q, want %q", c.kind, c.kit, c.args, got, c.want)
			}
		})
	}
	if !strings.Contains(clkind.MCPConfig("/kit"), `"command":"/kit/bin/obor"`) {
		t.Errorf("MCPConfig names the kit's bin/obor: %s", clkind.MCPConfig("/kit"))
	}
}

// TestStartArgsTable: the start argv for every shape of type args (each row a shape that matters: a positional prompt,
// a --mcp-config value, the variadic forms).
// Each row is the args as the lane type and obor's settings leave them, the kind, the prompt, and the argv; the prompt is
// positional, never a value of --mcp-config, and `--` appears at most once.
func TestStartArgsTable(t *testing.T) {
	t.Parallel()
	const obor = `{"mcpServers":{"obor":{"command":"/x/bin/obor"}}}`
	const other = `{"mcpServers":{"other":{"command":"/bin/other"}}}`
	const prompt = "review the rollout"
	dir := t.TempDir()
	oborFile, otherFile := filepath.Join(dir, "obor.json"), filepath.Join(dir, "other.json")
	for f, body := range map[string]string{oborFile: obor, otherFile: other} {
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ours := clkind.MCPConfig("/kit")
	const strict, cfg = "--strict-mcp-config", "--mcp-config"
	// codexReg is a Codex start's argv before its prompt (the MCP registration is on every start, prompted or not).
	codexReg := []string{"--no-daemon", "-m", "luna",
		"-c", `mcp_servers.obor.command="/kit/bin/obor"`,
		"-c", `mcp_servers.obor.args=["mcp"]`,
		"-c", "mcp_servers.obor.env_vars=" + cxkind.EnvVarsTOML(),
		"-c", `mcp_servers.obor.env={OBOR_NO_SELF_HOST="1"}`,
		"-c", `mcp_servers.obor.default_tools_approval_mode="approve"`}
	for _, c := range []struct {
		name, kind string
		args       []string
		prompt     string
		want       []string
	}{
		{"non-strict Claude, prompt", "claude", []string{"--model", "opus"}, prompt,
			[]string{"--model", "opus", prompt}},
		{"non-strict Claude with a config, prompt", "claude", []string{cfg, other}, prompt,
			[]string{cfg, other, "--", prompt}},
		{"strict, no obor config, prompt", "claude", []string{strict}, prompt,
			[]string{cfg, ours, strict, "--", prompt}},
		{"strict, obor config first value", "claude", []string{strict, cfg, obor}, prompt,
			[]string{strict, cfg, obor, "--", prompt}},
		{"strict, obor in a later inline value", "claude", []string{cfg, other, obor, strict}, prompt,
			[]string{cfg, other, obor, strict, "--", prompt}},
		{"strict, obor in a later file value", "claude", []string{cfg, otherFile, oborFile, strict}, prompt,
			[]string{cfg, otherFile, oborFile, strict, "--", prompt}},
		{"strict, obor after the = spelling", "claude", []string{cfg + "=" + other, obor, strict}, prompt,
			[]string{cfg + "=" + other, obor, strict, "--", prompt}},
		{"strict, obor in a repeated flag", "claude", []string{cfg, other, cfg, obor, strict}, prompt,
			[]string{cfg, other, cfg, obor, strict, "--", prompt}},
		{"strict, trailing unrelated config, prompt", "claude", []string{strict, cfg, other}, prompt,
			[]string{cfg, ours, strict, cfg, other, "--", prompt}},
		{"resume: no -- and nothing positional added", "claude", []string{strict, cfg, obor}, "",
			[]string{strict, cfg, obor}},
		{"resume, obor added: no --", "claude", []string{strict}, "",
			[]string{cfg, ours, strict}},
		{"lead, default settings absent (a config trailing): prompt positional", "claude", []string{strict, cfg, other}, prompt,
			[]string{cfg, ours, strict, cfg, other, "--", prompt}},
		{"worker with obor's --settings after the configs: prompt positional", "claude",
			[]string{strict, cfg, obor, "--settings", `{"autoMemoryEnabled":false,"remoteControlAtStartup":false}`}, prompt,
			[]string{strict, cfg, obor, "--settings", `{"autoMemoryEnabled":false,"remoteControlAtStartup":false}`, "--", prompt}},
		{"a multi-line prompt is one line", "claude", []string{"--model", "opus"}, "a\nb",
			[]string{"--model", "opus", "a b"}},
		{"Codex: its own registration, prompt last", "codex", []string{"-m", "luna"}, prompt, slices.Concat(codexReg, []string{prompt})},
		{"Codex, no prompt: still registered", "codex", []string{"-m", "luna"}, "", codexReg},
		{"OpenCode: --prompt, no registration", "opencode", []string{"--auto"}, prompt,
			[]string{"--standalone", "--auto", "--prompt", prompt}},
		{"OpenCode resume", "opencode", []string{"--auto"}, "", []string{"--standalone", "--auto"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			in := append([]string(nil), c.args...)
			got := launch.StartArgs(c.kind, "/kit", c.args, c.prompt)
			if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
				t.Errorf("startArgs(%s, %q, %q) =\n %q\nwant\n %q", c.kind, c.args, c.prompt, got, c.want)
			}
			if strings.Join(c.args, "\x00") != strings.Join(in, "\x00") {
				t.Errorf("startArgs changed its args: %q", c.args)
			}
			dashes := 0
			for _, a := range got {
				if a == "--" {
					dashes++
				}
			}
			if dashes > 1 {
				t.Errorf("%d `--` in %q", dashes, got)
			}
			if c.kind == "claude" && c.prompt != "" && got[len(got)-1] != strings.ReplaceAll(c.prompt, "\n", " ") {
				t.Errorf("the prompt is not last: %q", got)
			}
		})
	}
}

// a lane worker's start reads the project's committed CLI config in its lane worktree (its cwd), in both
// passes of the argv (LaunchArgs, then the kind's start with the kit): Claude's settings file keeps the key its file
// sets and stays strict with obor's --mcp-config; Codex with a top-level sandbox_mode and approval_policy starts without
// the config args' -s workspace-write and -a never (their update-check option stays).
func TestStartReadsTheLaneProjectConfig(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, typ, rel, file string
		has, lacks           []string // of the Start call, with the content of a Claude start's settings file
	}{
		{"claude", "", ".claude/settings.json", `{"enabledMcpjsonServers":["mine"],"autoMemoryEnabled":true}`,
			[]string{`settings file {"permissions":{"deny":["Agent","Workflow"]},"remoteControlAtStartup":false}`,
				"kind=claude", "--strict-mcp-config"},
			[]string{"autoMemoryEnabled"}},
		{"codex", "luna", ".codex/config.toml", "sandbox_mode = \"read-only\"\napproval_policy = \"on-request\"\n",
			[]string{"kind=codex", "-c check_for_update_on_startup=false"}, []string{"workspace-write", "-a never"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			start := func(file string) string {
				x := setup(t)
				if file != "" {
					path := filepath.Join(x.lane, c.rel)
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				x.shell("w1:p3", "pj-l-01", "")
				if out, ok := x.restart(launch.Request{Agent: "pj-l-01", Fresh: true, Type: c.typ}); !ok {
					t.Fatal(out)
				}
				return x.startCall() + " settings file " + x.settingsFile("pj-l-01")
			}
			before := start("") // precondition: without the file, the start carries obor's flags
			for _, l := range c.lacks {
				if !strings.Contains(before, l) {
					t.Fatalf("precondition: no project file, Start %q lacks %q", before, l)
				}
			}
			got := start(c.file)
			for _, h := range c.has {
				if !strings.Contains(got, h) {
					t.Errorf("Start %q lacks %q", got, h)
				}
			}
			for _, l := range c.lacks {
				if strings.Contains(got, l) {
					t.Errorf("Start %q has %q", got, l)
				}
			}
		})
	}
}
