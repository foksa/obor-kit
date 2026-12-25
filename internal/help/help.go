// Package help is obor's one list of commands: each subcommand cmd/obor dispatches, its usage line, one line on
// what it does and its group. `obor help` prints it and obor web's Help page shows it (GET /api/help), with README's
// "First steps", "Requirements", "Install" and "Set up a project" sections read from the kit's README at request
// time (Sections).
package help

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"obor/internal/terminal"
)

// Command is one row: a subcommand, its usage line (without "usage: "), what it does and its group (one of Groups).
type Command struct {
	Name  string `json:"name"`
	Usage string `json:"usage"`
	Desc  string `json:"desc"`
	Group string `json:"group"`
}

// Groups is the groups in the order they are shown.
var Groups = []string{"tasks", "reviews", "agents", "project", "setup", "internals"}

// Commands is every subcommand cmd/obor dispatches (cmd/obor's TestHelpTableMatchesDispatch keeps the two alike), by
// group, in the order shown.
var Commands = []Command{
	{"spec", `obor spec set <T-xx> <path> [--note "<what changed>"] | obor spec show <T-xx> [--report] | obor spec list`,
		"store a task spec (it needs a Difficulty: line), print its current rev or, with --report, its latest task_done report, or list the specs", "tasks"},
	{"dispatch", "obor dispatch <T-xx> [--model <model[:effort]>,…] [--after <T-yy,T-zz>] [--force]",
		"run a task on the first free lane of its tier, now or once the --after tasks merge", "tasks"},
	{"watch", `obor watch [<T-xx>[,<T-yy>…] …] [--note "<text>"] | obor watch --rm <T-xx>[,<T-yy>…]`,
		"one line to the lead when the tasks merge (or one is dropped); no argument lists the watches", "tasks"},
	{"resume", `obor resume <T-xx> ["<text>"] [--regate|--sendback] | obor resume nightly "<why>"`,
		"act on a task's needs-you: answer its question, nudge a stalled worker, send it back, decide; end the nightly's full-check RED needs-you with a why (only --regate and --sendback are flags: any other argument is the text, -- too, and -- ends the flags)", "tasks"},
	{"drop", `obor drop <T-xx> "<why>" [--discard] [--force]`,
		"stop a task's worker and free its lane (--discard: its unmerged work too)", "tasks"},
	{"drive", "obor drive <name> [--model <model[:effort]>] | obor drive <T-xx>",
		"work on a branch by hand in an interactive agent: a new drive on a free lane (<T-xx>: a drive's agent started again)", "tasks"},
	{"land", `obor land <T-xx|name> ["<summary>"]`,
		"submit a drive's branch: the gate, the integrator and the merge as for any task", "tasks"},
	{"idle", `obor idle ["<why nothing is in flight>"] | obor idle --owner "<what you wait on>"`,
		"show the idle state, or acknowledge it with why nothing is in flight; --owner: wait on the owner (until their next prompt or a plain obor idle \"<why>\"; your own dispatch, brief or review request keeps it)", "tasks"},
	{"review", `obor review | obor review start [--after <T-a>[,<T-b>…]] [--note "<text>"] | obor review --rm` +
		` | obor review close …`,
		"the review state (no argument), a review request now or after tasks merge, ending it; close is the review's own step", "reviews"},
	{"lead", "obor lead [--resume]", "bring the project's lead back: in its own pane, else in this one when it is alone in its tab, else in a new lead tab (--resume continues its last session); a project never set up runs obor init, which starts it", "agents"},
	{"restart", "obor restart <agent> [--pane <id>] [--fresh|--handoff] [--force] | obor restart <agent> --stop [--pane <id>] [--force]",
		"restart an agent in its pane (--fresh: a new session; --handoff: the lead's handoff restart, implies --fresh), or stop it",
		"agents"},
	{"read", "obor read <agent> [--lines <n>]",
		"an agent's pane as the project's terminal shows it: its last lines (60 unless --lines says another)", "agents"},
	{"interrupt", "obor interrupt <agent>",
		"end an agent's turn without quitting it (the agent stays running and takes the next prompt; the input stays as its CLI leaves it)", "agents"},
	{"answer", `obor answer <agent> <key>... [--text "<text>"]`,
		"answer the dialog an agent waits at: keys enter, esc, up, down, left, right, shift+left, tab, space or 1-9, in order, sent only while it is blocked there; --text then types a free-text answer with Enter (never into a permission dialog, never to a lane worker; a text alone only to a kind whose free-text choice takes it without its key)", "agents"},
	{"brief", `obor brief <role-agent> [--fresh] "<text>"`,
		"give a role agent (integrator, reviewer, …) a brief once it is idle", "agents"},
	{"send", `obor send <project> "<text>"`, "post a line to another project's lead", "agents"},
	{"tell-lead", `obor tell-lead "<text>"`, "post a line to this project's lead (from a drive)", "agents"},
	{"prompt", `obor prompt <agent> "<text>" [--clear]`, "type your own prompt into the lead's, a role agent's or a drive agent's pane, as if you typed it there (a draft in its input stays; --clear replaces it first; a lane worker or the integrator gets obor resume)", "agents"},
	{"whoami", "obor whoami [--json]", "this session's role, agent, lane, task and the protected files it may edit", "agents"},
	{"show", `obor show <file>… [--title "<text>"]`,
		"keep a copy of a file (an image, markdown, text or a self-contained HTML page) and print its link in obor web for the owner; 2 to 12 images in one call are one page, each named by a letter (the first is A)", "agents"},
	{"status", "obor status [--facts] [--json] [--short]",
		"serve, lanes, agents, what needs you, the last full check (--short: serve, the open review, at work, running, needs-you)", "project"},
	{"fit", "obor fit [off [<agent>]]",
		"the panes a terminal view's Fit holds at another screen's size (every running obor web of the project); off gives them their own size back, the agent's pane alone or every fitted pane, and the view that fitted turns its Fit off", "agents"},
	{"web", "obor web [--listen 127.0.0.1:<port> | <tailscale-ip>:<port>] | obor web open [--alert] [--target <t|a|p> <project> <id>]",
		"a localhost page for every project on this machine (launchd keeps it up on macOS): lanes, queue, needs-you, events, reports, setup, help; --listen on the Mac's Tailscale IP serves it to the tailnet with no login (a LAN address is refused); open opens the page in the browser, started first when it does not run where a service manager keeps it (on macOS: launchd; with none, only a running page opens and open says to run obor web) (--alert: a failure shows in an alert too, for the obor app; --target <t|a|p> <project> <id>: that task's, agent's or project's page, a project's id empty or absent)", "project"},
	{"pause", `obor pause [--model <name>] [--for <dur>] "<why>" | obor pause [--model <name>] --clear`,
		"stop dispatching (quota, waiting on you), or stop using one model; --clear ends it", "project"},
	{"plugin", "obor plugin add|list|remove|update|enable|disable|restart|set|logs …",
		"machine-wide plugins: add a plugin (a path is linked in place; https, ssh, file:// or owner/repo is a git source, cloned and pinned), list their states and logs, remove, update, enable, disable, restart, set their settings (the owner, in a plain terminal tab; list and logs anyone may run)", "project"},
	{"stop", `obor stop ["<why>"] [--force] [--free [--dry-run]]`,
		"put the project to sleep: its agents stop, serve handles the sessions those stops made disposable (up to 2 min; what is left, the next obor start deletes) and goes; files, config and its entry in the machine's project list stay (obor projects leaves a stopped project out); --force keeps open tasks open; --free removes the project's clean worktrees under lanes.dir after it stops, keeping dirty ones and, while any task is open, every lane, and showing each one's ignored-file size and the total freed (--dry-run lists the same lines and removes nothing)", "project"},
	{"start", "obor start", "wake a stopped project", "project"},
	{"projects", "obor projects [--names]",
		"the obor projects this machine knows, with serve up or down (--names: their names only, one per line)", "project"},
	{"config", "obor config [get <path> | validate]", "print the effective config, one value, or check it (validate checks the checkout it runs in)", "project"},
	{"run", "obor run <command-name> [args…]", "run a configured command (commands.<name>) under its timeout (obor run <name> --help: its configured line, runs nothing)", "project"},
	{"events", "obor events [--follow] [--all] [--after <seq> | end | <name>=<seq>[,…]] [--json]",
		"the event log after a cursor, one line per record (--follow: new ones as serve writes them; --all: every project on this machine, each record naming its project; --after end: from now; --json: an integration's JSON lines)", "project"},
	{"flakes", "obor flakes", "the tests that failed and then passed on a retry in the last 7 days", "project"},
	{"nightly", "obor nightly [on HH:MM | off]", "run the nightly checks now, or schedule or unschedule them", "project"},
	{"prune", "obor prune [--dry-run] [--unmerged]",
		"delete the task branches of merged tasks (--unmerged: of tasks dropped over 14 days ago) and the clean worktrees of lanes and roles the config no longer names; each line has the tip sha it had; --dry-run lists only", "project"},
	{"sessions", "obor sessions prune [--dry-run] [--yes]",
		"delete the sessions no project records and obor no longer needs, machine-wide, stopped projects' included: probe leftovers and unrecorded worktree sessions (recorded sessions are serve's to delete); the default is a dry run that counts them by class, project and kind and reports each project's recorded count; --yes deletes them", "project"},
	{"version", "obor version", "this binary's version and where it came from", "project"},
	{"help", "obor help", "this list", "project"},
	{"init", "obor init [--name N] [--prefix P] [--terminal " + terminal.Spelling() + "]",
		"set up a project: plugin, git hooks, .obor/config.json, lanes, agent panes, obor serve, then it starts the lead, in this pane when it is alone in its tab (a lead already running is left as it is); a new project's terminal is the one it is typed in (else the one that runs: herdr when both), --terminal picks it", "setup"},
	{"uninstall", "obor uninstall [--dry-run] [--discard] [--purge] [--force]",
		"undo obor init: agents, serve, panes, worktrees, task branches, git hooks, plugin and project list go; .obor/config.json and the store stay (--purge: the store too; --discard: dirty worktrees and unmerged branches too; --force: open tasks too)", "setup"},
	{"setup", "obor setup <lane|pane|role|githooks|agents|mcp> …",
		"one setup step on its own (a lane, a pane, the git hooks, the MCP server, …)", "setup"},
	{"serve", "obor serve [install | uninstall | restart | dump]",
		"the project's app: dispatch, gate, merges (install: its launchd agent)", "setup"},
	{"hook", "obor hook noop|pre-tool-use|stop|stop-failure|session-start|user-prompt-submit|wait",
		"the agents' hooks (each kind with hooks runs them)", "internals"},
	{"kind", "obor kind <kit kind> [args…]",
		"run a kit kind's call in this obor (a kind's hooks run obor kind <kind> hook)", "internals"},
	{"mcp", "obor mcp [--desktop] [--check]",
		"the agents' MCP server of job tools (--desktop: the owner's desktop app's project reads and tell_lead; --check: one line on whether it answers)", "internals"},
	{"has", "obor has <subcommand> [<sub-subcommand>]", "exit 0 when this binary implements it (the shim asks)", "internals"},
	{"from", "obor from <kit> <args…>",
		"launchd's entry, not a command to type: replace this process with <kit>/bin/obor <args…> (the signed binary at ~/.obor/bin/obor hands over to the kit's shim this way)", "internals"},
}

