// Package plugin is a plugin kind: an agents.Kind whose CLI-specific part is an executable, any language,
// answering obor's kind protocol (docs/agents/kind-protocol.md): one JSON request on stdin, one JSON reply on stdout,
// per run. A project names it as agents.kinds.<name>.plugin; obor serve (at its start and when the command changes,
// Ensure), obor init and obor setup agents run its describe and cache the reply (the manifest) in the state dir. What
// the manifest answers (caps, stop, headless forms, the transcript glob, the inbox record) is read from that cache,
// never by running the command: hooks and the guard load the config, and hook time stays the binary's own; without a
// cache the guard denies the kind's program outright. The calls that run it (start, not-ready, install, turn, deliver,
// chrome, dialog) first describe it again when the command changed (its mtime, or another path) since the cache was
// written. A command this binary links (Local: the kit's own kinds, by their binary's name) is answered in process:
// no process runs and nothing is cached, so it leaves no file under the state dir's kinds/.
package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"obor/internal/agents"
	"obor/internal/project"
)

func init() { agents.Plugins = loader{} }

// Version is the protocol's version: every request carries it, every reply must name it.
const Version = 1

// Manifest is describe's reply: what obor reads without running the command.
type Manifest struct {
	Version int      `json:"version"`
	Name    string   `json:"name"`   // the kind's name: the config's kinds.<name>
	Status  string   `json:"status"` // terminal | hooks | transcript (agents.Caps.Status)
	Caps    Caps     `json:"caps"`
	Efforts []string `json:"efforts,omitempty"`
	// EffortsCall: the kind answers efforts, the list its CLI states for a start (agents.EffortLister), in place of
	// Efforts.
	EffortsCall bool `json:"efforts_call,omitempty"`
	// RoleArgs: the kind's start reads the role's args as their own field (start's role_args) instead of obor
	// appending them to args. Absent: obor appends them, as a kind that knows no other field takes them.
	RoleArgs bool     `json:"role_args,omitempty"`
	Vars     []string `json:"vars,omitempty"` // every variable start's env may set (agents.Kind.Vars)
	Env      []string `json:"env,omitempty"`  // the variables obor snapshots into every request (HOME, the CLI's own)
	Stop     Stop     `json:"stop"`
	Headless Headless `json:"headless"`
	// EnvDefaults are the values a variable of Env takes in Transcript when the environment has it empty (${VAR} of
	// Env in them: Codex's CODEX_HOME, ${HOME}/.codex).
	EnvDefaults map[string]string `json:"env_defaults,omitempty"`
	// Transcript is the glob of a session's transcript: {sid} the session id, ${VAR} a variable Env names; "": none.
	Transcript string `json:"transcript,omitempty"`
	// InboxRecord are the variables whose values (a JSON object, name → value) are a session's inbox record, the record
	// deliver gets back; none, or one of them empty: no record.
	InboxRecord []string `json:"inbox_record,omitempty"`
	// InboxSocket are the variables of a session's inbox record that names its socket itself: {"socket": <socket's
	// value>, "token": <token's value, left out when empty>}, as the SessionStart hook writes it and deliver gets it back;
	// the socket's variable empty: no record. nil: none (a kind with inbox_record names neither).
	InboxSocket *InboxSocket `json:"inbox_socket,omitempty"`
	NotReady    *NotReady    `json:"not_ready,omitempty"` // nil: a start is ready once the agent runs
	Typed       bool         `json:"typed,omitempty"`     // every line is typed into the pane: no deliver call
	MCPLane     MCPLane      `json:"mcp_lane"`
	// ProjectWarnings: the kind answers project-warnings (obor config validate's notes on the project's CLI files).
	ProjectWarnings bool `json:"project_warnings,omitempty"`
	// Messages: the kind answers turn's what: messages, the chat rows of a transcript part (agents.Caps.Messages).
	Messages bool `json:"messages,omitempty"`
	// Chrome: the kind answers chrome, its TUI's input area on a screen's rows (agents.Caps.Chrome).
	Chrome bool `json:"chrome,omitempty"`
	// DialogCall: the kind answers dialog, the type of the dialog on a screen's rows (agents.Caps.DialogCall).
	DialogCall bool `json:"dialog_call,omitempty"`
	// QuestionCall: the kind answers question, a question dialog on a screen's rows read whole
	// (agents.Caps.QuestionCall).
	QuestionCall bool `json:"question_call,omitempty"`
	// ProjectConfig is the CLI's config file a setting for its agents belongs in (agents.ProjectConfig), relative to a
	// project's root; "": none.
	ProjectConfig string `json:"project_config,omitempty"`
	// MCPProjectFile is the file of the project its MCP server definitions belong in when it is not ProjectConfig
	// (agents.MCPProjectFile), relative to a project's root; "": ProjectConfig.
	MCPProjectFile string `json:"mcp_project_file,omitempty"`
	// JobNote is the text every work job an agent of this kind gets adds after the job's wake: the kind's own words on
	// what its CLI does (obor's extension, not a sandbox, enforces the role text's denials); "": none.
	JobNote string `json:"job_note,omitempty"`
	// ModelFlags are the spellings of the flag a model id goes on the args with, the first one appended when the args
	// name none (agents.ModelEditor; none: --model).
	ModelFlags []string `json:"model_flags,omitempty"`
	// HookOff names the args that switch off the hooks obor's guard rides on (agents.HookOff): a start with one runs
	// unguarded; nil: none.
	HookOff *HookOff `json:"hook_off,omitempty"`
	// InstallFiles are the files of the CLI's package beside its program on PATH (symlinks followed) whose
	// com.apple.quarantine obor reads on macOS: the quarantined ones go to install-check (agents.InstallChecker,
	// agents.StartChecker); none: no check.
	InstallFiles []string `json:"install_files,omitempty"`
}

