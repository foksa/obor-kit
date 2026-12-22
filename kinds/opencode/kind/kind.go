// Package kind is the OpenCode kind as obor's kind protocol answers it (docs/agents/kind-protocol.md): the
// reference plugin kind, built as the binary obor-kind-opencode (kinds/opencode). --prompt, a resume with --session,
// /exit with its popup's second Enter, `opencode run`/`acp`/`serve`/`api` denied, obor's MCP server and plugin (<kit>/opencode, its hook
// transport, which acts on the hooks' answers, and its session inbox: InboxVar) in each start's generated config
// (OPENCODE_CONFIG: obor's entries, a lane's start disabling the user's own MCP servers too and clearing the shell's
// inline config, ConfigContentVar; config.go), lines
// posted to the session's inbox (deliver), the session's context size from the plugin's token file
// (TranscriptGlob), and a stopped agent's sessions' claims released in OpenCode's database (claims.go, so its
// background service cannot resume them). Handle is one request; the binary runs it on its stdin, a test binary in
// process (testkit).
package kind

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"obor/internal/agents"
)

// Version is the protocol version this kind speaks.
const Version = 1

// Name is the kind's name (models.<name>.kind, kinds.<name>).
const Name = "opencode"

// JobNote is what every work job of an OpenCode agent carries: the extension, not a sandbox, enforces the role text's
// denials.
const JobNote = "You run in OpenCode, not in a sandbox: obor's extension enforces the role text's denials."

// ModelVar is the variable obor's plugin (opencode/obor.js) reads the start's model and effort from,
// provider/model[#variant]: it switches each new root session of the start to it.
const ModelVar = "OBOR_OPENCODE_MODEL"

// InboxVar is the variable obor's plugin (opencode/obor.js) puts in the env of the session-start hook it runs: the
// session's inbox socket, which it binds per session. The manifest's inbox_record names it, so the hook records it as
// the session's inbox, and deliver posts there.
const InboxVar = "OBOR_OPENCODE_INBOX"

// ResumeVar is the variable the start puts the resumed session's id in (unset on a fresh start): OpenCode runs the
// plugin's hooks in a server process it spawns, whose argv has no --session but whose env is the TUI's, so obor's plugin
// (opencode/obor.js) reads the id from here and binds that session's inbox at plugin start.
const ResumeVar = "OBOR_OPENCODE_RESUME"

// ConfigVar is the variable that names a start's generated config: a path, so the typed env line stays short
// (herdr refuses over-long lines).
const ConfigVar = "OPENCODE_CONFIG"

// ConfigContentVar is OpenCode's inline config layer in the environment. It is a user layer, not one of the kind's
// registry vars: a lane's start names it empty (the start unsets it), so no MCP server or plugin of the user's shell
// config reaches a lane, and a lead's or role's start leaves it as the pane has it.
const ConfigContentVar = "OPENCODE_CONFIG_CONTENT"

// SkillsVar is OpenCode's own switch that leaves the Claude skill dirs unread (~/.claude/skills with the user's synced
// skills, and the project's .claude/skills): "1" on a trimmed start. .agents/skills and .opencode/skills still load.
const SkillsVar = "OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"

// ConfigFile is the generated config's name in the project's state dir, for a start that is no lane's (a lead's, a
// role's).
const ConfigFile = "opencode.json"

// NoSubagentsConfigFile is the generated config's name for a start that is no lane's and runs no subagents (the
// role's subagents switch off, `agents.roles.<role>.subagents`; unset, off for a worker, the drive agent and the
// integrator, on for the rest): its bytes carry the subagent deny (config.go's subagentDeny), so it names its own
// file and two overlapping starts never write one path with different bytes, as LaneConfigFile's starts do not.
const NoSubagentsConfigFile = "opencode-nosubagents.json"

// LaneConfigFile is the generated config's name in the project's state dir, for a lane's agent (a worker, the drive
// agent) starting in dir: its config disables the user's own MCP servers and keeps the project's own, which are the
// files of dir, so the name carries a hash of dir (agy names its settings file the same way) and two overlapping
// starts in two lanes never write one path with different bytes. Two starts in one dir — the lane's worker, and
// its drive agent when it takes the lane — name this one file; serve starts one lane agent at a time in a lane (a
// dispatch or a drive takes a free lane), so they never overlap here, and each start writes its file before its CLI
// reads it, even where the two roles' subagents switches differ and the bytes do. OpenCode reads the file at start
// and `opencode reload` re-reads the config, so it must outlive the session: it stays in the state dir.
func LaneConfigFile(dir string) string {
	sum := sha256.Sum256([]byte(dir))
	return "opencode-lane-" + hex.EncodeToString(sum[:4]) + ".json"
}

