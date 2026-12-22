package port

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Keys are obor's names for the keys SendKeys takes: these and a digit ("1"); each terminal adapter maps them to its
// terminal's own.
const (
	KeyEnter     = "enter"
	KeyEsc       = "esc"
	KeyCtrlC     = "ctrl+c"
	KeyCtrlU     = "ctrl+u"
	KeyUp        = "up"
	KeyDown      = "down"
	KeyLeft      = "left"
	KeyRight     = "right"
	KeyShiftLeft = "shift+left"
	KeyTab       = "tab"
	KeySpace     = "space"
	// KeyNewline is a new line in an agent's input that sends nothing (the Terminal view's Shift+Enter). Every adapter
	// maps it to ctrl+j, which each terminal encodes for the program's keyboard mode (a line feed; the kitty protocol's
	// CSI 106;5u): the new line Claude Code, Codex, OpenCode and pi each take, where Shift+Enter is a bare Enter in the
	// legacy mode on herdr and Alt+Enter queues a follow-up in pi.
	KeyNewline = "newline"
)

// PaneOps is the pane operations a terminal adapter implements: read panes, look at one, type into it, start an agent.
// Every terminal implements it; its own name registry (Namer) is optional, and Control adds a label scan when the
// adapter has none. A pane is named by its id, an agent by its pane's label. A "not found" error matches NotFound;
// every other kind of failure the callers ask about is a predicate below (PaneBusy, NotReady, TimedOut, …), never a
// code of the terminal's.
type PaneOps interface {
	Prompter
	// Pane is pane as the terminal reports it now: its label and cwd, and the facts of the agent that runs in it
	// (Agent "" when none does). Group is not set. NotFound: the terminal has no such pane.
	Pane(ctx context.Context, pane string) (Pane, error)
	Panes(ctx context.Context) ([]Pane, error)
	ProcessInfo(ctx context.Context, pane string) (ProcessInfo, error)
	// Screen is the pane's visible text, its last lines.
	Screen(ctx context.Context, pane string, lines int) (string, error)
	// Recent is the pane's recent output, its last lines, long lines unwrapped: what a wait for a line the shell
	// printed reads (the env line's mark). The visible screen can lag behind what the shell printed after an agent
	// exits, while recent output carries the mark; a terminal without that distinction serves Screen's text.
	Recent(ctx context.Context, pane string, lines int) (string, error)
	// WaitStatus waits (up to timeout) for the agent in pane to be in one of until (idle, done): the error matches
	// TimedOut when it is not; any other error says no agent is there to wait for (none ran, or it left the pane).
	WaitStatus(ctx context.Context, pane string, until []string, timeout time.Duration) error
	RenamePane(ctx context.Context, pane, label string) error // label "" clears it
	// Write types text into pane, whatever runs there, and with submit sends Enter after it: the multiplexer's way to
	// type (a command line at a shell, an agent's quit). It judges nothing: an agent at a dialog gets the text too.
	Write(ctx context.Context, pane, text string, submit bool) error
	// SendKeys sends keys (Keys' names) to pane, whatever runs there.
	SendKeys(ctx context.Context, pane string, keys ...string) error
	// Start is the terminal's own start of an agent CLI in a pane whose shell has the agent's env and cwd already
	// (launch typed its env line there). Start returns once the agent runs in the pane, the pane as the terminal then
	// shows it (its ID may be another pane than s.Pane: the agent runs there). A failed start's error matches PaneBusy
	// when the pane is no available shell (the caller may wait for its shell and start again), NotReady when the agent
	// waits at a startup dialog, TimedOut when no agent came up within s.Bound, NameHeld when a live agent in another
	// pane holds the agent's name (a start that lost a race: a refusal for good), and Accepted when the terminal had
	// accepted the start (its command ran: the agent may run, at a dialog say). A name the terminal keeps of an
	// earlier start of it that no live agent holds is the adapter's to clear and retry within s.Bound, said on s.Say.
	Start(ctx context.Context, s AgentStart) (Pane, error)
	// Focus shows pane in the terminal's own window through the terminal's own API (a notification click's target)
	// and returns the bundle id of the app that holds that window, for the caller to bring forward ("": nothing to
	// raise).
	Focus(ctx context.Context, pane string) (bundleID string, err error)
	// Focused is whether the terminal holds pane focused now, as its own API reports it, and the bundle id of the app
	// that holds the terminal's window ("": unknown). It reads, never focuses or starts anything; a terminal that
	// cannot tell answers false.
	Focused(ctx context.Context, pane string) (focused bool, bundleID string, err error)
}

