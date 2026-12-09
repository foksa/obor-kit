// Package kind is pi as obor's kind protocol answers it (docs/agents/kind-protocol.md), built as the binary
// obor-kind-pi (kinds/pi). A start is `pi --approve -e {kit}/pi/obor.js [--model <provider/id>] [--thinking <level>]
// [--name <name>]` (a start with a session id, obor's on a fresh start or the one it resumes, adds --session-id <id>),
// then `--` and the prompt; a session flag in the args is refused, since the start owns them; the model is checked
// against `pi --list-models` run with the launch's --approve, the type's
// args and the selected model in the start's dir (a check start runs no list), one cached list per key (the
// model included) under ~/.obor/pi (models.go), and a model the list lacks is a start warning, never a refusal; a model
// id written `provider/id:level` gives its level as the effort when the start names none and the suffix is one of pi's
// levels, any other suffix being part of the id. The extension registers
// obor's MCP server at each start and carries the hooks and the session's inbox (pi/obor.js). /quit with one Enter;
// -p/--print, --mode and the subcommands that write the user's pi config denied; lines posted to the session's inbox;
// the turn, its context and a limit's reset read from the session JSONL (turn.go). Handle is one request; the binary
// runs it on its stdin, a test binary in process (testkit).
package kind

import (
	"encoding/json"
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

// Name is the kind's name (models.<name>.kind, kinds.<name>) and its CLI's executable.
const Name = "pi"

// JobNote is what every work job of a pi agent carries: the extension, not a sandbox, enforces the role text's
// denials.
const JobNote = "You run in pi, not in a sandbox: obor's extension enforces the role text's denials."

// ResumeVar is the variable the start puts the resumed session's id in (unset on a fresh start): pi's extension
// (pi/obor.js) reads it to tell a resumed start from a fresh one, since pi's session_start names a startup both ways
// (docs/research/pi-probes.md P9), and the session-start hook reports the id either way.
const ResumeVar = "OBOR_PI_RESUME"

// InboxVar is the variable obor's extension (pi/obor.js) puts in the env of the session-start hook it runs: the
// session's inbox socket, which it binds per session. The manifest's inbox_record names it, so the hook records it as
// the session's inbox, and deliver posts there.
const InboxVar = "OBOR_PI_INBOX"

// Extension is the extension a start loads with -e: {kit}/pi/obor.js, the hooks' and the inbox's transport.
func Extension(kit string) string { return filepath.Join(kit, "pi", "obor.js") }

// fixedArgs are the flags every start carries: --approve trusts the project for this run only (a lane's worktree is a
// new path every start, and herdr shows the trust dialog as idle, not blocked; docs/research/pi-probes.md P1, P8).
var fixedArgs = []string{"--approve"}

// headlessValueOpts are pi's options that take the next word (pi --help), so the guard's headless forms do not read a
// value as a subcommand.
var headlessValueOpts = []string{"--provider", "--model", "--api-key", "--system-prompt", "--append-system-prompt",
	"--mode", "--session", "--session-id", "--fork", "--session-dir", "--agent-dir", "--name", "-n", "--models",
	"--tools", "-t", "--exclude-tools", "-xt", "--thinking", "--extension", "-e", "--skill", "--prompt-template",
	"--theme", "--use-theme", "--export", "--tui-mode"}

// headlessShortOpts are pi's short options of more than one letter (pi --help): whole options, so the guard reads -np
// as --no-prompt-templates, not as the cluster -n -p.
var headlessShortOpts = []string{"-nt", "-nbt", "-xt", "-ne", "-ns", "-np", "-nc", "-na"}

// request is one call's request: the fields of every call (docs/agents/kind-protocol.md "The calls").
type request struct {
	Version    int               `json:"version"`
	Env        map[string]string `json:"env"`
	Kit        string            `json:"kit"`
	Args       []string          `json:"args"`
	Resume     string            `json:"resume"`
	Prompt     string            `json:"prompt"`
	Name       string            `json:"name"`
	Effort     string            `json:"effort"`
	Session    string            `json:"session"`
	Dir        string            `json:"dir"`
	What       string            `json:"what"`
	Tail       string            `json:"tail"`
	First      string            `json:"first"`
	Rows       []string          `json:"rows"`
	Error      string            `json:"error"`
	Details    string            `json:"details"`
	At         string            `json:"at"`
	Text       string            `json:"text"`
	Record     string            `json:"record"`
	Check      bool              `json:"check"`      // the start checks its wiring, not a launch: a check runs no list
	ID         string            `json:"id"`         // delete-session: the session's id
	Transcript string            `json:"transcript"` // delete-session: the session's file as recorded
}

// Handle is call's reply to req, as JSON; an error for a request that does not parse or names another version, or a
// call this kind does not answer. A start that cannot be built is a reply with error, not an error. A launch's model
// check runs `pi --list-models` live and keeps its answer as the cached list; a check start lists nothing.
func Handle(call string, req []byte) ([]byte, error) {
	return handle(call, req, piModels, true, efforts)
}

// HandleReads is Handle with models as pi's model list in place of `pi --list-models` (a launch reads it with
// the type's args, the start's model and the start's dir), and so the cache it falls back to, and efforts as the
// thinking levels `pi --help` lists: an in-process kind with fixed lists runs no pi (internal/testkit's). A supplied
// model list is no live answer, so it is never stored as the cached one.
func HandleReads(models func(args []string, dir string) ([]byte, error), efforts func() agents.EffortList) func(call string, req []byte) ([]byte, error) {
	return func(call string, req []byte) ([]byte, error) { return handle(call, req, models, false, efforts) }
}

// handle is Handle with models as the start's model list, kept as the cached list when store is set, and efforts as
// the efforts call's read.
func handle(call string, req []byte, models func([]string, string) ([]byte, error), store bool,
	efforts func() agents.EffortList) ([]byte, error) {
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
		reply = start(in, models, store, efforts)
	case "efforts":
		l := efforts()
		reply = map[string]any{"efforts": l.List, "source": l.Source, "warning": l.Warning}
	case "install":
		reply = map[string]any{"mcp": map[string]any{"where": "start"}}
	case "project-warnings":
		reply = map[string]any{"warnings": ProjectWarnings(in.Dir, os.ReadFile)}
	case "turn":
		reply = turn(in)
	case "deliver":
		// The socket InboxVar names, one agents.DeliverInbox line to it: the extension hands it to pi as a custom
		// message and wakes the session (at once when idle, at its settle when busy).
		reply = agents.DeliverInbox(in.Text, in.Record, InboxVar)
	case "delete-session":
		said, err := DeleteSession(in.Env, in.ID, in.Transcript)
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

// describe is the manifest. Caps: hooks through pi's extension, which acts on the hooks' answers (hook_answers: the
// prompt's context and a stop's block) and reports only a typed prompt or its wake (typed_prompts: inbox lines are
// custom messages, the wake is `[obor inbox] …`), resume by the session id obor names (named_session: a fresh start
// gets obor's id, a resume the recorded one, and the session-start hook confirms it), the model as a required
// provider/id, and the session's inbox (the extension's per-session socket, recorded from InboxVar:
// inbox_record). Status from the terminal's agent detection (herdr detects a pi pane with no integration). Stop:
// /quit, typed with Enter (its command popup takes that Enter and runs it; docs/research/pi-probes.md P8), Ctrl+U
// clears the input; never Ctrl+C, whose second press exits. Headless: pi starts print mode whenever stdin or stdout is
// no TTY, so the guard denies every pi from a tool whatever its arguments unless its first argument is one of the forms
// that run no agent (always: --help, -h, --version, -v, --list-models, --export, list); -p/--print, --mode's json and
// rpc, the subcommands that write the user's config, and the multi-letter short options (-np, -ne, …) still deny after
// such an argument as the forms agents type. JobNote: the extension, not a sandbox, enforces the role text's denials.
// Transcript: the session JSONL under pi's default session dir
// ({HOME}/.pi/agent/sessions, one dir per cwd), named <timestamp>_<session id>.jsonl. MCP: the extension registers
// obor's server at each start (install's lane is per start); no file is written. Project warnings: a server of the
// project's .pi/mcp.json that the project's committed MCP config does not declare, which a lane's guard denies
// (project.go).
func describe() map[string]any {
	return map[string]any{
		"name":   Name,
		"status": "terminal",
		"caps": map[string]any{"hooks": "plugin", "after_interrupt": "empty", "while_working": "steers", "inbox": true, "hook_answers": true,
			"typed_prompts": true, "resume": true, "named_session": true, "model_arg": true},
		"efforts_call": true,
		"vars":         []string{ResumeVar},
		"env":          []string{"HOME"},
		"stop":         map[string]any{"quit": "/quit", "clear_input": []string{"ctrl+u"}},
		"headless": map[string]any{"print_flag": true, "value_opts": headlessValueOpts, "short_opts": headlessShortOpts,
			"flags":       []string{"--mode"},
			"subcommands": []string{"install", "remove", "uninstall", "update", "config", "auth", "mcp"},
			"always":      true,
			"except":      []string{"--help", "-h", "--version", "-v", "--list-models", "--export", "list"}},
		"transcript":       TranscriptGlob,
		"session_delete":   true,
		"inbox_record":     []string{InboxVar},
		"project_warnings": true,
		"project_config":   ProjectConfig,
		"mcp_lane": map[string]any{"registered": true, "how": "-e " + Extension("{kit}") +
			" (the extension registers " + filepath.Join("{kit}", "bin", "obor") + " mcp)"},
		"job_note": JobNote,
	}
}

// TranscriptGlob is the manifest's transcript glob: pi's default session dir, one directory per cwd, and a session's
// file named <timestamp>_<session id>.jsonl.
const TranscriptGlob = "${HOME}/.pi/agent/sessions/*/*_{sid}.jsonl"

// start: --approve, -e {kit}/pi/obor.js, the type's args but their --model/-m and --thinking (or the start's effort
// replaces that one), then --model <provider/id>, --thinking <effort> when the start has one, --name <name> when the
// start has one, --session-id <id> when the start names a session or resumes one, and `--` <prompt> for a first prompt.
// A session flag in the args
// (--continue/-c, --resume/-r, --session, --session-id, --fork, --no-session, word or =) is refused: the start owns
// them, and pi exits on --session-id beside one or, on a fresh start, --continue opens the directory's last session;
// --session-dir is not one. The model id is the config's id verbatim and must name its provider (pi resolves
// `provider/id`; a bare pattern needs --provider). An id written `provider/id:level` has its level read as the effort
// when the start names none and the suffix is one of pi's levels; the --model carries the id without it. Any other
// suffix is part of the id, as pi's model-resolver reads it. When a model is named, a launch reads pi's model
// list (modelList), run with the launch's --approve, the type's args minus the effort and the start's --model (pi binds
// an inline --api-key to the provider that model names, and a list without one holds no model the key makes available;
// the prompt and the resume are the start's own fields, never its args) and in the start's dir, so that a model an arg
// such as --api-key makes available is listed; an id the list does not hold is a warning, not a refusal (pi itself is
// the authority on what it can run), and so is a list it cannot read, with that key's cached list standing in for one
// that failed. A check start (the effort check, `obor setup mcp --model`'s) lists nothing: a check reads no CLI live
// data that runs project code, and with --approve the list loads the project's extensions.
// A start passes --session-id, not --session: pi opens the current directory's session of that id, or creates one
// under it, so a resume of an id with no file yet (pi writes a session's file once it has a message) or of one made
// under another directory starts instead of exiting or asking to fork it, and a fresh start is the session of the id
// obor named, from its first line. A start with no id (a fresh start of a caller that names none) passes none and pi
// picks its own. A resume's id reaches the extension as ResumeVar; a fresh start has that variable empty (unset). A
// --name the args already carry is the start's (the args win). No file is written.
func start(in request, models func([]string, string) ([]byte, error), store bool, efforts func() agents.EffortList) map[string]any {
	if f := sessionFlag(in.Args); f != "" {
		return map[string]any{"error": fmt.Sprintf("arg %s selects pi's session; obor starts and resumes it (remove it from "+
			"agents.kinds.pi.args or the model's args)", f)}
	}
	rest, raw, argEffort := splitArgs(in.Args)
	var levels []string
	var levelWarn string
	if in.Effort != "" || argEffort != "" || strings.Contains(raw, ":") {
		l := efforts()
		levels, levelWarn = l.List, l.Warning
	}
	model, level, hasLevel := splitLevel(raw, levels)
	effort := in.Effort
	if effort == "" {
		effort = argEffort
	}
	if effort == "" && hasLevel {
		effort = level
	}
	switch {
	case model == "" && effort != "":
		return map[string]any{"error": fmt.Sprintf("effort %s needs a model id (models.<name>.id, provider/id)", effort)}
	case effort != "" && len(levels) > 0 && !slices.Contains(levels, effort):
		return map[string]any{"error": fmt.Sprintf("effort %q is not one of the efforts %s --help lists (%s)", effort, Name,
			strings.Join(levels, ", "))}
	case model != "" && !strings.Contains(model, "/"):
		return map[string]any{"error": fmt.Sprintf("model %s names no provider (models.<name>.id, provider/id)", model)}
	}
	var warns []string
	if levelWarn != "" {
		warns = append(warns, "WARN "+levelWarn)
	}
	if model != "" && !in.Check {
		list, from, warn := modelList(in.Env["HOME"], in.Dir, rest, model, models, store)
		if warn != "" {
			warns = append(warns, warn)
		}
		if len(list) > 0 {
			if why := checkModel(list, model, from); why != "" {
				warns = append(warns, "WARN "+why)
			}
		}
	}
	args := slices.Clone(fixedArgs)
	if in.Kit != "" {
		args = append(args, "-e", Extension(in.Kit))
	}
	for _, a := range rest {
		if !slices.Contains(fixedArgs, a) {
			args = append(args, a)
		}
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort != "" {
		args = append(args, "--thinking", effort)
	}
	if in.Name != "" && !namesSession(rest) {
		args = append(args, "--name", in.Name)
	}
	// The session this start runs as: the one it resumes, else the one obor named for a fresh start.
	session := in.Session
	if in.Resume != "" {
		session = in.Resume
	}
	if session != "" {
		args = append(args, "--session-id", session)
	}
	if in.Prompt != "" {
		args = append(args, "--", in.Prompt)
	}
	reply := map[string]any{"args": args, "env": map[string]string{ResumeVar: in.Resume}}
	if len(warns) > 0 {
		reply["warnings"] = warns
	}
	return reply
}

// splitLevel is a model id without pi's thinking level: `provider/id:level` → `provider/id`, `level`, true when the
// suffix is one of pi's levels; any other suffix is part of the id, as pi's model-resolver reads it (splitThinkingSuffix).
func splitLevel(id string, levels []string) (model, level string, ok bool) {
	if i := strings.LastIndex(id, ":"); i >= 0 && slices.Contains(levels, id[i+1:]) {
		return id[:i], id[i+1:], true
	}
	return id, "", false
}

// sessionArgs are pi's own session-selecting flags (pi --help): the start passes --session-id on a resume and names the
// session with --name, so the args carry none of them; --session-dir is not one.
var sessionArgs = []string{"--continue", "-c", "--resume", "-r", "--session", "--session-id", "--fork", "--no-session"}

// sessionFlag is the session flag arg names, as the word or before its = ("" none): a start refuses it rather than
// letting pi exit on a conflicting --session-id or open the directory's last session on a fresh start.
func sessionFlag(args []string) string {
	for _, a := range args {
		for _, f := range sessionArgs {
			if a == f || strings.HasPrefix(a, f+"=") {
				return f
			}
		}
	}
	return ""
}

// namesSession is whether args already name the session (--name/-n, with a word or =): the args' name is the start's.
func namesSession(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return a == "--name" || a == "-n" || strings.HasPrefix(a, "--name=") || strings.HasPrefix(a, "-n=")
	})
}

// splitArgs is args without their --model/-m and --thinking (with their word, or either spelling with =), and the
// values they named.
func splitArgs(args []string) (rest []string, model, effort string) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case (a == "--model" || a == "-m" || a == "--thinking") && i+1 < len(args):
			if a == "--thinking" {
				effort = args[i+1]
			} else {
				model = args[i+1]
			}
			i++
		case strings.HasPrefix(a, "--model="):
			model = strings.TrimPrefix(a, "--model=")
		case strings.HasPrefix(a, "-m="):
			model = strings.TrimPrefix(a, "-m=")
		case strings.HasPrefix(a, "--thinking="):
			effort = strings.TrimPrefix(a, "--thinking=")
		default:
			rest = append(rest, a)
		}
	}
	return rest, model, effort
}

