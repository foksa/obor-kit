// Package guard is obor's Claude Code hooks: the Stop, SessionStart and UserPromptSubmit hooks (stop.go, session.go,
// prompt.go) and the PreToolUse hook (`obor hook pre-tool-use`, run through bin/obor): the event JSON in,
// allow (exit 0: normally no output, one line on stderr after a recovered panic) or deny (exit 2, one line "obor: …"
// on stderr). Bash commands are parsed with
// mvdan.cc/sh/v3/syntax (shell.go); a command the project's rules.deny_commands matches is denied for every role
// (obor-kit's config carries the Go load-run rule); writes — the editor tools and the Bash write targets
// alike (checkWrite) — are checked against rules.protected_files and the role's write profile (config.Role: a
// reviewer or deep_dive writes only under the main checkout's reviews.dir, never in its own role
// worktree; a custom role — advisor, researcher, triage, a project's own — only its write list; a role
// whose roles.<name> row is missing while its agent runs writes nothing and reads git only; a final symlink at
// its destination too); a write to the machine settings file (~/.obor/settings.json, under the
// hook environment's state home, a final symlink resolved) is denied for every role except the lead
// — the role-less owner in the main checkout is exempt —, one to the plugin list or under the plugins' directory and a
// read of a file directly in a plugin's directory (Read, Grep, a shell word naming one) for every role, the lead included
// (plugins.go), and an editor tool of a worker against its lane's boundary: no other worktree of this repo
// (the main checkout included), no other obor project, no final symlink out of the lane. A GitReadOnly role (reviewer,
// deep_dive, every custom role) runs git reads only (gitRead); the reviewer and the deep dive also check out a commit
// in their own role worktree.
// No role but the lead moves HEAD in the main checkout: the integrator, the reviewer and the deep dive
// work in their own worktrees, and a custom role there reads git only. Which files of its lane
// a worker edits is not checked (placement is checked at accept). An MCP tool call (tool_name "mcp",
// tool_input.mcp_server; a kind's transport maps its CLI's MCP tool to it) is denied for a lane-bound role (a worker,
// the owner's drive agent) when it names a server the project's committed MCP config (agents.ProjectMCPFile) does not
// declare; obor's own is always allowed. The deny line names agents.ProjectMCPFile, or the file tool_input.mcp_file
// names: a kind whose declared servers live in another file (Codex's .codex/config.toml) sends it. An agent CLI run headless (codex exec,
// claude -p, opencode run) is denied for every role: agents run in the terminal's panes. An agent's shell command that
// names one of obor web's write routes at its loopback address is denied for every role (the lead included): the page's
// writes are the owner's (their shell, obor web). A shell command running `agy agentapi new-conversation` is denied to
// every agent with a role: its conversation's hooks never fire. A call a kind's transport says obor
// cannot guard (tool_name "unguarded": tool_input.tool its CLI's tool, tool_input.why the transport's reason) is denied
// with that reason for every session but a role-less one in the main checkout (the owner's own), which has no opinion.
// A call that starts a subagent whose sessions the transport binds to the agent's (tool_name "subagent", agy's
// invoke_subagent with its root conversation) follows the session role's subagents switch (config.Subagents): no
// opinion where it is on for a role the config knows, else the unguarded rule; a role the config does not know
// fail-closes to the unguarded rule whatever the switch's default says.
// A write naming no file and a Bash call with no command are denied for every session: a renamed CLI argument
// arrives as an empty one, and a check of nothing would allow it.
//
// It is an accident guard: it does not try to stop a crafted bypass (an interpreter, a script file, an alias, a
// variable set by an earlier call). The git pre-push hook is the backstop for pushes. Writes by an interpreter or a
// script (python, node, a script file) are not checked at all.
//
// Fails open: no project, no .obor/config.json, bad input or any internal error → allow; a panic that is not a
// denial allows and leaves one line on stderr. Only a matched rule denies.
// Fails closed on a.obor/config.json that exists but does not load (an unknown key is ignored): every
// session but a lead (and a role-less one in the main checkout) is denied writes inside the repo's worktrees and git
// writes; git push, pkill/killall and headless agent runs stay denied for everyone, on the default config.
package guard

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/roles"
	"obor/internal/settings"
	"obor/internal/spec"
	"obor/internal/store"
)