// Namer is a terminal's own name registry: the pane whose live agent the terminal holds under name, the agent as the
// terminal reports it (its label not read). NotFound: no live agent holds the name. An answer that names no pane is an
// error, never "no holder". A terminal without one gets the label scan Control adds.
type Namer interface {
	Named(ctx context.Context, name string) (Pane, error)
}

// PaneControl is the pane operations launch and setup hold: PaneOps and the name registry. Control builds it; launch
// starts an agent through its PaneControl's Start.
type PaneControl interface {
	PaneOps
	Namer
}

// Control is c as the port's PaneControl: obor's rule in front of Prompt and of ReplaceInput (a pane that runs no
// agent is refused as NotFound, a blocked one as Blocked with its Note in the message, one that takes no input yet as
// NoInput (ControlAt's rule), before any key; else c's own keys and Prompt type, as its terminal does) and the name
// registry (c's own Named when it has one, else the live pane labelled name whose program reports an agent). The rule
// is applied where the terminal is built, so every prompt of the core passes it on every terminal kind; Answer
// (Answerer) is its reverse there, for the owner's answer at a dialog. Its pane reads are c's own, the terminal's word
// on the status (ControlAt corrects it by the screen).
func Control(c PaneOps) PaneControl { return ControlAt(c, nil, nil) }

// ControlAt is Control whose every pane read (Pane, and the one read in front of Prompt, ReplaceInput and Answer) is
// the pane as its screen shows it (AtDialog by seen): an agent its terminal reads idle or done at its kind's dialog
// reads blocked, so a prompt is refused and an answer's keys go out. noInput is the rule in front of Prompt and
// ReplaceInput for an agent that takes no typed input yet: its terminal may read it idle before it has drawn its input
// box, and would answer success for a text that is lost. cmd/obor builds each terminal kind through it with the
// project's kinds' rules; both nil is Control.
func ControlAt(c PaneOps, seen DialogSeen, noInput InputRule) PaneControl {
	g := guarded{PaneOps: c, seen: seen, noInput: noInput}
	if n, ok := c.(Namer); ok {
		return controlled{guarded: g, Namer: n}
	}
	return controlled{guarded: g, Namer: scan{c}}
}

// WithWaits is c, a PaneControl of ControlAt, whose pane reads also take an agent with an open wait its own hook reported
// (open, by pane id: serve's record) as at its dialog (AtDialog). Another PaneControl is c as it is.
func WithWaits(c PaneControl, open func(pane string) bool) PaneControl {
	g, ok := c.(controlled)
	if !ok {
		return c
	}
	g.waits = open
	return g
}

// InputReplacer is a Prompter that also replaces the agent's input line (Control's PaneControl has it): an owner prompt
// with clear sends its kind's clear keys and then its text through it, both behind the one read of the pane Prompt's
// rule makes.
type InputReplacer interface {
	// ReplaceInput is the rule, then keys (Keys' names) to pane, then text typed as Prompt types it (no clear of its
	// own). cleared: the keys went out; began: a byte of the text may have reached the pane. A refusal of the rule, or
	// keys that failed, is cleared false: nothing was sent.
	ReplaceInput(ctx context.Context, pane string, keys []string, text string) (cleared, began bool, err error)
}