// turn answers what: last, session, context or reset.
func turn(in request) map[string]any {
	switch in.What {
	case "last":
		t, ok := LastTurn([]byte(in.Tail))
		if !ok {
			return map[string]any{"ok": false}
		}
		reset := ""
		if !t.Reset.IsZero() {
			reset = t.Reset.Format(time.RFC3339)
		}
		return map[string]any{"ok": true, "turn": map[string]any{"id": t.ID, "error": t.Error, "details": t.Details,
			"ended": t.Ended, "reset": reset}}
	case "session":
		s, ok := Session([]byte(in.First))
		if !ok {
			return map[string]any{"ok": false}
		}
		started := ""
		if !s.Started.IsZero() {
			started = s.Started.Format(time.RFC3339)
		}
		return map[string]any{"ok": true, "session": map[string]any{"id": s.ID, "cwd": s.Cwd, "started": started}}
	case "context":
		c, ok := Context([]byte(in.Tail))
		if !ok {
			return map[string]any{"ok": false}
		}
		return map[string]any{"ok": true, "context": map[string]any{"tokens": c.Tokens,
			"at": c.At.UTC().Format(time.RFC3339), "ttl": ""}}
	case "reset":
		at, _ := time.Parse(time.RFC3339, in.At)
		reset, limited := Reset(in.Error, in.Details, at)
		out := map[string]any{"limited": limited, "reset": ""}
		if !reset.IsZero() {
			out["reset"] = reset.Format(time.RFC3339)
		}
		return out
	}
	return map[string]any{"error": fmt.Sprintf("turn: no what %q", in.What)}
}