// denial is raised (panic) by deny and caught by Run: a matched rule ends the check at once.
type denial struct{ reason string }

func deny(reason string) { panic(denial{reason}) }

// denyRule is one compiled rules.deny_commands entry.
type denyRule struct {
	re      *regexp.Regexp
	alone   bool // deny a matching command run alone; without it only two matching commands at once are denied
	message string
}

// denyRules compiles the project's rules.deny_commands. A pattern that does not compile is skipped: config validate
// refuses it, and the guard fails open (only a matched rule denies).
func denyRules(cfg *config.Config) []denyRule {
	if cfg == nil {
		return nil
	}
	var out []denyRule
	for _, r := range cfg.DenyCommands() {
		re, err := regexp.Compile(r.Match)
		if err != nil {
			continue
		}
		out = append(out, denyRule{re: re, alone: r.Alone, message: r.Message})
	}
	return out
}

// Run checks one hook call (the PreToolUse event JSON) in the environment env: 0 and "" to allow, 2 and the reason
// line (without "obor: ") to deny. A panic that is not a denial allows and leaves one line naming the guard and the
// panic on errw (fail open: the hook contract reads exit 2 as a denial).
func Run(input []byte, env project.Env, errw io.Writer) (code int, reason string) {
	defer func() {
		if r := recover(); r != nil {
			code, reason = recovered(r, errw)
		}
	}()
	g := load(input, env)
	if g == nil {
		return 0, ""
	}
	if g.tool == "Bash" {
		g.bash()
		g.recordBackground()
	} else if g.tool == "mcp" {
		g.mcp()
	} else if g.tool == "unguarded" {
		g.unguarded()
	} else if g.tool == "subagent" {
		g.subagent()
	} else if g.tool == "Read" || g.tool == "Grep" {
		g.checkPluginRead(g.target, g.cwd, g.tool == "Grep")
	} else {
		g.edit()
	}
	return 0, ""
}

// recovered is the answer a recovered panic ends the check with: a denial denies; any other panic allows and says so
// on errw (nil writes nowhere), never re-panicking (Go exits 2 there, which the hook reads as a denial).
func recovered(r any, errw io.Writer) (code int, reason string) {
	if d, ok := r.(denial); ok {
		return 2, d.reason
	}
	if errw != nil {
		fmt.Fprintf(errw, "obor guard: internal panic; allowing the call: %v\n", r)
	}
	return 0, ""
}

// event is the part of the PreToolUse event the guard reads.
type event struct {
	ToolName  string `json:"tool_name"`
	Cwd       string `json:"cwd"`
	SessionID string `json:"session_id"`
	ToolInput struct {
		Command         string `json:"command"`
		FilePath        string `json:"file_path"`
		NotebookPath    string `json:"notebook_path"`
		Path            string `json:"path"` // a Grep call's
		RunInBackground bool   `json:"run_in_background"`
		Description     string `json:"description"`
		MCPServer       string `json:"mcp_server"`
		MCPFile         string `json:"mcp_file"` // an mcp call's: the config file its servers are declared in
		Tool            string `json:"tool"`     // an unguarded or subagent call's: the CLI's tool
		Why             string `json:"why"`      // an unguarded or subagent call's: the transport's reason for its deny
	} `json:"tool_input"`
}

