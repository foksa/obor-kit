// Package kind is Claude Code as obor's kind protocol answers it (docs/agents/kind-protocol.md), linked into obor as
// obor-kind-claude (kinds/claude): its start argv (--settings, obor's --mcp-config on a strict start, --resume) and the
// settings file of a start that trims the user's settings (start.go), its quit, its headless flag, its plugin manifest,
// its transcripts and its session inbox. Handle is one request; obor answers it in process (plugin.Local), as a test
// binary does (testkit).
package kind

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/agents"
)

// Version is the protocol version this kind speaks.
const Version = 1

// Name is the kind's name (models.<name>.kind, kinds.<name>).
const Name = "claude"

// TranscriptGlob is the manifest's transcript glob: $CLAUDE_CONFIG_DIR (its default ~/.claude, env_defaults)
// /projects/<dir>/<sid>.jsonl with any project dir (*): Claude derives the dir from its start cwd as it sees fit
// (resolved symlinks, a hash past 200 characters), so only the session id names the file and the path recorded by the
// session itself is the true one.
const TranscriptGlob = "${CLAUDE_CONFIG_DIR}/projects/*/{sid}.jsonl"

// request is one call's request: the fields of every call (docs/agents/kind-protocol.md "The calls").
type request struct {
	Version     int               `json:"version"`
	Env         map[string]string `json:"env"`
	Kit         string            `json:"kit"`
	Args        []string          `json:"args"`
	Settings    map[string]any    `json:"settings"`
	Resume      string            `json:"resume"`
	Prompt      string            `json:"prompt"`
	Name        string            `json:"name"`
	Effort      string            `json:"effort"`
	StrictMCP   bool              `json:"strict_mcp"`
	TrimUser    bool              `json:"trim_user"`
	NoSubagents bool              `json:"no_subagents"`
	Check       bool              `json:"check"`
	Session     string            `json:"session"`
	Agent       string            `json:"agent"`
	Dir         string            `json:"dir"`
	What        string            `json:"what"`
	Tail        string            `json:"tail"`
	Rows        []string          `json:"rows"`
	Error       string            `json:"error"`
	Details     string            `json:"details"`
	At          string            `json:"at"`
	Text        string            `json:"text"`
	Record      string            `json:"record"`
	ID          string            `json:"id"`
	Transcript  string            `json:"transcript"`
	Scratch     string            `json:"scratch"`
}

// Handle is call's reply to req, as JSON; an error for a request that does not parse or names another version, or a
// call this kind does not answer. A start the kind refuses is a reply with error, not an error. The request's numbers
// are read as written (a setting's value goes into the settings file as it came).
func Handle(call string, req []byte) ([]byte, error) { return handle(call, req, cliEfforts) }

// HandleEfforts is Handle with efforts as the kind's read of the effort values `claude --help` lists: an in-process
// kind with a fixed list runs no claude (internal/testkit's).
func HandleEfforts(efforts func() agents.EffortList) func(call string, req []byte) ([]byte, error) {
	return func(call string, req []byte) ([]byte, error) { return handle(call, req, efforts) }
}

