package wire

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/terminal"
)

// OBOR_CALL_DEADLINE, in seconds (fractions allowed), is every method's deadline when set; unset or no
// number, the table's own. The table's rows are the values, not the constants: a changed constant is a changed
// deadline here, before any call waits on it. A dispatch (a move is one), a drop and a drive have the verdict deadline:
// serve answers them at once and stops the worker in its merge loop.
func TestCallDeadline(t *testing.T) {
	for _, c := range []struct {
		env, method string
		want        time.Duration
	}{
		{"", MethodAccept, 15 * time.Second},
		{"", MethodSendback, 15 * time.Second},
		{"", MethodTurn, 8 * time.Second},
		{"", MethodSession, 8 * time.Second},
		{"", MethodStopped, 5 * time.Second},
		{"", MethodLeadLines, 3 * time.Second},   // under OpenCode's 5 s hook timeout
		{"", MethodInbox, 1 * time.Second},       // one attempt before the hook's own requests (Register)
		{"", MethodWait, 500 * time.Millisecond}, // last in each turn hook, inside its timeout
		{"", MethodDispatch, 15 * time.Second},
		{"", MethodDrop, 15 * time.Second},
		{"", MethodPrune, 90 * time.Second},
		{"", MethodDrive, 75 * time.Second},       // serve holds its reply for the new drive's lane
		{"", MethodOwnerPrompt, 80 * time.Second}, // above serve's bound and every terminal's send bound
		{"", MethodAgentStart, 65 * time.Second},  // above serve's minute on a start's effect (obor web's start too)
		{"0.2", MethodAccept, 200 * time.Millisecond},
		{"0.2", MethodTurn, 200 * time.Millisecond},
		{"0.2", MethodStopped, 200 * time.Millisecond},
		{"0.2", MethodDrive, 200 * time.Millisecond},
		{"0.2", MethodOwnerPrompt, 200 * time.Millisecond},
		{"bogus", MethodAccept, 15 * time.Second},
	} {
		t.Setenv("OBOR_CALL_DEADLINE", c.env)
		if got := callDeadline(c.method); got != c.want {
			t.Errorf("OBOR_CALL_DEADLINE=%q: callDeadline(%s) = %v, want %v", c.env, c.method, got, c.want)
		}
	}
}