type guard struct {
	env                    project.Env
	tool, cwd, cmd, target string
	mcpServer, mcpFile     string // an mcp call's server name and its config file (tool_input.mcp_server, .mcp_file)
	cliTool, why           string // an unguarded or subagent call's CLI tool and the transport's reason (tool_input.tool, .why)
	background             bool   // a Bash call run in the background (run_in_background)
	description, session   string // the Bash call's description, the hook's session id
	repo                   *project.Repo
	cfg                    *config.Config
	broken                 error // the config does not load (cfg is config.Fallback): fail closed
	root, top              string

	rules []denyRule // rules.deny_commands, compiled once per call

	protected []string

	detected     project.Role // the session's role (project.DetectRole)
	role, lane   string
	laneDir      string
	restricted   bool
	protectedWho string

	worktrees       []string
	worktreesLoaded bool

	unlocks     []string // the lane's protected-file unlocks (unlocked), read once
	unlocksRead bool

	pluginList, pluginDir []string // pluginPaths, read once
	pluginsRead           bool
}

// unlocked is the paths the lane's task spec names under "Protected files this task may edit" (spec.Protected; the
// store's current rev), read once per hook call from the store's lanes and specs tables (read-only: serve may be
// down), so a change the lead sets applies at the next call. No row, no task, no spec, or a store that cannot be read:
// none.
func (g *guard) unlocked() []string {
	if g.unlocksRead {
		return g.unlocks
	}
	g.unlocksRead = true
	row, ok, err := store.ReadLaneAt(g.root, g.lane)
	if err != nil || !ok || row.Task == "" {
		return nil
	}
	if sp, ok, err := store.ReadSpecAt(g.root, row.Task); err == nil && ok {
		g.unlocks = sp.Spec.Protected
	}
	return g.unlocks
}

// specUnlocks: p is inside this worker's lane and its stored spec names p's lane path under "Protected files this task
// may edit" (the spec is the lead's authorization for a protected file, and only the lead sets one; a glob
// unlocks nothing). A symlink (its target may be another lane's file) or a directory (its children are not
// listed) never unlocks.
func (g *guard) specUnlocks(p string) bool {
	if g.role != "worker" || g.laneDir == "" || !strings.HasPrefix(p, g.laneDir+"/") {
		return false
	}
	r := p[len(g.laneDir)+1:]
	for _, u := range g.unlocked() {
		if u == r {
			fi, err := os.Lstat(p)
			if err != nil {
				return os.IsNotExist(err)
			}
			return fi.Mode().IsRegular()
		}
	}
	return false
}

// load reads the event, the project and the role; nil = nothing to guard (allow).
func load(input []byte, env project.Env) *guard {
	var ev event
	if json.Unmarshal(input, &ev) != nil {
		return nil
	}
	switch ev.ToolName {
	case "Bash", "Edit", "Write", "MultiEdit", "NotebookEdit", "Read", "Grep", "mcp", "unguarded", "subagent":
	default:
		return nil
	}
	g := &guard{env: env, tool: ev.ToolName, cwd: ev.Cwd, cmd: ev.ToolInput.Command, target: ev.ToolInput.FilePath,
		mcpServer: ev.ToolInput.MCPServer, mcpFile: ev.ToolInput.MCPFile, background: ev.ToolInput.RunInBackground,
		description: ev.ToolInput.Description, session: ev.SessionID, cliTool: ev.ToolInput.Tool, why: ev.ToolInput.Why}
	if g.target == "" {
		g.target = ev.ToolInput.NotebookPath
	}
	if g.tool == "Grep" {
		g.target = ev.ToolInput.Path
	}
	if g.cwd == "" {
		g.cwd, _ = os.Getwd()
	}
	if fi, err := os.Stat(g.cwd); err != nil || !fi.IsDir() {
		return nil
	}
	g.cwd = project.Physical(g.cwd)
	repo, cfg, _, err := loadAt(g.cwd)
	if repo == nil || errors.Is(err, config.ErrNoConfig) {
		return nil
	}
	g.broken = err
	g.repo, g.top, g.root, g.cfg = repo, repo.Top, repo.Root, cfg
	g.rules = denyRules(cfg)
	g.protected = cfg.ProtectedFiles()
	g.detectRole()
	return g
}

