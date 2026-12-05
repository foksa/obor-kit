package guard

import (
	"testing"

	"obor/internal/terminal"
)

// cliRead, the one allowlist walk over a terminal CLI's reads: an option that reads on its own reads with no command
// word (the value options skipped); a bare program, or one with only options that are no read, runs a command; a
// command whose entry is nil reads with any words; a command with subcommands reads by a listed one only ("": the
// command alone), naming the command and its subcommand when denied; a call reads only with a read method, naming the
// method when denied.
func TestCLIRead(t *testing.T) {
	t.Parallel()
	c := terminal.CLI{Program: "tm", ValueOpts: []string{"-S", "--server"},
		Reads:  map[string][]string{"ls": nil, "--skill": nil, "home": {""}, "pane": {"list", "read"}, "api": {"call"}},
		Calls:  []string{"server.status"},
		Object: "panes"}
	for _, x := range []struct {
		name string
		args []string
		ok   bool
		what string // the denial's command words when !ok
	}{
		{"an option that reads alone", []string{"--skill"}, true, ""},
		{"a read option after a value option", []string{"-S", "s.sock", "--skill"}, true, ""},
		{"bare", nil, false, "a bare tm (it attaches or opens a window)"},
		{"an option that is no read, alone", []string{"--detach"}, false, "a bare tm (it attaches or opens a window)"},
		{"a value option alone", []string{"--server", "ls"}, false, "a bare tm (it attaches or opens a window)"},
		{"a command read with any words", []string{"ls", "--all", "x"}, true, ""},
		{"a command after a value option", []string{"-S", "s.sock", "ls"}, true, ""},
		{"a command that is no read", []string{"kill", "p1"}, false, "tm kill"},
		{"a read option beside a command that is no read", []string{"--skill", "kill"}, false, "tm kill"},
		{"a command read alone", []string{"home"}, true, ""},
		{"a command read alone, with a subcommand", []string{"home", "set", "h1"}, false, "tm home set"},
		{"a listed subcommand", []string{"pane", "read", "p1"}, true, ""},
		{"a subcommand not listed", []string{"pane", "send-keys", "p1", "enter"}, false, "tm pane send-keys"},
		{"a command with subcommands, alone", []string{"pane"}, false, "tm pane"},
		{"a call of a read method", []string{"api", "call", "server.status"}, true, ""},
		{"a call of another method", []string{"api", "call", "session.create", "{}"}, false, "tm api call session.create"},
		{"a call with no method", []string{"api", "call"}, false, "tm api call"},
	} {
		what, ok := cliRead(c, x.args)
		if ok != x.ok || what != x.what {
			t.Errorf("%s: cliRead(%q) = %q, %v; want %q, %v", x.name, x.args, what, ok, x.what, x.ok)
		}
	}
}

