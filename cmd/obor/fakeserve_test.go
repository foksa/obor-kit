package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
)

// sentCall is a request's call as the fake serve reads it off the socket: every key a CLI request sends (the
// wire.*Req types share them), one field per key, named as the key, so a test checks the bytes serve gets.
type sentCall struct {
	wire.Envelope
	Task    string              `json:"task"`
	Job     string              `json:"job"`
	Note    string              `json:"note"`
	Desktop bool                `json:"desktop"`
	To      string              `json:"to"`
	Lane    string              `json:"lane"`
	Types   []string            `json:"types"`
	Force   bool                `json:"force"`
	After   []string            `json:"after"`
	Accept  []string            `json:"accept"`
	Discard bool                `json:"discard"`
	Report  string              `json:"report"`
	Spec    string              `json:"spec"`
	Source  string              `json:"source"`
	Changes []wire.ConfigChange `json:"changes"`
	Until   int64               `json:"until"`
	UntilMS int64               `json:"until_ms"`
	Model   string              `json:"model"`
	Clear   bool                `json:"clear"`
	From    string              `json:"from"`
	Fresh   bool                `json:"fresh"`
	Error   string              `json:"error"`
	Details string              `json:"details"`
	Ended   bool                `json:"ended"`
	Running bool                `json:"running"`
	Session *store.Session      `json:"session_fact"`
	Seq     int64               `json:"seq"`
	Owner   bool                `json:"owner"`
	SID     string              `json:"session"`
	Record  *project.Inbox      `json:"record"`
	Began   bool                `json:"began"`
	Keys    []string            `json:"keys"`
	Text    string              `json:"text"`
	Action  string              `json:"action"`
	Digit   int                 `json:"digit"`
	Step    int                 `json:"step"`
}

// fakeServe answers a project's app socket (<root>/.obor/state/serve.sock): status with st, every other request with
// reply (or err, or the method's own reply from replyWith), and records the requests.
type fakeServe struct {
	mu      sync.Mutex
	calls   []sentCall
	methods []string          // the method of each call
	waits   []wire.WaitReq    // the wait requests (a hook's), apart from calls: every turn hook's last one
	reply   string            // the reply every method not in replies gets
	replies map[string]string // replyWith: a method's reply
	n       int               // requests of any method but wait
	ln      net.Listener
}

// stop closes the socket (its file removed): serve down.
func (f *fakeServe) stop() { _ = f.ln.Close() }

// replyWith sets the reply one method gets ("": reply).
func (f *fakeServe) replyWith(method, reply string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.replies == nil {
		f.replies = map[string]string{}
	}
	f.replies[method] = reply
}

// startFakeServe is a fakeServe on root's socket, and a fresh state home.
func startFakeServe(t *testing.T, root string, st wire.Status, reply, errText string) (home string, f *fakeServe) {
	t.Helper()
	return t.TempDir(), startFakeServeAt(t, wire.SocketPath(root), st, reply, errText)
}

// startFakeServeAt is startFakeServe's server listening at sock (a previous one there is not reached).
func startFakeServeAt(t *testing.T, sock string, st wire.Status, reply, errText string) *fakeServe {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	f := &fakeServe{ln: ln, reply: reply}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			b, _ := bufio.NewReader(c).ReadBytes('\n')
			var req struct {
				Method string          `json:"method"`
				Raw    json.RawMessage `json:"call"`
				Call   *sentCall       `json:"-"`
			}
			_ = json.Unmarshal(b, &req)
			_ = json.Unmarshal(req.Raw, &req.Call)
			f.mu.Lock()
			if req.Method == wire.MethodWait {
				var w wire.WaitReq
				_ = json.Unmarshal(req.Raw, &w)
				f.waits = append(f.waits, w)
			} else {
				f.n++
				if req.Call != nil {
					f.calls, f.methods = append(f.calls, *req.Call), append(f.methods, req.Method)
				}
			}
			reply := f.reply
			if r, ok := f.replies[req.Method]; ok {
				reply = r
			}
			f.mu.Unlock()
			ans := map[string]any{"reply": reply, "error": errText}
			if req.Method == "status" {
				ans = map[string]any{"status": st}
			}
			out, _ := json.Marshal(ans)
			_, _ = c.Write(append(out, '\n'))
			c.Close()
		}
	}()
	return f
}

func (f *fakeServe) requests() (calls []sentCall, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentCall(nil), f.calls...), f.n
}

// sentWaits is the wait requests so far, copied under its mutex.
func (f *fakeServe) sentWaits() []wire.WaitReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]wire.WaitReq(nil), f.waits...)
}

// sentMethods is the method of each call so far, copied under its mutex.
func (f *fakeServe) sentMethods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}

// servedProject is a project whose merge loop is obor serve's (an integrator role), with lane L-01; edits change the
// config further.
func servedProject(t *testing.T, edits ...func(map[string]any)) *testkit.Project {
	t.Helper()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "task/T-01")
	p.Config(append([]func(map[string]any){testkit.Set("agents.roles.integrator", "")}, edits...)...)
	return p
}

// triageProject is a served project with roles.triage configured (axis-alies' shape): its triage agent is pj-triage.
func triageProject(t *testing.T) *testkit.Project {
	t.Helper()
	return servedProject(t, testkit.Set("agents.roles.triage", "opus"))
}