// The retries' production waits, by value: a test that needs shorter ones puts its Waits on the call's context
// (WaitsKey), and this is where a changed constant is seen.
func TestRetryWaits(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want time.Duration
	}{
		{"the retry wait", waits.RetryWait, 500 * time.Millisecond},
		{"the margin", waits.Margin, 200 * time.Millisecond},
	} {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

// A test's Waits on the context are the call's: its own table's deadline for the method, not OBOR_CALL_DEADLINE's nor
// the production table's. Production sets none, and gets the table.
func TestWaitsOnContext(t *testing.T) {
	short := Waits{
		Verdict: 1 * time.Second, Turn: 60 * time.Millisecond, StopFailure: 40 * time.Millisecond,
		LeadLines: 30 * time.Millisecond, Prune: 900 * time.Millisecond, Drive: 70 * time.Millisecond,
		OwnerPrompt: 80 * time.Millisecond, Start: 90 * time.Millisecond, RetryWait: 5 * time.Millisecond,
		Margin: 2 * time.Millisecond,
	}
	ctx := context.WithValue(context.Background(), WaitsKey{}, short)
	for _, c := range []struct {
		method string
		want   time.Duration
	}{
		{MethodAccept, 1 * time.Second},
		{MethodTurn, 60 * time.Millisecond},
		{MethodStopped, 40 * time.Millisecond},
		{MethodLeadLines, 30 * time.Millisecond},
		{MethodPrune, 900 * time.Millisecond},
		{MethodDrive, 70 * time.Millisecond},
		{MethodOwnerPrompt, 80 * time.Millisecond},
		{MethodAgentStart, 90 * time.Millisecond},
	} {
		if w, d := waitsFor(ctx, c.method); w != short || d != c.want {
			t.Errorf("waitsFor(%s) under a test's waits = %+v, %v; want %+v's %v", c.method, w, d, short, c.want)
		}
	}
	t.Setenv("OBOR_CALL_DEADLINE", "0.2") // the environment's deadline is the production knob; a test's waits are its own
	if w, d := waitsFor(ctx, MethodAccept); w != short || d != time.Second {
		t.Errorf("with OBOR_CALL_DEADLINE set: waitsFor = %+v, %v; want the context's %+v and 1s", w, d, short)
	}
	t.Setenv("OBOR_CALL_DEADLINE", "")
	if w, d := waitsFor(context.Background(), MethodAccept); w != waits || d != verdictDeadline {
		t.Errorf("without a test's waits: waitsFor = %+v, %v; want the production table and %v", w, d, verdictDeadline)
	}
}

// A verdict its deadline ends says serve may still be working on it, naming the method and the deadline: its
// transport failure ("use of closed network connection") is not a thing a caller can act on.
func TestVerdictDeadlineLine(t *testing.T) {
	dir, err := os.MkdirTemp("", "wire") // a short dir: a unix socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := dir + "/serve.sock"
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := ln.Accept() // accepted, never answered
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	t.Setenv("OBOR_CALL_DEADLINE", "0.2")
	for _, r := range []Req{&DispatchReq{}, &DropReq{}, &DriveReq{}} {
		method := r.Method()
		_, err := Verdict(context.Background(), sock, r)
		if err == nil {
			t.Fatalf("Verdict(%s) answered from a socket that never does", method)
		}
		want := "obor serve did not answer " + method + " in 200ms: it may still be working on it (obor status shows whether it landed)"
		if err.Error() != want {
			t.Errorf("Verdict(%s) error = %q, want %q", method, err, want)
		}
		if g := (*GaveUp)(nil); !errors.As(err, &g) || g.Code() != Indeterminate {
			t.Errorf("Verdict(%s) error %T, want a *GaveUp, code %q", method, err, Indeterminate)
		}
		if strings.Contains(err.Error(), "closed network connection") {
			t.Errorf("Verdict(%s) error carries the transport's text: %q", method, err)
		}
	}
}

// An owner prompt's caller outlasts a slow send (a reply 65 s after the request, above the old 15 s default and under
// every bound, is the caller's to read, not a deadline line) and, when it does give up first, says the send may still
// land and names the screen to read before retrying: a retry with the same call id gets the first answer.
func TestOwnerPromptDeadline(t *testing.T) {
	if ownerPromptDeadline != terminal.OwnerPromptDeadline() || ownerPromptDeadline <= terminal.OwnerPromptTimeout() ||
		ownerPromptDeadline <= terminal.HCSendBound {
		t.Fatalf("precondition: the owner prompt deadline %s, serve's bound %s, hc's send bound %s; want the caller's "+
			"the longest", ownerPromptDeadline, terminal.OwnerPromptTimeout(), terminal.HCSendBound)
	}
	call := func() *OwnerPromptReq {
		return &OwnerPromptReq{Envelope: Envelope{Root: "/p", CallID: "o1"}, To: "pj-lead", Text: "hi", Source: PromptCLI}
	}
	t.Run("under the bound", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer server.Close()
				if _, err := bufio.NewReader(server).ReadBytes('\n'); err != nil {
					return
				}
				time.Sleep(65 * time.Second)
				_, _ = server.Write([]byte(`{"reply":"PROMPTED pj-lead (typed into pane w1:p1)"}` + "\n"))
			}()
			const want = "PROMPTED pj-lead (typed into pane w1:p1)"
			got, err := verdict(context.Background(), oneConn(client), call())
			if err != nil || got != want {
				t.Errorf("an owner prompt answered 65 s on: %q, %v; want %q", got, err, want)
			}
			<-done // the fake terminal's send, even when the old deadline ended the call first
		})
	})
	t.Run("gave up", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer server.Close()
				if _, err := bufio.NewReader(server).ReadBytes('\n'); err != nil {
					return
				}
				_, _ = io.Copy(io.Discard, server) // no answer: the caller gives up first
			}()
			_, err := verdict(context.Background(), oneConn(client), call())
			want := "obor serve did not answer owner_prompt in 1m20s: the send may still land; check the agent's screen " +
				"(obor read pj-lead) before retrying — a retry with the same call id gets the first answer"
			if err == nil || err.Error() != want {
				t.Errorf("an owner prompt the caller gave up on: %v; want %q", err, want)
			}
			if g := (*GaveUp)(nil); !errors.As(err, &g) || g.Code() != Indeterminate {
				t.Errorf("an owner prompt the caller gave up on: %T, want a *GaveUp, code %q", err, Indeterminate)
			}
			<-done // the caller closed the connection under the fake server's read
		})
	})
}