// Steps are the usage lines of a command's own steps: a subcommand with arguments of its own but no row of its own in
// Commands (obor review start, obor review close, obor web open). Commands and Steps are the one source of every usage line the CLI
// prints: each command's usage error prints Usage of its name.
var Steps = map[string]string{
	"review start":   `obor review start [--after <T-a>[,<T-b>…]] [--note "<text>"]`,
	"web open":       `obor web open [--alert] [--target <t|a|p> <project> <id>]`,
	"review close":   `obor review close "<summary>" [--accept "<line>"]… [--force]`,
	"plugin add":     `obor plugin add <source> [--ref <tag|branch|commit>] [--path <subdir>] [--yes]`,
	"plugin list":    `obor plugin list`,
	"plugin remove":  `obor plugin remove <name> [--keep-data]`,
	"plugin update":  `obor plugin update [<name>|--all] [--dry-run] [--yes]`,
	"plugin enable":  `obor plugin enable <name>`,
	"plugin disable": `obor plugin disable <name>`,
	"plugin restart": `obor plugin restart <name>`,
	"plugin set":     `obor plugin set <name> [<key> [<value>]]`,
	"plugin logs":    `obor plugin logs <name> [-f]`,
}

// StepDescriptions are the one-line descriptions of the steps whose own help prints them (plugin's verbs).
var StepDescriptions = map[string]string{
	"plugin add":     "add a plugin: a URL (https, ssh, file://) or owner/repo is a git source, cloned and pinned (uncommitted edits do not run); any path is a linked directory, even with .git, and a relative directory containing a slash is written ./a/b; use file://<path> to add a local repository as a git source",
	"plugin list":    "each plugin's manifest, source and commit, state and reason, and whether obor web is running",
	"plugin remove":  "remove a plugin: stops it and deletes its code, settings and data (--keep-data keeps its data)",
	"plugin update":  "fetch what a git plugin's ref names now (no name: every plugin), show what changed and ask before it runs; --yes answers, except when the new version changes its command, needs or settings; --dry-run only shows; files that changed on disk are put back",
	"plugin enable":  "switch a plugin on",
	"plugin disable": "switch a plugin off; its settings and data stay",
	"plugin restart": "stop and start a plugin again (after editing a linked directory)",
	"plugin set":     "set a setting; no key asks for each, and a secret is read with no echo or from stdin, never from argv",
	"plugin logs":    "print a plugin's log, its stored secrets as dots (-f follows it)",
}