// Caps are agents.Caps as the manifest spells them; Status and Transcript come from the manifest's status and
// transcript.
type Caps struct {
	Hooks string `json:"hooks,omitempty"` // none | native | plugin
	// AfterInterrupt is what the kind leaves in its input line after an interrupt: empty | restores | unknown
	// (absent: unknown).
	AfterInterrupt string `json:"after_interrupt,omitempty"`
	// WhileWorking is what the kind does with a prompt typed while its agent works: steers | queued | unknown (absent:
	// unknown).
	WhileWorking string `json:"while_working,omitempty"`
	// Dialog is what the kind's dialogs take per type (absent: neither digits nor text anywhere).
	Dialog        Dialogs `json:"dialog,omitzero"`
	Inbox         bool    `json:"inbox,omitempty"`
	HookAnswers   bool    `json:"hook_answers,omitempty"`
	TypedPrompts  bool    `json:"typed_prompts,omitempty"`
	Resume        bool    `json:"resume,omitempty"`
	Skills        bool    `json:"skills,omitempty"`
	Sessions      bool    `json:"sessions,omitempty"`
	NamedSession  bool    `json:"named_session,omitempty"`
	ProjectPlugin bool    `json:"project_plugin,omitempty"`
	ModelArg      bool    `json:"model_arg,omitempty"`
	VersionVar    string  `json:"version_var,omitempty"`
	App           string  `json:"app,omitempty"` // the name its agents report in a terminal's status ("" the kind's)
}

// Dialogs are agents.Dialogs as the manifest spells them: permission, question and trust, each {digits, text,
// multi_text_bare, free_opens, multi_leave, last_step, next, back}.
type Dialogs struct {
	Permission DialogFacts `json:"permission,omitzero"`
	Question   DialogFacts `json:"question,omitzero"`
	Trust      DialogFacts `json:"trust,omitzero"`
}

// DialogFacts are agents.DialogFacts; multi_leave is tab, enter or submit (any other value: the answer rule leaves no
// multi-select); next and back are a step key, left, right or tab (any other value: the action is not offered).
type DialogFacts struct {
	Digits        bool   `json:"digits,omitempty"`
	Text          bool   `json:"text,omitempty"`
	MultiTextBare bool   `json:"multi_text_bare,omitempty"`
	FreeOpens     bool   `json:"free_opens,omitempty"`
	MultiLeave    string `json:"multi_leave,omitempty"`
	LastStep      bool   `json:"last_step,omitempty"`
	Next          string `json:"next,omitempty"`
	Back          string `json:"back,omitempty"`
}