// AnswerKey: name is one of the keys an answer at a dialog may send (Answerer): enter, esc, the four arrows,
// shift+left (it opens Codex's held question), tab, space and a digit 1-9. Every terminal types them alike
// (docs/research/console-probes-dialogs.md); ctrl+c and ctrl+u are no answer.
func AnswerKey(name string) bool {
	switch name {
	case KeyEnter, KeyEsc, KeyUp, KeyDown, KeyLeft, KeyRight, KeyShiftLeft, KeyTab, KeySpace:
		return true
	}
	return len(name) == 1 && name[0] >= '1' && name[0] <= '9'
}

// Answerer answers the dialog an agent waits at (Control's PaneControl has it): the owner's keys, and a text, behind
// one read of the pane.
type Answerer interface {
	// Answer is one read of pane, then send's keys (AnswerKey names) in order, then its text typed with Enter ("":
	// none). Refused before any key: a pane that runs no agent (NotFound), an agent that is
	// not blocked at that read (NotBlocked: a key into an idle pane types into its input or submits a draft), or
	// check's refusal of the pane as read (nil: no check). check gets the pane and screen, one read of the pane's
	// screen (its last AnswerScreen lines) for a check that needs it (the dialog's type when the pane's note names
	// none), made only when called, before any key. sent: the keys went out (a text alone: it
	// did); an error with sent true is the text's, after the keys.
	Answer(ctx context.Context, pane string, send AnswerSend, check AnswerCheck) (sent bool, err error)
}

// AnswerSend is what one Answer sends: keys (AnswerKey names) in order, then a text typed with Enter after it ("": no
// text).
type AnswerSend struct {
	Keys []string
	Text string
}

// AnswerCheck is an answer's check of the pane as its read found it (Answerer): screen reads the pane's screen once,
// when the check calls it. An error refuses the answer before any key.
type AnswerCheck func(p Pane, screen func() (string, error)) error

// AnswerScreen is how many screen lines an answer's check reads: a dialog sits at the screen's bottom.
const AnswerScreen = 40

// controlled is c as PaneControl: the guarded pane operations and the name registry, the adapter's own or the label
// scan.
type controlled struct {
	guarded
	Namer
}

// scan is the name registry a terminal without one of its own gets: the live pane labelled name whose program reports
// an agent, from the adapter's pane list.
type scan struct{ c PaneOps }

func (s scan) Named(ctx context.Context, name string) (Pane, error) {
	ps, err := s.c.Panes(ctx)
	if err != nil {
		return Pane{}, err
	}
	for _, p := range ps {
		if p.Label == name && p.Agent != "" {
			p.Group = ""
			return p, nil
		}
	}
	return Pane{}, &noName{name}
}

// noName is scan's refusal of a name no live agent holds (NotFound).
type noName struct{ name string }

func (e *noName) Error() string  { return "no live agent is labelled " + e.name }
func (e *noName) NotFound() bool { return true }

// guarded is c's pane operations with the rule in front of Prompt and ReplaceInput, its pane reads corrected by the
// open waits (waits, by pane id; nil: none known) and by the screen through seen (nil: no screen rule). noInput is the
// kinds' rule for an agent that takes no input yet (nil: none).
type guarded struct {
	PaneOps
	seen    DialogSeen
	noInput InputRule
	waits   func(pane string) bool
}

// Pane is c's own read of pane as its screen shows it (look).
func (g guarded) Pane(ctx context.Context, pane string) (Pane, error) {
	p, _, err := g.look(ctx, pane)
	return p, err
}