// Each terminal's CLIs are guarded from its descriptor: outside the lead a read (and any --help, and the manual obor
// whoami names) is allowed and a write is denied, wrapped or by path too; the lead and the owner's role-less session
// in the main checkout run them all; the integrator and the reviewer are denied too. herdr's reads are the ones its
// manual lists for inspecting panes and agents, one row each, and the writes that drive panes and agents (a prompt,
// keys, a close, a start, a rename) are denied.
func TestTerminalCLIDeniedOutsideTheLead(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	const why = "a way around dispatch"
	writes := []string{
		// herdr: the writes of a way around dispatch, a bare herdr (it attaches), a session's server
		"herdr agent prompt w1:p2 'do it'", "herdr pane send-keys w1:p2 enter", "herdr pane close w1:p2",
		"herdr agent start claude --pane w1:p2", "herdr pane rename w1:p2 x", "herdr", "herdr --session probe",
		"herdr --session probe pane split w1:p2", "herdr server stop", "herdr workspace create --cwd /tmp",
		"/Users/x/.local/bin/herdr agent prompt w1:p2 x", "env HERDR_SOCKET_PATH=/tmp/s herdr pane close w1:p2",
		// hc, herdr-app and rex: a write each, a bare program, a verb no read lists
		"hc send t3 'do it'", "hc", "hc keep t3", "/Users/x/.local/bin/hc kill t1",
		"herdr-app do space.new --name x", "herdr-app", "herdr-app shot x.png",
		"rex send -b block:1 'do it'", "rex", "rex -S unix:///tmp/s.sock kill s1",
	}
	var cases []tc
	for _, cmd := range writes {
		cases = append(cases, bash("worker", L, cmd, why), bash("lead", P, cmd, ""), bash("-", P, cmd, ""))
	}
	for _, role := range []string{"integrator", "reviewer"} {
		for _, cmd := range []string{"herdr agent prompt w1:p2 x", "hc send t1 x", "herdr-app do tab.new",
			"rex send -b block:1 x"} {
			cases = append(cases, bash(role, P, cmd, "only the lead drives terminals"))
		}
	}
	reads := []string{
		// herdr's reads, one row per verb
		"herdr pane list", "herdr pane get w1:p2", "herdr pane read w1:p2 --lines 20", "herdr pane layout",
		"herdr pane process-info w1:p2", "herdr agent list", "herdr agent get w1:p2", "herdr agent wait w1:p2 --state idle",
		"herdr agent explain w1:p2", "herdr api schema", "herdr --skill", "herdr --help", "herdr integration status",
		"herdr --session probe pane list", "herdr pane send-keys --help", "herdr agent prompt -h",
		// a read of hc, herdr-app and rex each, and the manuals obor whoami names
		"hc ls --all", "hc --version", "hc --skill", "herdr-app ls", "herdr-app --skill", "rex api call server.status",
		"rex skill show", "rex --autostart=false api call session.list",
		"echo herdr agent prompt w1:p2 x", "grep 'hc kill' notes.md",
	}
	for _, cmd := range reads {
		cases = append(cases, bash("worker", L, cmd, ""))
	}
	cases = append(cases,
		bash("worker", L, "herdr pane list && herdr pane send-keys w1:p2 enter", "herdr pane send-keys is no read of "+
			"herdr: it can make, end, type into or change panes, tabs, workspaces or agents — a way around dispatch and "+
			"the worker's write limits; only the lead drives terminals (reads are fine: herdr --skill, agent "+
			"list|get|wait|explain, api schema, integration status, pane list|get|read|layout|process-info; any --help)"),
		bash("worker", L, "hc", "a bare hc (it attaches or opens a window) is no read of hc"),
		bash("worker", L, "rex block close block:1", "rex block close is no read of rex"),
		bash("worker", L, "rex api call session.create '{}'", "rex api call session.create is no read of rex"))
	check(t, f.Project, cases)
}

// obor prompt types the owner's own prompt into an agent's pane: denied for every obor agent (a worker, a role agent,
// the lead), whatever form runs the binary (by path, behind an assignment, the shim run by bash); the owner's
// role-less session runs it, and an agent runs obor's other verbs.
func TestOborPromptDeniedForAgents(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	P, L := f.P, f.L
	const why = "obor prompt types the owner's own prompt into an agent's pane: it is the owner's (their shell, obor web), never an agent's"
	forms := []string{"obor prompt pj-lead 'do it'", "/Users/x/.local/bin/obor prompt pj-rev hi",
		"OBOR_NO_SELF_HOST=1 ./bin/obor prompt pj-lead hi", "bash bin/obor prompt pj-lead hi",
		"cd /tmp && obor prompt pj-lead hi"}
	var cases []tc
	for _, cmd := range forms {
		cases = append(cases, bash("worker", L, cmd, why), bash("reviewer", P, cmd, why), bash("lead", P, cmd, why),
			bash("-", P, cmd, ""))
	}
	cases = append(cases,
		bash("lead", P, "obor prompt pj-rev hi", "never an agent's (lead); reach an agent with obor's lines: obor brief "+
			`<role agent> "<text>", obor resume <T-xx> "<text>", obor tell-lead "<text>"`),
		bash("worker", L, "obor status", ""), bash("lead", P, `obor brief pj-rev "prompt it"`, ""),
		bash("worker", L, "echo obor prompt pj-lead hi", ""))
	check(t, f.Project, cases)
}
