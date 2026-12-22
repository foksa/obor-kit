package wire

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"obor/internal/terminal"
	"obor/internal/version"
)

// Ask is the status of the app listening on the unix socket at path.
func Ask(ctx context.Context, path string) (Status, error) {
	ans, err := ask(ctx, path, Request{Method: "status"})
	if err != nil {
		return Status{}, err
	}
	if ans.Status == nil {
		return Status{}, errors.New("no status in the answer")
	}
	return *ans.Status, nil
}

// SocketPath is the app socket of the serve of the project at root: <root>/.obor/state/serve.sock (one serve per
// project).
func SocketPath(root string) string { return filepath.Join(root, ".obor", "state", "serve.sock") }

// NewCallID is a new call's id: a repeated call id gets the app's stored reply, so every call (a CLI request, an MCP
// tool call) has its own.
func NewCallID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Verdict sends the request r (a VerdictReq, a DispatchReq, …) to the app listening at path, its envelope stamped
// with this binary's version: its reply line, or the app's refusal as the error. r's JSON is the socket line: the
// union's keys less the ones no serve reads for its method (request_test.go's drops), never a promise of the old
// bytes. The call has its method's deadline
// (callDeadline) or ctx's, the earlier; the waits a test puts on ctx (WaitsKey) replace the table and its retries'
// waits. A call its deadline ends says serve may still be working on it; an owner prompt's says more (gaveUp). A
// DeadlineReq carries that instant when it is sent, so serve lands nothing a caller that gave up would never see.
func Verdict(ctx context.Context, path string, r Req) (string, error) {
	return verdict(ctx, dialSocket(path), r)
}

// dialSocket is the one-attempt connection opener of the app's unix socket at path: a dial failure names the socket
// (dialErr).
func dialSocket(path string) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "unix", path)
		if err != nil {
			return nil, dialErr(path, err)
		}
		return c, nil
	}
}