// look is one read of pane: c's own Pane, corrected by the screen (AtDialog), and screen, the read of its last
// AnswerScreen lines that the correction made (made on first call only, then its text again): a check after it sees
// the frame the status was read from.
func (g guarded) look(ctx context.Context, pane string) (Pane, func() (string, error), error) {
	var text string
	var err error
	read := false
	screen := func() (string, error) {
		if !read {
			text, err = g.PaneOps.Screen(ctx, pane, AnswerScreen)
			read = true
		}
		return text, err
	}
	p, perr := g.PaneOps.Pane(ctx, pane)
	if perr != nil {
		return p, screen, perr
	}
	var waits bool
	if g.waits != nil {
		waits = g.waits(pane)
	}
	return AtDialog(p, waits, g.seen, screen), screen, nil
}

// Prompt is the rule, then c's own Prompt.
func (g guarded) Prompt(ctx context.Context, pane, text string, clear bool) (bool, error) {
	if err := g.rule(ctx, pane); err != nil {
		return false, err
	}
	return g.PaneOps.Prompt(ctx, pane, text, clear)
}

// ReplaceInput is the rule, then c's own SendKeys of keys and c's own Prompt of text (InputReplacer). The one read
// covers both: an agent that opens a dialog between it and the keys gets them (the window every prompt's rule has).
func (g guarded) ReplaceInput(ctx context.Context, pane string, keys []string, text string) (cleared, began bool, err error) {
	if err := g.rule(ctx, pane); err != nil {
		return false, false, err
	}
	if err := g.PaneOps.SendKeys(ctx, pane, keys...); err != nil {
		return false, false, err
	}
	began, err = g.PaneOps.Prompt(ctx, pane, text, false)
	return true, began, err
}

// Answer is the answer's rule, the reverse of Prompt's: one read of the pane, which must run an agent blocked at a
// dialog and pass check (with a read of its screen, when check asks for it: the read the status was corrected by,
// when it was); then c's own SendKeys of send's keys and Write of its text with Enter (Answerer). The one read covers
// every key of the call.
func (g guarded) Answer(ctx context.Context, pane string, send AnswerSend, check AnswerCheck) (bool, error) {
	p, screen, err := g.look(ctx, pane)
	switch {
	case err != nil:
		return false, err
	case p.Agent == "":
		return false, &noAgent{pane}
	case p.Status != "blocked":
		return false, &notBlocked{pane: pane, status: p.Status}
	}
	if check != nil {
		if err := check(p, screen); err != nil {
			return false, err
		}
	}
	if len(send.Keys) > 0 {
		if err := g.PaneOps.SendKeys(ctx, pane, send.Keys...); err != nil {
			return false, err
		}
	}
	if send.Text != "" {
		if err := g.PaneOps.Write(ctx, pane, send.Text, true); err != nil {
			return len(send.Keys) > 0, err
		}
	}
	return true, nil
}

// rule is obor's rule in front of any key to an agent: one read of the pane (its agent, its blocked status, the
// screen's correction of it, and Note), so a dialog is never answered and a pane that runs no agent gets nothing; then
// the kind's word on whether it takes input yet (noInput, by the whole screen), so a text is never typed where it would
// be lost. A working agent took its input already: it is not asked.
func (g guarded) rule(ctx context.Context, pane string) error {
	p, _, err := g.look(ctx, pane)
	switch {
	case err != nil:
		return err
	case p.Agent == "":
		return &noAgent{pane}
	case p.Status == "blocked":
		return &blockedPane{pane: pane, note: p.Note}
	case g.noInput == nil || p.Status == "working":
		return nil
	}
	screen := func() (string, error) { return g.PaneOps.Screen(ctx, pane, InputScreen) }
	if why := g.noInput(p.Agent, screen); why != "" {
		return &noInput{pane: pane, agent: p.Agent, why: why}
	}
	return nil
}

// noAgent is the guard's refusal of a pane that runs no agent (NotFound): nothing was typed.
type noAgent struct{ pane string }

func (e *noAgent) Error() string  { return e.pane + " runs no agent" }
func (e *noAgent) NotFound() bool { return true }

