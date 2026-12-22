// Package kind is the Codex CLI as obor's kind protocol answers it (docs/agents/kind-protocol.md), linked into obor as
// obor-kind-codex (kinds/codex): `resume <sid>` first, obor's fixed flags, obor's MCP server and its hooks
// (hook.go; the guard's tool table guard.go) as -c options on every start (~/.codex/config.toml is never edited), the user's MCP servers off on a lane's start, the args'
// sandbox and approval flags dropped where the project's file sets them (start.go), /quit, `codex exec` denied, rollout
// transcripts (turn.go), prompts typed, the install's quarantine check (install-check), the efforts each model states
// (efforts.go). Handle is one request; obor answers it in process (plugin.Local), as a test binary does (testkit).
package kind

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/agents"
)

// Version is the protocol version this kind speaks.
const Version = 1

// Name is the kind's name (models.<name>.kind, kinds.<name>).
const Name = "codex"

// ConfigFile is the project's committed config, relative to the start dir.
const ConfigFile = ".codex/config.toml"

// TranscriptGlob is the manifest's transcript glob: $CODEX_HOME (its default ~/.codex, env_defaults)
// /sessions/YYYY/MM/DD/rollout-<time>-<sid>.jsonl.
const TranscriptGlob = "${CODEX_HOME}/sessions/*/*/*/rollout-*-{sid}.jsonl"

// installFiles are the binaries of a Codex package, side by side: Codex spawns the code-mode host for every tool
// call (0.167) and the exec server for commands. obor reads their quarantine flags for install-check.
var installFiles = []string{"codex", "codex-code-mode-host", "codex-exec-server"}

// updatePattern is the screen of a Codex that updated itself and exited instead of starting.
const updatePattern = `(?i)updat(ed|ing) (codex|to )|restart codex|new version (of codex )?(is )?(available|installed)`

// EnvVarsTOML is the TOML array of the variables Codex forwards to obor's server (it starts MCP servers with a
// stripped environment).
func EnvVarsTOML() string {
	b, _ := json.Marshal(agents.EnvVars) // a JSON string array is a TOML one
	return string(b)
}

// request is one call's request: the fields of every call (docs/agents/kind-protocol.md "The calls").
type request struct {
	Version     int               `json:"version"`
	Env         map[string]string `json:"env"`
	Kit         string            `json:"kit"`
	Args        []string          `json:"args"`
	RoleArgs    []string          `json:"role_args"` // a custom role's own flags (agents.roles.<name>.args.codex)
	Resume      string            `json:"resume"`
	Prompt      string            `json:"prompt"`
	Model       string            `json:"model"`
	Effort      string            `json:"effort"`
	TrimUser    bool              `json:"trim_user"`
	StrictMCP   bool              `json:"strict_mcp"`
	NoSubagents bool              `json:"no_subagents"`
	WriteDirs   []string          `json:"write_dirs"`
	Dir         string            `json:"dir"`
	What        string            `json:"what"`
	Tail        string            `json:"tail"`
	First       string            `json:"first"`
	Rows        []string          `json:"rows"`
	Error       string            `json:"error"`
	Details     string            `json:"details"`
	At          string            `json:"at"`
	Files       []quarantined     `json:"files"`
	ID          string            `json:"id"`
}

// Handle is call's reply to req, as JSON; an error for a request that does not parse or names another version, or a
// call this kind does not answer. A start the kind refuses is a reply with error, not an error.
func Handle(call string, req []byte) ([]byte, error) { return handle(call, req, catalog) }

// HandleModels is Handle with run as `codex debug models` in place of the CLI (a test's fixture): bundled true is
// the retry with --bundled. It runs no codex.
func HandleModels(run func(bundled bool) ([]byte, error)) func(call string, req []byte) ([]byte, error) {
	return func(call string, req []byte) ([]byte, error) {
		return handle(call, req, func() (Catalog, string, error) { return readCatalog(run) })
	}
}

