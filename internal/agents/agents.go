// Package agents is the bridge layer (docs/module-map.md): what differs per agent CLI obor drives, as data and pure
// functions over strings and bytes, plus the caches the kinds share (ModelCache, EffortsCache). No herdr, no
// sockets, no exec: the adapters (launch, setup, guard, herdr, inbox) do that and ask the kind what differs. Every kind
// is a plugin kind: an executable answering obor's kind protocol (agents/plugin, docs/agents/kind-protocol.md; the
// kit's Claude, Codex, OpenCode, agy and pi, kinds/<name>, answered in process), built by the config that names it: a
// project's kinds are a Kinds value (config.Config.Kinds).
package agents

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Kind is one agent CLI as obor drives it.
type Kind interface {
	Name() string // the kind's name: models.<name>.kind (on herdr, its --kind)

	// A kind's start is Whole's one call: StartOf.

	// NotReady is why a just-started agent cannot take a prompt yet, from its screen ("": nothing of this kind's).
	NotReady(screen string) string
	// Efforts are the effort values Start.Effort takes, from the CLI's own help; nil: this kind takes none. An
	// EffortLister's list, read from its CLI, is checked in their place.
	Efforts() []string
	// Vars are every variable a start's env may set: the kind's part of the registry (Kinds.Vars).
	Vars() []string

	// Stop is the quit recipe; launch runs it (the group proofs and the terminate ladder stay in launch).
	Stop() Stop

	// Headless are the argv forms of this CLI the guard denies (an accident guard: forms agents type).
	Headless() Headless

	// Install is where the MCP server reaches this kind (env: the user's HOME, XDG_CONFIG_HOME); setup checks it. A kind
	// installs nothing user-global.
	Install(kit string, env func(string) string) Install

	// Transcript is the path (a glob) of session sid's transcript (env: HOME and the kind's own config dir variable).
	// It takes no cwd: how a kind names its transcript's directory is the kind's own (Claude resolves symlinks and
	// hashes a long path), and the one true path is the one the session itself reports (the SessionStart hook).
	// "" when the kind keeps none obor can find.
	Transcript(env func(string) string, sid string) string
	// LastTurn is the last turn a part of a session's transcript records, whole lines only (a partial last line is
	// not read); ok false: none in it. The adapter passes the transcript's end, then earlier parts while none is found.
	// A kind whose hooks report a stop reads none (Caps.Status not StatusTranscript).
	LastTurn(tail []byte) (t Turn, ok bool)
	// Context is a session's context size as a part of its transcript records it (the adapter gives the kind the
	// transcript's tail): the kind's own line format, its last main-chain line with a token count. ok false: none in
	// the part, or the line's time does not parse.
	Context(tail []byte) (c Context, ok bool)
	// Dialog is the dialog at the bottom of a screen's rows (ScreenRows), from the kind's own frame text: its type
	// (DialogPermission, DialogQuestion or DialogTrust) and, on a question, its free-text choice's digit and whether it
	// holds typed text (ScreenDialog); ok false: none of the kind's dialogs is there (an input box, a shell, a screen its
	// rule does not know). Callers use DialogOnScreen, which asks only a kind with Caps.DialogCall.
	Dialog(rows []string) (d ScreenDialog, ok bool)
	// NoInput is why a running agent does not take typed input at this moment, from its screen's rows (ScreenRows): a
	// screen the kind knows takes none (a CLI that has not drawn its input box); "" for every other screen, one the rule
	// does not know included. Unlike NotReady it is no failed start: the same agent takes the text later. Callers use
	// the function NoInput, which asks only a kind with Caps.NoInputCall.
	NoInput(rows []string) (why string)
	// Session is the session a transcript's first line names (launch finds a new session's transcript by it);
	// ok false: this kind's transcripts name none there, or the line is not such a record.
	Session(first []byte) (s Session, ok bool)
	// Reset reads an API error a turn ended on (errText as the CLI names it, details its message, seen at at):
	// limited, the error is a usage or rate limit, so the turn can go on once it resets; reset, when the
	// message says it does (zero: it names no time).
	Reset(errText, details string, at time.Time) (reset time.Time, limited bool)

	// Deliver is how text reaches a running session of this kind: Typed (herdr agent.prompt), an inbox post built from
	// the session's inbox record, or Sent: the kind sent it itself (agy's agentapi send-message). ok false: the record
	// names no inbox, or the kind's own send was refused (Refused: the kind's why, when it gives one); keep the line
	// queued. An empty text is the record's check: nothing is sent.
	Deliver(text string, record []byte) (Delivery, bool)
	// InboxRecord is the inbox record of a session from an environment of it (env: its SessionStart hook's, or a
	// command's the agent runs), in the format Deliver reads; nil: env holds no inbox of this kind.
	InboxRecord(env func(string) string) []byte

	Caps() Caps
}