// blockedPane is the guard's refusal of a pane whose agent waits at a dialog (Blocked): a key would answer it. note is
// the terminal's own line on the status (port.Pane.Note), absent when it gives none.
type blockedPane struct{ pane, note string }

func (e *blockedPane) Error() string {
	if e.note == "" {
		return e.pane + " is blocked: typing would answer its dialog"
	}
	return e.pane + " is blocked (" + e.note + "): typing would answer its dialog"
}

func (e *blockedPane) Blocked() bool { return true }

// noInput is the guard's refusal of a pane whose agent takes no typed input yet (NoInput): the text would be lost. why
// is the kind's reason.
type noInput struct{ pane, agent, why string }

func (e *noInput) Error() string {
	return e.agent + " in " + e.pane + " takes no input yet (" + e.why + "): the text would be lost"
}

func (e *noInput) NoInput() bool { return true }

// notBlocked is the answer's refusal of a pane whose agent waits at no dialog (NotBlocked): a key would type into its
// input. status is the terminal's word for the agent's status then ("" none).
type notBlocked struct{ pane, status string }

func (e *notBlocked) Error() string {
	status := e.status
	if status == "" {
		status = "no status"
	}
	return e.pane + " is at no dialog (" + status + "): a key would type into its input"
}

func (e *notBlocked) NotBlocked() bool { return true }

// AgentStart is one agent start a terminal makes (PaneOps.Start): the pane, the agent's name (obor's label of the
// pane), its kind and the kind's program, argv after the program (the first prompt in it already, Prompt too), the env and cwd launch's env
// line gave the pane's shell (an adapter that starts a program with its own env and cwd may pass them; one that types
// the command at the shell reads neither), how long the agent may take to come up and how often the adapter looks,
// and where the adapter's own lines go.
type AgentStart struct {
	Pane, Label, Kind string
	// Program is the kind's executable (agents.Programs of the kind in the launching pass's config): an adapter that types
	// the command line reads it, and looks no kind up.
	Program string
	Argv    []string
	// Env is NAME=VALUE for each variable the env line exports; the registry's other variables it unsets.
	Env    []string
	Cwd    string        // the directory the env line changed to ("": the shell's)
	Prompt string        // the first prompt, in Argv already ("": none)
	Bound  time.Duration // for the agent to come up (0: the adapter's default)
	Poll   time.Duration // how often the adapter looks while it waits (0: the adapter's default)
	// Say takes the adapter's lines (a name it kept and cleared, a start it counts though its own answer failed); nil:
	// silent.
	Say func(format string, args ...any)
}

// NotFound: err says the pane or agent asked about does not exist (an error in the chain with NotFound() true).
func NotFound(err error) bool {
	var e interface{ NotFound() bool }
	return errors.As(err, &e) && e.NotFound()
}

// PaneBusy: err says the pane is not an available shell to start an agent in (an error in the chain with PaneBusy()
// true): its shell is not up yet, or a program or an agent holds it.
func PaneBusy(err error) bool {
	var e interface{ PaneBusy() bool }
	return errors.As(err, &e) && e.PaneBusy()
}

// NotReady: err says the agent started but waits at a startup dialog (an error in the chain with NotReady() true).
func NotReady(err error) bool {
	var e interface{ NotReady() bool }
	return errors.As(err, &e) && e.NotReady()
}

// Blocked: err says the agent in the pane waits at a dialog, so typing would answer it (an error in the chain with
// Blocked() true).
func Blocked(err error) bool {
	var e interface{ Blocked() bool }
	return errors.As(err, &e) && e.Blocked()
}

// NoInput: err says the agent in the pane does not take typed input yet, nothing typed; the same prompt may go later
// (an error in the chain with NoInput() true).
func NoInput(err error) bool {
	var e interface{ NoInput() bool }
	return errors.As(err, &e) && e.NoInput()
}

