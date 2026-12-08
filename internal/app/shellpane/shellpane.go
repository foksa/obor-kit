// Package shellpane is the shell pane model of the terminals that run an agent by typing its command line at a pane's
// login shell (hc's terminals, Rex's blocks): the agent start (Start: the command line typed, then up by the status
// rule) and the wait for an agent's status (WaitStatus, over the terminal's port.Panes). Each adapter gives its own
// facts (Terminal: a pane as the start reads it, its label, the typing); the rules are here, once. It imports
// app/port, progstatus, project, config and agents only.
package shellpane

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/project"
)

// Agents is ps's panes whose program reports an agent (Pane.Agent), with its label and cwd: the terminal setup's list,
// read the same way by hc's terminals and Rex's blocks.
func Agents(ps []port.Pane) []port.Pane {
	out := []port.Pane{}
	for _, p := range ps {
		if p.Agent != "" {
			out = append(out, p)
		}
	}
	return out
}

// Kinds is a client's kinds now: its Kinds function's answer, or those of no config (config.NoConfigKinds) when it has
// none (a client's Kinds field is nil).
func Kinds(f func() agents.Kinds) agents.Kinds {
	if f == nil {
		return config.NoConfigKinds()
	}
	return f()
}

// Timeout is a client's bound on one request: d, or 10 s when d is 0 (a client's Timeout field).
func Timeout(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return 10 * time.Second
}

// LastLines is text's last n lines (n ≤ 0: text).
func LastLines(text string, n int) string {
	if n <= 0 {
		return text
	}
	ls := strings.Split(text, "\n")
	if len(ls) <= n {
		return text
	}
	return strings.Join(ls[len(ls)-n:], "\n")
}

// wheelRows is how many rows one wheel report moves a program that takes the wheel (Claude Code's fullscreen mode
// scrolls about 3), and wheelMax the most reports one Wheel holds.
const wheelRows, wheelMax = 3, 50

// Wheel is the SGR mouse reports a terminal emulator sends for a wheel of lines rows (lines < 0 up, button 64; > 0
// down, 65) at the middle row of a screen rows high: one per wheelRows rows, at least one, at most wheelMax ("" for
// no rows), for a terminal adapter's port.PaneScroller to send a program that asked for mouse reports.
func Wheel(lines, rows int) string {
	return wheelAt(port.MouseEvent{Wheel: lines, Col: 1, Row: max(1, rows/2)})
}

// wheelAt is the SGR mouse reports of the wheel e (its rows, cell and modifiers: mouseMods), as Wheel counts them.
func wheelAt(e port.MouseEvent) string {
	if e.Wheel == 0 {
		return ""
	}
	button := 65
	if e.Wheel < 0 {
		button = 64
	}
	n := min(wheelMax, (max(e.Wheel, -e.Wheel)+wheelRows-1)/wheelRows)
	return strings.Repeat(fmt.Sprintf("\x1b[<%d;%d;%dM", button+mouseMods(e), e.Col, e.Row), n)
}

// mouseMods is the modifier bits an SGR mouse report's button carries for e: Alt 8, Ctrl 16 (Shift, 4, a terminal
// emulator keeps for its own selection).
func mouseMods(e port.MouseEvent) int {
	m := 0
	if e.Alt {
		m += 8
	}
	if e.Ctrl {
		m += 16
	}
	return m
}

// MouseModeOf is the mouse reports a program takes by the DEC private modes it set (on): SGR's (1006) with normal
// (1000), button-event (1002) or any-event (1003) tracking, and motion with the last two.
func MouseModeOf(on func(mode int) bool) port.MouseMode {
	motion := on(1002) || on(1003)
	return port.MouseMode{On: on(1006) && (on(1000) || motion), Motion: on(1006) && motion}
}

// MouseReports is the SGR mouse reports a terminal emulator sends for evs to a program that takes m: CSI < b ; col ;
// row M for a press (b the button) or a motion (b the button + 32), m for a release, a wheel's as Wheel counts them
// at its cell (b 64 up, 65 down); b carries the modifiers (mouseMods); a motion only with m.Motion, and nothing
// without m.On.
func MouseReports(evs []port.MouseEvent, m port.MouseMode) string {
	if !m.On {
		return ""
	}
	var b strings.Builder
	for _, e := range evs {
		if e.Wheel != 0 {
			b.WriteString(wheelAt(e))
			continue
		}
		if e.Motion && !m.Motion {
			continue
		}
		button, final := e.Button+mouseMods(e), "m"
		if e.Motion {
			button += 32
		}
		if e.Press || e.Motion {
			final = "M"
		}
		fmt.Fprintf(&b, "\x1b[<%d;%d;%d%s", button, e.Col, e.Row, final)
	}
	return b.String()
}