// norm is a lexical, absolute path.
func norm(p string) string { return filepath.Clean("/" + p) }

// detectRole: the session's role (design "Roles"): project.DetectRole (a lane cwd makes a worker, whatever the env).
// rules.protected_files bind every session but a lead and a role-less one in the main checkout.
func (g *guard) detectRole() {
	g.detected = project.DetectRole(g.repo, g.cfg, g.env)
	g.role, g.lane = g.detected.Role, g.detected.Lane
	if roles.LaneBound(g.role) { // a worker or the owner's drive agent: edits stay in its lane
		if g.detected.Source != "env" {
			g.laneDir = g.top
		} else if d := g.cfg.LanesDir() + "/" + g.lane; g.lane != "" && project.IsDir(d) {
			g.laneDir = project.Physical(d)
		}
	}

	g.restricted = g.role != "lead" && (g.role != "none" || g.top != g.root)
	g.protectedWho = "lead-only) — don't change it; ask the lead (final message or QUESTIONS.md)"
}

// phys is the physical absolute path of p (relative to base): the deepest existing directory resolved, the rest
// appended. ok false when it cannot be resolved.
func (g *guard) phys(p, base string) (string, bool) {
	switch {
	case strings.HasPrefix(p, "/"):
	case p == "~":
		p = g.env.Get("HOME")
	case strings.HasPrefix(p, "~/"):
		p = g.env.Get("HOME") + "/" + p[2:]
	default:
		p = base + "/" + p
	}
	if !strings.HasPrefix(p, "/") {
		return "", false
	}
	d, rest := norm(p), ""
	for {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			break
		}
		rest = "/" + filepath.Base(d) + rest
		d = filepath.Dir(d)
	}
	out := strings.TrimSuffix(project.Physical(d), "/") + rest
	if out == "" {
		out = "/"
	}
	return out, true
}

// loadWorktrees: the main checkout and every <common>/worktrees/*/gitdir (what `git worktree list` reads).
func (g *guard) loadWorktrees() {
	if g.worktreesLoaded {
		return
	}
	g.worktreesLoaded = true
	g.worktrees = []string{g.root}
	files, _ := filepath.Glob(filepath.Join(g.repo.Common, "worktrees", "*", "gitdir"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		line, _, _ := strings.Cut(string(b), "\n")
		if !strings.HasPrefix(line, "/") {
			line = filepath.Dir(f) + "/" + line // worktree.useRelativePaths
		}
		if d := strings.TrimSuffix(line, "/.git"); project.IsDir(d) {
			g.worktrees = append(g.worktrees, project.Physical(d))
		}
	}
}

// wtOf is the worktree of this repo containing p (longest match), or "".
func (g *guard) wtOf(p string) string {
	g.loadWorktrees()
	wt := ""
	for _, w := range g.worktrees {
		if (p == w || strings.HasPrefix(p, w+"/")) && len(w) > len(wt) {
			wt = w
		}
	}
	return wt
}

// rel is ${p#"$wt"/}.
func rel(p, wt string) string {
	if strings.HasPrefix(p, wt+"/") {
		return p[len(wt)+1:]
	}
	return p
}

// checkProtected denies when the physical path p is a protected file of its worktree. A symlink at p is also checked
// at its target.
func (g *guard) checkProtected(p string) {
	if g.broken != nil && g.restricted && g.wtOf(p) != "" {
		deny(unreadable(g.broken))
	}
	if !g.restricted || len(g.protected) == 0 {
		return
	}
	g.protectedAt(p)
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if t, err := filepath.EvalSymlinks(p); err == nil && t != p {
			g.protectedAt(t)
		}
	}
}