func (d Dialogs) facts() agents.Dialogs {
	of := func(f DialogFacts) agents.DialogFacts {
		leave := f.MultiLeave
		if leave != agents.MultiLeaveTab && leave != agents.MultiLeaveEnter && leave != agents.MultiLeaveSubmit {
			leave = ""
		}
		return agents.DialogFacts{Digits: f.Digits, Text: f.Text, MultiTextBare: f.MultiTextBare, FreeOpens: f.FreeOpens,
			MultiLeave: leave, LastStep: f.LastStep, Next: agents.StepKey(f.Next), Back: agents.StepKey(f.Back)}
	}
	return agents.Dialogs{Permission: of(d.Permission), Question: of(d.Question), Trust: of(d.Trust)}
}

// Stop is agents.Stop; Dialog.Key a regular expression.
type Stop struct {
	Quit        string   `json:"quit,omitempty"`
	SecondEnter bool     `json:"second_enter,omitempty"`
	ClearInput  []string `json:"clear_input,omitempty"`
	Interrupt   []string `json:"interrupt,omitempty"`
	AfterEscape []string `json:"after_escape,omitempty"`
	Program     string   `json:"program,omitempty"`
	Dialog      *struct {
		Option string `json:"option"`
		Key    string `json:"key,omitempty"`
	} `json:"dialog,omitempty"`
}

// Headless is agents.Headless.
type Headless struct {
	Programs    []string `json:"programs,omitempty"`
	Subcommands []string `json:"subcommands,omitempty"`
	Anywhere    []string `json:"anywhere,omitempty"`
	ValueOpts   []string `json:"value_opts,omitempty"`
	ShortOpts   []string `json:"short_opts,omitempty"`
	PrintFlag   bool     `json:"print_flag,omitempty"`
	Flags       []string `json:"flags,omitempty"`
	Always      bool     `json:"always,omitempty"`
	Except      []string `json:"except,omitempty"`
}

// NotReady is how a start's screen says the agent cannot take a prompt yet: Pattern (a regular expression; Why the
// reason when it matches) or Call (run not-ready per poll).
type NotReady struct {
	Pattern string `json:"pattern,omitempty"`
	Why     string `json:"why,omitempty"`
	Call    bool   `json:"call,omitempty"`
}

// InboxSocket names the variables of an inbox record that names its socket (Manifest.InboxSocket).
type InboxSocket struct {
	Socket string `json:"socket"`
	Token  string `json:"token,omitempty"`
}

// HookOff is agents.HookOff as the manifest spells it: Flags switch the hooks off alone; SettingsFlag's inline JSON
// value naming SettingsKey true does.
type HookOff struct {
	Flags        []string `json:"flags,omitempty"`
	SettingsFlag string   `json:"settings_flag,omitempty"`
	SettingsKey  string   `json:"settings_key,omitempty"`
}

// MCPLane is closure 3 as data (agents.MCPRegistration.Lane): how a lane's start gets obor's MCP server ({kit} in how:
// the kit install names), or Call: the kind answers it per start's args (mcp-lane).
type MCPLane struct {
	How        string `json:"how"`
	Registered bool   `json:"registered,omitempty"`
	Static     bool   `json:"static,omitempty"`
	Call       bool   `json:"call,omitempty"`
}

// manifest is a checked Manifest with its regular expressions compiled.
type manifest struct {
	Manifest
	notReady, dialogKey *regexp.Regexp
}

var hookTransports = map[string]agents.HookTransport{"": agents.HooksNone, "none": agents.HooksNone,
	"native": agents.HooksNative, "plugin": agents.HooksPlugin}