// Mouse is port.PaneMouser's policy, by the modes t reads: evs go to the program as MouseReports' SGR reports where it
// takes them, nothing where it takes none or evs make none; the answer is the mode.
func Mouse(ctx context.Context, t port.ModalTyper, pane string, evs []port.MouseEvent) (port.MouseMode, error) {
	var mode port.MouseMode
	err := t.TypeByModes(ctx, pane, func(m port.PaneModes) ([]byte, error) {
		mode = m.Mouse
		return []byte(MouseReports(evs, m.Mouse)), nil
	})
	return mode, err
}

// ErrPrimaryScreen is ScrollData's refusal of a scroll to a program on the primary screen that takes no mouse reports:
// nothing is sent. Such a program pages no content of its own; where the terminal keeps its scrollback, that is where
// the history is, and the adapter says so in its own words.
var ErrPrimaryScreen = errors.New("the program is on the primary screen")

// ScrollData is the bytes a scroll of lines rows (lines < 0 up; never ScrollBottom, which sends nothing) sends the
// program in a pane whose modes are m, under rule: the wheel's SGR mouse reports (Wheel, at the middle of m.Rows)
// where the program takes the mouse, which is view; the PageUp (CSI 5~) or PageDown (CSI 6~) key where it is on the
// alternate screen without them, which is input; and nothing, ErrPrimaryScreen, for a program on neither.
func ScrollData(lines int, m port.PaneModes, rule port.ScrollRule) ([]byte, error) {
	switch {
	case m.Mouse.On:
		if err := rule.Wheel(); err != nil {
			return nil, err
		}
		return []byte(Wheel(lines, m.Rows)), nil
	case m.Alternate:
		if err := rule.Keys(); err != nil {
			return nil, err
		}
		if lines < 0 {
			return []byte("\x1b[5~"), nil
		}
		return []byte("\x1b[6~"), nil
	}
	return nil, ErrPrimaryScreen
}

// Look is a pane as a start reads it: the pane as the terminal reports it (Group not set), whether its shell is up
// (something holds its foreground), the program other than the pane's shell that holds the foreground ("" at the
// shell), and whether the pane's status is a program's report that counts (hc: a status; Rex: a root record whose
// owner holds the foreground).
type Look struct {
	Pane     port.Pane
	Up       bool
	Program  string
	Reported bool
}

// Terminal is what a start needs of a terminal: its name in the start's messages ("hc", "rex"), a pane read now
// (NotFound: no such pane), the pane marked as the agent's (its name, label "" leaves the name, and its kind, where
// the terminal keeps one), and a command line typed at the pane with Enter after it. Type's began says the line may
// have reached the pane (false only when nothing was typed).
type Terminal interface {
	Name() string
	Look(ctx context.Context, pane string) (Look, error)
	Mark(ctx context.Context, pane, label, kind string) error
	Type(ctx context.Context, pane, line string) (began bool, err error)
}

// Start is the agent start (port.PaneOps) on a shell pane: s.Program and s.Argv as one command line (CommandLine) typed at
// the pane's shell, which has the agent's env and cwd already (launch's env line; s.Env and s.Cwd are not read), after
// the pane is marked with the agent's name and kind. It returns once the agent is up (started): a program other than
// the shell holds the foreground and reports a status naming s.Kind, idle or done (or working, or blocked at a dialog
// the prompt opened, for a start with a first prompt). The error matches port.PaneBusy when the pane is no available
// shell (its shell is not up, or a program holds its foreground), and, once the command line was typed, port.Accepted
// and one of: port.NotReady when the agent of a start with no first prompt reports blocked (a startup dialog: Claude's
// trust dialog) or a program holds the foreground with no status at the bound (a dialog that reports nothing: Codex's
// trust dialog; launch reads the screen for it),
// port.TimedOut when the shell still holds the foreground at the bound. A shell pane holds no agent names, so no start
// is refused as port.NameHeld.
func Start(ctx context.Context, t Terminal, s port.AgentStart) (port.Pane, error) {
	if s.Program == "" {
		return port.Pane{}, fmt.Errorf("%s: no program for agent kind %s", t.Name(), s.Kind)
	}
	l, err := t.Look(ctx, s.Pane)
	if err != nil {
		return port.Pane{}, err
	}
	if !l.Up || l.Program != "" {
		why := "its shell is not up"
		if l.Up {
			why = l.Program + " runs there"
		}
		return port.Pane{}, &paneBusy{fmt.Sprintf("%s: %s is not an available shell (%s)", t.Name(), s.Pane, why)}
	}
	if err := t.Mark(ctx, s.Pane, s.Label, s.Kind); err != nil {
		return port.Pane{}, err
	}
	if began, err := t.Type(ctx, s.Pane, CommandLine(s.Program, s.Argv)); err != nil {
		if began {
			return port.Pane{}, &accepted{err}
		}
		return port.Pane{}, err
	}
	p, err := up(ctx, t, s)
	if err != nil {
		return port.Pane{}, &accepted{err}
	}
	return p, nil
}

