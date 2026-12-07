package hc

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/shellpane"
	"obor/internal/project"
	"obor/internal/terminal"
)

// SendBound is how long a terminal.send may take: hc pastes the text only after a person's unsent draft is sent or
// cleared, up to its draft_wait of 60 s (hc's config, the person's: obor leaves it as it is), else after a quiet
// pause (a send to an idle agent answered in under 1.6 s, one that starts no turn in about 5 s). It is the hc
// descriptor's own bound, which serve's and the caller's owner-prompt deadlines outlast.
const SendBound = terminal.HCSendBound

// Prompt types text to the agent in pane (port.Prompter): terminal.send without force, which hc refuses with kind
// blocked when the agent reported a dialog in the meantime (port.Blocked). clear: ctrl+u clears the input first (a send
// appends to what is already typed there). began is false only when nothing was typed: a refusal (hc's answer), or a
// request that never went out; a send whose answer never came (the connection went, or SendBound passed) may have typed.
//
// hc types into whatever runs in the pane: the guard in front of every terminal's Prompt read the pane first (its agent,
// its blocked status). An agent that exits between that read and this send gets the text at its shell. herdr makes the
// read and the send one call (agent.prompt); hc would need a send refused unless the program reports a status, an
// upstream ask.
func (cl *Client) Prompt(ctx context.Context, pane, text string, clear bool) (bool, error) {
	if clear {
		if err := cl.SendKeys(ctx, pane, port.KeyCtrlU); err != nil {
			return false, err
		}
	}
	if err := cl.send(ctx, pane, text, false); err != nil {
		var e *Error
		return errors.As(err, &e) && e.sent && e.Kind == "", err
	}
	return true, nil
}

// send is terminal.send of text to pane, bounded by SendBound: pasted, then Enter. force types at a blocked program
// too.
func (cl *Client) send(ctx context.Context, pane, text string, force bool) error {
	p := map[string]any{"terminal": pane, "text": text}
	if force {
		p["force"] = true
	}
	return cl.doFor(ctx, "terminal.send", SendBound, func(ctx context.Context, s *session) error {
		return s.call(ctx, "terminal.send", p, nil)
	})
}

// Write types text into pane, whatever runs there: with submit, terminal.send with force (a dialog gets it too), the
// text pasted, then Enter; without, typeBare, the text alone.
func (cl *Client) Write(ctx context.Context, pane, text string, submit bool) error {
	if submit {
		return cl.send(ctx, pane, text, true)
	}
	return cl.typeBare(ctx, pane, text)
}

// pasteStart and pasteEnd frame a bracketed paste; pasteOn and pasteOff are the mode's set and reset, as a first paint
// carries them (it resets every mode, then sets the program's).
const (
	pasteStart, pasteEnd = "\x1b[200~", "\x1b[201~"
	pasteOn, pasteOff    = "\x1b[?2004h", "\x1b[?2004l"
)