// A start's caller outlasts the verdict deadline (RV-337 #1): with the table shortened (a tenth of a second for the
// verdict's 15 s, the start's own scaled alike), a start serve answers past the verdict deadline returns its reply, not
// an indeterminate call, a normal start and a fresh one alike (the same request).
func TestAgentStartDeadline(t *testing.T) {
	short := Waits{Verdict: 150 * time.Millisecond, Start: 650 * time.Millisecond,
		RetryWait: 5 * time.Millisecond, Margin: 2 * time.Millisecond}
	const answerAfter = 300 * time.Millisecond
	if answerAfter <= short.Verdict || answerAfter >= short.Start {
		t.Fatalf("precondition: the answer %s after the call, want it past the verdict deadline %s and under the "+
			"start's %s", answerAfter, short.Verdict, short.Start)
	}
	for _, fresh := range []bool{false, true} {
		t.Run(fmt.Sprintf("fresh=%t", fresh), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, server := net.Pipe()
				defer client.Close()
				done := make(chan struct{})
				go func() {
					defer close(done)
					defer server.Close()
					if _, err := bufio.NewReader(server).ReadBytes('\n'); err != nil {
						return
					}
					time.Sleep(answerAfter)
					_, _ = server.Write([]byte(`{"reply":"RESTARTED pj-lead (pane w1:p1, session s1)"}` + "\n"))
				}()
				const want = "RESTARTED pj-lead (pane w1:p1, session s1)"
				r := &AgentStartReq{Envelope: Envelope{Root: "/p", Agent: "pj-lead", CallID: "s1"}, Source: PromptWeb,
					Fresh: fresh}
				got, err := verdict(context.WithValue(context.Background(), WaitsKey{}, short), oneConn(client), r)
				if err != nil || got != want {
					t.Errorf("a start answered %s on: %q, %v; want %q", answerAfter, got, err, want)
				}
				<-done
			})
		})
	}
}

// oneConn is a verdict's connection opener on c: an in-memory pipe a testing/synctest bubble can wait on.
func oneConn(c net.Conn) func(context.Context) (net.Conn, error) {
	return func(context.Context) (net.Conn, error) { return c, nil }
}

// A lead_lines verdict names the instant its call ends, so serve records what it hands only while the hook that
// asked still waits: the method's own deadline from now, or ctx's earlier one.
func TestVerdictStampsLeadLinesDeadline(t *testing.T) {
	dir, err := os.MkdirTemp("", "wire") // a short dir: a unix socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := dir + "/serve.sock"
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = bufio.NewReader(c).ReadString('\n') // the request first: a reply before it lands can be lost to EPIPE
			_, _ = c.Write([]byte(`{"reply":"[obor other] hi"}` + "\n"))
			c.Close()
		}
	}()
	t.Setenv("OBOR_CALL_DEADLINE", "")
	// Each row gets its own ctx at its call: the deadline is measured from that call's start, not the first row's.
	for _, c := range []struct {
		name    string
		timeout time.Duration // 0: no ctx deadline
		want    time.Duration
	}{
		{"the method's deadline", 0, leadLinesDeadline},
		{"ctx's earlier deadline", time.Second, time.Second},
	} {
		ctx := context.Background()
		cancel := func() {}
		if c.timeout > 0 {
			ctx, cancel = context.WithTimeout(ctx, c.timeout)
		}
		r := &LeadLinesReq{}
		at := time.Now()
		got, err := Verdict(ctx, sock, r)
		cancel()
		if err != nil || got != "[obor other] hi" {
			t.Fatalf("%s: %q, %v", c.name, got, err)
		}
		if d := time.UnixMilli(r.UntilMS).Sub(at); d < c.want-250*time.Millisecond || d > c.want+250*time.Millisecond {
			t.Errorf("%s: the request's deadline is %s from now, want %s", c.name, d, c.want)
		}
	}
}