// handle is Handle with cat as the model catalog.
func handle(call string, req []byte, cat func() (Catalog, string, error)) ([]byte, error) {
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
	case "install":
		reply = map[string]any{"mcp": map[string]any{"where": "start"}}
	case "install-check":
		reply = installCheck(in.Files)
	case "turn":
		reply = turn(in)
	case "dialog":
		d, ok := Dialog(in.Rows)
		reply = map[string]any{"ok": ok, "dialog": d.Type, "free": d.Free, "typed": d.Typed}
	case "efforts":
		reply = efforts(in, cat)
	case "project-warnings":
		reply = map[string]any{"warnings": projectWarnings(in.Dir)}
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

// describe is the manifest. Caps: hooks as the start's own args (hook.go), which act on the hooks' answers (hook_answers:
// a lead's lines at its prompt and its turn's end; no typed_prompts: its prompt hook does not tell the owner's), a resume
// by the rollout's session id, sessions read from a rollout's first line; status from the transcript (turn reads a turn's start and end from the rollout). Stop: /quit, Ctrl+U clears the input. Headless:
// `codex exec` (alias e, owner 2026-10-27); exec also as a later word, as codex's optional prompt precedes its
// subcommand (`codex "hello" exec hi`); the alias is too short to count there (ValueOpts: codex --help).
// Not ready: Codex updated itself and exited. Typed: every line is typed into the pane, no inbox. MCP: obor's server
// as launch args on every start, nothing installed. Model: -m <id>. Efforts: per model, from `codex debug models`
// (efforts). Install files: the package's binaries install-check reads. Dialog: a digit answers its permission and
// question dialogs, and text with Enter its question's "Other" once the question is opened (shift+left); its trust
// dialog takes neither (docs/research/console-probes-dialogs.md); dialog_call: the type of the dialog on a screen's
// rows (Dialog).
func describe() map[string]any {
	return map[string]any{
		"name":   Name,
		"status": "transcript",
		"caps": map[string]any{"hooks": "start", "hook_answers": true, "after_interrupt": "empty", "while_working": "steers",
			"resume": true, "sessions": true,
			"dialog": map[string]any{"permission": map[string]any{"digits": true},
				"question": map[string]any{"digits": true, "text": true}}},
		"dialog_call":  true,
		"efforts_call": true,
		"role_args":    true,
		"env":          []string{"HOME", "CODEX_HOME"},
		"env_defaults": map[string]string{"CODEX_HOME": "${HOME}/.codex"},
		"stop":         map[string]any{"quit": "/quit", "clear_input": []string{"ctrl+u"}},
		"headless": map[string]any{"subcommands": []string{"exec", "e"}, "anywhere": []string{"exec"},
			"value_opts": []string{"-c", "--config", "--enable", "--disable", "--remote", "--remote-auth-token-env", "-i",
				"--image", "-m", "--model", "--local-provider", "-p", "--profile", "-s", "--sandbox", "-C", "--cd",
				"--add-dir", "-a", "--ask-for-approval"}},
		"transcript":     TranscriptGlob,
		"session_delete": true,
		"not_ready":      map[string]any{"pattern": updatePattern, "why": "updated itself and exited"},
		"typed":          true,
		"mcp_lane": map[string]any{"registered": true, "how": "launch args -c mcp_servers.obor.command=" +
			filepath.Join("{kit}", "bin", "obor") + ", env_vars=" + EnvVarsTOML() + ", env " + agents.Pin + "=1"},
		"project_warnings": true,
		"project_config":   ConfigFile,
		"model_flags":      []string{"-m", "--model"},
		"install_files":    installFiles,
	}
}

// turn: the rollout's last turn (LastTurn), the session its first line names (Session), its context size (Context)
// and whether an error a turn ended on is the usage limit (Reset). Times go as RFC 3339 with their fraction.
func turn(in request) map[string]any {
	format := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.RFC3339Nano)
	}
	switch in.What {
	case "last":
		t, ok := LastTurn([]byte(in.Tail))
		if !ok {
			return map[string]any{"ok": false}
		}
		return map[string]any{"ok": true, "turn": map[string]any{"id": t.ID, "error": t.Error, "details": t.Details,
			"ended": t.Ended, "reset": format(t.Reset)}}
	case "session":
		s, ok := Session([]byte(in.First))
		if !ok {
			return map[string]any{"ok": false}
		}
		return map[string]any{"ok": true, "session": map[string]any{"id": s.ID, "cwd": s.Cwd, "started": format(s.Started)}}
	case "context":
		c, ok := Context([]byte(in.Tail))
		if !ok {
			return map[string]any{"ok": false}
		}
		return map[string]any{"ok": true, "context": map[string]any{"tokens": c.Tokens, "at": format(c.At), "ttl": c.TTL}}
	case "reset":
		at, _ := time.Parse(time.RFC3339, in.At)
		r, limited := Reset(in.Error, in.Details, at)
		return map[string]any{"limited": limited, "reset": format(r)}
	}
	return map[string]any{"error": fmt.Sprintf("turn: no what %q", in.What)}
}