// NotBlocked: err says the agent in the pane waits at no dialog, so an answer's key would type into its input (an
// error in the chain with NotBlocked() true).
func NotBlocked(err error) bool {
	var e interface{ NotBlocked() bool }
	return errors.As(err, &e) && e.NotBlocked()
}

// NameHeld: err says a start was refused for good because a live agent in another pane holds the agent's name; it
// returns that pane's id (an error in the chain with NameHeld() string).
func NameHeld(err error) (pane string, held bool) {
	var e interface{ NameHeld() string }
	if !errors.As(err, &e) {
		return "", false
	}
	return e.NameHeld(), true
}

// Accepted: err is a failed agent start the terminal had accepted (a start; an error in the chain with
// Accepted() true): it ran the agent's command, so the agent may run, at a startup dialog say.
func Accepted(err error) bool {
	var e interface{ Accepted() bool }
	return errors.As(err, &e) && e.Accepted()
}

// TimedOut: err says the terminal's wait ended at its own timeout (an error in the chain with TimedOut() true).
func TimedOut(err error) bool {
	var e interface{ TimedOut() bool }
	return errors.As(err, &e) && e.TimedOut()
}

// Answered: err is the terminal's own answer, an error it sent (an error in the chain with Answered() true), not a
// connection that went.
func Answered(err error) bool {
	var e interface{ Answered() bool }
	return errors.As(err, &e) && e.Answered()
}

// NotRunning: err says the multiplexer is not running or not reachable (an error in the chain with Unavailable() true).
func NotRunning(err error) bool {
	var e interface{ Unavailable() bool }
	return errors.As(err, &e) && e.Unavailable()
}

// StartFailure is why the adapter could not start the terminal that is not running (an error in the chain with
// StartFailure()); "" when it tried no start, or none failed. The same failure again reads the same.
func StartFailure(err error) string {
	var e interface{ StartFailure() string }
	if !errors.As(err, &e) {
		return ""
	}
	return e.StartFailure()
}

// Unsent: err is a refusal the terminal made before sending anything (an error in the chain with Unsent() true): hc's
// Write without Enter of a text it cannot type whole. Any other Write error may come after the text reached the pane.
func Unsent(err error) bool {
	var e interface{ Unsent() bool }
	return errors.As(err, &e) && e.Unsent()
}

// NeedsForce: err is a stop without force that refused an agent only a forced stop ends: still working after Escape,
// or its exit dialog names background tasks (launch's Stop; an error in the chain with NeedsForce() true).
func NeedsForce(err error) bool {
	var e interface{ NeedsForce() bool }
	return errors.As(err, &e) && e.NeedsForce()
}

// The stop's waits and the one bound they fit in: launch's Stop keeps to the bound whatever
// OBOR_RESTART_WAIT says.

// StopIdle is how long a stop waits for a working agent to go idle after Escape before it refuses without force, or
// exits anyway with it: launch's Idle default.
const StopIdle = 30 * time.Second

// StopQuit is how long a stop waits for an agent to exit after its quit: launch's Wait default for a stop (an
// OBOR_RESTART_WAIT larger than it is capped so the total holds).
const StopQuit = 20 * time.Second

// StopTerminate is the kill sequence a stop may still run after those waits: the agent's ladder (SIGTERM ≤ 3 s, then
// SIGKILL ≤ 2 s), and its leftovers' (the same).
const StopTerminate = 10 * time.Second

// StopBound is the most a stop may take: its idle wait, its quit wait and its terminate together.
const StopBound = StopIdle + StopQuit + StopTerminate

// Adopter is an optional capability of a terminal's setup (hc has it, herdr does not): it places the project's live
// terminals that no window shows yet (made while the window was closed) by the placement rules, and returns how many it
// placed. A window still closed is a NotRunning error with nothing placed. Serve calls it after each connect.
type Adopter interface {
	Adopt(ctx context.Context, pr PlaceProject) (int, error)
}