// TranscriptGlob is the manifest's transcript glob: obor's own state dir for a session's token file, which the plugin
// (opencode/obor.js, tokensPath) appends one line to per root session's step, and reports as transcript_path.
const TranscriptGlob = "${HOME}/.obor/opencode/{sid}.jsonl"

// request is one call's request: the fields of every call (docs/agents/kind-protocol.md "The calls").
type request struct {
	Version  int               `json:"version"`
	Env      map[string]string `json:"env"`
	Kit      string            `json:"kit"`
	Args     []string          `json:"args"`
	Resume   string            `json:"resume"`
	Prompt   string            `json:"prompt"`
	Effort   string            `json:"effort"`
	TrimUser bool              `json:"trim_user"`
	// StrictMCP is a lane's agent (agents.Start.StrictMCP: a worker, the owner's drive agent): its generated config
	// disables the user's own MCP servers.
	StrictMCP bool `json:"strict_mcp"`
	// NoSubagents is a start that runs no subagents (agents.Start.NoSubagents: the role's subagents switch off,
	// `agents.roles.<role>.subagents`; unset, off for a worker, the drive agent and the integrator, on for the
	// rest): its generated config denies OpenCode's subagent tool.
	NoSubagents bool     `json:"no_subagents"`
	Dir         string   `json:"dir"`
	What        string   `json:"what"`
	Tail        string   `json:"tail"`
	Error       string   `json:"error"`
	Details     string   `json:"details"`
	At          string   `json:"at"`
	Text        string   `json:"text"`
	Record      string   `json:"record"`
	Rows        []string `json:"rows"`
	IDs         []string `json:"ids"`
	Recorded    []string `json:"recorded"`
	Keep        []string `json:"keep"`
	ID          string   `json:"id"`
}

// Handle is call's reply to req, as JSON; an error for a request that does not parse or names another version, or a
// call this kind does not answer. A start that cannot carry its effort is a reply with error, not an error.
func Handle(call string, req []byte) ([]byte, error) {
	var in request
	if err := json.Unmarshal(req, &in); err != nil {
		return nil, fmt.Errorf("malformed request: %v", err)
	}
	if in.Version != Version {
		return nil, fmt.Errorf("request version %d, this kind speaks %d", in.Version, Version)
	}
	var reply map[string]any
	switch call {
	case "describe":
		reply = describe()
	case "start":
		reply = start(in)
	case "efforts":
		// OpenCode states a model's variants only inside its running server, so no list answers here: any variant
		// passes the early checks with a WARN saying it is unchecked, and the CLI starts the model's default for one
		// it lacks.
		reply = map[string]any{"warning": "OpenCode states variants only inside its server"}
	case "install":
		reply = map[string]any{"mcp": map[string]any{"where": "start"}}
	case "turn":
		reply = turn(in)
	case "dialog":
		d, ok := Dialog(in.Rows)
		reply = map[string]any{"ok": ok, "dialog": d.Type, "free": d.Free, "typed": d.Typed}
	case "no-input":
		reply = map[string]any{"why": NoInput(in.Rows)}
	case "deliver":
		// The socket InboxVar names, one agents.DeliverInbox line to it: the plugin turns it into the session's prompt
		// (a turn when idle; when busy, read at the next model step).
		reply = agents.DeliverInbox(in.Text, in.Record, InboxVar)
	case "project-warnings":
		reply = map[string]any{"warnings": ProjectWarnings(in.Dir, os.ReadFile)}
	case "release-claims":
		reply = releaseClaims(in)
	case "release-orphan-claims":
		reply = releaseOrphanClaims(in)
	case "delete-session":
		said, err := DeleteSession(in.Env, in.ID)
		if err != nil {
			return nil, err
		}
		reply = map[string]any{"said": said}
	default:
		return nil, fmt.Errorf("no call %q", call)
	}
	reply["version"] = Version
	return json.Marshal(reply)
}