// A hook's inbox registration is one attempt, never retried, bounded by its deadline: a serve that accepts the
// request and never answers costs the caller exactly inboxDeadline (a fake clock, so no wall-clock wait), and the
// connection is closed when it gives up.
func TestRegisterIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client, server := net.Pipe()
		defer client.Close()
		dials := 0
		gotLine := make(chan string, 1)
		serverDone := make(chan struct{})
		go func() {
			defer close(serverDone)
			defer server.Close()
			br := bufio.NewReader(server)
			b, err := br.ReadBytes('\n')
			if err != nil {
				t.Errorf("serve reading the registration: %v", err)
				return
			}
			gotLine <- string(b)
			_, _ = io.Copy(io.Discard, br) // never answers, holds the connection until the caller drops it
		}()
		r := &InboxReq{Envelope: Envelope{Root: "/p", Agent: "ag", Role: "worker", CallID: "c1"}, Session: "s1"}
		start := time.Now()
		err := register(context.Background(), func(context.Context) (net.Conn, error) {
			dials++
			return client, nil
		}, r)
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("Register answered from a serve that never replies")
		}
		if dials != 1 {
			t.Errorf("Register dialed %d times, want 1 (one attempt, never retried)", dials)
		}
		if elapsed != inboxDeadline {
			t.Errorf("Register gave up after %v, want its deadline %v", elapsed, inboxDeadline)
		}
		if got := <-gotLine; !strings.Contains(got, `"method":"inbox"`) {
			t.Errorf("serve got %q; want the inbox registration", got)
		}
		<-serverDone
	})
}

// Notify makes one request: a request whose effect is serve's memory recovers nothing from a retry, and a caller's
// start is not held up by a serve that is not there. A connection that ends before its answer is the retry class a
// verdict is sent again on; Notify answers that error instead.
func TestNotifySendsOnce(t *testing.T) {
	t.Parallel()
	dir, err := os.MkdirTemp("", "wire") // a short dir: a unix socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := dir + "/serve.sock"
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	conns := 0
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns++
			mu.Unlock()
			c.Close() // a reply lost before its answer: what a verdict sends again
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := Notify(ctx, sock, StartedRequest("/p", "ag")); err == nil {
		t.Fatal("Notify answered from a socket that closed without a reply")
	}
	mu.Lock()
	got := conns
	mu.Unlock()
	if got != 1 {
		t.Errorf("Notify made %d requests, want 1 (it is not retried)", got)
	}
}

// A verdict is retried for the transport failures that carried nothing (the socket is not there) or may have
// carried the call to a serve that then went away (a connection closed before its line: a reset, an EOF, and the EPIPE
// of a write to a connection the app closed). Any other failure is the app's answer and is not retried.
func TestRetryClasses(t *testing.T) {
	t.Parallel()
	write := func(err error) error {
		return &net.OpError{Op: "write", Net: "unix", Err: os.NewSyscallError("write", err)}
	}
	for _, c := range []struct {
		name         string
		err          error
		absent, lost bool
	}{
		{"a refused dial", &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, true, false},
		{"a missing socket", &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.ENOENT)}, true, false},
		{"a reset connection", write(syscall.ECONNRESET), false, true},
		{"a closed connection", write(syscall.EPIPE), false, true},
		{"an ended stream", write(io.EOF), false, true},
		{"a refused write", write(syscall.EACCES), false, false},
	} {
		if got := absent(c.err); got != c.absent {
			t.Errorf("%s: absent = %v, want %v", c.name, got, c.absent)
		}
		if got := lostReply(c.err); got != c.lost {
			t.Errorf("%s: lostReply = %v, want %v", c.name, got, c.lost)
		}
	}
}