// TerminalSetup is what obor setup and obor init ask of the terminal, in terminal-neutral terms: the pane
// operations launch needs, the panes that run an agent now, a new pane for an agent placed where app/layout decides,
// and a project rename's share. Every terminal's setup implements it; setup decides whose pane and near what, never a
// tab, a workspace or a split (app/layout decides those). A setup that resumes its own agents offers ResumeHint.
type TerminalSetup interface {
	PaneOps
	// Agents is every pane that runs an agent now, with its label (obor's name of the agent; "": an agent obor did
	// not start, or a pane nobody labelled) and the agent's cwd.
	Agents(ctx context.Context) ([]Pane, error)
	// Place makes a new pane for an agent where p says and returns its id; app/layout decides where, the adapter
	// carries it out. Its refusals and failures are the lines setup prints after FAIL.
	Place(ctx context.Context, p Placement) (string, error)
	// RenameProject renames the terminal's group of the project from old to name (herdr: the workspace labelled old)
	// and relabels each pane of it whose label relabel maps to another label.
	RenameProject(ctx context.Context, old, name string, relabel func(label string) string) (Renamed, error)
	// CloseProject closes the project's panes, then the tabs (and the group) they leave empty, one line each; with
	// c.Dry it closes nothing and says what it would. A pane or tab that is not the project's is never touched.
	CloseProject(ctx context.Context, c CloseProject) ([]string, error)
	// TakeLead makes the caller's pane (p.Pane) the lead's home when it qualifies: a pane of this terminal, at its
	// shell (no agent runs in it; the command offering the pane, p.Caller, may hold its foreground), alone in its
	// tab, and (herdr) in a group that holds no pane of another project. Taken, the pane is labelled p.Agent, its tab
	// named lead and its group named after the project; not taken, nothing is touched and Line says why.
	TakeLead(ctx context.Context, p LeadPane) (LeadTaken, error)
	// LeadSpace readies the caller's group for the lead before anything is placed (obor init): when the pane
	// qualifies as TakeLead would take it, the group placement uses is made the caller's (hc: the caller's space named
	// after the project), so the project's panes go there and TakeLead takes the pane after them. Only the group is
	// touched; Taken says the group is the caller's, Line what was done or why not.
	LeadSpace(ctx context.Context, p LeadPane) (LeadTaken, error)
}

// ResumeHinter is an optional capability of a terminal's setup: ResumeHint is the line that saves a double start when
// the terminal resumes its own agents after a restart, which obor's restore then replaces ("" when the user's terminal
// config says it does not); obor never edits that config. A setup without it resumes no agent obor would restart.
type ResumeHinter interface {
	ResumeHint() string
}

// LeadPane is the caller's pane offered as the lead's home (obor lead): its id, the lead's agent name, the project
// and Caller, the process group of the command that offers it (0: none): a foreground of that group is that command
// itself, which exits before the lead starts there, never another program.
type LeadPane struct {
	Pane, Agent string
	Project     PlaceProject
	Caller      int
}

// LeadTaken is TakeLead's (and LeadSpace's) outcome: whether the pane is now the lead's (the group the caller's), and
// Line: what was done, or why the pane does not qualify.
type LeadTaken struct {
	Taken bool
	Line  string
}

// CloseProject is what obor uninstall asks the terminal to close: the project's name (its group is named after
// it) and, for a pane the terminal lists (its label and cwd), whether it is the project's (Ours).
type CloseProject struct {
	Name string
	Ours func(p Pane) bool
	Dry  bool
}