// describe is the manifest. Caps: hooks through obor's plugin, which acts on the hooks' answers (hook_answers: the
// prompt's context and a stop's block), typed prompts told from obor's (typed_prompts: an inbox line is a prompt
// tagged `[obor ` or `[obor] `, a stop's block reason and a child session run no hook), a resume by the session id
// the plugin reports; no hook event carries the version, so the marker takes OPENCODE_VERSION; status from the terminal's agent
// detection. Stop: /exit, typed with Enter (live 2026-10-17); its slash-command popup takes that Enter, a second one runs it (once the
// agent has exited it reaches the shell as an empty line). When it did not exit: Escape (the popup), then Ctrl+U, so
// the next typed message does not follow the quit. Interrupt: two Escapes, each its own key (a working TUI arms on the
// first, "esc again to interrupt", and interrupts on the second within 5 s; live 2026-12-04). Headless: `opencode run` (as the subcommand or a later word),
// `opencode acp`, `opencode serve` and `opencode api` (a request to the running server, a session's prompt included;
// ValueOpts: opencode --help), and every run without --standalone (the background service it would start resumes
// dead workers; --version/--help/-v/-h stay allowed, and upgrade, uninstall, service and pair are the owner's,
// typed in their own shell). ClaimRelease: the release-claims calls (claims.go) clearing a
// stopped agent's sessions' claims in OpenCode's database. Transcript: the plugin's per-session token file (TranscriptGlob), whose last line is a
// session's context size. Inbox: the plugin's per-session socket, recorded from InboxVar (inbox_record); lines are
// posted there (deliver), not typed. MCP: nothing user-global: obor's server and plugin reach each start through its
// generated config. Env: the variables that place the user's config dir, which a lane's start reads. ProjectConfig:
// the project's own config file, which every start's generated config gives way to. JobNote: the extension, not a
// sandbox, enforces the role text's denials. Dialog: a digit and text with Enter answer its question (its free row
// opens a text box by its digit: keyed); its permission dialog is one row (left, right, Enter) that takes neither, and
// it has no trust dialog (docs/research/console-probes-dialogs.md); dialog_call: the type of the dialog on a screen's
// rows (Dialog); no_input_call: the screens on which it takes no typed input (NoInput).
func describe() map[string]any {
	return map[string]any{
		"name":   Name,
		"status": "terminal",
		"caps": map[string]any{"hooks": "plugin", "after_interrupt": "empty", "while_working": "steers", "inbox": true, "hook_answers": true,
			"typed_prompts": true, "resume": true, "model_arg": true, "version_var": "OPENCODE_VERSION",
			"dialog": map[string]any{"question": map[string]any{"digits": true, "text": true, "keyed": true}}},
		"efforts_call": true,
		"vars":         []string{ModelVar, ConfigVar, SkillsVar, ResumeVar},
		"env":          []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"},
		"stop": map[string]any{"quit": "/exit", "second_enter": true, "clear_input": []string{"esc", "ctrl+u"},
			"interrupt": []string{"esc", "esc"}},
		"headless": map[string]any{"subcommands": []string{"run", "acp", "serve", "api"}, "anywhere": []string{"run"},
			"value_opts":    []string{"--server", "-s", "--session", "--prompt", "--completions", "--log-level"},
			"required_flag": "--standalone", "required_why": "without it opencode starts its background service, " +
				"which resumes dead workers' sessions (agents run in terminal panes; use --standalone); " +
				"opencode upgrade, uninstall, service and pair are the owner's, typed in their own shell",
			"except": []string{"--version", "--help", "-v", "-h"}},
		"claim_release":  true,
		"session_delete": true,
		"transcript":     TranscriptGlob,
		"inbox_record":   []string{InboxVar},
		"mcp_lane": map[string]any{"registered": true, "how": ConfigVar + " (the start's generated config: " +
			filepath.Join("{kit}", "bin", "obor") + " mcp, plugin " + filepath.Join("{kit}", Name) + ")"},
		"project_warnings": true,
		"project_config":   ProjectConfig,
		"job_note":         JobNote,
		"dialog_call":      true,
		"no_input_call":    true,
	}
}

// FixedArgs are the flags every start of this kind carries: --standalone (the TUI's own server, with the pane's env and
// cwd: a shared background server would run the agent's commands elsewhere). The permission grant (--auto) is the
// config's (agents.kinds.opencode.args).
var FixedArgs = []string{"--standalone"}