// Usage is the usage line of name, "usage: " included: a command's (Commands) or a step's (Steps). It prints no line
// for a name neither has: that is a caller's bug, not a user's.
func Usage(name string) string {
	for _, c := range Commands {
		if c.Name == name {
			return "usage: " + c.Usage
		}
	}
	if line, ok := Steps[name]; ok {
		return "usage: " + line
	}
	panic("help: no usage line for " + name)
}

// MCPHelp is `obor help mcp`: the usage line and description, then the entry to add to the Claude desktop app's MCP
// config with the stable signed binary (~/.obor/bin/obor, expanded for home), which an update replaces in place. obor
// writes nothing into the app's config. mcp is Commands' row.
func MCPHelp(home string) string {
	var row Command
	for _, c := range Commands {
		if c.Name == "mcp" {
			row = c
		}
	}
	bin, _ := json.Marshal(filepath.Join(home, ".obor", "bin", "obor"))
	return Usage("mcp") + "\n" + row.Desc + "\n\n" +
		"Claude desktop app (add to its MCP config; obor writes nothing there):\n" +
		fmt.Sprintf(`{"mcpServers": {"obor": {"command": %s, "args": ["mcp", "--desktop"]}}}`, bin) + "\n"
}

// Write is `obor help`: the usage line, then each group's commands, each its usage line and description.
func Write(w io.Writer) {
	fmt.Fprintln(w, "usage: obor <subcommand> [args…]")
	for _, g := range Groups {
		fmt.Fprintf(w, "\n%s:\n", g)
		for _, c := range Commands {
			if c.Group == g {
				fmt.Fprintf(w, "  %-10s %s\n  %-10s %s\n", c.Name, c.Desc, "", c.Usage)
			}
		}
	}
}