func (g *guard) protectedAt(p string) {
	wt := g.wtOf(p)
	if wt == "" {
		return
	}
	r := rel(p, wt)
	for _, glob := range g.protected {
		if spec.Match(r, glob) {
			if g.specUnlocks(p) {
				return
			}
			who := g.protectedWho
			if g.role == "worker" {
				who += "; a lead can unlock it for one task by naming the exact path under the spec's \"" +
					spec.ProtectedHeading + "\"; don't write it through a script or another tool"
			}
			deny(r + " is a protected file (rules.protected_files in .obor/config.json; " + who)
		}
	}
}

// linkDest is the resolved destination of a final symlink at p: each readlink in the chain, then the parent directories
// resolved physically (a destination that does not exist yet keeps its last component). p itself when p is not a
// symlink; ok false for a loop or an unreadable link.
func (g *guard) linkDest(p string) (string, bool) {
	for i := 0; i < 64; i++ {
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			return g.phys(p, g.cwd)
		}
		t, err := os.Readlink(p)
		if err != nil {
			return "", false
		}
		if !strings.HasPrefix(t, "/") {
			t = filepath.Dir(p) + "/" + t
		}
		p = norm(t)
	}
	return "", false
}

// checkLink: a selected path p that is a final symlink must resolve inside the worker's lane. phys resolves directory symlinks but leaves a final file symlink intact, so without this the worktree
// check above sees only the in-lane path and a link into another worktree (or anywhere else) passes.
func (g *guard) checkLink(p string) {
	if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return
	}
	t, ok := g.linkDest(p)
	if !ok {
		deny(p + " is a symlink that cannot be resolved — a " + g.role + " edits only inside its lane " + g.laneDir)
	}
	if t == p || strings.HasPrefix(t, g.laneDir+"/") {
		return
	}
	where := ""
	if wt := g.wtOf(t); wt != "" {
		where = " in another worktree of this repo (" + wt + ")"
	}
	deny(p + " is a symlink to " + t + where + " — a " + g.role + " edits only inside its lane " + g.laneDir)
}

// checkWriteArg: checkWrite for a path argument (a write target) of a Bash command run in dir. Read arguments are not
// passed here.
func (g *guard) checkWriteArg(arg, dir string) {
	if arg == "" {
		return
	}
	g.checkPluginWrite(arg, dir)
	p, ok := g.phys(arg, dir)
	if !ok {
		return
	}
	g.checkSettingsWrite(p)
	if !g.restricted {
		return
	}
	g.checkWrite(p)
}

// checkSettingsWrite denies a write to the machine settings file (settings.Path of the hook's
// environment: the state home it names, redirected or not) for every session but the lead's and the
// role-less owner's in the main checkout: only the lead may change the file every agent's notes are
// decided by ("Settings S4"; the owner changes it by hand or from obor web). p is physical (phys
// resolves its directories); a final symlink at p is resolved too (linkDest), so a link to the file
// denies as the file does, and a first creation (no file, no state home yet) denies by the path
// alone. It sits before the early returns that skip checkWrite (checkWriteArg and edit), where an
// unrestricted role would otherwise pass a write checkWrite never sees. Reads are never passed here.
func (g *guard) checkSettingsWrite(p string) {
	if g.role == "lead" || (g.role == "" || g.role == "none") && g.top == g.root {
		return
	}
	path, err := settings.Path(g.env)
	if err != nil {
		return
	}
	want, ok := g.phys(path, g.cwd)
	if !ok {
		return
	}
	if p == want {
		deny(p + " is the machine settings file — only the lead may write it; obor denies a " + g.role +
			" (the owner changes it from the Settings page in obor web or by hand)")
	}
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if t, ok := g.linkDest(p); ok && t == want {
			deny(p + " is a symlink to " + want + ", the machine settings file — only the lead may write it; obor denies a " +
				g.role + " (the owner changes it from the Settings page in obor web or by hand)")
		}
	}
}

