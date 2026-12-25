package main

import (
	"context"
	"fmt"
	"os"

	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/mcp"
	"obor/internal/project"
)

// mcpCmd is `obor mcp [--desktop] [--check]`: the stdio MCP server (internal/mcp): the role's job tools, or with
// --desktop the owner's desktop app's five tools (projects, project_status, task_report, agent_screen, tell_lead).
// Its stdout is the protocol, so it writes there directly, never through out's buffer. --desktop is refused with one
// line and exit 2 when started with OBOR_ROLE or inside a lane's or a role's worktree: an agent must not write to a
// lead as the owner's app. --check runs initialize and tools/list against the server itself and prints one line, the
// doctor's.
func mcpCmd(args []string) int {
	desktop, check := false, false
	for _, a := range args {
		switch a {
		case "--desktop":
			desktop = true
		case "--check":
			check = true
		default:
			errf("%s", help.Usage("mcp"))
			return 2
		}
	}
	cwd, _ := os.Getwd()
	if desktop {
		if line := desktopOwnerOnly(cwd, project.OSEnv); line != "" {
			errf("%s", line)
			return 2
		}
	}
	if check {
		var line string
		var err error
		if desktop {
			line, err = mcp.CheckDesktop(project.OSEnv)
		} else {
			line, err = mcp.Check(project.OSEnv)
		}
		if err != nil {
			fmt.Fprintln(out, "FAIL mcp: "+err.Error())
			return 1
		}
		fmt.Fprintln(out, line)
		return 0
	}
	o := mcp.Options{Env: project.OSEnv, Cwd: cwd, In: os.Stdin, Out: os.Stdout}
	if desktop {
		o.Desktop = desktopTools()
	}
	if err := mcp.Serve(context.Background(), o); err != nil {
		errf("obor mcp: %v", err)
		return 1
	}
	return 0
}

// desktopTools is the desktop app's reads and send: cmd/obor's root-based functions for internal/mcp.
func desktopTools() *mcp.Desktop {
	return &mcp.Desktop{
		StatusShort: statusShortAt,
		Status:      statusAt,
		Report:      taskReportAt,
		Screen:      readAt,
		TellLead:    tellLeadAt,
	}
}

// desktopOwnerOnly is the refusal of `obor mcp --desktop` started by an agent: one line when OBOR_ROLE is set, or
// the cwd is in a lane's or a role's worktree; "" for the owner.
func desktopOwnerOnly(cwd string, env project.Env) string {
	if role := env.Get("OBOR_ROLE"); role != "" {
		return fmt.Sprintf("obor mcp --desktop is only for the owner's own session: OBOR_ROLE=%s is set", role)
	}
	r, err := project.Find(cwd)
	if err != nil {
		return ""
	}
	cfg, err := config.Load(r.Root)
	if err != nil {
		return ""
	}
	if lane := project.LaneOf(r, cfg); lane != "" {
		return fmt.Sprintf("obor mcp --desktop is only for the owner's own session: %s is lane %s's worktree", cwd, lane)
	}
	for _, dir := range cfg.RoleWorktrees() {
		if r.Top == project.Physical(dir) {
			return fmt.Sprintf("obor mcp --desktop is only for the owner's own session: %s is a role's worktree", cwd)
		}
	}
	return ""
}