// parse is describe's reply b as kind name's manifest; an error says what is wrong with it.
func parse(name string, b []byte) (*manifest, error) {
	var m manifest
	if err := json.Unmarshal(b, &m.Manifest); err != nil {
		return nil, fmt.Errorf("malformed manifest: %v", err)
	}
	switch {
	case m.Version != Version:
		return nil, fmt.Errorf("manifest version %d, obor speaks %d", m.Version, Version)
	case m.Name != name:
		return nil, fmt.Errorf("manifest names kind %q, the config %q", m.Name, name)
	case !slices.Contains(agents.Statuses, agents.Status(m.Status)):
		return nil, fmt.Errorf("manifest status %q is none of terminal, hooks, transcript", m.Status)
	}
	if _, ok := hookTransports[m.Caps.Hooks]; !ok {
		return nil, fmt.Errorf("manifest caps.hooks %q is none of none, native, plugin", m.Caps.Hooks)
	}
	if m.Caps.AfterInterrupt != "" &&
		!slices.ContainsFunc(agents.AfterInterrupts, func(v agents.AfterInterrupt) bool { return string(v) == m.Caps.AfterInterrupt }) {
		return nil, fmt.Errorf("manifest caps.after_interrupt %q is none of empty, restores, unknown", m.Caps.AfterInterrupt)
	}
	if m.Caps.WhileWorking != "" &&
		!slices.ContainsFunc(agents.WhileWorkings, func(v agents.WhileWorking) bool { return string(v) == m.Caps.WhileWorking }) {
		return nil, fmt.Errorf("manifest caps.while_working %q is none of steers, queued, unknown", m.Caps.WhileWorking)
	}
	var err error
	if nr := m.NotReady; nr != nil {
		if nr.Call == (nr.Pattern != "") {
			return nil, errors.New("manifest not_ready names a pattern or call: true, one of them")
		}
		if nr.Pattern != "" {
			if m.notReady, err = regexp.Compile(nr.Pattern); err != nil {
				return nil, fmt.Errorf("manifest not_ready.pattern: %v", err)
			}
		}
	}
	if d := m.Stop.Dialog; d != nil && d.Key != "" {
		if m.dialogKey, err = regexp.Compile(d.Key); err != nil {
			return nil, fmt.Errorf("manifest stop.dialog.key: %v", err)
		}
	}
	return &m, nil
}

// cache is the manifest file obor setup agents writes: the manifest and the command it describes, as it was then.
type cache struct {
	Command  string          `json:"command"`
	Mtime    time.Time       `json:"mtime"`
	Manifest json.RawMessage `json:"manifest"`
}

// CacheFile is kind name's cached manifest in stateDir.
func CacheFile(stateDir, name string) string { return filepath.Join(stateDir, "kinds", name+".json") }

// Kind is a plugin kind: agents.Kind (and agents.Whole, agents.Fallible, agents.ArgsChecker, agents.ProjectChecker,
// agents.ProjectConfig, agents.MCPProjectFile, agents.Current, agents.ModelEditor, agents.InstallChecker,
// agents.StartChecker, agents.EffortLister) by running its command.
type Kind struct {
	name, command, stateDir string
	local                   Handler // non-nil: the kind answers in process (Local), no command runs

	fixed   bool // one start's kind (AsNow): m is its manifest for every call, the command not looked at again
	mu      sync.Mutex
	m       *manifest // nil: no usable cache (missing says why)
	missing error
	cmdAt   string    // the command the manifest describes
	mtimeAt time.Time // and its mtime then
}

// New is kind name as command, its manifest read from stateDir's cache (no process runs). A missing or unreadable
// cache leaves it without a manifest: every call that runs the command fails, naming obor setup agents.
func New(name, command, stateDir string) *Kind {
	k := &Kind{name: name, command: command, stateDir: stateDir}
	file := CacheFile(stateDir, name)
	b, err := os.ReadFile(file)
	var c cache
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err == nil {
		k.m, err = parse(name, c.Manifest)
	}
	if err != nil {
		k.missing = fmt.Errorf("kind %s: no manifest cached (%s: %v): run obor setup agents", name, file, err)
		return k
	}
	k.cmdAt, k.mtimeAt = c.Command, c.Mtime
	return k
}

// Cache runs kind name's describe, writes its manifest to stateDir's cache and returns the kind (obor setup agents,
// obor init). A command answered in process (Local) is described by its handler and caches nothing.
func Cache(name, command, stateDir string) (*Kind, error) {
	if h := localHandler(command); h != nil {
		k := local(name, stateDir, h)
		return k, k.missing
	}
	k := &Kind{name: name, command: command, stateDir: stateDir}
	if err := k.describe(); err != nil {
		return nil, err
	}
	return k, nil
}