// quarantined is one file of install_files that carries com.apple.quarantine, as obor read it: its path and flags.
type quarantined struct {
	Path  string `json:"path"`
	Flags uint32 `json:"flags"`
}

// userApproved is quarantine's user-approved bit (docs/research/codex-quarantine.md §3: "0181" → "01c1" once
// Gatekeeper's dialog was answered Open): such a file will not prompt again.
const userApproved = 0x0040

// installCheck is the install's warning and a start's refusal for the quarantined files obor read beside the resolved
// codex: those without the user-approved bit, and the package's version dir to clear (a package's bin/ sits in its
// version dir, Homebrew's Caskroom/codex/<version>). A quarantined codex-code-mode-host hangs at exec (macOS never
// approves it for a child process), so every tool call of a 0.167 session fails "timed out negotiating with the
// code-mode host" while the TUI itself starts fine; the Gatekeeper dialog would sit unanswered in an unattended pane.
// The lines name the files and the owner's fix (obor applies none).
func installCheck(files []quarantined) map[string]any {
	var paths []string
	for _, f := range files {
		if f.Flags&userApproved == 0 {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 {
		return map[string]any{"warnings": nil, "refusal": ""}
	}
	version := filepath.Dir(paths[0])
	if filepath.Base(version) == "bin" {
		version = filepath.Dir(version)
	}
	list := strings.Join(paths, ", ")
	return map[string]any{
		"warnings": []string{fmt.Sprintf("%s carry com.apple.quarantine: macOS may never start them, and every tool call "+
			"then times out negotiating with the code-mode host; fix: xattr -dr com.apple.quarantine %s", list, version)},
		"refusal": fmt.Sprintf("codex is quarantined: %s carry com.apple.quarantine and macOS may never start them, so "+
			"every tool call of the session would time out negotiating with the code-mode host; a Codex start is refused "+
			"until the owner clears the flag: xattr -dr com.apple.quarantine %s (obor applies no fix)", list, version),
	}
}

// projectWarnings: a config file in dir that does not parse, the line naming the file and the parse error (obor's
// start flags then apply as if it were absent).
func projectWarnings(dir string) []string {
	if _, _, err := projectKeys(dir); err != nil {
		return []string{err.Error() + ": obor's start flags apply as if it were absent"}
	}
	return nil
}

// entries is the names in dir: a user's skills dir for agents.UserSkills, which keeps those holding a SKILL.md (a file
// holds none).
func entries(dir string) ([]string, error) {
	es, err := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out, err
}

// DeleteArgv is the command that deletes Codex session id: `codex delete <uuid> --force` (no prompt; it removes the
// rollout, the thread's history rows, its session index entries and its state row; history.jsonl's prompt lines stay).
func DeleteArgv(id string) []string { return []string{Name, "delete", id, "--force"} }

// DeleteSession deletes Codex session id (DeleteArgv) with env's HOME and CODEX_HOME, a process group under
// agents.DeleteLimit; a session Codex does not have is deleted already.
func DeleteSession(env map[string]string, id string) (string, error) {
	if err := agents.CheckSessionID(id); err != nil {
		return "", err
	}
	return agents.DeleteByCLI(env, DeleteArgv(id)...)
}
