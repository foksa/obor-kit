package port

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// ctx is the port's tests' context.
var ctx = context.Background()

// fakeOps is an in-memory PaneOps for the port's tests: the pane each read reports (or the error it fails with), the
// terminal's panes, the pane's screen, each call in order (sent: "read", "screen 40", "keys k1,k2", "prompt text",
// "write text +enter"), each text its Prompt typed and each start asked of it; keysErr, promptErr and writeErr fail
// SendKeys, Prompt (before a byte) and Write.
type fakeOps struct {
	pane               Pane
	screen             string
	readErr            error
	keysErr, promptErr error
	writeErr           error
	panes              []Pane
	sent               []string
	typed              []string
	starts             []AgentStart
}

func (c *fakeOps) Prompt(_ context.Context, pane, text string, _ bool) (bool, error) {
	c.sent = append(c.sent, "prompt "+text)
	if c.promptErr != nil {
		return false, c.promptErr
	}
	c.typed = append(c.typed, pane+": "+text)
	return true, nil
}

func (c *fakeOps) Pane(context.Context, string) (Pane, error) {
	c.sent = append(c.sent, "read")
	return c.pane, c.readErr
}
func (c *fakeOps) Panes(context.Context) ([]Pane, error) { return c.panes, nil }
func (c *fakeOps) ProcessInfo(context.Context, string) (ProcessInfo, error) {
	return ProcessInfo{}, nil
}
func (c *fakeOps) Screen(_ context.Context, _ string, lines int) (string, error) {
	c.sent = append(c.sent, fmt.Sprintf("screen %d", lines))
	return c.screen, nil
}
func (c *fakeOps) Recent(context.Context, string, int) (string, error) { return "", nil }
func (c *fakeOps) WaitStatus(context.Context, string, []string, time.Duration) error {
	return nil
}
func (c *fakeOps) RenamePane(context.Context, string, string) error { return nil }
func (c *fakeOps) Write(_ context.Context, _, text string, submit bool) error {
	if submit {
		text += " +enter"
	}
	c.sent = append(c.sent, "write "+text)
	return c.writeErr
}
func (c *fakeOps) SendKeys(_ context.Context, _ string, keys ...string) error {
	c.sent = append(c.sent, "keys "+strings.Join(keys, ","))
	return c.keysErr
}
func (c *fakeOps) Start(_ context.Context, a AgentStart) (Pane, error) {
	c.starts = append(c.starts, a)
	return Pane{ID: a.Pane}, nil
}
func (c *fakeOps) Focus(context.Context, string) (string, error)         { return "", nil }
func (c *fakeOps) Focused(context.Context, string) (bool, string, error) { return false, "", nil }

// ownNamer is an adapter with a name registry of its own: Named reports found rather than scanning its panes.
type ownNamer struct {
	*fakeOps
	found Pane
}

func (n ownNamer) Named(context.Context, string) (Pane, error) { return n.found, nil }

// The guard in front of every terminal's Prompt: a pane that runs no agent is refused as NotFound, a blocked one as
// Blocked with its Note in the message (or without one), a failed read of the pane is returned; each of them before any
// key or text. An idle agent is typed to through the adapter's own Prompt.
func TestControl(t *testing.T) {
	t.Parallel()
	readErr := errors.New("hc terminal.get: no core answered")
	for _, tc := range []struct {
		name  string
		c     *fakeOps
		check func(err error) bool
		want  string // the refusal's message; "" when the prompt goes through
	}{
		{"no agent", &fakeOps{pane: Pane{ID: "t1"}}, NotFound, "t1 runs no agent"},
		{"blocked", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "blocked",
			Note: "permission: approve Bash: ls"}}, Blocked, "t1 is blocked (permission: approve Bash: ls): typing would answer its dialog"},
		{"blocked with no note", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "blocked"}}, Blocked,
			"t1 is blocked: typing would answer its dialog"},
		{"pane read fails", &fakeOps{readErr: readErr}, func(err error) bool { return errors.Is(err, readErr) },
			readErr.Error()},
		{"idle", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "idle"}}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			began, err := Control(tc.c).Prompt(ctx, "t1", "wake", true)
			if tc.check == nil {
				if !began || err != nil {
					t.Fatalf("Prompt = began %v, %v; want it typed", began, err)
				}
				if got := tc.c.typed; len(got) != 1 || got[0] != "t1: wake" {
					t.Errorf("typed %q, want the wake through the adapter's Prompt", got)
				}
				return
			}
			if began || !tc.check(err) {
				t.Fatalf("Prompt = began %v, %v; want a refusal before any typing", began, err)
			}
			if err.Error() != tc.want {
				t.Errorf("refusal = %q, want %q", err.Error(), tc.want)
			}
			if got := tc.c.typed; len(got) != 0 {
				t.Errorf("typed %q, want nothing", got)
			}
		})
	}
}