// Start is one start of an agent.
type Start struct {
	Kit      string         // this kit's root ("": no kit to name; no MCP registration on the command line)
	Args     []string       // the type's args as given
	RoleArgs []string       // the custom role's args for this kind (agents.roles.<name>.args.<kind>): its own flags, apart from Args
	Settings map[string]any // the settings to start with (config.Model.Launch); nil: none
	Resume   string         // the session id to resume ("": fresh)
	Prompt   string         // the first prompt of a fresh start, one line ("": none)
	// Name is the session's display name, for a kind that takes one on its command line (claude: --name; pi: --name; a
	// name the args set wins): a launch's start names it "<project> <agent>". A kind whose start takes none (codex,
	// agy) ignores it. "" none.
	Name string
	Read ReadFile // reads a file for a kind's helper (UserSkills, ProjectFile); nil: none is read
	// Effort is the effort to start with (a type reference's `:<effort>`): the kind sets it, replacing the one
	// Args set; "": Args as given.
	Effort string
	// StrictMCP is a lane's agent starting (a worker, the owner's drive agent): a kind that hides the MCP servers
	// its command line does not name starts that way, obor's own and the project's approved .mcp.json servers
	// registered on the start (claude: --strict-mcp-config with --mcp-config MCPConfig and those servers; a kind that
	// hides nothing ignores it).
	StrictMCP bool
	// Check is a start built to check its wiring, not to launch: a check reads no CLI live data that runs project
	// code, and the caller writes none of the files the start names (obor setup mcp --model builds one).
	Check bool
	// NoSubagents is an agent starting with its CLI's subagent tools off (the role's subagents switch off,
	// `agents.roles.<role>.subagents`; unset, off for a worker, the drive agent and the integrator, on for the
	// rest): a kind that has such tools sets the keys that remove them (codex: agents.enabled false), a key the
	// project's config or the type's args set aside; a kind with none ignores it.
	// false: the CLI's own default (a start whose role's switch is on keeps its subagents).
	NoSubagents bool
	// TrimUser is every agent but a lead starting: the kind switches off its default part of the user's own
	// settings (claude: the user's plugins, in its merged settings file; codex: -c features.plugins,
	// features.apps and skills.bundled.enabled false, skills.config with enabled false per skill of the user's skills
	// dir; opencode: OPENCODE_DISABLE_CLAUDE_CODE_SKILLS hides ~/.claude/skills and the project's .claude/skills).
	// Every other user setting applies, and so do the project's own config and obor's wiring. false: the user's own
	// settings are not trimmed (a lead).
	TrimUser bool
	// Root is the project's root (the main checkout), for a kind that reads the project's files beyond its start dir
	// (agy: the main checkout's hooks file); "": none is named.
	Root string
	// Agent is the agent's name, for a kind that writes a state file per agent (claude's settings file); "": none
	// is named.
	Agent string
	// Env is the start's environment (HOME, XDG_CONFIG_HOME, …), for a kind that reads its own config; nil: none.
	Env func(string) string
	// Dirs lists a dir's subdirectories by name (a user's skills dir, for UserSkills): the kind's I/O; nil: none is
	// listed.
	Dirs ListDirs
	// Session is the session id this start runs as, for a kind that takes one on its command line (Claude's
	// --session-id: obor chooses it and records it before the start); "" for one that takes none. A resume
	// names Resume instead.
	Session string
	// WriteState writes a file the start reads (OpenCode's generated config) as name in the project's state
	// dir, replacing the last start's, and returns its path: the adapter's I/O; nil: the start writes none.
	WriteState func(name string, data []byte) (path string, err error)
	// WriteDirs are dirs outside its cwd the agent writes (config.RoleWriteDirs: a reviewer's or deep dive's
	// files go to the main checkout's reviews dir from its role worktree): a kind that sandboxes its writes to the cwd
	// lets it write there too (codex: --add-dir); a kind with no such sandbox ignores them.
	WriteDirs []string
	// Dir is the start dir, the agent's cwd (its lane worktree, or the main checkout or role worktree of a role): a
	// kind reads the project's committed CLI config there with Read, for the keys its policy flags give way to (
	// a project customizes its agents natively); "" or Read nil: no project file is read, the flags as before.
	Dir string
	// ProbeDir is the dir outside every checkout the agent probes in (project.ProbeDir), for a kind whose CLI asks
	// before a write there: its start settings gain the rules for it. "" when the start names none, and a kind with
	// no such prompt ignores it.
	ProbeDir string
}

// JobNoter is a kind whose work jobs carry a note of its own: JobNote is the text after the job's wake (what the
// kind's CLI does, such as obor's extension, not a sandbox, enforcing the role text's denials); "" none.
type JobNoter interface {
	JobNote() string
}

// JobNoteOf is k's job note (JobNoter): "" when the kind gives none.
func JobNoteOf(k Kind) string {
	if n, ok := k.(JobNoter); ok {
		return n.JobNote()
	}
	return ""
}

// ProjectConfig is a kind with a config file a setting belongs in: ProjectConfig is its path (the project's own file,
// or the CLI's saved settings where it keeps no project settings file); "" when it names none.
type ProjectConfig interface {
	ProjectConfig() string
}

// ProjectConfigOf is the config file of k a setting belongs in (ProjectConfig); "" when k names none.
func ProjectConfigOf(k Kind) string {
	if c, ok := k.(ProjectConfig); ok {
		return c.ProjectConfig()
	}
	return ""
}

// MCPProjectFile is a kind whose project MCP server definitions belong in a file of their own: MCPProjectFile is its
// path, when it is not ProjectConfig (Claude's .mcp.json); "" when the kind reads its servers from ProjectConfig.
type MCPProjectFile interface {
	MCPProjectFile() string
}

// MCPProjectFileOf is k's project MCP server file (MCPProjectFile); "" when k's servers belong in its ProjectConfig.
func MCPProjectFileOf(k Kind) string {
	if c, ok := k.(MCPProjectFile); ok {
		return c.MCPProjectFile()
	}
	return ""
}

// HookOff is a kind's args that switch off the hooks obor's guard rides on: a start that carries one runs unguarded.
// Flags switch them off alone; SettingsFlag is an option whose value is an inline JSON settings object, and SettingsKey
// true in that object switches them off (Claude's --settings disableAllHooks). A kind without one names a zero
// HookOff.
type HookOff struct {
	Flags        []string
	SettingsFlag string
	SettingsKey  string
}

// HookOffer is a kind whose manifest names its own hook-off args (HookOff).
type HookOffer interface {
	HookOff() HookOff
}

// HookOffOf is k's hook-off args (HookOffer): the zero HookOff when the kind names none.
func HookOffOf(k Kind) HookOff {
	if h, ok := k.(HookOffer); ok {
		return h.HookOff()
	}
	return HookOff{}
}

// JSONObject is b as a JSON object, its numbers as written; an error: it does not parse, or it is no object.
func JSONObject(b []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("no JSON object")
	}
	if dec.More() {
		return nil, errors.New("text after the JSON object")
	}
	return m, nil
}

// MergePatch is target with patch laid over it as a JSON Merge Patch (RFC 7396), as a new map that shares no object
// with either: where patch holds an object the two merge key by key the same way (a target value that is no object
// counts as an empty one), a null in patch deletes the key, any other value (a list too) replaces the target's.
func MergePatch(target, patch map[string]any) map[string]any {
	out := make(map[string]any, len(target)+len(patch))
	for k, v := range target {
		if m, ok := v.(map[string]any); ok {
			v = MergePatch(m, nil)
		}
		out[k] = v
	}
	for k, v := range patch {
		switch pv := v.(type) {
		case nil:
			delete(out, k)
		case map[string]any:
			tm, _ := out[k].(map[string]any)
			out[k] = MergePatch(tm, pv)
		default:
			out[k] = v
		}
	}
	return out
}

// ReadFile reads a file for a kind (os.ReadFile): the adapter's I/O, handed to a pure function.
type ReadFile func(path string) ([]byte, error)

// ListDirs is the names of dir's subdirectories: the kind's I/O, handed to a pure helper (UserSkills).
type ListDirs func(dir string) ([]string, error)

