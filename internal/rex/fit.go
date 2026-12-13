package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"

	"obor/internal/app/port"
	"obor/internal/project"
)

var _ port.PaneSizer = (*Client)(nil)

// OwnerFor is how long an owner script stays (`rex do --for`): a Fit held longer than this ends with it, and the block
// passes back to the client in line.
const OwnerFor = "168h"

// FitPoll is how often a Fit reads the block's size until the owner's size applies.
const FitPoll = 100 * time.Millisecond

// ownerLua is a long-lived client that owns a block at a size (docs/research/console-probes-reflow.md): attached to
// the block's session (`rex do -s`), it takes the block (session.own_block take), asks for its size (the terminal
// block's resize) and stays connected while it listens for an event, until OwnerFor or its end.
const ownerLua = `
local a = rex.args
rex.call("session.own_block", {session_id = a.sid, block_ids = {a.bid}, mode = "take"})
rex.call("com.superlogical.terminal.resize", {session_id = a.sid, block_id = a.bid, args = {columns = a.cols, rows = a.rows}})
rex.on("block_owner_changed", function(e) end)
`

// ownerArgs are the owner script's rex.args: the block's session and id, the size it asks for.
type ownerArgs struct {
	Session string `json:"sid"`
	Block   string `json:"bid"`
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
}

// Fit holds the block at cols×rows (port.PaneSizer): an owner script of that size (ownerLua, `rex do -s <session>
// --for OwnerFor -e`). A Rex block follows its owner's size, and the terminal block's resize from a per-call client is
// dropped while another client (the Rex app) owns it, so the size is held by owning the block: the owner's Rex window
// shows the block at this size too while it is held. Fit returns once the block's size (the size method) is cols×rows.
// Resize starts an owner of the new size, then ends the old one; Release starts one of the given size, then ends it:
// the block passes back to the client in line that claimed it last (the Rex app, at its own size), and with none in
// line keeps the given size.
func (cl *Client) Fit(ctx context.Context, pane string, cols, rows int) (port.PaneFit, error) {
	a, err := cl.find(ctx, pane)
	if err != nil {
		return nil, err
	}
	f := &ownerFit{cl: cl, session: a.Session, block: pane}
	if err := f.take(ctx, cols, rows); err != nil {
		return nil, err
	}
	return f, nil
}

// ownerFit is one block's held owner script; stop ends it.
type ownerFit struct {
	cl             *Client
	session, block string
	mu             sync.Mutex
	stop           context.CancelFunc
}

// take starts an owner script of cols×rows, waits within ctx until the block's size is that, then ends the owner it
// replaces. An owner that exits first is refused with its stderr's line.
func (f *ownerFit) take(ctx context.Context, cols, rows int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	const op = "do " + Terminal + ".resize"
	args, _ := json.Marshal(ownerArgs{Session: f.session, Block: f.block, Cols: cols, Rows: rows})
	octx, stop := context.WithCancel(context.Background())
	cmd, err := f.cl.command(octx, op, "do", "-s", f.session, "--for", OwnerFor, "-e", ownerLua,
		"--args", string(args))
	if err != nil {
		stop()
		return err
	}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		stop()
		return &Error{Op: op, Msg: "rex did not start: " + err.Error()}
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t := time.NewTicker(FitPoll)
	defer t.Stop()
	for {
		var sz struct {
			Columns int `json:"columns"`
			Rows    int `json:"rows"`
		}
		if err := f.cl.call(ctx, &sz, Terminal+".size", blockParams(f.session, f.block, nil)); err != nil {
			stop()
			return err
		}
		if sz.Columns == cols && sz.Rows == rows {
			break
		}
		select {
		case <-done:
			stop()
			msg := "the owner script ended"
			if l := project.FirstLine(strings.TrimSpace(stderr.String())); l != "" {
				msg += ": " + l
			}
			return &Error{Op: op, Msg: msg}
		case <-ctx.Done():
			stop()
			return &Error{Op: op, Msg: fmt.Sprintf("the block is not %dx%d before %v", cols, rows, ctx.Err())}
		case <-t.C:
		}
	}
	if f.stop != nil {
		f.stop()
	}
	f.stop = stop
	return nil
}

// Resize holds the block at cols×rows: an owner of that size takes it from the one holding it.
func (f *ownerFit) Resize(ctx context.Context, cols, rows int) error { return f.take(ctx, cols, rows) }

// Release takes the block at cols×rows, then ends that owner too (Fit).
func (f *ownerFit) Release(ctx context.Context, cols, rows int) error {
	err := f.take(ctx, cols, rows)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stop != nil {
		f.stop()
		f.stop = nil
	}
	return err
}