// start: FixedArgs, then the type's args but their --model/-m (OpenCode's TUI takes none: the env carries the model to
// obor's plugin) and but a FixedArgs flag they repeat, then --session <id> for a resume and --prompt <prompt> when the
// start has one (a fresh session runs it as its first turn; a resumed one only puts it in its input box, unsent, OpenCode
// 2.6.7: launch types a resume's wake instead). Env:
// ResumeVar the resumed session's id, else "" (unset, the same way), ConfigVar, the path of the start's generated config
// (startConfig), and ModelVar <provider>/<model>[#<effort>] when the args name a
// model (the effort replaces a #variant the model names), else ModelVar "" (unset: the pane's shell may hold an
// earlier start's), and SkillsVar "1" on a start that trims the user's settings (trim_user: every agent but a lead),
// else "" (unset, the same way), and ConfigContentVar "" on a lane's start (StrictMCP: a worker, the drive agent), so
// the user's inline config of the pane's shell reaches no lane; a lead's or role's start names it not at all, so the
// pane's own value stands. OpenCode's interactive TUI has no --model flag (2.2.0: only `opencode run` and `mini` take one) and,
// for a new session, ranks the variant it remembers in its state (model.json) above the config's; obor's plugin switches
// the session in its prompt hook, after the TUI's own pre-submit switch, so the start's model and variant win from the
// first turn (a live probe). obor never guesses a model: args without --model set none, so OpenCode's own choice
// stands, and an effort on them is the start's error.
func start(in request) map[string]any {
	rest, model := splitModel(in.Args)
	args := slices.Clone(FixedArgs)
	for _, a := range rest {
		if !slices.Contains(FixedArgs, a) {
			args = append(args, a)
		}
	}
	if in.Effort != "" && model == "" {
		return map[string]any{"error": fmt.Sprintf("effort %s needs a model id (models.<name>.model, provider/model)",
			in.Effort)}
	}
	if model != "" && in.Effort != "" {
		model, _, _ = strings.Cut(model, "#")
		model += "#" + in.Effort
	}
	if in.Resume != "" {
		args = append(args, "--session", in.Resume)
	}
	if in.Prompt != "" {
		args = append(args, "--prompt", in.Prompt)
	}
	env := map[string]string{ModelVar: model, SkillsVar: "", ResumeVar: in.Resume}
	if in.TrimUser {
		env[SkillsVar] = "1"
	}
	if in.StrictMCP {
		env[ConfigContentVar] = ""
	}
	files := []map[string]string{}
	if in.Kit != "" {
		name, conf := startConfig(in)
		env[ConfigVar] = "{file:" + name + "}"
		files = append(files, map[string]string{"name": name, "bytes": string(conf)})
	}
	return map[string]any{"args": args, "env": env, "files": files}
}

// startConfig is a start's generated config: its name in the state dir and its bytes. A lane's (StrictMCP: a worker,
// the drive agent) disables the user's own MCP servers; every other start's is obor's own entries. A start that runs
// no subagents (NoSubagents: the role's subagents switch off, `agents.roles.<role>.subagents`; unset, off for a
// worker, the drive agent and the integrator, on for the rest) denies OpenCode's subagent tool in its config.
func startConfig(in request) (name string, conf []byte) {
	if in.StrictMCP {
		c := config{kit: in.Kit, userDir: UserDir(in.Env), read: os.ReadFile, lane: true, dir: in.Dir,
			noSubagents: in.NoSubagents}
		return LaneConfigFile(in.Dir), c.bytes()
	}
	if in.NoSubagents {
		return NoSubagentsConfigFile, config{kit: in.Kit, noSubagents: true}.bytes()
	}
	return ConfigFile, Config(in.Kit)
}

// splitModel is args without their --model/-m (with its word, or either spelling with =), and the model they named.
func splitModel(args []string) (rest []string, model string) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case (a == "--model" || a == "-m") && i+1 < len(args):
			model = args[i+1]
			i++
		case strings.HasPrefix(a, "--model="):
			model = strings.TrimPrefix(a, "--model=")
		case strings.HasPrefix(a, "-m="):
			model = strings.TrimPrefix(a, "-m=")
		default:
			rest = append(rest, a)
		}
	}
	return rest, model
}

// pluginEntry is the plugins entry of the kit's plugin package dir.
func pluginEntry(kit string) string { return "file://" + filepath.Join(kit, Name) }