// Ensure is Cache when kind name's cache in stateDir does not describe command as it is now (none, unreadable, another
// command, another mtime: obor serve); wrote says it described. A kind answered in process (Local) caches
// nothing: it needs no cache.
func Ensure(name, command, stateDir string) (wrote bool, err error) {
	if localHandler(command) != nil {
		return false, nil
	}
	if b, err := os.ReadFile(CacheFile(stateDir, name)); err == nil {
		var c cache
		fi, serr := os.Stat(command)
		if json.Unmarshal(b, &c) == nil && serr == nil && c.Command == command && c.Mtime.Equal(fi.ModTime()) {
			if _, err := parse(name, c.Manifest); err == nil {
				return false, nil
			}
		}
	}
	if _, err := Cache(name, command, stateDir); err != nil {
		return false, err
	}
	return true, nil
}

// describe runs describe and makes its manifest k's and the cache's. Called with k.mu held, or before k is shared.
func (k *Kind) describe() error {
	fi, err := executable(k.command)
	if err != nil {
		return fmt.Errorf("kind %s: describe: %v", k.name, err)
	}
	mtime := fi.ModTime()
	var raw json.RawMessage
	if err := k.run("describe", nil, &raw); err != nil {
		return err
	}
	m, err := parse(k.name, raw)
	if err != nil {
		return fmt.Errorf("kind %s: describe: %v", k.name, err)
	}
	b, _ := json.MarshalIndent(cache{Command: k.command, Mtime: mtime, Manifest: raw}, "", "  ")
	file := CacheFile(k.stateDir, k.name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("kind %s: describe: %v", k.name, err)
	}
	if err := project.WriteAtomic(file, append(b, '\n')); err != nil {
		return fmt.Errorf("kind %s: describe: %v", k.name, err)
	}
	k.m, k.missing, k.cmdAt, k.mtimeAt = m, nil, k.command, mtime
	return nil
}

// executable is command's file info; an error when it is no executable file.
func executable(command string) (os.FileInfo, error) {
	fi, err := os.Stat(command)
	switch {
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0:
		return nil, fmt.Errorf("%s is not an executable file", command)
	}
	return fi, nil
}

// AsNow (agents.Current) is k for one start: its manifest as a call that runs the command gets it (described again
// when the command changed), fixed in the kind returned, so what the start asks of the kind and its start call are of
// one manifest. An error: no manifest, or the changed command's describe failed.
func (k *Kind) AsNow() (agents.Kind, error) {
	m, err := k.manifest()
	if err != nil {
		return nil, err
	}
	return &Kind{name: k.name, command: k.command, stateDir: k.stateDir, local: k.local, fixed: true, m: m}, nil
}

// manifest is k's manifest for a call that runs the command: described again first when the command changed since the
// cache (another path, another mtime). A fixed kind's is the one it was made with.
func (k *Kind) manifest() (*manifest, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil || k.local != nil || k.fixed {
		return k.m, k.missing
	}
	if fi, err := os.Stat(k.command); err != nil || k.cmdAt != k.command || !fi.ModTime().Equal(k.mtimeAt) {
		if err := k.describe(); err != nil {
			return nil, err
		}
	}
	return k.m, nil
}

// cached is k's manifest as loaded, for the methods that run nothing (nil: none).
func (k *Kind) cached() *manifest {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m
}

// Handler is a kind answering in process: call's reply to the request req, as its binary would print it (an error: the
// binary's non-zero exit).
type Handler func(call string, req []byte) ([]byte, error)

// Main is a kind binary's main, `obor-kind-<name> <call> < request.json`: handle's reply to the call with the request on
// stdin goes to stdout with a newline. A wrong number of arguments, a failed call or a failed write exits 2 naming the
// binary and the call; the reply written, 0. cmd/obor's kit kinds and the conformance suite's external kind binaries
// both use it.
func Main(name string, handle Handler, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	binary := "obor-kind-" + name
	if len(args) != 1 {
		fmt.Fprintf(stderr, "usage: %s <call> < request.json (docs/agents/kind-protocol.md)\n", binary)
		return 2
	}
	req, err := io.ReadAll(stdin)
	if err == nil {
		var out []byte
		if out, err = handle(args[0], req); err == nil {
			_, err = stdout.Write(append(out, '\n'))
			if err == nil {
				return 0
			}
		}
	}
	fmt.Fprintf(stderr, "%s: %s: %v\n", binary, args[0], err)
	return 2
}

