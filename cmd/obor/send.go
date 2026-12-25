package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/inbox"
	"obor/internal/project"
	"obor/internal/roles"
	"obor/internal/version"
)

// sendCmd is `obor send <project> "<text>"`, a lead's or the owner's: a request to the target project's serve
// (wire.MethodSend), which posts "[obor] [obor <this project>] <text> (reply: obor send <this project> "…")" to that
// project's lead's Claude session.
// <project> is a project this machine knows by name (obor projects), lead@<name> (the same: only a lead gets
// messages), or a path into an obor project. Serve's reply (SENT to …), or FAIL: the own project, an unknown
// name, not an obor project, serve down or its refusal (exit 1).
func sendCmd(args []string) int {
	if len(args) != 2 || args[0] == "" || strings.TrimSpace(args[1]) == "" {
		fmt.Fprintln(out, "FAIL "+help.Usage("send"))
		return 1
	}
	ctx, env := context.Background(), project.OSEnv
	return request(ctx, env, func(cfg *config.Config, id wire.Envelope) (wire.Req, error) {
		root, err := sendTarget(args[0], env)
		if err != nil {
			return nil, err
		}
		if project.Physical(root) == project.Physical(cfg.Root) {
			return nil, errors.New("obor send goes to another project's lead, not this one")
		}
		id.Root = root
		c := &wire.SendReq{Envelope: id, Text: args[1], From: cfg.ProjectName()}
		return c, nil
	})
}

// sendTarget is the root of the project target names: a known name (or lead@<name>, the same thing), or a path inside
// an obor project (its main checkout).
func sendTarget(target string, env project.Env) (string, error) {
	if st, err := os.Stat(target); err == nil && st.IsDir() {
		repo, err := project.Find(target)
		if err != nil || !project.Configured(repo.Root) {
			return "", fmt.Errorf("%s is not in an obor project (no .obor/config.json)", target)
		}
		return repo.Root, nil
	}
	name := strings.TrimPrefix(target, "lead@")
	if root, ok := project.RootOf(name, env); ok {
		return root, nil
	}
	if strings.ContainsRune(target, os.PathSeparator) || target == "." || target == ".." {
		return "", fmt.Errorf("%s is not a directory: obor send takes a known project name (obor projects) or a path "+
			"into the target project", target)
	}
	return "", project.UnknownProject(name, env)
}

// tellLeadAt is `obor mcp --desktop`'s tell_lead for the project at root: a line to that project's lead from the
// owner's desktop app (SendReq.Desktop: from Claude desktop, no reply). The reply is serve's SENT … line; a refusal
// is obor send's FAIL line as the error. A serve older than the desktop field refuses the send with the sender
// refusal, bare or with serve's version-skew suffix; the error says instead that the serve is an older version that
// takes no desktop message and how it catches up. The owner's envelope names no role or agent.
func tellLeadAt(ctx context.Context, root, text string) (string, error) {
	r := &wire.SendReq{Envelope: wire.Envelope{Root: root, CallID: wire.NewCallID()}, Text: text, Desktop: true}
	reply, err := wire.Verdict(ctx, wire.SocketPath(root), r)
	if err != nil {
		if oldServeRefusal(err.Error()) {
			if name, ok := project.NameAt(root); ok && name != "" {
				return "", fmt.Errorf("FAIL %s's obor serve is an older version that takes no message from the desktop "+
					"app: it follows the installed obor when its work ends (30 minutes at most), or restart it", name)
			}
		}
		return "", fmt.Errorf("FAIL %v", err)
	}
	return reply, nil
}

// oldServeRefusal reports whether msg is the sender refusal a serve older than the desktop field gives: "send: the
// sender project is required", bare or with the version-skew suffix serve appends when its caller runs another
// version (version.SkewSuffix), and nothing else.
func oldServeRefusal(msg string) bool {
	rest, ok := strings.CutPrefix(msg, "send: the sender project is required")
	return ok && (rest == "" || version.IsSkewSuffix(rest))
}