// The guard's rule comes before the first clear key: ReplaceInput through Control reads the pane once, refuses an
// agentless, blocked or unreadable pane with nothing sent (cleared false), and on an idle agent sends the keys and then
// the text (no read between them); keys that fail send no text (cleared false), a text that fails before a byte after
// the keys is cleared true, began false.
func TestControlReplaceInput(t *testing.T) {
	t.Parallel()
	readErr := errors.New("hc terminal.get: no core answered")
	keysErr := errors.New("herdr pane.send_keys: unknown key")
	promptErr := errors.New("herdr agent.prompt: agent_blocked")
	idle := Pane{ID: "t1", Agent: "opencode", Status: "idle"}
	for _, tc := range []struct {
		name           string
		c              *fakeOps
		cleared, began bool
		err            error // nil: no error; else errors.Is it, or the predicate check
		check          func(err error) bool
		sent           []string
	}{
		{"no agent", &fakeOps{pane: Pane{ID: "t1"}}, false, false, nil, NotFound, []string{"read"}},
		{"blocked", &fakeOps{pane: Pane{ID: "t1", Agent: "opencode", Status: "blocked", Note: "question"}}, false, false,
			nil, Blocked, []string{"read"}},
		{"pane read fails", &fakeOps{readErr: readErr}, false, false, readErr, nil, []string{"read"}},
		{"idle", &fakeOps{pane: idle}, true, true, nil, nil, []string{"read", "keys esc,ctrl+u", "prompt hi"}},
		{"keys fail", &fakeOps{pane: idle, keysErr: keysErr}, false, false, keysErr, nil,
			[]string{"read", "keys esc,ctrl+u"}},
		{"text fails", &fakeOps{pane: idle, promptErr: promptErr}, true, false, promptErr, nil,
			[]string{"read", "keys esc,ctrl+u", "prompt hi"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, ok := Control(tc.c).(InputReplacer)
			if !ok {
				t.Fatal("Control's PaneControl is no InputReplacer")
			}
			cleared, began, err := r.ReplaceInput(ctx, "t1", []string{KeyEsc, KeyCtrlU}, "hi")
			if cleared != tc.cleared || began != tc.began {
				t.Errorf("ReplaceInput = cleared %v, began %v; want %v, %v", cleared, began, tc.cleared, tc.began)
			}
			switch {
			case tc.check != nil:
				if !tc.check(err) {
					t.Errorf("ReplaceInput error %v, want the guard's refusal", err)
				}
			case tc.err != nil:
				if !errors.Is(err, tc.err) {
					t.Errorf("ReplaceInput error %v, want %v", err, tc.err)
				}
			case err != nil:
				t.Errorf("ReplaceInput error %v, want none", err)
			}
			if strings.Join(tc.c.sent, " | ") != strings.Join(tc.sent, " | ") {
				t.Errorf("calls %q, want %q", tc.c.sent, tc.sent)
			}
		})
	}
}

// The answer's key set: enter, esc, the four arrows, shift+left, tab, space and the digits 1-9; nothing else (ctrl+c,
// ctrl+u, 0, two digits, a letter, a name a terminal may know, any case but its own).
func TestAnswerKey(t *testing.T) {
	t.Parallel()
	for _, k := range []string{KeyEnter, KeyEsc, KeyUp, KeyDown, KeyLeft, KeyRight, KeyShiftLeft, KeyTab, KeySpace,
		"1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		if !AnswerKey(k) {
			t.Errorf("AnswerKey(%q) false, want an answer's key", k)
		}
	}
	for _, k := range []string{"", KeyCtrlC, KeyCtrlU, "0", "10", "y", "f5", "Enter", "shift+right", "nosuchkey"} {
		if AnswerKey(k) {
			t.Errorf("AnswerKey(%q) true, want no answer's key", k)
		}
	}
}