// verdict is Verdict over open, which dials one attempt's connection: production's dials the socket at path, a test's
// an in-memory pipe (which a testing/synctest bubble can wait on).
func verdict(ctx context.Context, open func(context.Context) (net.Conn, error), r Req) (string, error) {
	method := r.Method()
	w, d := waitsFor(ctx, method)
	if dl, ok := ctx.Deadline(); ok { // ctx's earlier deadline is the one that ends the call
		if left := time.Until(dl); left < d {
			d = max(left, 0)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	if dr, ok := r.(DeadlineReq); ok {
		dr.SetDeadline(time.Now().Add(d))
	}
	// Every call names the binary that sent it: one place, so a serve that answers another version says so.
	r.Env().Version = version.Version
	b, err := json.Marshal(r)
	if err != nil {
		return "", fmt.Errorf("%s: %v", method, err)
	}
	ans, err := verdictAsk(ctx, open, Request{Method: method, Call: b}, w)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && cut(err) {
			return "", gaveUp(r, d)
		}
		return "", err
	}
	return ans.Reply, nil
}

// Indeterminate is the code of a call its deadline ended before serve answered (GaveUp): no refusal, serve may still
// complete it, and a retry with the same call id gets its first answer.
const Indeterminate = "indeterminate"

// GaveUp is a call its deadline ended before serve answered: its code Indeterminate, its Error the prose.
type GaveUp struct{ Text string }

func (g *GaveUp) Error() string { return g.Text }

// Code is GaveUp's code: Indeterminate.
func (g *GaveUp) Code() string { return Indeterminate }

// gaveUp is a call its deadline ended (GaveUp): serve may still be working on it. An owner prompt's says the send may
// have landed, and names the screen to read before retrying; a retry with the same call id gets the first answer.
func gaveUp(r Req, d time.Duration) error {
	if p, ok := r.(*OwnerPromptReq); ok {
		return &GaveUp{fmt.Sprintf("obor serve did not answer %s in %s: the send may still land; check the agent's "+
			"screen (obor read %s) before retrying — a retry with the same call id gets the first answer",
			r.Method(), d.Round(time.Millisecond), p.To)}
	}
	return &GaveUp{fmt.Sprintf("obor serve did not answer %s in %s: it may still be working on it (obor status shows "+
		"whether it landed)", r.Method(), d.Round(time.Millisecond))}
}

// Notify sends the request r once to the app listening at path, its envelope stamped with this binary's version, and
// returns its answer's error (nil: the app took it). It is not retried: a request whose effect is serve's own state in
// memory (a started request ending an agent's skew entry) recovers nothing from a serve that is not there, and starts
// run on the caller's clock. Absent: no app listens at path.
func Notify(ctx context.Context, path string, r Req) error {
	_, err := Once(ctx, path, r)
	return err
}

// Register sends a hook's one-dial request r (the inbox registration, InboxReq, or a wait, WaitReq) to the app
// listening at path: one dial, never retried, under its method's deadline (the table's Inbox, 1 s, or Wait, 500 ms; OBOR_CALL_DEADLINE or a test's WaitsKey when set) or ctx's, the earlier,
// so a stale socket or a silent serve costs the hook at most that before its own requests, whose deadlines and retries
// are their own. Its error: the app's refusal or the transport's.
func Register(ctx context.Context, path string, r Req) error {
	return register(ctx, dialSocket(path), r)
}

// register is Register over open, which dials one attempt's connection: production's dials the socket at path, a
// test's an in-memory pipe a testing/synctest bubble can wait on.
func register(ctx context.Context, open func(context.Context) (net.Conn, error), r Req) error {
	_, d := waitsFor(ctx, r.Method())
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	_, err := once(ctx, open, r)
	return err
}

// Once is Notify with the reply line: one attempt, never retried (a read such as where, whose caller decides on its
// own what a serve that is not there means). Absent: no app listens at path.
func Once(ctx context.Context, path string, r Req) (string, error) {
	return once(ctx, dialSocket(path), r)
}

// once is Once over open, which dials one attempt's connection: production's dials the socket at path, a test's an
// in-memory pipe a testing/synctest bubble can wait on.
func once(ctx context.Context, open func(context.Context) (net.Conn, error), r Req) (string, error) {
	r.Env().Version = version.Version
	b, err := json.Marshal(r)
	if err != nil {
		return "", fmt.Errorf("%s: %v", r.Method(), err)
	}
	ans, err := askOpen(ctx, open, Request{Method: r.Method(), Call: b})
	return ans.Reply, err
}

// The deadlines of the socket's callers, the table: a call is retried inside its own deadline, so a serve restart
// that ends before it loses nothing. The hooks' are under their timeouts (10 s and 15 s); status has none: a read
// fails at once.
const (
	verdictDeadline     = 15 * time.Second       // a CLI verdict, an MCP tool's call
	turnDeadline        = 8 * time.Second        // a hook's turn and SessionStart (session) calls
	stopFailureDeadline = 5 * time.Second        // the StopFailure hook's stopped call
	leadLinesDeadline   = 3 * time.Second        // the lead's lead_lines and owner_typed calls
	inboxDeadline       = 1 * time.Second        // a hook's inbox registration (Register): one attempt, never retried
	waitDeadline        = 500 * time.Millisecond // a hook's wait request (Register): one attempt, never retried
	pruneDeadline       = 90 * time.Second       // obor prune: one git call per branch, over a thousand the first time
	driveDeadline       = 75 * time.Second       // obor drive: serve answers once the new drive's lane is prepared (its wait: a minute)
)

// StartDeadline is an agent start's caller deadline (agent_start: obor web's start, its one owner of the number): past
// serve's own minute on a request's effect (app's requestTimeout), which outlasts the launcher's waits for a placed
// shell and a busy start, so a start that places a pane and waits for its shell and its agent answers in the one
// call; a call it ends is indeterminate, and a retry with the same call id gets serve's first answer.
const StartDeadline = 65 * time.Second

// ownerPromptDeadline is an owner prompt's caller deadline: terminal.OwnerPromptDeadline, above serve's own bound and
// so above every terminal's send bound, so a send the terminal still holds reaches it first.
var ownerPromptDeadline = terminal.OwnerPromptDeadline()

// The retries' production waits: a call waits RetryWait between attempts, and none starts later than Margin before
// its deadline, so the last attempt still has time to be answered.
const (
	askRetryWait = 500 * time.Millisecond
	askMargin    = 200 * time.Millisecond
)

// Waits are a call's deadlines, its retry wait and the margin before its deadline: the production table below, or the
// shorter ones a test puts on a call's context under WaitsKey, so a serve restart it wants to survive costs it tens of
// milliseconds instead of seconds.
type Waits struct {
	Verdict, Turn, StopFailure, LeadLines, Inbox, Wait, Prune, Drive, OwnerPrompt, Start time.Duration
	RetryWait, Margin                                                                    time.Duration
}

// WaitsKey is the context key of a call's waits: a test gives one call short ones with
// context.WithValue(ctx, WaitsKey{}, Waits{…}); production never sets it.
type WaitsKey struct{}

// waits is the production table: the deadlines above with the retries' waits.
var waits = Waits{
	Verdict:     verdictDeadline,
	Turn:        turnDeadline,
	StopFailure: stopFailureDeadline,
	LeadLines:   leadLinesDeadline,
	Inbox:       inboxDeadline,
	Wait:        waitDeadline,
	Prune:       pruneDeadline,
	Drive:       driveDeadline,
	OwnerPrompt: ownerPromptDeadline,
	Start:       StartDeadline,
	RetryWait:   askRetryWait,
	Margin:      askMargin,
}

// deadline is a method's deadline in w's table.
func (w Waits) deadline(method string) time.Duration {
	switch method {
	case MethodTurn, MethodSession:
		return w.Turn
	case MethodStopped:
		return w.StopFailure
	case MethodLeadLines, MethodOwnerTyped:
		return w.LeadLines
	case MethodInbox:
		return w.Inbox
	case MethodWait:
		return w.Wait
	case MethodPrune:
		return w.Prune
	case MethodDrive:
		return w.Drive
	case MethodOwnerPrompt:
		return w.OwnerPrompt
	case MethodAgentStart:
		return w.Start
	}
	return w.Verdict
}

// waitsFor is a call's waits and its method's deadline: the short ones a test put on ctx, else the production table.
func waitsFor(ctx context.Context, method string) (Waits, time.Duration) {
	if w, ok := ctx.Value(WaitsKey{}).(Waits); ok {
		return w, w.deadline(method)
	}
	return waits, callDeadline(method)
}

// callDeadline is method's deadline: OBOR_CALL_DEADLINE when it is set to a positive number of seconds, else the
// production table above.
func callDeadline(method string) time.Duration {
	if s := os.Getenv("OBOR_CALL_DEADLINE"); s != "" {
		if secs, err := strconv.ParseFloat(s, 64); err == nil && secs > 0 {
			return time.Duration(secs * float64(time.Second))
		}
	}
	return waits.deadline(method)
}

// ask sends req once to the app socket at path and reads its answer; an answer's error is the error. It is not
// retried: obor status reports a serve that is not there at once.
func ask(ctx context.Context, path string, req Request) (Answer, error) {
	return askOnce(ctx, path, req)
}

// verdictAsk is ask for a verdict's request (a CLI verdict, an MCP tool's, a hook's: task_done, job_next, turn …),
// retried until ctx's deadline less w.Margin while it cannot have done harm: a refused or missing socket carried
// nothing (serve binds only once its project is loaded, so a restart is a socket not there yet), and a reply lost
// after the request was written is sent again with the same call id, which the app's stored reply answers
// (docs/state-model.md, class F). Any other error, the app's refusal included, is returned at once.
func verdictAsk(ctx context.Context, open func(context.Context) (net.Conn, error), req Request, w Waits) (Answer, error) {
	last := time.Now().Add(-w.Margin) // no deadline: one attempt
	if d, ok := ctx.Deadline(); ok {
		last = d.Add(-w.Margin)
	}
	for {
		ans, err := askOpen(ctx, open, req)
		if err == nil || ctx.Err() != nil || !(absent(err) || lostReply(err)) {
			return ans, err
		}
		wait := min(w.RetryWait, time.Until(last))
		if wait <= 0 {
			return Answer{}, err
		}
		select {
		case <-ctx.Done():
			return Answer{}, err
		case <-time.After(wait):
		}
	}
}

// lostReply is a transport failure that may follow an app which recorded the call and then went away unanswered: the
// connection closed before a line, reset, or a write to a connection the app has closed (EPIPE: a serve that went away
// between the dial and the request). The call is sent again with its call id, which the app's stored reply
// answers.
func lostReply(err error) bool {
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, io.EOF)
}