// Local are the commands this binary answers in process, by the command a config names (config.KindCommand): a kind
// whose command is one of them gets its handler, never a process. obor links the kit's kinds here by their binary's
// name (cmd/obor's kitKinds); a test binary has testkit's (agy with a fixed model list). Any other command runs.
var Local = map[string]Handler{}

// InProcess: command is answered in process (Local), so it runs nothing and needs no cache.
func InProcess(command string) bool { return localHandler(command) != nil }

// localHandler is the handler command is answered by in process: Local's entry for the command. nil: the command runs.
func localHandler(command string) Handler { return Local[command] }

// local is kind name answered by h: its manifest from h's describe, nothing cached; a describe that fails leaves it
// without a manifest (missing says why).
func local(name, stateDir string, h Handler) *Kind {
	k := &Kind{name: name, stateDir: stateDir, local: h}
	var raw json.RawMessage
	err := k.run("describe", nil, &raw)
	if err == nil {
		k.m, err = parse(name, raw)
	}
	k.missing = err
	return k
}

// loader is the binary's agents.PluginLoader.
type loader struct{}

func (loader) Kind(name, command, stateDir string) agents.Kind {
	if h := localHandler(command); h != nil {
		return local(name, stateDir, h)
	}
	return New(name, command, stateDir)
}

// Check: command is executable and its describe answers with a manifest of kind name; the kind with that manifest
// (nothing is cached: the cache stays setup's). A command answered in process (Local) is described by its handler.
func (loader) Check(name, command string) (agents.Kind, error) {
	if h := localHandler(command); h != nil {
		k := local(name, "", h)
		return k, k.missing
	}
	fi, err := executable(command)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	k := &Kind{name: name, command: command}
	if err := k.run("describe", nil, &raw); err != nil {
		return nil, err
	}
	m, err := parse(name, raw)
	if err != nil {
		return nil, fmt.Errorf("kind %s: describe: %v", name, err)
	}
	k.m, k.cmdAt, k.mtimeAt = m, command, fi.ModTime()
	return k, nil
}

func (k *Kind) Name() string { return k.name }

// Uncached (agents.Uncached) is why k has no manifest (nil: it has one).
func (k *Kind) Uncached() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m != nil {
		return nil
	}
	return k.missing
}

// Caps are the manifest's: Status its status, Transcript whether it names a transcript glob, Messages its messages,
// Chrome its chrome, DialogCall its dialog_call, QuestionCall its question_call.
func (k *Kind) Caps() agents.Caps {
	m := k.cached()
	if m == nil {
		return agents.Caps{}
	}
	c := m.Caps
	after := agents.AfterInterrupt(c.AfterInterrupt)
	if after == "" {
		after = agents.AfterInterruptUnknown
	}
	working := agents.WhileWorking(c.WhileWorking)
	if working == "" {
		working = agents.WhileWorkingUnknown
	}
	return agents.Caps{Hooks: hookTransports[c.Hooks], AfterInterrupt: after, WhileWorking: working, Dialog: c.Dialog.facts(), Inbox: c.Inbox,
		HookAnswers: c.HookAnswers, TypedPrompts: c.TypedPrompts, Resume: c.Resume, Skills: c.Skills,
		Transcript: m.Transcript != "", Status: agents.Status(m.Status), Sessions: c.Sessions, Messages: m.Messages,
		Chrome: m.Chrome, DialogCall: m.DialogCall, QuestionCall: m.QuestionCall, NamedSession: c.NamedSession, ProjectPlugin: c.ProjectPlugin,
		ModelArg: c.ModelArg, VersionVar: c.VersionVar, App: c.App}
}

func (k *Kind) Efforts() []string {
	if m := k.cached(); m != nil {
		return m.Efforts
	}
	return nil
}

// ProjectConfig (agents.ProjectConfig) is the manifest's project_config.
func (k *Kind) ProjectConfig() string {
	if m := k.cached(); m != nil {
		return m.ProjectConfig
	}
	return ""
}