// Answer through Control is the reverse of the prompt's rule, one read before the first key: a pane with no agent
// (NotFound), an agent at no dialog (NotBlocked, its status named), an unreadable pane, and the check's refusal send
// nothing (sent false); an agent blocked at that read gets every key in order and then the text with Enter, with no
// read between them. A check that reads the screen gets the pane's last AnswerScreen lines, read after the pane and
// before the first key; one that does not reads none. Keys that fail send no text (sent false); a text that fails after
// the keys is sent true. A bare text goes without Enter.
func TestControlAnswer(t *testing.T) {
	t.Parallel()
	readErr := errors.New("hc terminal.get: no core answered")
	keysErr := errors.New("herdr pane.send_keys: unknown key")
	writeErr := errors.New("herdr pane.send_input: gone")
	checkErr := errors.New("no text at this dialog")
	blocked := Pane{ID: "t1", Agent: "claude", Status: "blocked", Note: "question: answer: Colour?"}
	for _, tc := range []struct {
		name  string
		c     *fakeOps
		check AnswerCheck
		sent  bool
		is    func(err error) bool // nil: no error
		why   string               // the refusal's message, when it is the port's own
		calls []string
	}{
		{"no agent", &fakeOps{pane: Pane{ID: "t1"}}, nil, false, NotFound, "t1 runs no agent", []string{"read"}},
		{"idle", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "idle"}}, nil, false, NotBlocked,
			"t1 is at no dialog (idle): a key would type into its input", []string{"read"}},
		{"working", &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "working"}}, nil, false, NotBlocked,
			"t1 is at no dialog (working): a key would type into its input", []string{"read"}},
		{"no status", &fakeOps{pane: Pane{ID: "t1", Agent: "claude"}}, nil, false, NotBlocked,
			"t1 is at no dialog (no status): a key would type into its input", []string{"read"}},
		{"pane read fails", &fakeOps{readErr: readErr}, nil, false, func(err error) bool { return errors.Is(err, readErr) },
			"", []string{"read"}},
		{"check refuses", &fakeOps{pane: blocked}, func(Pane, func() (string, error)) error { return checkErr }, false,
			func(err error) bool { return errors.Is(err, checkErr) }, "", []string{"read"}},
		{"blocked", &fakeOps{pane: blocked}, func(p Pane, _ func() (string, error)) error {
			if p.Note != blocked.Note {
				return errors.New("check got another pane")
			}
			return nil
		}, true, nil, "", []string{"read", "keys down,4", "write Purple +enter"}},
		{"check reads the screen", &fakeOps{pane: blocked, screen: "4. Type something."},
			func(_ Pane, screen func() (string, error)) error {
				if text, err := screen(); err != nil || text != "4. Type something." {
					return fmt.Errorf("check read screen %q, %v", text, err)
				}
				return nil
			}, true, nil, "", []string{"read", "screen 40", "keys down,4", "write Purple +enter"}},
		{"keys fail", &fakeOps{pane: blocked, keysErr: keysErr}, nil, false,
			func(err error) bool { return errors.Is(err, keysErr) }, "", []string{"read", "keys down,4"}},
		{"text fails", &fakeOps{pane: blocked, writeErr: writeErr}, nil, true,
			func(err error) bool { return errors.Is(err, writeErr) }, "", []string{"read", "keys down,4", "write Purple +enter"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, ok := Control(tc.c).(Answerer)
			if !ok {
				t.Fatal("Control's PaneControl is no Answerer")
			}
			sent, err := a.Answer(ctx, "t1", AnswerSend{Keys: []string{KeyDown, "4"}, Text: "Purple"}, tc.check)
			if sent != tc.sent {
				t.Errorf("Answer sent %v, want %v", sent, tc.sent)
			}
			switch {
			case tc.is == nil && err != nil:
				t.Errorf("Answer error %v, want none", err)
			case tc.is != nil && !tc.is(err):
				t.Errorf("Answer error %v, want the case's", err)
			case tc.why != "" && err.Error() != tc.why:
				t.Errorf("refusal %q, want %q", err.Error(), tc.why)
			}
			if strings.Join(tc.c.sent, " | ") != strings.Join(tc.calls, " | ") {
				t.Errorf("calls %q, want %q", tc.c.sent, tc.calls)
			}
		})
	}
	// Keys alone send no text; a text alone sends no keys.
	keysOnly := &fakeOps{pane: blocked}
	if sent, err := Control(keysOnly).(Answerer).Answer(ctx, "t1", AnswerSend{Keys: []string{"1"}}, nil); !sent || err != nil ||
		strings.Join(keysOnly.sent, " | ") != "read | keys 1" {
		t.Errorf("keys alone: sent %v, %v, calls %q; want read, keys 1", sent, err, keysOnly.sent)
	}
	textOnly := &fakeOps{pane: blocked}
	if sent, err := Control(textOnly).(Answerer).Answer(ctx, "t1", AnswerSend{Text: "Purple"}, nil); !sent || err != nil ||
		strings.Join(textOnly.sent, " | ") != "read | write Purple +enter" {
		t.Errorf("text alone: sent %v, %v, calls %q; want read, the text with enter", sent, err, textOnly.sent)
	}
}