// handle is Handle with efforts as the efforts call's read.
func handle(call string, req []byte, efforts func() agents.EffortList) ([]byte, error) {
	var in request
	dec := json.NewDecoder(bytes.NewReader(req))
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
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
		l := efforts()
		reply = map[string]any{"efforts": l.List, "source": l.Source, "warning": l.Warning}
	case "install":
		reply = install(in.Kit)
	case "mcp-lane":
		how, registered, static := lane(in.Kit, in.Args)
		reply = map[string]any{"how": how, "registered": registered, "static": static}
	case "turn":
		reply = turn(in)
	case "dialog":
		d, ok := Dialog(in.Rows)
		reply = map[string]any{"ok": ok, "dialog": d.Type, "free": d.Free, "typed": d.Typed}
	case "deliver":
		reply = deliver(in.Text, in.Record)
	case "project-warnings":
		reply = map[string]any{"warnings": projectWarnings(in.Dir)}
	case "delete-session":
		said, err := DeleteSession(in.Env, in.ID, in.Transcript, in.Scratch)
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

// describe is the manifest. Caps: the plugin's native hooks, which act on their answers and tell a person's typed
// prompt; a fresh start names its session (--session-id), resumes, a plugin's slash command as the first prompt, obor's
// plugin from the project's .claude/settings.json; status from the terminal (herdr's agent detection). Stop: /exit.
// Escape puts Claude's interrupted prompt back into the input box, and /exit typed after it would be sent as part of
// that text (live 2026-10-13): Ctrl+C clears the whole input (it only arms "press again to exit"). With background
// tasks running, /exit opens a dialog ("Exit and stop tasks / Move to background / Stay"), its options numbered.
// second_enter: with many slash commands the menu over "/exit" can take the Enter (owner 2026-11-02); a second Enter
// after the first poll submits it (never into the dialog). Headless: claude has no headless subcommand; its headless
// form is -p / --print. Inbox: the session's messaging socket and token, as Claude Code sets them in its hooks'
// environment (inbox_socket: a record that names its socket). MCP: the kit's plugin manifest, or on a strict start
// obor's --mcp-config (mcp-lane reads the start's args). Dialog: a digit answers its permission and question dialogs,
// and text with Enter its question's "Type something else" once that choice's digit selected it (keyed); its trust dialog
// is unnumbered (docs/research/console-probes-dialogs.md); dialog_call: the type of the dialog on a screen's rows
// (Dialog). session_delete: a session's own files removed by id (DeleteSession).
func describe() map[string]any {
	return map[string]any{
		"name":   Name,
		"status": "terminal",
		"caps": map[string]any{"hooks": "native", "after_interrupt": "restores", "while_working": "steers", "inbox": true, "hook_answers": true,
			"typed_prompts": true, "resume": true, "skills": true, "named_session": true, "project_plugin": true,
			"app": "claude-code",
			"dialog": map[string]any{"permission": map[string]any{"digits": true},
				"question": map[string]any{"digits": true, "text": true, "keyed": true}}},
		"efforts_call": true,
		"env":          []string{"HOME", "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_TMPDIR", "TMPDIR"},
		"env_defaults": map[string]string{"CLAUDE_CONFIG_DIR": "${HOME}/.claude"},
		"stop": map[string]any{"quit": "/exit", "second_enter": true, "clear_input": []string{"ctrl+u"},
			"after_escape": []string{"ctrl+c"},
			"dialog":       map[string]any{"option": "Exit and stop tasks", "key": `([1-9])[.)] *Exit and stop tasks`}},
		"headless":         map[string]any{"print_flag": true},
		"transcript":       TranscriptGlob,
		"inbox_socket":     map[string]any{"socket": "CLAUDE_CODE_MESSAGING_SOCKET", "token": "CLAUDE_CODE_MESSAGING_TOKEN"},
		"mcp_lane":         map[string]any{"call": true},
		"project_warnings": true,
		"dialog_call":      true,
		"session_delete":   true,
		"project_config":   SettingsFile,
		"mcp_project_file": MCPFile,
		// --bare skips the plugin's hooks, and an inline --settings with disableAllHooks turns them off: both drop
		// obor's guard, so validate refuses them in any args.
		"hook_off": map[string]any{"flags": []string{"--bare"}, "settings_flag": "--settings", "settings_key": "disableAllHooks"},
	}
}

// install: the kit's plugin manifest registers the server (mcpServers.obor: `bash ${CLAUDE_PLUGIN_ROOT}/bin/obor mcp`,
// so the shipped manifest never names the kit's path), which every obor Claude pane loads with the plugin; a start with
// --strict-mcp-config hides it, so obor names its own on that start (a lane's agent always is such a start: mcp-lane).
func install(kit string) map[string]any {
	shim := []string{"${CLAUDE_PLUGIN_ROOT}/bin/obor", "mcp"}
	return map[string]any{"mcp": map[string]any{"where": agents.Manifest,
		"path": filepath.Join(kit, ".claude-plugin", "plugin.json"), "key": []string{"mcpServers", "obor"},
		"entry":    map[string]any{"command": "bash", "args": shim, "env": map[string]string{agents.Pin: "1"}},
		"unpinned": map[string]any{"command": "bash", "args": shim}}}
}

// turn: the transcript tail's context size (Context) and whether an error a turn ended on is the usage limit (Reset).
// No turn and no session are read from a transcript (status terminal: the StopFailure hook reports a stop, the
// SessionStart hook the session id and its transcript_path). Times go as RFC 3339 with their fraction.
func turn(in request) map[string]any {
	format := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format(time.RFC3339Nano)
	}
	switch in.What {
	case "last", "session":
		return map[string]any{"ok": false}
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

// Context is a transcript tail's context size: the last main-chain assistant line with usage (its input, cache read and
// cache creation tokens), that line's time and the cache TTL the line wrote ("1h", "5m"; "" when none does). A
// sidechain line is no main chain.
func Context(tail []byte) (agents.Context, bool) {
	ts, found := "", false
	var c agents.Context
	for _, line := range strings.Split(string(tail), "\n") {
		var l transcriptLine
		if json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		u := l.Message.Usage
		if l.Type != "assistant" || u == nil || l.IsSidechain {
			continue
		}
		c.Tokens = u.Input + u.CacheRead + u.CacheCreation
		switch {
		case u.Creation.OneHour > 0:
			c.TTL = "1h"
		case u.Creation.FiveMin > 0:
			c.TTL = "5m"
		}
		ts, found = l.Timestamp, true
	}
	at, err := time.Parse(time.RFC3339, ts)
	if !found || err != nil || c.Tokens < 0 {
		return agents.Context{}, false
	}
	c.At = at
	return c, true
}

// transcriptLine is what Context reads of a transcript line: an assistant message's usage.
type transcriptLine struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	Timestamp   string `json:"timestamp"`
	Message     struct {
		Usage *struct {
			Input         int `json:"input_tokens"`
			CacheRead     int `json:"cache_read_input_tokens"`
			CacheCreation int `json:"cache_creation_input_tokens"`
			Creation      struct {
				OneHour int `json:"ephemeral_1h_input_tokens"`
				FiveMin int `json:"ephemeral_5m_input_tokens"`
			} `json:"cache_creation"`
		} `json:"usage"`
	} `json:"message"`
}

// Reset: StopFailure's error rate_limit is a limit (billing_error, overloaded, … are not); its error_details name
// the reset when they carry an epoch ("…|<epoch>") or a clock time ("resets 6pm"; agents.ResetIn).
func Reset(errText, details string, at time.Time) (time.Time, bool) {
	if errText != "rate_limit" {
		return time.Time{}, false
	}
	return agents.ResetIn(details, at), true
}

// deliver posts to the session's inbox, as the SessionStart hook recorded it ({"socket", "token"}): the two lines of
// the binary's own sender, {"type":"auth","token":…} (when the record has a token) then
// {"type":"user","message":{"role":"user","content":<text>}}. Written against Claude Code 2.1.312 (cross-session
// messaging needs ≥ 2.1.224; code.claude.com/docs/en/cross-session-messaging.md: an idle receiving session starts a
// new turn with the message). ok false: the record names no socket.
func deliver(text, record string) map[string]any {
	var in struct {
		Socket string `json:"socket"`
		Token  string `json:"token"`
	}
	if json.Unmarshal([]byte(record), &in) != nil || in.Socket == "" {
		return map[string]any{"ok": false}
	}
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	var lines []string
	if in.Token != "" {
		b, _ := json.Marshal(struct {
			Type  string `json:"type"`
			Token string `json:"token"`
		}{"auth", in.Token})
		lines = append(lines, string(b))
	}
	b, _ := json.Marshal(struct {
		Type    string  `json:"type"`
		Message message `json:"message"`
	}{"user", message{"user", text}})
	lines = append(lines, string(b))
	return map[string]any{"ok": true, "delivery": map[string]any{"socket": in.Socket, "lines": lines}}
}

// DeleteSession removes session id's own files under Claude's config dir (env's CLAUDE_CONFIG_DIR, else
// $HOME/.claude): its transcript <projects>/<dir>/<id>.jsonl (the recorded transcript's dir, else any project dir
// holding it), that dir's <id>/ (its tool results) and file-history/<id>/. Then it removes the session's scratch
// folder when scratch is a Claude scratchpad path (<temp base>/s/<digits>/scratchpad) owned by this user, with
// removeScratch. Claude has no verb for one session (its
// purge works per project, and on a worktree drops the main checkout's ~/.claude.json entry), so obor deletes the set
// purge lists for the session; history.jsonl's prompt lines and ~/.claude.json stay. A file already gone is no
// failure; nothing outside the config dir's projects and file-history is touched, and outside the scratch base
// nothing is touched.
func DeleteSession(env map[string]string, id, transcript, scratch string) (string, error) {
	if err := agents.CheckSessionID(id); err != nil {
		return "", err
	}
	conf := env["CLAUDE_CONFIG_DIR"]
	if conf == "" {
		if env["HOME"] == "" {
			return "", fmt.Errorf("no CLAUDE_CONFIG_DIR and no HOME: Claude's config dir is unknown")
		}
		conf = filepath.Join(env["HOME"], ".claude")
	}
	projects := filepath.Join(conf, "projects")
	var dirs []string
	if transcript != "" && filepath.Base(transcript) == id+".jsonl" {
		dirs = append(dirs, filepath.Dir(transcript))
	}
	matches, _ := filepath.Glob(filepath.Join(projects, "*", id+".jsonl"))
	for _, m := range matches {
		dirs = append(dirs, filepath.Dir(m))
	}
	var paths []string
	for _, d := range dirs {
		paths = append(paths, filepath.Join(d, id+".jsonl"), filepath.Join(d, id))
	}
	said, err := agents.RemovePaths(projects, "session "+id, paths)
	if err != nil {
		return "", err
	}
	hist, err := agents.RemovePaths(filepath.Join(conf, "file-history"), "its file history",
		[]string{filepath.Join(conf, "file-history", id)})
	if err != nil {
		return "", err
	}
	sc, err := removeScratch(env, scratch)
	if err != nil {
		return "", err
	}
	return said + "; " + hist + "; " + sc, nil
}