// MCPProjectFile (agents.MCPProjectFile) is the manifest's mcp_project_file.
func (k *Kind) MCPProjectFile() string {
	if m := k.cached(); m != nil {
		return m.MCPProjectFile
	}
	return ""
}

// JobNote (agents.JobNoter) is the manifest's job_note: the text each of the kind's work jobs carries.
func (k *Kind) JobNote() string {
	if m := k.cached(); m != nil {
		return m.JobNote
	}
	return ""
}

// HookOff (agents.HookOffer) is the args the manifest names as switching the hooks off.
func (k *Kind) HookOff() agents.HookOff {
	m := k.cached()
	if m == nil || m.HookOff == nil {
		return agents.HookOff{}
	}
	return agents.HookOff{Flags: m.HookOff.Flags, SettingsFlag: m.HookOff.SettingsFlag, SettingsKey: m.HookOff.SettingsKey}
}

// WithModel (agents.ModelEditor) is args with model as the value of the manifest's model_flags (--model when it names
// none): agents.SetFlag.
func (k *Kind) WithModel(args []string, model string) []string {
	flags := []string{"--model"}
	if m := k.cached(); m != nil && len(m.ModelFlags) > 0 {
		flags = m.ModelFlags
	}
	return agents.SetFlag(args, flags, model)
}

func (k *Kind) Vars() []string {
	if m := k.cached(); m != nil {
		return m.Vars
	}
	return nil
}

func (k *Kind) Stop() agents.Stop {
	m := k.cached()
	if m == nil {
		return agents.Stop{}
	}
	s := m.Stop
	out := agents.Stop{Quit: s.Quit, SecondEnter: s.SecondEnter, ClearInput: s.ClearInput, Interrupt: s.Interrupt,
		AfterEscape: s.AfterEscape, Program: s.Program}
	if s.Dialog != nil {
		out.Dialog = &agents.Dialog{Option: s.Dialog.Option, Key: m.dialogKey}
	}
	return out
}

func (k *Kind) Headless() agents.Headless {
	m := k.cached()
	if m == nil {
		return agents.Headless{}
	}
	h := m.Headless
	return agents.Headless{Programs: h.Programs, Subcommands: h.Subcommands, Anywhere: h.Anywhere,
		ValueOpts: h.ValueOpts, ShortOpts: h.ShortOpts, PrintFlag: h.PrintFlag, Flags: h.Flags,
		Always: h.Always, Except: h.Except}
}

// Transcript is the manifest's glob with sid and the env's values in, a variable env has empty taking its env_defaults
// value, cleaned (filepath.Clean); "" when it names none or a variable it names is empty (or not among the manifest's
// env).
func (k *Kind) Transcript(env func(string) string, sid string) string {
	m := k.cached()
	if m == nil || m.Transcript == "" {
		return ""
	}
	empty := false
	value := func(v string) string {
		if slices.Contains(m.Env, v) && env != nil {
			return env(v)
		}
		return ""
	}
	out := os.Expand(strings.ReplaceAll(m.Transcript, "{sid}", sid), func(v string) string {
		val := value(v)
		if d := m.EnvDefaults[v]; val == "" && d != "" {
			val = os.Expand(d, func(w string) string {
				val := value(w)
				empty = empty || val == ""
				return val
			})
		}
		empty = empty || val == ""
		return val
	})
	if empty {
		return ""
	}
	return filepath.Clean(out)
}

// InboxRecord is the manifest's inbox_record variables and their values in env, as a JSON object, or the record
// inbox_socket names ({"socket", "token"}); nil: it names neither, or a variable it needs is empty.
func (k *Kind) InboxRecord(env func(string) string) []byte {
	m := k.cached()
	if m == nil || env == nil {
		return nil
	}
	if s := m.InboxSocket; s != nil {
		rec := InboxSocket{Socket: env(s.Socket)}
		if rec.Socket == "" {
			return nil
		}
		if s.Token != "" {
			rec.Token = env(s.Token)
		}
		b, _ := json.Marshal(rec)
		return b
	}
	if len(m.InboxRecord) == 0 {
		return nil
	}
	rec := map[string]string{}
	for _, v := range m.InboxRecord {
		if rec[v] = env(v); rec[v] == "" {
			return nil
		}
	}
	b, _ := json.Marshal(rec)
	return b
}