// absent is a request that certainly did not land: the dial was refused or the socket missing (no serve, or one that
// has not loaded its project yet: it binds after its replay).
func absent(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT)
}

// Absent: err is a call that certainly did not land (absent(): no serve is listening): a caller may then leave a
// record to the agent's own hook (a Claude start's session: its SessionStart hook records it anyway).
func Absent(err error) bool { return absent(err) }

// Permission: err is a dial refused for permission (EPERM or EACCES, e.g. a sandbox blocking the socket): not a
// missing listener, so callers report an error instead of "serve: down".
func Permission(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) || errors.Is(err, os.ErrPermission)
}

// dialErr wraps a dial failure of serve's socket at path: a permission refusal names the socket instead of claiming
// serve is not running; any other dial error keeps "obor serve is not running".
func dialErr(path string, err error) error {
	if Permission(err) {
		return fmt.Errorf("serve socket %s could not be opened (permission): %w", path, err)
	}
	return fmt.Errorf("obor serve is not running (%w)", err)
}

// cut is a transport failure the call's own deadline caused: ctx closed the connection under the read (net.ErrClosed,
// "use of closed network connection"; io.ErrClosedPipe on an in-memory pipe) or ended the dial. A verdict maps it to
// the deadline's own line.
func cut(err error) bool {
	return errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, os.ErrDeadlineExceeded) ||
		errors.Is(err, context.DeadlineExceeded)
}

// askOnce is one request on its own connection; see ask.
func askOnce(ctx context.Context, path string, req Request) (Answer, error) {
	return askOpen(ctx, dialSocket(path), req)
}

// askOpen is one request on the connection open makes; see ask.
func askOpen(ctx context.Context, open func(context.Context) (net.Conn, error), req Request) (Answer, error) {
	// A caller with no deadline still has one; a caller's own (a verdict's table) is its own.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, verdictDeadline)
		defer cancel()
	}
	c, err := open(ctx)
	if err != nil {
		return Answer{}, err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	b, _ := json.Marshal(req) // strings only: cannot fail
	if _, err := c.Write(append(b, '\n')); err != nil {
		return Answer{}, err
	}
	b, err = bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return Answer{}, err
	}
	var ans Answer
	if err := json.Unmarshal(b, &ans); err != nil {
		return Answer{}, err
	}
	switch {
	case ans.Error != "" && ans.Code != "":
		return Answer{}, &Refusal{Code: ans.Code, Text: ans.Error}
	case ans.Error != "":
		return Answer{}, errors.New(ans.Error)
	}
	return ans, nil
}