// A dial refused for permission (EPERM/EACCES) is classified as Permission and names the socket instead of claiming
// serve is not running; no-listener dials (ENOENT, ECONNREFUSED) stay Absent and "obor serve is not running".
func TestDialErr(t *testing.T) {
	t.Parallel()
	const sock = "/work/pj/.obor/state/serve.sock"
	dial := func(err error) error {
		return &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", err)}
	}
	for _, c := range []struct {
		name              string
		raw               error
		wantPerm, wantAbs bool
		wantPrefix        string
	}{
		{"EPERM", dial(syscall.EPERM), true, false, "serve socket " + sock + " could not be opened (permission): "},
		{"EACCES", dial(syscall.EACCES), true, false, "serve socket " + sock + " could not be opened (permission): "},
		{"ErrPermission", os.ErrPermission, true, false, "serve socket " + sock + " could not be opened (permission): "},
		{"ENOENT", dial(syscall.ENOENT), false, true, "obor serve is not running ("},
		{"ECONNREFUSED", dial(syscall.ECONNREFUSED), false, true, "obor serve is not running ("},
	} {
		err := dialErr(sock, c.raw)
		if got := Permission(err); got != c.wantPerm {
			t.Errorf("%s: Permission = %v, want %v (err: %v)", c.name, got, c.wantPerm, err)
		}
		if got := Absent(err); got != c.wantAbs {
			t.Errorf("%s: Absent = %v, want %v (err: %v)", c.name, got, c.wantAbs, err)
		}
		if !strings.HasPrefix(err.Error(), c.wantPrefix) {
			t.Errorf("%s: err = %q, want prefix %q", c.name, err, c.wantPrefix)
		}
		if c.wantPerm && strings.Contains(err.Error(), "not running") {
			t.Errorf("%s: permission error claims serve is not running: %q", c.name, err)
		}
	}
}

// A refusal whose answer carries a code comes back as a *Refusal with that code and the answer's prose; one without a
// code is a plain error with no code; a call no serve took is Absent, no Refusal (a client's serve_down).
func TestRefusalCode(t *testing.T) {
	t.Parallel()
	codeOf := func(err error) string {
		var r *Refusal
		if errors.As(err, &r) {
			return r.Code
		}
		return ""
	}
	dir, err := os.MkdirTemp("", "wire") // a short dir: a unix socket path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := dir + "/serve.sock"
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	answers := make(chan string, 2)
	answers <- `{"error":"prompt: pj-rev is blocked","code":"blocked"}`
	answers <- `{"error":"prompt: a text is required"}`
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = bufio.NewReader(c).ReadBytes('\n')
			_, _ = c.Write([]byte(<-answers + "\n"))
			c.Close()
		}
	}()
	req := &OwnerPromptReq{Envelope: Envelope{Root: "/p", CallID: "c1"}, To: "pj-rev", Text: "hi", Source: PromptCLI}
	_, err = Verdict(context.Background(), sock, req)
	if code := codeOf(err); code != PromptBlocked || err.Error() != "prompt: pj-rev is blocked" {
		t.Errorf("coded refusal: %v (code %q); want %q with its prose", err, code, PromptBlocked)
	}
	_, err = Verdict(context.Background(), sock, req)
	if code := codeOf(err); err == nil || code != "" || err.Error() != "prompt: a text is required" {
		t.Errorf("uncoded refusal: %v (code %q); want its prose and no code", err, code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = Verdict(context.WithValue(ctx, WaitsKey{}, Waits{Verdict: 100 * time.Millisecond,
		OwnerPrompt: 100 * time.Millisecond, RetryWait: 10 * time.Millisecond,
		Margin: 50 * time.Millisecond}),
		dir+"/none.sock", req)
	if err == nil || !Absent(err) || codeOf(err) != "" {
		t.Errorf("no serve: %v (code %q); want Absent, no refusal (a client's %s)", err, codeOf(err), PromptServeDown)
	}
}