// SectionNames is README's sections the Help page shows, in order.
var SectionNames = []string{"First steps", "Requirements", "Install", "Set up a project", "Other devices"}

// Section is one README section: its heading and its markdown body (without the heading line).
type Section struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Sections is SectionNames' sections of readme ("## <name>" up to the next "## "); one missing is an error naming it.
func Sections(readme string) ([]Section, error) {
	var out []Section
	var missing []string
	lines := strings.Split(readme, "\n")
	for _, name := range SectionNames {
		start := -1
		for i, l := range lines {
			if strings.TrimRight(l, " \r") == "## "+name {
				start = i + 1
				break
			}
		}
		if start < 0 {
			missing = append(missing, name)
			continue
		}
		end := len(lines)
		inCode := false
		for i := start; i < len(lines); i++ {
			if strings.HasPrefix(lines[i], "```") {
				inCode = !inCode
			}
			if !inCode && strings.HasPrefix(lines[i], "## ") {
				end = i
				break
			}
		}
		out = append(out, Section{name, strings.TrimSpace(strings.Join(lines[start:end], "\n"))})
	}
	if len(missing) > 0 {
		return nil, errors.New("README has no section " + strings.Join(missing, ", "))
	}
	return out, nil
}

// Intro is the first paragraph under readme's title (its first "# " line): "" when there is no title, or a heading
// follows the title.
func Intro(readme string) string {
	lines := strings.Split(readme, "\n")
	title := -1
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimRight(l, " \r"), "# ") {
			title = i
			break
		}
	}
	if title < 0 {
		return ""
	}
	i := title + 1
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i >= len(lines) || strings.HasPrefix(lines[i], "#") {
		return ""
	}
	start := i
	for i < len(lines) && strings.TrimSpace(lines[i]) != "" && !strings.HasPrefix(lines[i], "#") {
		i++
	}
	return strings.TrimSpace(strings.Join(lines[start:i], "\n"))
}