// turn: a session's context size from its token file's tail (Context); no turn and no session are read (status
// terminal). Reset: the plugin maps a provider quota failure with a retry time to rate_limit and writes its reset in
// error_details; billing/auth/server errors are not limits.
func turn(in request) map[string]any {
	switch in.What {
	case "reset":
		if in.Error != "rate_limit" {
			return map[string]any{"limited": false, "reset": ""}
		}
		at, _ := time.Parse(time.RFC3339, in.At)
		reset := ""
		if t := agents.ResetIn(in.Details, at); !t.IsZero() {
			reset = t.Format(time.RFC3339)
		}
		return map[string]any{"limited": true, "reset": reset}
	case "context":
		c, ok := Context([]byte(in.Tail))
		if !ok {
			return map[string]any{"ok": false}
		}
		return map[string]any{"ok": true, "context": map[string]any{"tokens": c.Tokens,
			"at": c.At.UTC().Format(time.RFC3339), "ttl": ""}}
	case "last", "session":
		return map[string]any{"ok": false}
	}
	return map[string]any{"error": fmt.Sprintf("turn: no what %q", in.What)}
}

// Context is the context size a token file's tail last line names: its tokens (a step's input + cache read + cache
// write, the sum obor reads from Claude's transcript) and its time. ok false: no line with a count, or the last one's
// time does not parse.
func Context(tail []byte) (agents.Context, bool) {
	var last *struct {
		Tokens *int   `json:"tokens"`
		At     string `json:"at"`
	}
	for _, line := range strings.Split(string(tail), "\n") {
		var l struct {
			Tokens *int   `json:"tokens"`
			At     string `json:"at"`
		}
		if json.Unmarshal([]byte(line), &l) == nil && l.Tokens != nil {
			last = &l
		}
	}
	if last == nil || *last.Tokens < 0 {
		return agents.Context{}, false
	}
	at, err := time.Parse(time.RFC3339, last.At)
	if err != nil {
		return agents.Context{}, false
	}
	return agents.Context{Tokens: *last.Tokens, At: at}, true
}

// ProjectFiles are the project config files OpenCode reads in a start dir (opencode.ai/docs/config), relative to it.
var ProjectFiles = []string{"opencode.json", "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc"}

// ProjectWarnings: a project file defining mcp.servers.obor replaces obor's server (OpenCode's project layer
// outranks OPENCODE_CONFIG, docs/research/agent-project-config.md §3), and a file that does not parse. dir "": none.
func ProjectWarnings(dir string, read func(string) ([]byte, error)) []string {
	out := []string{}
	if dir == "" {
		return out
	}
	for _, rel := range ProjectFiles {
		b, err := read(filepath.Join(dir, rel))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var doc struct {
			MCP struct {
				Servers map[string]json.RawMessage `json:"servers"`
			} `json:"mcp"`
		}
		if err == nil {
			err = json.Unmarshal(plainJSON(b), &doc)
		}
		switch {
		case err != nil:
			out = append(out, rel+": does not parse ("+err.Error()+")")
		case doc.MCP.Servers["obor"] != nil:
			out = append(out, rel+": mcp.servers.obor replaces obor's own server (the project's config wins): remove it")
		}
	}
	return out
}

// plainJSON is JSONC as JSON: its // and /* */ comments and the commas before a closing bracket or brace dropped,
// strings as they are.
func plainJSON(b []byte) []byte {
	out := make([]byte, 0, len(b))
	comma := -1 // the index in out of a comma that may trail
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c == '"':
			j := i + 1
			for ; j < len(b) && b[j] != '"'; j++ {
				if b[j] == '\\' {
					j++
				}
			}
			j = min(j, len(b)-1)
			out = append(out, b[i:j+1]...)
			i, comma = j, -1
			continue
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
			i--
			continue
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			end := strings.Index(string(b[i+2:]), "*/")
			if end < 0 {
				return out // an open comment: what is left is no JSON
			}
			i += end + 3
			continue
		case c == ',':
			comma = len(out)
		case c == ']' || c == '}':
			if comma >= 0 {
				out = append(out[:comma], out[comma+1:]...)
			}
			comma = -1
		case c != ' ' && c != '\t' && c != '\n' && c != '\r':
			comma = -1
		}
		out = append(out, c)
	}
	return out
}

// DeleteArgv is the command that deletes OpenCode session id: `opencode --standalone session delete <id>` (a private
// server for the one call, never the background service; the session row goes, its messages with it).
func DeleteArgv(id string) []string { return []string{Name, "--standalone", "session", "delete", id} }

// DeleteSession deletes OpenCode session id (DeleteArgv) with env's HOME and XDG dirs, a process group under
// agents.DeleteLimit; a session OpenCode does not have is deleted already.
func DeleteSession(env map[string]string, id string) (string, error) {
	if err := agents.CheckSessionID(id); err != nil {
		return "", err
	}
	return agents.DeleteByCLI(env, DeleteArgv(id)...)
}