// UserDir is the user's config dir of a kind's CLI: $<envVar> when the start's environment sets it, else
// $HOME/<dflt>; "": the start has no environment, or it names neither (nothing of the user's is read then).
func UserDir(in Start, envVar, dflt string) string {
	if in.Env == nil {
		return ""
	}
	if d := in.Env(envVar); d != "" {
		return d
	}
	if home := in.Env("HOME"); home != "" {
		return filepath.Join(home, dflt)
	}
	return ""
}

// UserSkills are the skills of a user's config dir (UserDir): the names of the subdirectories of its skills dir
// that hold a SKILL.md (a dir without one is no skill), sorted, without the dot dirs (a CLI's own, such as Codex's
// .system). nil: no config dir (""), no lister or reader, or a skills dir that does not list.
func UserSkills(in Start, userDir string) []string {
	if userDir == "" || in.Dirs == nil || in.Read == nil {
		return nil
	}
	dir := filepath.Join(userDir, "skills")
	names, err := in.Dirs(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, n := range names {
		if strings.HasPrefix(n, ".") {
			continue
		}
		if _, err := in.Read(filepath.Join(dir, n, "SKILL.md")); err == nil {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// ProjectFile is the file rel of the start's dir (in.Dir), read with in.Read. found false: no dir or reader,
// or no such file; err: a file there that could not be read (the kind then starts as if it set nothing).
func ProjectFile(in Start, rel string) (b []byte, found bool, err error) {
	if in.Dir == "" || in.Read == nil {
		return nil, false, nil
	}
	b, err = in.Read(filepath.Join(in.Dir, rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	return b, true, err
}

// ProjectChecker is a kind that reads a project's committed CLI config: Warnings are `obor config validate`'s
// notes on the files in dir, "<file>: <why>" each (a file that does not parse, a key that disables part of obor).
type ProjectChecker interface {
	ProjectWarnings(dir string, read ReadFile) []string
}

// ProjectWarnings are every kind's ProjectChecker warnings on dir's files, kinds in name order; a kind in described
// (a plugin kind obor config validate just described) answers in place of s's, whose manifest may not be cached.
func (s Kinds) ProjectWarnings(dir string, read ReadFile, described map[string]Kind) []string {
	var out []string
	for _, n := range s.Names() {
		k := s.lookup(n)
		if d := described[n]; d != nil {
			k = d
		}
		if c, ok := k.(ProjectChecker); ok {
			out = append(out, c.ProjectWarnings(dir, read)...)
		}
	}
	return out
}

// InstallHost is the machine a kind's CLI is installed on, the adapter's I/O handed to a pure check.
type InstallHost struct {
	GOOS     string                            // runtime.GOOS
	LookPath func(name string) (string, error) // the CLI on the user's PATH
	Resolve  func(path string) (string, error) // symlinks followed (filepath.EvalSymlinks)
	// Quarantine is the file's com.apple.quarantine flags (xattr -p, "0181" → 0x0181); ok false: the flag is not set.
	Quarantine func(path string) (flags uint32, ok bool)
}

// InstallChecker is a kind that checks its CLI's install: Warnings are `obor setup mcp`'s lines, one per problem,
// each naming the file and the fix (obor applies none).
type InstallChecker interface {
	InstallWarnings(h InstallHost) []string
}

// StartChecker is a kind that refuses a start its CLI's install cannot make work: StartRefusal is why ("" the
// start may go ahead), naming the files and the owner's fix. h is the machine's install; the kind runs no process.
type StartChecker interface {
	StartRefusal(h InstallHost) string
}

// StartRefusal is the kind name's refusal of a start on machine h ("" when the start may go ahead, or no such kind).
func (s Kinds) StartRefusal(kind string, h InstallHost) string {
	if c, ok := s.lookup(kind).(StartChecker); ok {
		return c.StartRefusal(h)
	}
	return ""
}

var trustRE = regexp.MustCompile(`(?i)trust (this|the) (folder|directory|repository)|do you trust`)

// TrustDialog: screen, an agent's pane as it shows now, shows a "Trust this folder?" dialog, every kind's (Claude's
// and Codex's word it, Claude's in a git worktree "Trust this repository?"; a kind with none never shows one). The agent runs and holds its first prompt (every kind takes
// it as an argument) until a person answers the dialog in the pane.
func TrustDialog(screen string) bool {
	return trustRE.MatchString(screen)
}

// TrustHint is the one guidance for agent (of kind; "": Default) held by a trust dialog (TrustDialog) in pane: select
// the dialog's trust option there. It names a key only where the kind's default option is trust; Claude's default is
// "No, exit" (the live probes answer it with down, Enter), so Enter alone quits Claude, and the hint warns of it. No
// other kind's default is established, so no hint names a key.
func TrustHint(kind, agent, pane string) string {
	how := "select its trust option there"
	if kind == "" || kind == Default {
		how = `select its trust option ("Yes, I trust this folder") there, not the default "No, exit", which quits Claude`
	}
	return agent + " waits at a 'Trust this folder?' dialog in pane " + pane + ": " + how + " (once per repo)"
}

// Stop is a kind's quit recipe.
type Stop struct {
	Quit        string   // typed with Enter ("/exit", "/quit")
	SecondEnter bool     // the slash-command popup takes the first Enter; a second one, a poll later, runs the quit
	ClearInput  []string // the keys that clear the input line (what a person typed, an owner prompt with Clear): before the quit, and when it did not exit
	Interrupt   []string // the keys that interrupt a working agent, each sent on its own (empty: one Escape)
	AfterEscape []string // the keys after a forced Escape, before the quit (the interrupted prompt is put back)
	Program     string   // the leader's program when it is not Name() ("": Name())
	Dialog      *Dialog  // the dialog the quit opens while the agent has background tasks; nil: none
}

// Dialog is a quit's dialog: without force it is closed (Escape) and the stop refused; force picks Option.
type Dialog struct {
	Option string         // the option force picks; on the screen while the dialog is open
	Key    *regexp.Regexp // Option's key on the screen: its first submatch (no match: the dialog shows no key for it)
}

// Headless are the argv forms of a CLI that run it headless.
type Headless struct {
	Programs    []string // the executables the forms are denied for (nil: Name()): the command word's base name
	Subcommands []string // denied as the first positional word
	Anywhere    []string // also denied as any later positional word before `--`
	ValueOpts   []string // global options that take the next word as their value (so it is no subcommand)
	ShortOpts   []string // short options of more than one letter (pi's -np, -ne), read whole before a word is tried as a cluster
	PrintFlag   bool     // -p / --print, also inside a short-flag cluster, before `--`
	Flags       []string // long flags that run it headless (`--prompt`, a print alias), either spelling, before `--`
	// Always: the program runs headless from a tool whatever its arguments (pi picks print mode whenever stdin or
	// stdout is no TTY), so the guard denies it unless its first argument is one of Except. False: the forms above are
	// the whole of it.
	Always bool
	Except []string // Always: the first-argument forms that run no agent (`--help`, `--version`, `list`)
	// RequiredFlag is a long flag every run must carry before `--` (opencode's `--standalone`: without it the
	// command starts the CLI's background service, which resumes dead workers): the guard denies a run without it,
	// unless its first argument is one of Except (the forms that start nothing, `--help`/`--version`). RequiredWhy
	// is the rest of that denial, naming why the flag is required.
	RequiredFlag string
	RequiredWhy  string
}

// ClaimReleaser is a kind whose CLI keeps a resumable claim on a session in its own database (opencode's
// background service resumes every root session a turn claimed and no terminal event released). One rule for
// both releases: a claim is cleared only for a session id this project recorded for the kind — after obor has
// confirmed the agent's process is gone, ReleaseClaims clears each id recorded for that agent (the session
// stays: a later obor start may resume it), and at serve's start ReleaseOrphanClaims clears the ids recorded
// (for the kind) whose agent has no live pane (keep names the live panes' agents' session ids), counting in
// left the claimed sessions no recorded id named, left alone. Both fail soft: a missing database, a missing
// column or a busy database comes back as the one warning, never an error, and nothing is released past it. env
// is the environment the kind's database path is read from (HOME and the kind's own data dir variable).
type ClaimReleaser interface {
	ReleaseClaims(env func(string) string, ids []string) (released []string, warning string)
	ReleaseOrphanClaims(env func(string) string, recorded, keep []string) (released []string, left int, warning string)
}

// SessionDeleter is a kind that deletes one of its CLI's saved sessions: obor calls it once it is done with a session
// (the agent's process is confirmed gone and nothing of obor resumes it; internal/app's sessiondelete.go), never for
// the lead's. ref names the session as obor recorded it; env is the environment the kind's own store is read from
// (HOME and its config dir variable), applied over the process's own for a CLI it runs. A session already gone is a
// delete that succeeded (nil): a delete runs again after a crash. said is what it removed, one line ("": nothing to
// say); an error is the kind's failure, said by obor and never the stop's, merge's or drop's. HasSessionDelete is
// whether the kind answers the call at all (a plugin kind's manifest says session_delete).
type SessionDeleter interface {
	HasSessionDelete() bool
	DeleteSession(env func(string) string, ref SessionRef) (said string, err error)
}

// SessionDeleterOf is k's session delete (ok false: k answers none).
func SessionDeleterOf(k Kind) (SessionDeleter, bool) {
	d, ok := k.(SessionDeleter)
	if !ok || !d.HasSessionDelete() {
		return nil, false
	}
	return d, true
}

// SessionRef is a session a kind deletes: its id, the transcript the session reported ("" none recorded; the kind
// finds its own files by id) and its scratch folder ("" none recorded, or a folder a session not being deleted still
// names: a kind deletes only the files it owns and ignores a path it does not use).
type SessionRef struct {
	ID         string `json:"id"`
	Transcript string `json:"transcript,omitempty"`
	Scratch    string `json:"scratch,omitempty"`
}

// ProjectMCPFile is the project file where a kind registers MCP servers beside the project's own (Install's Where
// Project, git-committed, under the project's root): agy's workspace MCP config, obor's server among its mcpServers.
// A lane-bound role calls only the servers it declares.
const ProjectMCPFile = ".agents/mcp_config.json"

// Install is how obor's MCP server, and a plugin kind's hooks, reach a kind.
type Install struct {
	MCP MCPRegistration
	// Hooks is obor's hooks entry in a file of the project (Where Project, its Path, Key and Entry; Lane unused), which
	// obor setup agents writes as it writes MCP's; Where "": the kind's hooks need no project file.
	Hooks MCPRegistration
}

// Where obor's MCP server reaches a CLI.
const (
	Manifest = "manifest" // the kit's plugin manifest (Path)
	PerStart = "start"    // launch args on every start: nothing to install
	Project  = "project"  // a file of the project, committed (Path: under the project's root): obor setup agents writes it
)

// MCPRegistration is how obor's MCP server reaches a CLI.
type MCPRegistration struct {
	Where    string         // Manifest, PerStart or Project
	Path     string         // the manifest, or the project's file ("" for PerStart)
	Key      []string       // Manifest, Project: the obor entry's place in the file's JSON, outermost first
	Entry    map[string]any // Manifest, Project: the obor entry
	Unpinned map[string]any // Manifest: the entry as written before the pin: registered, with a warning
	// Lane is how a start with the type's args gets the server (obor setup mcp --lane): static true when the Where
	// registration serves it (setup checks that file), else registered per start or not, how saying which.
	Lane func(args []string, read ReadFile) (how string, registered, static bool)
}

// Session is a session as its transcript's first line names it: its id, the cwd it started in and when.
type Session struct {
	ID, Cwd string
	Started time.Time
}

// Turn is one turn of a session as its transcript records it: its id, whether the event read is its end (Ended;
// false: its start, the turn still running) and, when it ended on an error (a usage limit), the error as the
// CLI names it and its message (Error "": it did not, or has not ended yet), and when the limit it hit resets as the
// transcript records it (zero: unknown).
type Turn struct {
	ID, Error, Details string
	Ended              bool
	Reset              time.Time
}

// Context is a session's context size as its transcript's tail records it: the tokens of its last main-chain line
// with a count, that line's time, and the cache TTL the line names ("1h", "5m", a Codex event's "30m"; "" none says).
type Context struct {
	Tokens int
	At     time.Time
	TTL    string
}

// Delivery is how one text reaches a running session.
type Delivery struct {
	Typed  bool     // the terminal's prompt with the text as it is
	Socket string   // inbox: the unix socket to dial
	Lines  []string // inbox: the JSON lines to write, in order
	// Sent: the kind delivered the text itself, no socket (its CLI's own send); for an empty text (the record's check)
	// nothing is sent: the record names the kind's own send
	Sent bool
	// Refused is why the kind's own send, or its deliver call, failed (ok false): nothing was delivered
	Refused string
}

// HookTransport is how a kind runs obor's hooks.
type HookTransport int

const (
	HooksNone   HookTransport = iota // no hooks
	HooksNative                      // the CLI's own hooks (the plugin's hooks/hooks.json)
	HooksPlugin                      // obor's plugin for the CLI: it leaves a marker obor status checks
	HooksStart                       // the start's own args: the guard, the waits on the owner and a lead's lines, no turn
)

// AfterInterrupt is what a kind leaves in its input line after an interrupt (Caps.AfterInterrupt): empty, the
// interrupted prompt restored, or unknown (not probed).
type AfterInterrupt string

const (
	AfterInterruptEmpty    AfterInterrupt = "empty"
	AfterInterruptRestores AfterInterrupt = "restores"
	AfterInterruptUnknown  AfterInterrupt = "unknown"
)

// AfterInterrupts are the values of Caps.AfterInterrupt, as a manifest writes them.
var AfterInterrupts = []AfterInterrupt{AfterInterruptEmpty, AfterInterruptRestores, AfterInterruptUnknown}

// WhileWorking is what a kind does with a prompt typed while its agent works (Caps.WhileWorking): it steers, it
// queues the prompt until the turn ends, or unknown (not probed).
type WhileWorking string

const (
	WhileWorkingSteers  WhileWorking = "steers"
	WhileWorkingQueued  WhileWorking = "queued"
	WhileWorkingUnknown WhileWorking = "unknown"
)

// WhileWorkings are the values of Caps.WhileWorking, as a manifest writes them.
var WhileWorkings = []WhileWorking{WhileWorkingSteers, WhileWorkingQueued, WhileWorkingUnknown}

// Caps are a kind's capabilities.
type Caps struct {
	Hooks HookTransport
	// AfterInterrupt is what the kind leaves in its input line when a turn is interrupted: empty (nothing), restores
	// (the interrupted prompt comes back; an owner prompt then replaces it only with clear) or unknown (not probed).
	AfterInterrupt AfterInterrupt
	// WhileWorking is what the kind does with a prompt typed while its agent works: steers (the agent takes it in
	// the running turn), queues it until the turn ends, or unknown (not probed).
	WhileWorking WhileWorking
	// Dialog is what the kind's dialogs take per dialog type: the owner's answer types text only where its type's
	// Text says so.
	Dialog Dialogs
	Inbox  bool // Deliver posts over the session's inbox socket, or the kind sends the text itself (Delivery.Sent)
	// HookAnswers: its hook transport acts on the hooks' answers (user-prompt-submit's context, stop's block), so a
	// lead with no live inbox takes its lines through them (LeadLines)
	HookAnswers bool
	// TypedPrompts: its user-prompt-submit hook tells a prompt the person typed from obor's own (tagged `[obor] ` or
	// `[obor `) and the CLI's machine turns, so the lead's hook reports the owner's typed prompt to serve, which ends
	// an owner-wait
	TypedPrompts bool
	Resume       bool // Start honours Resume
	Skills       bool // a first prompt may be a plugin's slash command (/obor:lead)
	Transcript   bool // Transcript finds the session file
	// Status is where the agent's status and turns come from: StatusTranscript, LastTurn reads the session's
	// turns from its transcript (Codex); StatusTerminal, herdr's agent detection; StatusHooks, its hooks.
	Status   Status
	Sessions bool // Session reads the session a transcript begins with: launch reports a fresh start's
	// DialogCall: Dialog reads the type of the dialog on a screen (DialogOnScreen asks no other kind)
	DialogCall bool
	// NoInputCall: NoInput tells the screens on which the agent takes no typed input (the function NoInput asks no
	// other kind)
	NoInputCall bool
	// NamedSession: a fresh start names its session id (Start.Session: obor's choice, recorded before the start) and
	// its transcript is the path the session itself reports: obor is the only source of its session ids, so herdr's
	// agent_session is never adopted for a resume.
	NamedSession  bool
	ProjectPlugin bool // loads obor's plugin from the project's .claude/settings.json (a worktree needs the file too)
	ModelArg      bool // its own default model may not work: a model should name its id
	// VersionVar is the session's environment variable holding the CLI's version, for the plugin marker ("": none)
	VersionVar string
	// App is the name its agents give themselves in a terminal's status report (hc's OSC 7501 status.app); "": the
	// kind's name.
	App string
}

// How lines reach a lead (design "Lines to the lead"; LeadLines): posted to its session's inbox, handed by its hooks'
// answers, or only shown by `obor status`.
const (
	LinesInbox  = "inbox"
	LinesHooks  = "hooks"
	LinesStatus = "status"
)

// LeadLines is how lines reach a lead of a kind with caps c, the one rule serve's delivery, the lead's hooks and obor
// whoami read: inbox when the kind has one and live says the lead's inbox record is live (project.InboxLive: a socket
// that is there, or a record the kind sends with that no send refused: posted); else hooks when its hook transport acts
// on the hooks' answers (a kind with no inbox, or one whose session recorded none, whose socket is gone or whose send
// was refused: the hook path takes them); else status (they wait).
func LeadLines(c Caps, live bool) string {
	switch {
	case c.Inbox && live:
		return LinesInbox
	case c.HookAnswers:
		return LinesHooks
	}
	return LinesStatus
}

// Status is a kind's source of its agents' status (idle, working, done) and turns (Caps.Status).
type Status string

const (
	StatusTerminal   Status = "terminal"   // the terminal's agent detection (herdr's own; OSC 7501 on hc and rex)
	StatusHooks      Status = "hooks"      // the kind's hooks report a turn's start and stop
	StatusTranscript Status = "transcript" // LastTurn reads the turns from the session's transcript
)

// Statuses are the Status values, in the manifest's order (a plugin kind's `status`).
var Statuses = []Status{StatusTerminal, StatusHooks, StatusTranscript}

// TurnsRead: k's turns are read from its transcript (Caps.Status StatusTranscript).
func TurnsRead(k Kind) bool { return k.Caps().Status == StatusTranscript }

// Default is the kind of an agent with no type that herdr reports no kind for.
const Default = "claude"

// Pin is the variable every kit-owned `obor mcp` start sets, as hooks do: bin/obor then runs this kit, not the main
// checkout of the obor checkout the agent happens to sit in.
const Pin = "OBOR_NO_SELF_HOST"

// EnvVars are the variables `obor mcp` reads from the agent's session (internal/mcp); a CLI that starts MCP servers
// with a stripped environment forwards them.
var EnvVars = []string{RoleVar, LaneVar, PaneVar, "OBOR_STATE_HOME"}

// RoleVar, LaneVar and PaneVar are an agent's identity in its env (the role's env value, its lane, its terminal pane:
// project.PaneOf resolves it); RetiredVars are variables an older obor exported that no start sets any more
// (OBOR_AGENT, a name is derived, project.Self): every start unsets them.
const (
	RoleVar = "OBOR_ROLE"
	LaneVar = "OBOR_LANE"
	PaneVar = "OBOR_PANE"
)

var RetiredVars = []string{"OBOR_AGENT"}

// Vars is the registry of every variable a start of any of s's agents sets: the identity vars, the retired ones and
// each kind's own (Kind.Vars), sorted. A start unsets every one it does not set, so no value of an earlier start in the
// pane's shell survives into it, whatever the kinds.
func (s Kinds) Vars() []string {
	out := append([]string{RoleVar, LaneVar, PaneVar}, RetiredVars...)
	for _, n := range s.Names() {
		if k := s.lookup(n); k != nil {
			out = append(out, k.Vars()...)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

// EnvVar is one variable a start sets.
type EnvVar struct{ Name, Value string }

// StartVars is the one builder of a start's env: set, the role's env value ("": none), the lane ("": none), the
// pane the agent starts in ("": not known yet, a pane being made) and the kind's StartEnv vars, in that order (a
// kind's sorted); unset, every registry var (Vars) the start does not set and keep does not name, and every var of the
// pane the kind's env names empty outside the registry (that start's own clear: OpenCode's OPENCODE_CONFIG_CONTENT on a
// lane's start), sorted. keep is a var the caller leaves as the pane has it (an unknown agent's OBOR_ROLE: obor cannot
// tell it).
func (s Kinds) StartVars(role, lane, pane string, kind map[string]string, keep ...string) (set []EnvVar, unset []string) {
	if role != "" {
		set = append(set, EnvVar{RoleVar, role})
	}
	if lane != "" {
		set = append(set, EnvVar{LaneVar, lane})
	}
	if pane != "" {
		set = append(set, EnvVar{PaneVar, pane})
	}
	keys := make([]string, 0, len(kind))
	for k := range kind {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var clear []string
	registry := s.Vars()
	for _, k := range keys {
		switch v := kind[k]; {
		case k == RoleVar || k == LaneVar || k == PaneVar: // obor's own: no kind sets them
		case v != "":
			set = append(set, EnvVar{k, v})
		case !slices.Contains(keep, k) && !slices.Contains(registry, k): // a var of the pane this start clears alone
			clear = append(clear, k)
		}
	}
	for _, v := range registry {
		if !slices.Contains(keep, v) && !slices.ContainsFunc(set, func(e EnvVar) bool { return e.Name == v }) {
			unset = append(unset, v)
		}
	}
	unset = append(unset, clear...)
	sort.Strings(unset)
	return set, unset
}

// Kinds are the kinds one project runs: the plugin kinds its config names, the kit's among them
// (config.Config.Kinds). The zero Kinds holds none. A Kinds is never changed: a config load builds a new one, so two
// projects' configs in one process each keep their own.
type Kinds struct {
	plugins map[string]Kind
}

// WithPlugins is the kinds ks, by name (a later kind of a name replaces an earlier one).
func WithPlugins(ks []Kind) Kinds {
	s := Kinds{plugins: map[string]Kind{}}
	for _, k := range ks {
		s.plugins[k.Name()] = k
	}
	return s
}

// Lookup is the kind of name; ok false: no such kind.
func (s Kinds) Lookup(name string) (Kind, bool) {
	k, ok := s.plugins[name]
	return k, ok
}

// lookup is Lookup's kind alone (nil: none).
func (s Kinds) lookup(name string) Kind {
	k, _ := s.Lookup(name)
	return k
}

// Names are s's kinds, sorted.
func (s Kinds) Names() []string {
	out := make([]string, 0, len(s.plugins))
	for n := range s.plugins {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// PluginLoader builds the kinds a project's config names as executables (agents.kinds.<name>.plugin); the plugin
// package (internal/agents/plugin) sets Plugins from its init, so the config (which cannot import it) builds them.
type PluginLoader interface {
	// Kind is the kind name answering obor's kind protocol as command, its manifest the one obor setup agents cached in
	// stateDir: no process runs (hooks and the guard load the config).
	Kind(name, command, stateDir string) Kind
	// Check runs command's describe: why it cannot be the kind name (not executable, no answer, a bad manifest), else
	// the kind with the manifest it answered, which it caches nowhere (obor config validate checks efforts against it).
	Check(name, command string) (Kind, error)
}

// Plugins is the binary's PluginLoader; nil: this binary runs no plugin kinds.
var Plugins PluginLoader

// Uncached is a plugin kind that may have no manifest at hand: Uncached is why (nil: it has one). Without one
// its Headless is empty, so the guard denies its program outright rather than let a headless run through.
type Uncached interface {
	Uncached() error
}

// Current is a kind whose description can change between two starts (a plugin kind's command): AsNow is the kind as
// its command describes it now, described again when the command changed, and fixed from then on: every answer and
// call of the kind it returns is of that one description. An error: the command cannot be described.
type Current interface {
	AsNow() (Kind, error)
}

// AsNow is k for one start, built at the launch boundary: a Current kind as its command describes it now, any other
// kind itself. What the start reads of the kind (its caps) and the start call are of one description.
func AsNow(k Kind) (Kind, error) {
	if c, ok := k.(Current); ok {
		return c.AsNow()
	}
	return k, nil
}

// Fallible is a kind whose install can fail (a plugin kind runs a process): Install with its error, for the project
// at root ("": none; a registration in the project's files then names its path relative to a project's root). Its
// Install gives the failure's zero form (no registration, Lane saying why).
type Fallible interface {
	InstallErr(kit, root string, env func(string) string) (Install, error)
}

// Launch is one start as its kind built it: the argv after the binary and the start's own env (variable → value; ""
// unsets it), from one complete Start (StartOf).
type Launch struct {
	Args []string
	Env  map[string]string
}

// Whole is a kind's start, one call (a plugin kind runs its command once per start): the argv, the env and the files
// it writes come from one reply to the complete Start, applied together.
type Whole interface {
	StartWhole(in Start) (Launch, error)
}

// StartOf is k's start of in, a complete Start built once at the launch boundary: its one call (Whole). An error: the
// kind refused the start or its call failed, or k has no start.
func StartOf(k Kind, in Start) (Launch, error) {
	w, ok := k.(Whole)
	if !ok {
		return Launch{}, fmt.Errorf("kind %s has no start", k.Name())
	}
	return w.StartWhole(in)
}

// InstallOf is k.Install(kit, env), or a Fallible kind's InstallErr for the project at root.
func InstallOf(k Kind, kit, root string, env func(string) string) (Install, error) {
	if f, ok := k.(Fallible); ok {
		return f.InstallErr(kit, root, env)
	}
	return k.Install(kit, env), nil
}

// ByProgram is the kind whose Headless.Programs (default: its Name()) holds program, an executable's base name; ok
// false: no kind runs as program.
func (s Kinds) ByProgram(program string) (Kind, bool) {
	for _, n := range s.Names() {
		if k := s.lookup(n); k != nil && slices.Contains(Programs(k), program) {
			return k, true
		}
	}
	return nil, false
}

// ByApp is the kind of kinds whose agents report app as their name in an OSC 7501 status (Caps.App, else the kind's
// name); "" when no kind does.
func ByApp(kinds Kinds, app string) string {
	if app == "" {
		return ""
	}
	for _, n := range kinds.Names() {
		if k, ok := kinds.Lookup(n); ok {
			if a := k.Caps().App; a == app || a == "" && n == app {
				return n
			}
		}
	}
	return ""
}

// Skills: the kind named name takes a plugin's slash command as its first prompt (its Caps.Skills); an unknown kind
// does not.
func (s Kinds) Skills(name string) bool {
	k, ok := s.Lookup(name)
	return ok && k.Caps().Skills
}

// Resumes: the kind named name resumes a session (its Caps.Resume); an unknown kind
// does not either.
func (s Kinds) Resumes(name string) bool {
	k, ok := s.Lookup(name)
	return ok && k.Caps().Resume
}

// NamedSession: the kind named name starts a session obor names itself (its Caps.NamedSession); an unknown
// kind's sessions are not obor's.
func (s Kinds) NamedSession(name string) bool {
	k, ok := s.Lookup(name)
	return ok && k.Caps().NamedSession
}

// CheckEffort is why the kind named kind cannot start model (its id, "" none) with args and effort ("" takes any
// kind): an unknown kind, or a value outside the list its CLI states (EffortLister), else outside its Efforts (a kind
// with none takes no effort). obor spec set, dispatch, config validate and a launch refuse it; hooks never check one.
func (s Kinds) CheckEffort(kind, model string, args []string, effort string) error {
	if effort == "" {
		return nil
	}
	k, ok := s.Lookup(kind)
	if !ok {
		return fmt.Errorf("kind %s has no bridge, so no effort", kind)
	}
	return checkEffort(k, model, args, effort)
}

// EffortList is what a kind's CLI states of the efforts a start takes (EffortLister): List (empty: the CLI states
// none here, so any effort passes), Source where obor read it ("claude 2.1.335 --help"), Warning a note on how it was
// read: the last cached list in place of one obor could not read, or no list read at all (EffortsCache).
type EffortList struct {
	List    []string
	Source  string
	Warning string
}

// EffortLister is a kind that reads the efforts a start takes from its CLI (a plugin kind whose manifest says
// efforts_call): EffortList is the list for a start of model (its id) with args; ok false: the kind reads none, its
// Efforts stand.
type EffortLister interface {
	EffortList(model string, args []string) (l EffortList, ok bool)
}

// Log receives the WARN line of an effort check made against a cached list or none (EffortList.Warning).
var Log io.Writer = os.Stderr

// effortWarnings are the (kind, warning) pairs this process has logged: a warning reads once per pair.
var effortWarnings sync.Map

// warnOnce reports whether the (kind, warning) pair has not been logged in this process yet.
func warnOnce(kind, warning string) bool {
	_, seen := effortWarnings.LoadOrStore(kind+"\x00"+warning, struct{}{})
	return !seen
}

// EffortsOf are the efforts a start of model with args of k takes: the list its CLI states (EffortLister), else its
// Efforts. anyEffort: the kind's CLI states no list for that start, or none could be read, so any value passes
// (checkListed); an empty list without it: the kind takes no effort.
func EffortsOf(k Kind, model string, args []string) (list []string, anyEffort bool) {
	if l, ok := k.(EffortLister); ok {
		if read, ok := l.EffortList(model, args); ok {
			return read.List, len(read.List) == 0
		}
	}
	return k.Efforts(), false
}

// ArgsChecker is a kind whose effort also depends on the type's args (OpenCode: --model; a plugin kind asks its
// start).
type ArgsChecker interface {
	CheckEffort(args []string, effort string) error
}

// CheckEffortArgs is CheckEffort and, for a kind that checks its args too (ArgsChecker), why args cannot carry effort.
func (s Kinds) CheckEffortArgs(kind, model string, args []string, effort string) error {
	if err := s.CheckEffort(kind, model, args, effort); err != nil || effort == "" {
		return err
	}
	if c, ok := s.lookup(kind).(ArgsChecker); ok {
		return c.CheckEffort(args, effort)
	}
	return nil
}

// CheckEffortOf is CheckEffortArgs for a kind at hand (obor config validate's plugin kind as its describe just
// answered), not a Kinds' kind of its name.
func CheckEffortOf(k Kind, model string, args []string, effort string) error {
	if effort == "" {
		return nil
	}
	if err := checkEffort(k, model, args, effort); err != nil {
		return err
	}
	if c, ok := k.(ArgsChecker); ok {
		return c.CheckEffort(args, effort)
	}
	return nil
}

// LaneRefusal is why a lane's start (a worker's or the drive agent's: Start.StrictMCP) of the kind named kind would
// refuse args, "" when it takes them or there is no such kind: its start built to check its wiring (Start.Check). A plugin kind in described (one obor config validate just described) answers in place
// of s's, whose manifest may not be cached. obor config validate reports a model whose args its kind refuses there.
func (s Kinds) LaneRefusal(kind string, args []string, described map[string]Kind) string {
	k := s.lookup(kind)
	if d := described[kind]; d != nil {
		k = d
	}
	// a check start (Start.Check): no file it names is written, WriteState giving no path, and no live CLI check that
	// runs project code (a check reads no such data).
	if w, ok := k.(Whole); ok {
		noWrite := func(string, []byte) (string, error) { return "", nil }
		if _, err := w.StartWhole(Start{Args: args, StrictMCP: true, Check: true, WriteState: noWrite}); err != nil {
			return err.Error()
		}
	}
	return ""
}

// ModelEditor is a kind that names its model in the args (config.Model): WithModel is args with model in place
// of the model they name (appended when they name none; "" drops it), every other arg as it is.
type ModelEditor interface {
	WithModel(args []string, model string) []string
}

// ModelArgs is args of kind with model as their model (ModelEditor); an error for a kind whose model is no arg.
func (s Kinds) ModelArgs(kind string, args []string, model string) ([]string, error) {
	e, ok := s.lookup(kind).(ModelEditor)
	if !ok {
		return nil, fmt.Errorf("kind %s names no model in its args", kind)
	}
	return e.WithModel(args, model), nil
}

// SetFlag is args with the value of the flag any of names spells (`<name> <value>` or `<name>=<value>`) set to value:
// the first one keeps its place and spelling, a later one is dropped; none: names[0] value appended. Value "" drops
// every one. Every other arg stays as it is (a bridge's WithModel).
func SetFlag(args, names []string, value string) []string {
	out := make([]string, 0, len(args)+2)
	set := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		spaced, joined := false, ""
		for _, n := range names {
			if a == n && i+1 < len(args) {
				spaced = true
			} else if strings.HasPrefix(a, n+"=") {
				joined = n
			}
		}
		switch {
		case spaced:
			if !set && value != "" {
				out = append(out, a, value)
				set = true
			}
			i++
		case joined != "":
			if !set && value != "" {
				out = append(out, joined+"="+value)
				set = true
			}
		default:
			out = append(out, a)
		}
	}
	if !set && value != "" {
		out = append(out, names[0], value)
	}
	return out
}

// checkEffort is CheckEffort for a kind at hand.
func checkEffort(k Kind, model string, args []string, effort string) error {
	kind := k.Name()
	if l, ok := k.(EffortLister); ok {
		if list, ok := l.EffortList(model, args); ok {
			return checkListed(kind, list, effort)
		}
	}
	switch {
	case len(k.Efforts()) == 0:
		return fmt.Errorf("kind %s takes no effort (%q)", kind, effort)
	case !slices.Contains(k.Efforts(), effort):
		return fmt.Errorf("effort %q is not one of %s's (%s)", effort, kind, strings.Join(k.Efforts(), ", "))
	}
	return nil
}

// checkListed is why effort is outside l, the list kind's CLI states: refused naming the list and its source; no list
// (the CLI states none, or none could be read) passes it. A warning (a cached list, or none read) goes to Log, once
// per (kind, warning) per process.
func checkListed(kind string, l EffortList, effort string) error {
	if l.Warning != "" && warnOnce(kind, l.Warning) {
		switch {
		case len(l.List) == 0:
			fmt.Fprintf(Log, "obor: WARN kind %s: %s: effort %s goes to it unchecked\n", kind, l.Warning, effort)
		default:
			fmt.Fprintf(Log, "obor: WARN kind %s: %s\n", kind, l.Warning)
		}
	}
	if len(l.List) > 0 && !slices.Contains(l.List, effort) {
		return fmt.Errorf("effort %q is not one of the efforts %s lists (%s)", effort, cmp.Or(l.Source, kind),
			strings.Join(l.List, ", "))
	}
	return nil
}

// Programs are k's executables: Headless.Programs, else its Name().
func Programs(k Kind) []string {
	if p := k.Headless().Programs; len(p) > 0 {
		return p
	}
	return []string{k.Name()}
}

// resetEpoch is a limit message's reset as Unix seconds after a '|' (Claude Code's "… usage limit reached|<epoch>").
var resetEpoch = regexp.MustCompile(`\|(\d{10})\b`)

// resetClock is a limit message's reset as a clock time: "resets 6pm", "resets at 6:30 PM", "try again at 6:30 PM".
var resetClock = regexp.MustCompile(`(?i)\b(?:resets|try again)(?: at)? (\d{1,2})(?::(\d{2}))? ?([ap])\.?m\b`)

// resetDate is a limit message's reset as a date and a clock time: "try again at Dec 10th, 2026 9:00 AM" (Codex),
// the day with or without its ordinal, the year optional.
var resetDate = regexp.MustCompile(`(?i)\b(?:resets|try again)(?: at)? ([a-z]{3,9})\.? (\d{1,2})(?:st|nd|rd|th)?,?(?: (\d{4}),?)? (\d{1,2})(?::(\d{2}))? ?([ap])\.?m\b`)

// ResetIn is the reset time a limit message names, in at's location (the clock of the machine the agent runs on): an
// epoch after a '|'; else a date and a clock time (no year: its next occurrence after at); else a clock time's next
// occurrence after at. Zero: it names none.
func ResetIn(text string, at time.Time) time.Time {
	if m := resetEpoch.FindStringSubmatch(text); m != nil {
		sec, _ := strconv.ParseInt(m[1], 10, 64) // ten digits: cannot fail
		return time.Unix(sec, 0)
	}
	if m := resetDate.FindStringSubmatch(text); m != nil {
		if t := resetOn(m[1], m[2], m[3], m[4], m[5], m[6], at); !t.IsZero() {
			return t
		}
	}
	m := resetClock.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}
	}
	h, ok := clock(m[1], m[2], m[3])
	if !ok {
		return time.Time{}
	}
	t := time.Date(at.Year(), at.Month(), at.Day(), h, minutes(m[2]), 0, 0, at.Location())
	if t.Before(at) {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// resetOn is a dated reset: month (its name or the name's first three letters), day, year ("": the date's next
// occurrence after at) and the clock (hour, minutes, a or p) in at's location; zero for a date or a clock that is none.
func resetOn(month, day, year, hour, mins, ampm string, at time.Time) time.Time {
	mon, err := time.Parse("Jan", strings.ToUpper(month[:1])+strings.ToLower(month[1:3]))
	h, ok := clock(hour, mins, ampm)
	d, _ := strconv.Atoi(day) // digits: cannot fail
	if err != nil || !ok || d < 1 || d > 31 {
		return time.Time{}
	}
	y := at.Year()
	if year != "" {
		y, _ = strconv.Atoi(year) // four digits: cannot fail
	}
	t := time.Date(y, mon.Month(), d, h, minutes(mins), 0, 0, at.Location())
	if t.Day() != d { // no such day in that month
		return time.Time{}
	}
	if year == "" && t.Before(at) {
		t = t.AddDate(1, 0, 0)
	}
	return t
}

// clock is a 12-hour clock's hour (1-12, ampm "a" or "p") as 0-23; ok false for an hour or minutes out of range.
func clock(hour, mins, ampm string) (int, bool) {
	h, _ := strconv.Atoi(hour) // digits: cannot fail
	if h < 1 || h > 12 || minutes(mins) > 59 {
		return 0, false
	}
	h %= 12
	if strings.EqualFold(ampm, "p") {
		h += 12
	}
	return h, true
}

// minutes is a clock's minutes ("": 0).
func minutes(s string) int {
	m, _ := strconv.Atoi(s) // digits or "": cannot fail
	return m
}