// typeBare types text into pane with no Enter (terminal.send presses one after every text): terminal.attach as a
// viewer that types (no observe) at the terminal's own size (terminal.get's: nothing is resized), the text as DATA on
// its channel, the bytes a person's terminal sends for it, exact (case and all); then CLOSE, and the core's CLOSE back
// says it took them. A text with a newline goes as one bracketed paste (its newlines as CR, as a terminal emulator
// pastes them), so no line goes before the rest; a program whose first paint leaves bracketed paste off gets none of
// it, since each newline would be its Enter. That refusal, and one of a text with an escape byte (it could end the
// paste or press a key), come before anything is sent (port.Unsent).
func (cl *Client) typeBare(ctx context.Context, pane, text string) error {
	refuse := func(why string) error {
		return &Error{Op: "terminal.attach", Msg: why + ", nothing typed: " + project.FirstLine(text), unsent: true}
	}
	if strings.ContainsRune(text, 0x1b) {
		return refuse("a text with an escape byte")
	}
	if text == "" {
		return nil
	}
	rec, err := cl.live(ctx, pane)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, shellpane.Timeout(cl.Timeout))
	defer cancel()
	c, err := cl.dial(ctx, "terminal.attach")
	if err != nil {
		return err
	}
	defer c.Close()
	context.AfterFunc(ctx, func() { c.Close() })
	if d, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(d)
	}
	r := bufio.NewReader(c)
	ch, err := attachFramed(ctx, c, r, map[string]any{"terminal": rec.Address, "cols": rec.Cols, "rows": rec.Rows})
	if err != nil {
		return err
	}
	paint, err := channelData(ctx, r, ch)
	if err != nil {
		return err
	}
	b := []byte(text)
	if strings.Contains(text, "\n") {
		if bytes.LastIndex(paint, []byte(pasteOn)) <= bytes.LastIndex(paint, []byte(pasteOff)) {
			return refuse("a text with a newline into a program that takes no bracketed paste (each newline would " +
				"be its Enter)")
		}
		b = []byte(pasteStart + strings.ReplaceAll(text, "\n", "\r") + pasteEnd)
	}
	if err := writeFrame(c, ch, frameData, b); err != nil {
		e := connError(ctx, "terminal.attach", err)
		e.sent = true
		return e
	}
	if err := writeFrame(c, ch, frameClose, nil); err != nil {
		e := connError(ctx, "terminal.attach", err)
		e.sent = true
		return e
	}
	for {
		got, kind, _, err := readFrame(r)
		if err != nil {
			e := connError(ctx, "terminal.attach", err)
			e.sent = true
			return e
		}
		if got == ch && kind == frameClose {
			return nil
		}
	}
}

// channelData is the payload of the first DATA on channel ch (an attach's first paint); a CLOSE on ch before it is
// the terminal's end.
func channelData(ctx context.Context, r *bufio.Reader, ch uint32) ([]byte, error) {
	for {
		got, kind, payload, err := readFrame(r)
		if err != nil {
			return nil, connError(ctx, "terminal.attach", err)
		}
		switch {
		case got != ch:
		case kind == frameData:
			return payload, nil
		case kind == frameClose:
			return nil, &Error{Op: "terminal.attach", Kind: "not_found", Msg: "the terminal ended: " + string(payload)}
		}
	}
}

// keyNames is obor's key names (port.Keys) as hc's.
var keyNames = map[string]string{port.KeyEnter: "enter", port.KeyEsc: "esc", port.KeyCtrlC: "ctrl+c", port.KeyCtrlU: "ctrl+u",
	port.KeyNewline: "ctrl+j"}

// hcKeys is keys in hc's names: obor's names mapped (keyNames), any other (a digit, a kind's own key) lowercased. hc
// reads a key name without its case (`L` presses l), so no key is told from another by case.
func hcKeys(keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if h, ok := keyNames[k]; ok {
			k = h
		}
		out = append(out, strings.ToLower(k))
	}
	return out
}

// SendKeys is terminal.keys: keys (obor's names) pressed in pane, whatever runs there.
func (cl *Client) SendKeys(ctx context.Context, pane string, keys ...string) error {
	return cl.call(ctx, nil, "terminal.keys", map[string]any{"terminal": pane, "keys": hcKeys(keys)})
}

// RenamePane sets pane's obor.agent label (terminal.label); label "" removes it.
func (cl *Client) RenamePane(ctx context.Context, pane, label string) error {
	return cl.label(ctx, pane, map[string]string{LabelAgent: label})
}

// label is terminal.label: each of labels set on pane, a "" value removing that label.
func (cl *Client) label(ctx context.Context, pane string, labels map[string]string) error {
	return cl.call(ctx, nil, "terminal.label", map[string]any{"terminal": pane, "labels": labels})
}

// WaitStatus waits up to timeout for the agent in pane to be in one of until: shellpane's wait on its own
// subscription to the core (Panes, no Core: it only dials). A lost connection (no line for HeartbeatLost) is
// NotRunning.
func (cl *Client) WaitStatus(ctx context.Context, pane string, until []string, timeout time.Duration) error {
	return shellpane.WaitStatus(ctx, "hc", Panes{C: cl}, pane, until, timeout)
}