// sessionRole is this session's role as config.Role finds it (a table or custom role; ok false: none). A non-empty role
// the config does not find fails closed as a custom role writing nothing and reading git only (gone names it).
func (g *guard) sessionRole() (roles.Role, bool) {
	rc, ok := g.cfg.Role(g.role)
	if ok || g.gone() == "" {
		return rc.Role, ok
	}
	return roles.Custom(g.role, nil), true
}

// gone is why this session's role is one config.Role does not find, "" when it is known or the session has no
// role ("" / "none"): the roles.<name> row was removed while the agent runs. Such a role writes nothing and runs git
// reads only — fail closed, with a denial naming the missing row (checkWrite, gitRead).
func (g *guard) gone() string {
	if g.role == "" || g.role == "none" {
		return ""
	}
	if _, ok := g.cfg.Role(g.role); ok {
		return ""
	}
	return "roles." + g.role + " is not in .obor/config.json (removed while the agent runs?) — a role the config does " +
		"not name writes nothing and runs git reads only; ask the lead to restore the row"
}

// writeProfile is the write profile of this session's role ("": none).
func (g *guard) writeProfile() roles.WriteProfile {
	r, _ := g.sessionRole()
	return r.Write
}

// profiled: the write profile limits where the role writes (reviews, a custom role's write list).
func profiled(wp roles.WriteProfile) bool {
	return wp == roles.WriteReviewsOnly || wp == roles.WriteList
}

// checkWrite is the one path policy of a write to the physical path p, used by every write route the guard sees (the
// editor tools and the Bash write targets: redirections, tee, cp, mv, rm, sed -i, git checkout/restore paths):
// protected files, then the role's write profile, at p and — when p is a final symlink (phys leaves it intact) — at its
// destination; a link that cannot be resolved is denied for a profiled role. Writes by an interpreter
// (python -c, node -e) or a script file are not seen at all: an accident guard, not a sandbox.
func (g *guard) checkWrite(p string) {
	g.checkProtected(p)
	wp := g.writeProfile()
	if !profiled(wp) {
		return
	}
	if why := g.profileDenial(wp, p); why != "" {
		deny(why)
	}
	if fi, err := os.Lstat(p); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return
	}
	t, ok := g.linkDest(p)
	if !ok {
		deny(p + " is a symlink that cannot be resolved — a " + g.role + " writes only through paths it can resolve")
	}
	if why := g.profileDenial(wp, t); why != "" {
		deny(p + " is a symlink to " + t + ": " + why)
	}
}

// profileDenial is the deny reason of the write profile wp for the physical path p, "" when allowed. Inside this repo's
// worktrees a reviewer / deep_dive writes only under the main checkout's reviews.dir (default docs/reviews: it
// runs in its role worktree, its files go to the main checkout), a custom role (advisor, researcher, triage …) only its
// write list. Outside the repo (/tmp) is not limited.
func (g *guard) profileDenial(wp roles.WriteProfile, p string) string {
	wt := g.wtOf(p)
	if wt == "" {
		return ""
	}
	r := rel(p, wt)
	if wp == roles.WriteList {
		if why := g.gone(); why != "" {
			return r + " — " + why
		}
		role, _ := g.sessionRole()
		return listDenial(g.role, role.WritePaths, r)
	}
	if wp != roles.WriteReviewsOnly {
		return ""
	}
	dirs, instead := g.cfg.ReviewWriteDirs(), "report the change as a finding instead"
	for _, d := range dirs {
		if strings.HasPrefix(r, d+"/") && wt == g.root { // the main checkout's (not its own role worktree's)
			return ""
		}
	}
	return r + " is outside the " + g.role + " write profile — a " + g.role + " writes only under " +
		strings.Join(dirs, ", ") + " in the main checkout " + g.root + "; " + instead
}