// ControlAt reads every pane as its screen shows it: an agent its terminal reads done at its kind's dialog is blocked to
// Pane, refused a prompt (Blocked, nothing typed) and given an answer's keys, the check getting the screen the status
// was read from (one screen read before the key); working at the same dialog stays at no dialog (NotBlocked, no screen
// read); idle with no dialog takes the prompt.
func TestControlAt(t *testing.T) {
	t.Parallel()
	const frame = "❯ 4. [✔] Kiwi"
	seen := func(kind, screen string) bool { return kind == "claude" && screen == frame }
	done := Pane{ID: "t1", Agent: "claude", Status: "done"}
	if p, err := ControlAt(&fakeOps{pane: done, screen: frame}, seen, nil).Pane(ctx, "t1"); err != nil || p.Status != "blocked" {
		t.Errorf("Pane at the dialog = %+v, %v; want blocked", p, err)
	}
	prompted := &fakeOps{pane: done, screen: frame}
	if began, err := ControlAt(prompted, seen, nil).Prompt(ctx, "t1", "wake", false); began || !Blocked(err) || len(prompted.typed) != 0 {
		t.Errorf("Prompt at the dialog = began %v, %v, typed %q; want Blocked, nothing typed", began, err, prompted.typed)
	}
	answered := &fakeOps{pane: done, screen: frame}
	check := func(_ Pane, screen func() (string, error)) error {
		if text, err := screen(); err != nil || text != frame {
			return fmt.Errorf("check read %q, %v", text, err)
		}
		return nil
	}
	sent, err := ControlAt(answered, seen, nil).(Answerer).Answer(ctx, "t1", AnswerSend{Keys: []string{KeyDown}}, check)
	if !sent || err != nil || strings.Join(answered.sent, " | ") != "read | screen 40 | keys down" {
		t.Errorf("Answer at the dialog = sent %v, %v, calls %q; want read, one screen read, keys down", sent, err, answered.sent)
	}
	working := &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "working"}, screen: frame}
	if sent, err := ControlAt(working, seen, nil).(Answerer).Answer(ctx, "t1", AnswerSend{Keys: []string{KeyDown}}, nil); sent ||
		!NotBlocked(err) || strings.Join(working.sent, " | ") != "read" {
		t.Errorf("Answer working at the dialog = sent %v, %v, calls %q; want NotBlocked after the read alone", sent, err,
			working.sent)
	}
	idle := &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "idle"}, screen: "❯ "}
	if began, err := ControlAt(idle, seen, nil).Prompt(ctx, "t1", "wake", false); !began || err != nil {
		t.Errorf("Prompt idle with no dialog = began %v, %v; want it typed", began, err)
	}
}

// An agent whose kind says it takes no input yet gets no byte: Prompt and ReplaceInput are refused as NoInput, its why
// in the message, after one read of its whole screen. The same agent working is not asked, and one the rule has nothing
// against takes the prompt.
func TestControlAtNoInput(t *testing.T) {
	t.Parallel()
	const blank, box = "", "┃ ready"
	rule := func(kind string, screen func() (string, error)) string {
		if text, err := screen(); kind != "opencode" || err != nil || text != blank {
			return ""
		}
		return "nothing drawn"
	}
	ops := func(status, screen string) *fakeOps {
		return &fakeOps{pane: Pane{ID: "t1", Agent: "opencode", Status: status}, screen: screen}
	}
	const why = "opencode in t1 takes no input yet (nothing drawn): the text would be lost"
	early := ops("idle", blank)
	if began, err := ControlAt(early, nil, rule).Prompt(ctx, "t1", "wake", true); began || !NoInput(err) || err.Error() != why ||
		strings.Join(early.sent, " | ") != "read | screen 200" {
		t.Errorf("Prompt before the draw = began %v, %v, calls %q; want NoInput %q after the reads alone", began, err, early.sent, why)
	}
	early = ops("idle", blank)
	cleared, began, err := ControlAt(early, nil, rule).(InputReplacer).ReplaceInput(ctx, "t1", []string{KeyCtrlU}, "wake")
	if cleared || began || !NoInput(err) || strings.Join(early.sent, " | ") != "read | screen 200" {
		t.Errorf("ReplaceInput before the draw = cleared %v, began %v, %v, calls %q; want NoInput, no key", cleared, began, err, early.sent)
	}
	for _, c := range []*fakeOps{ops("idle", box), ops("working", blank)} {
		if began, err := ControlAt(c, nil, rule).Prompt(ctx, "t1", "wake", false); !began || err != nil || len(c.typed) != 1 {
			t.Errorf("Prompt to a %s agent showing %q = began %v, %v; want it typed", c.pane.Status, c.screen, began, err)
		}
	}
}