// Placement is a new agent pane setup asks the terminal for (obor setup pane / role, obor drive, obor init): whose
// pane it is, its kind, its cwd and env, and where. At most one of Group, In; none: by Kind, in a group of the
// project whose panes are all of that kind and which has room, else in a new one. A group holding the lead's pane is
// the lead's alone: nothing else goes there, not even by In. app/layout decides where (which group, a split or a new
// one, its label); the adapter asks it with its terminal's facts and carries the answer out.
type Placement struct {
	Kind    PaneKind // what the pane is to placement
	Cwd     string   // the new pane's cwd
	Env     []string // NAME=VALUE for the new pane's shell ("NAME=": set empty)
	Group   string   // in a new group labelled Group (obor setup --new-tab)
	In      string   // in the group the terminal knows by this id (obor setup --tab), unless it is the lead's
	Project PlaceProject
	Say     func(line string) // the placement's progress lines (a new group, a split)
	// Starts: the caller starts an agent in the pane at once, its start typing the env line (cwd and env) at the
	// pane's shell first (Start.Env), so the pane's shell needs no line typed by the placement too. Without it a
	// placed pane has Cwd and Env as Place returns.
	Starts bool
}

// PaneKind is what a pane is to placement: the lead's, a lane's (its worker or drive agent), or a role's (any other
// role of the project: integrator, reviewer, a custom one).
type PaneKind string

const (
	KindLead PaneKind = "lead"
	KindLane PaneKind = "lane"
	KindRole PaneKind = "role"
)

// PlaceProject is the project a placement is for: its name (a group of its own is named after it), root (that
// group's first pane works there), how many panes a group may hold, which cwds are the project's (Has: the main
// checkout or under its lanes dir), and the kind of a pane by its label (KindOf: "" for a label that names no agent
// of the project, or none).
type PlaceProject struct {
	Name, Root string
	MaxPanes   int
	Has        func(cwd string) bool
	KindOf     func(label string) PaneKind
}

// Renamed is RenameProject's outcome: the step's line, Already when nothing was left to do, and Warn when the terminal
// could not be asked (Line says what to do by hand).
type Renamed struct {
	Line          string
	Already, Warn bool
}

// NotShown is the reason a Panes adapter gives when its toast was not shown: herdr's busy, rate_limited, disabled or
// no_foreground_client. A best-effort toast: the caller logs it and goes on.
type NotShown struct {
	Reason string
}

func (n *NotShown) Error() string { return "notification not shown: " + n.Reason }

// Process is one foreground process of a pane.
type Process struct {
	PID     int      `json:"pid"`
	Name    string   `json:"name"`
	Argv0   string   `json:"argv0"`
	Argv    []string `json:"argv"`
	Cmdline string   `json:"cmdline"`
	Cwd     string   `json:"cwd"`
}

// ProcessInfo is a pane's shell and the processes of its foreground process group (an agent and what it runs in that
// group, e.g. an `obor run` started by Claude's Bash tool).
type ProcessInfo struct {
	Pane      string    `json:"pane_id"`
	ShellPID  int       `json:"shell_pid"`
	FgPGID    int       `json:"foreground_process_group_id"` // == ShellPID: the shell has the foreground
	Processes []Process `json:"foreground_processes"`
}

// AtShell: the pane's shell has the foreground (false when the terminal did not say).
func (p ProcessInfo) AtShell() bool { return p.ShellPID != 0 && p.FgPGID == p.ShellPID }

// Foreground is the program in the pane's foreground: the group leader's argv0 without its path ("" when unknown).
func (p ProcessInfo) Foreground() string {
	for _, pr := range p.Processes {
		if pr.PID == p.FgPGID {
			return pr.Program()
		}
	}
	if len(p.Processes) > 0 {
		return p.Processes[0].Program()
	}
	return ""
}

// Program is the process's argv0 (else its name) without its path.
func (p Process) Program() string {
	s := p.Argv0
	if s == "" {
		s = p.Name
	}
	return s[strings.LastIndex(s, "/")+1:]
}

// NoteOf is the note a terminal without one of its own gets: one snapshot's Note.
func NoteOf(p Panes) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		snap, err := p.Snapshot(ctx)
		if err != nil {
			return "", err
		}
		return snap.Note, nil
	}
}