// listDenial is the deny reason of a custom role's write list for r (a path relative to its worktree), "" when the list
// takes it: an entry "dir/" takes everything under dir, any other entry that one file.
func listDenial(role string, list []string, r string) string {
	for _, w := range list {
		clean := path.Clean(w)
		if strings.HasSuffix(w, "/") && strings.HasPrefix(r, clean+"/") || r == clean {
			return ""
		}
	}
	a := "a "
	if strings.ContainsRune("aeiou", rune(role[0])) {
		a = "an "
	}
	if len(list) == 0 {
		return r + " is outside the " + role + " write profile — " + a + role + " writes no file in the project; " +
			"put what you would write in your answer instead"
	}
	return r + " is outside the " + role + " write profile — " + a + role + " writes only " + strings.Join(list, ", ") +
		" (roles." + role + ".write); put anything else in your answer instead"
}

// oborServer is the name every kind registers obor's MCP server under (`mcpServers.obor` in an MCP config): it is
// always a lane-bound role's to call, even while the project declares no server at all.
const oborServer = "obor"

// mcpOnly is the line every MCP call a lane-bound role may not make gets (owner 11-22), naming file: the config file the
// project's servers are declared in (the event's mcp_file when its kind's servers live elsewhere, else
// agents.ProjectMCPFile).
func mcpOnly(file string) string {
	if file == "" {
		file = agents.ProjectMCPFile
	}
	return "obor lanes use the project's MCP servers only (" + file + "; owner 11-22)"
}

// mcp guards an MCP tool call (tool_name "mcp", tool_input.mcp_server the server it names): a lane-bound role (the
// worker, the owner's drive agent) calls the servers the project declares and obor's; the user's own servers and an
// agy plugin's are not the project's. Every other role has no opinion: the lead and the role agents keep every server.
func (g *guard) mcp() {
	if !roles.LaneBound(g.role) {
		return
	}
	if g.mcpServer == "" {
		deny("an MCP call naming no server — " + mcpOnly(g.mcpFile))
	}
	if !g.projectServers()[g.mcpServer] {
		deny("MCP server " + g.mcpServer + " — " + mcpOnly(g.mcpFile))
	}
}

// projectServers is the MCP servers the project declares, obor's always: the mcpServers keys of the project's
// committed MCP config (agents.ProjectMCPFile), read from the main checkout (a lane worktree's copy is the same file,
// and a hand-edited one there is not the project's). A missing or unreadable file declares none.
func (g *guard) projectServers() map[string]bool {
	servers := map[string]bool{oborServer: true}
	b, err := os.ReadFile(filepath.Join(g.root, agents.ProjectMCPFile))
	if err != nil {
		return servers
	}
	var doc struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return servers
	}
	for name := range doc.Servers {
		servers[name] = true
	}
	return servers
}

// unguarded decides a call the kind's transport cannot hand the guard (tool_name "unguarded"): a deny with the
// transport's reason for every session but a role-less one in the main checkout (the owner's own agent), which has no
// opinion; a role-less session outside the main checkout keeps the deny. A reason the transport left empty is denied
// naming the tool.
func (g *guard) unguarded() {
	if g.role == "none" && g.top == g.root {
		return
	}
	if strings.TrimSpace(g.why) == "" {
		deny("tool " + g.cliTool + " is one obor cannot guard, and its transport gives no reason (tool_input.why is empty)")
	}
	deny(g.why)
}

// subagent decides a call that starts a subagent whose sessions the kind's transport binds to the agent's (tool_name
// "subagent": its hooks never record the child, and they bring the child's tool calls to the guard as the agent's
// own): the session role's subagents switch (config.Subagents) decides, no opinion where it is on; where it is off,
// and for a role-less session, and for a role the config does not know (config.Role finds none: no table role, no
// kit default row, no agents.roles.<role> row), the unguarded rule (a deny with the transport's reason, the owner's
// own session in the main checkout no opinion). The unknown-role case is its own check: Subagents alone answers the
// default rule for any name, unknown ones included.
func (g *guard) subagent() {
	if _, known := g.cfg.Role(g.role); g.role != "none" && known && g.cfg.Subagents(g.role) {
		return
	}
	g.unguarded()
}