// CommandLine is program and argv as one shell command line, each word quoted.
func CommandLine(program string, argv []string) string {
	words := []string{project.ShellQuote(program)}
	for _, a := range argv {
		words = append(words, project.ShellQuote(a))
	}
	return strings.Join(words, " ")
}

// up reads s.Pane at once and then every s.Poll (default 1 s) until its agent is up, within s.Bound (default 30 s).
func up(ctx context.Context, t Terminal, s port.AgentStart) (port.Pane, error) {
	bound := cmp.Or(s.Bound, 30*time.Second)
	poll := cmp.Or(s.Poll, time.Second)
	tick := time.NewTicker(poll)
	defer tick.Stop()
	end := time.NewTimer(bound)
	defer end.Stop()
	var last Look
	for {
		l, err := t.Look(ctx, s.Pane)
		if port.NotFound(err) {
			return port.Pane{}, err
		}
		if err == nil {
			last = l
			if p, done, err := started(t.Name(), l, s); done {
				return p, err
			}
		}
		select {
		case <-ctx.Done():
			return port.Pane{}, ctx.Err()
		case <-end.C:
			if last.Program != "" {
				return port.Pane{}, &notReady{fmt.Sprintf("%s: %s runs in %s and reported no status within %s: it may wait at "+
					"a startup dialog", t.Name(), last.Program, s.Pane, bound)}
			}
			return port.Pane{}, &timedOut{fmt.Sprintf("%s: no %s agent came up in %s within %s", t.Name(), s.Kind, s.Pane, bound)}
		case <-tick.C:
		}
	}
}

// started is what l says of s's start: done with the agent's pane once it is up (a program holds the foreground and
// reports a status naming s.Kind, ready, or busy on a first prompt: working, or blocked at a dialog the prompt
// opened), done with a NotReady error when it reports blocked with no first prompt (a startup dialog); not done while
// no program reports a status there. A first-prompt start whose agent is blocked at Claude's trust dialog is up here
// too: launch reads its screen for that dialog.
func started(name string, l Look, s port.AgentStart) (port.Pane, bool, error) {
	if l.Program == "" || !l.Reported {
		return port.Pane{}, false, nil
	}
	p := l.Pane
	switch {
	case p.Status == "blocked" && (s.Prompt == "" || p.Agent != s.Kind):
		return port.Pane{}, true, &notReady{fmt.Sprintf("%s: the %s agent in %s is blocked at start (%s)", name, s.Kind, s.Pane, p.Note)}
	case p.Agent != s.Kind: // a status naming another kind: not this start's agent
		return port.Pane{}, false, nil
	case p.Ready(), p.Busy() && s.Prompt != "":
		return p, true, nil
	}
	return port.Pane{}, false, nil
}

// paneBusy is a start refused because the pane is no available shell (port.PaneBusy).
type paneBusy struct{ msg string }

func (e *paneBusy) Error() string  { return e.msg }
func (e *paneBusy) PaneBusy() bool { return true }

// notReady is a started agent that waits at a startup dialog (port.NotReady).
type notReady struct{ msg string }

func (e *notReady) Error() string  { return e.msg }
func (e *notReady) NotReady() bool { return true }

// accepted is a failed start whose command line was typed (port.Accepted): the agent may run.
type accepted struct{ err error }

func (e *accepted) Error() string  { return e.err.Error() }
func (e *accepted) Unwrap() error  { return e.err }
func (e *accepted) Accepted() bool { return true }

// timedOut is a wait that ended at its own bound (port.TimedOut).
type timedOut struct{ msg string }

func (e *timedOut) Error() string  { return e.msg }
func (e *timedOut) TimedOut() bool { return true }