// DeleteSession unlinks pi session id's file (the session is the file; pi keeps no index): the recorded transcript
// when its base name is <timestamp>_<id>.jsonl and it is a regular file, removed under its own directory as the base
// (a session started with --session-dir or PI_CODING_AGENT_SESSION_DIR records outside the default dir), and any
// file of that id under $HOME/.pi/agent/sessions. A recorded path naming another id, or not a regular file, is not
// unlinked. A file already gone is no failure; when nothing was removed and the recorded transcript lies outside
// every dir searched, said names the default dir it was not found under, never that nothing is left.
func DeleteSession(env map[string]string, id, transcript string) (string, error) {
	if err := agents.CheckSessionID(id); err != nil {
		return "", err
	}
	if env["HOME"] == "" {
		return "", fmt.Errorf("no HOME: pi's sessions dir is unknown")
	}
	dir := filepath.Join(env["HOME"], ".pi", "agent", "sessions")
	recorded := false
	if strings.HasSuffix(filepath.Base(transcript), "_"+id+".jsonl") {
		if info, err := os.Lstat(transcript); err == nil && info.Mode().IsRegular() {
			recorded = true
		}
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*", "*_"+id+".jsonl"))
	said, err := agents.RemovePaths(dir, "session "+id, matches)
	if err != nil {
		return "", err
	}
	var removed []string
	if strings.HasPrefix(said, "removed ") {
		removed = append(removed, strings.TrimPrefix(said, "removed "))
	}
	if recorded {
		said, err := agents.RemovePaths(filepath.Dir(transcript), "session "+id, []string{transcript})
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(said, "removed ") {
			removed = append(removed, strings.TrimPrefix(said, "removed "))
		}
	}
	if len(removed) > 0 {
		return "removed " + strings.Join(removed, ", "), nil
	}
	if transcript != "" && !recorded && !underDir(dir, transcript) {
		return "session " + id + " not found under " + dir, nil
	}
	return "nothing of session " + id + " left", nil
}

// underDir is whether p lies under base, both read through their symlinks as RemovePaths reads them.
func underDir(base, p string) bool {
	if real, err := filepath.EvalSymlinks(base); err == nil {
		base = real
	}
	if real, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
		p = filepath.Join(real, filepath.Base(p))
	}
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(p))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