// briefCmd is `obor brief <role-agent> [--fresh] "<text>"`, the lead's or the owner's: the one way to brief a role
// agent. A request to obor serve (wire.MethodBrief) that its pane or session reads "[obor <caller>] <text>"
// once the agent is idle; once that agent has worked on it and is idle again, serve posts
// "[obor] <agent> finished (briefed <age> ago)" to the lead's session. --fresh is the same request with fresh set:
// serve admits and records the brief (as any brief; the reviewer's and the deep dive's merges are held), and
// only then stops a running agent and starts it clean, the text its first prompt. The CLI stops nothing: a refused
// brief leaves the agent running. Serve's reply (BRIEFED …), or FAIL: not a role agent, serve down or its refusal
// (exit 1).
func briefCmd(args []string) int {
	fresh, rest := false, make([]string, 0, len(args))
	for _, a := range args {
		if a == "--fresh" {
			fresh = true
			continue
		}
		rest = append(rest, a)
	}
	if len(rest) != 2 || rest[0] == "" || strings.TrimSpace(rest[1]) == "" {
		fmt.Fprintln(out, "FAIL "+help.Usage("brief"))
		return 1
	}
	agent, text := rest[0], rest[1]
	ctx, env := context.Background(), project.OSEnv
	_, cfg, rc := load()
	if rc != 0 {
		fmt.Fprintln(out, noConfig)
		return 1
	}
	if !roleAgent(cfg, agent) {
		fmt.Fprintf(out, "FAIL %s is no role agent of this project (reviewer, deep_dive, advisor …; not the lead, the integrator or a worker)\n", agent)
		return 1
	}
	reply, err := brief(ctx, cfg, agent, text, fresh, env)
	if err != nil {
		fmt.Fprintf(out, "FAIL %v\n", err)
		return 1
	}
	fmt.Fprintln(out, reply)
	return 0
}

// brief is the brief request for agent (text the line its pane or session reads; fresh: serve starts it fresh on it);
// agent must be a role's agent other than the lead's, the integrator's and a worker's (reviewer, deep_dive, advisor,
// …).
func brief(ctx context.Context, cfg *config.Config, agent, text string, fresh bool, env project.Env) (string, error) {
	cwd, _ := os.Getwd()
	r := &wire.BriefReq{Envelope: caller(env, cwd, cfg), To: agent, Text: text, Fresh: fresh}
	return wire.Verdict(ctx, wire.SocketPath(cfg.Root), r)
}

// roleAgent: agent is an agent of cfg (a role's) that serve sends no jobs to: not the lead, the
// integrator or a lane's agent (a worker, a drive).
func roleAgent(cfg *config.Config, agent string) bool {
	info, ok := cfg.AgentLookup(agent, "")
	return ok && info.Role != "lead" && info.Role != "integrator" && !roles.LaneBound(info.Role)
}

// poster posts serve's lines and job wakes into an agent's session whose kind has an inbox (app.Poster) over the
// project at root and the pass's kinds: inbox.Poster is the shared path, which the live conformance tier's inbox row
// posts through too. Nothing is typed into a pane.
type poster struct {
	root  string
	kinds agents.Kinds
}

// Post posts line to agent's session as kind posts it (see inbox.Poster.Post).
func (p poster) Post(ctx context.Context, kind, agent, line string) (began bool, err error) {
	return (inbox.Poster{Root: p.root, Kinds: p.kinds}).Post(ctx, kind, agent, line)
}

// inboxed is app.Options.Inboxed for the project at root (its config as it is now): project.InboxLive.
func inboxed(root string) func(agent string) (string, bool) {
	return func(agent string) (string, bool) {
		cfg, err := config.Load(root)
		if err != nil {
			return "", false
		}
		return project.InboxLive(cfg, agent)
	}
}
