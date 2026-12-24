// Command stubmcp is the conformance suite's stand-in for `obor` (deep dive §6): the live tier builds it into a
// scratch kit as bin/obor-stub, behind a bin/obor shell wrapper, so a driver's real start argv (claude, codex, opencode)
// starts it where it would start obor. It writes what it saw and, as an MCP server, answers enough to come up:
//
//	obor-stub mcp [label…]   record {pid, ppid, cwd, argv, env}; then a stdio MCP server: initialize, tools/list, tools/call (pong), ping
//	obor-stub hook <name>    record the same plus the hook's stdin; exit 0, no output
//	obor-stub agent [args…]  record the same, then stand in for a Claude session in a pane (agent)
//
// Records go to <the binary's dir>/../out/<mode>-<name>-<pid>.json: a Codex MCP server gets a stripped environment, so
// the output path cannot come from a variable.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "stubmcp:", err)
		os.Exit(1)
	}
	out := filepath.Join(filepath.Dir(exe), "..", "out")
	if len(os.Args) > 1 && os.Args[1] == "kind" { // a Codex start's hooks: no opinion
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "hook" {
		stdin, _ := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err := write(out, newRecord("hook", os.Args[2], string(stdin))); err != nil {
			fmt.Fprintln(os.Stderr, "stubmcp:", err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "agent" {
		if err := agent(out, os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "stubmcp:", err)
			os.Exit(1)
		}
		return
	}
	if err := write(out, newRecord("mcp", strings.Join(os.Args[min(2, len(os.Args)):], "-"), "")); err != nil {
		fmt.Fprintln(os.Stderr, "stubmcp:", err)
	}
	if err := serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "stubmcp:", err)
		os.Exit(1)
	}
}

// turn is how long the stand-in agent's turn takes.
const turn = time.Second

// agent stands in for an interactive Claude session: it records its start (its argv holds the first prompt), then makes
// a turn of it and of each line typed at it, recorded as agentline-<n>. A turn is Claude's OSC 7501 status, working then
// idle, and no model call. It ends with its input, or at Claude's /exit.
func agent(out string, in io.Reader, tty io.Writer) error {
	if err := write(out, newRecord("agent", "", "")); err != nil {
		return err
	}
	status := func(state string) { fmt.Fprintf(tty, "\033]7501;state=%s:app=claude-code\007", state) }
	work := func() {
		status("working")
		time.Sleep(turn)
		status("idle")
	}
	work()
	sc := bufio.NewScanner(in)
	for n := 1; sc.Scan(); n++ {
		switch strings.TrimSpace(sc.Text()) {
		case "":
			continue
		case "/exit":
			return nil
		}
		if err := write(out, newRecord("agentline", fmt.Sprint(n), sc.Text())); err != nil {
			return err
		}
		work()
	}
	return sc.Err()
}

// Record is what one run of the stub saw. The live tier reads it back (tests/conformance).
type Record struct {
	Mode  string            `json:"mode"` // mcp, hook, agent or agentline
	Name  string            `json:"name"` // the hook's name; an MCP server's labels (the args after mcp, joined by -)
	PID   int               `json:"pid"`
	PPID  int               `json:"ppid"`
	Cwd   string            `json:"cwd"`
	Argv  []string          `json:"argv"`
	Env   map[string]string `json:"env"`
	Stdin string            `json:"stdin,omitempty"` // a hook's stdin; an agentline's line
}

func newRecord(mode, name, stdin string) Record {
	cwd, _ := os.Getwd()
	env := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	return Record{Mode: mode, Name: name, PID: os.Getpid(), PPID: os.Getppid(), Cwd: cwd, Argv: os.Args, Env: env, Stdin: stdin}
}

// write puts r in dir as <mode>-<name>-<pid>.json, through a temporary file so a reader never sees half of it.
func write(dir string, r Record) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	name := r.Mode
	if r.Name != "" {
		name += "-" + safe(r.Name)
	}
	path := filepath.Join(dir, fmt.Sprintf("%s-%d.json", name, r.PID))
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// safe is s with every byte but letters, digits, - and _ as _: a file name part.
func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, s)
}

// serve answers newline-delimited JSON-RPC from in on out until in ends.
func serve(in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<16), 16<<20)
	for sc.Scan() {
		if b := reply(sc.Bytes()); b != nil {
			if _, err := out.Write(append(b, '\n')); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// reply is the answer to one JSON-RPC line; nil for a notification (no id) or a line that is not JSON-RPC.
func reply(line []byte) []byte {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			ProtocolVersion string `json:"protocolVersion"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &req) != nil || len(req.ID) == 0 || string(req.ID) == "null" {
		return nil
	}
	resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch req.Method {
	case "initialize":
		version := req.Params.ProtocolVersion
		if version == "" {
			version = "2025-06-18"
		}
		resp["result"] = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "obor-conformance-stub", "version": "1"},
		}
	case "tools/list":
		resp["result"] = map[string]any{"tools": []any{map[string]any{
			"name":        "ping",
			"description": "conformance stub: answers pong",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		}}}
	case "tools/call":
		resp["result"] = map[string]any{"content": []any{map[string]any{"type": "text", "text": "pong"}}}
	case "ping":
		resp["result"] = map[string]any{}
	default:
		resp["error"] = map[string]any{"code": -32601, "message": "method not found: " + req.Method}
	}
	b, _ := json.Marshal(resp)
	return b
}