// WithWaits: an idle agent with an open wait its hook reported refuses a prompt (Blocked, nothing typed, no screen read);
// the same agent in a pane with none takes it.
func TestWithWaits(t *testing.T) {
	t.Parallel()
	for _, open := range []string{"t1", "t2"} {
		ops := &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "idle"}, screen: "❯ "}
		c := WithWaits(ControlAt(ops, func(string, string) bool { return false }, nil), func(pane string) Wait {
			if pane == open {
				return WaitOpen
			}
			return WaitNone
		})
		began, err := c.Prompt(ctx, "t1", "wake", false)
		if waits := open == "t1"; began == waits || Blocked(err) != waits || (len(ops.typed) == 0) != waits {
			t.Errorf("a wait open in %s: Prompt = began %v, %v, typed %q", open, began, err, ops.typed)
		}
	}
}

// A terminal's own agent start survives the guard: Start is part of PaneOps.
func TestControlKeepsStart(t *testing.T) {
	t.Parallel()
	c := &fakeOps{pane: Pane{ID: "t1", Agent: "claude", Status: "idle"}}
	a := AgentStart{Pane: "t1", Kind: "claude"}
	if p, err := Control(c).Start(ctx, a); err != nil || p.ID != "t1" {
		t.Errorf("Start through the control = %+v, %v; want the terminal's start", p, err)
	}
	if len(c.starts) != 1 || c.starts[0].Pane != a.Pane || c.starts[0].Kind != a.Kind {
		t.Errorf("started %+v, want the terminal's own Start asked once", c.starts)
	}
}

// An adapter with no name registry of its own gets the label scan: the live pane labelled name whose program reports an
// agent, and NotFound for a name no live agent holds.
func TestControlNamedScansLabels(t *testing.T) {
	t.Parallel()
	c := &fakeOps{panes: []Pane{
		{ID: "t1", Label: "w1", Agent: "claude", Group: "proj"},
		{ID: "t2", Label: "w2"},
		{ID: "t3", Label: "w2", Agent: "codex"},
	}}
	got, err := Control(c).Named(ctx, "w1")
	if err != nil || got.ID != "t1" || got.Agent != "claude" || got.Group != "" {
		t.Errorf("Named w1 = %+v, %v; want t1's live agent, no group", got, err)
	}
	if got, err = Control(c).Named(ctx, "w2"); err != nil || got.ID != "t3" {
		t.Errorf("Named w2 = %+v, %v; want the pane whose live agent holds the label", got, err)
	}
	if _, err = Control(c).Named(ctx, "nobody"); !NotFound(err) || err.Error() != "no live agent is labelled nobody" {
		t.Errorf("Named nobody = %v, want NotFound and its reason", err)
	}
}

// An adapter with its own name registry keeps it: the label scan is only for a terminal without one.
func TestControlKeepsOwnNamed(t *testing.T) {
	t.Parallel()
	c := ownNamer{fakeOps: &fakeOps{panes: []Pane{{ID: "t1", Label: "w1", Agent: "claude"}}},
		found: Pane{ID: "reg:w1"}}
	if got, err := Control(c).Named(ctx, "w1"); err != nil || got.ID != "reg:w1" {
		t.Errorf("Named w1 = %+v, %v; want the adapter's own registry", got, err)
	}
}

// snapshotPanes is a Panes whose snapshot carries note (or fails with err).
type snapshotPanes struct {
	note string
	err  error
}

func (p snapshotPanes) Subscribe(context.Context) (*Stream, error) { return nil, nil }
func (p snapshotPanes) Snapshot(context.Context) (Snapshot, error) {
	return Snapshot{Note: p.note}, p.err
}

// NoteOf is the note a terminal without one of its own gets: one snapshot's Note; its error propagates.
func TestNoteOf(t *testing.T) {
	t.Parallel()
	if got, err := NoteOf(snapshotPanes{note: "newer terminal"})(ctx); err != nil || got != "newer terminal" {
		t.Errorf("NoteOf = %q, %v; want the snapshot's note", got, err)
	}
	bad := errors.New("no answer")
	if _, err := NoteOf(snapshotPanes{err: bad})(ctx); err != nil {
		if !errors.Is(err, bad) {
			t.Errorf("NoteOf over a failed snapshot = %v, want its error", err)
		}
	}
}