// edit guards Edit / Write / MultiEdit / NotebookEdit: a call naming no file is denied for every session.
func (g *guard) edit() {
	if g.target == "" {
		arg := "file_path"
		if g.tool == "NotebookEdit" {
			arg = "notebook_path"
		}
		a := "a "
		if strings.HasPrefix(g.tool, "Edit") {
			a = "an "
		}
		deny(a + g.tool + " call naming no file (tool_input." + arg + " is empty): obor cannot check a write to nothing")
	}
	g.checkPluginWrite(g.target, g.cwd)
	p, ok := g.phys(g.target, g.cwd)
	if !ok {
		return
	}
	g.checkSettingsWrite(p)
	if !g.restricted && !profiled(g.writeProfile()) {
		return
	}
	g.checkWrite(p)
	if !roles.LaneBound(g.role) || g.laneDir == "" {
		return
	}
	if !strings.HasPrefix(p, g.laneDir+"/") {
		if wt := g.wtOf(p); wt != "" {
			deny(p + " is in another worktree of this repo (" + wt + ") — a " + g.role + " edits only inside its lane " + g.laneDir)
		}
		if root := otherProject(p); root != "" {
			deny(p + " is in another obor project (" + root + ") — a " + g.role + " edits only inside its lane " + g.laneDir)
		}
		return
	}
	g.checkLink(p)
}

// otherProject is the nearest directory above p with a .obor/config.json: another obor project's checkout (the
// caller has ruled out this repo's worktrees); "" when there is none (scratch, /tmp).
func otherProject(p string) string {
	for d := filepath.Dir(p); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".obor", "config.json")); err == nil {
			return d
		}
		if d == "/" || d == "." {
			return ""
		}
	}
}

// bash guards a Bash command (shell.go): a call with no command is denied for every session.
func (g *guard) bash() {
	if strings.TrimSpace(g.cmd) == "" {
		deny("a Bash call with no command (tool_input.command is empty): obor cannot check a command it cannot read")
	}
	g.script(g.cmd, g.cwd, 0)
}

// recordBackground records an allowed Bash call run in the background: its description and command with the
// agent, pane and session, so obor status and web show the live process under its description
// (project.AppendBackground: one append, no wait).
func (g *guard) recordBackground() {
	if !g.background || strings.TrimSpace(g.cmd) == "" {
		return
	}
	pane, _ := project.PaneOf(g.cfg, g.env) // none: a call outside a pane, recorded without one
	project.AppendBackground(g.root, project.BackgroundCall{At: time.Now().Unix(), Agent: project.SelfAgent(g.cfg, g.detected),
		Pane: pane, Session: g.session, Description: g.description, Command: g.cmd})
}

// unparsedChars is how much of a command the unparsed record keeps.
const unparsedChars = 200

// recordUnparsed records a Bash call whose parse stopped at a syntax error: when, the agent and role, the parser's
// error and the call's command cut to unparsedChars characters, so the lead can count how often agents write a command
// the parser rejects (project.AppendUnparsed: one append, no wait). A nested string's parse (sh -c, eval) is the same
// call, logged from the same site. A restricted role's call is denied after the record (run); the lead's is checked as
// far as it parsed and allowed when nothing before the error denies.
func (g *guard) recordUnparsed(err error) {
	cmd := g.cmd
	if r := []rune(cmd); len(r) > unparsedChars {
		cmd = string(r[:unparsedChars])
	}
	project.AppendUnparsed(g.root, project.UnparsedCall{At: time.Now().Unix(), Agent: project.SelfAgent(g.cfg, g.detected),
		Role: g.role, Error: err.Error(), Command: cmd})
}
