package web

// The agent-session writes (v1): the owner's prompt typed into an agent's pane, the interrupt that ends an agent's
// turn, the owner's answer at the dialog an agent waits at (keys, and a question's text), the start of a stopped lead
// or role agent, and the owner's word to a lane worker's task (obor resume's request: a worker takes no typed prompt). Each is a request to the project's serve,
// which resolves the agent to a pane through its identity table (or the task to its action) and records the fact; obor
// web writes nothing itself. The body names the project and the agent or task, and
// its call_id is the client's, so a retry with the same id gets serve's first answer. A refusal is serve's code passed
// through unchanged {error, code}, with one HTTP status per code (refusalStatus); a call its deadline ended unanswered
// is {error, code: indeterminate}, 504: serve may still complete it, and a retry with the same call id gets its first
// answer.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"syscall"

	"obor/internal/app/wire"
	"obor/internal/project"
)

// v1Head is what every agent-session write's body carries: the project and the client's call id.
type v1Head struct {
	Project string `json:"project"`
	CallID  string `json:"call_id"`
}

func (h *v1Head) head() *v1Head { return h }

// v1Body is a pointer to an agent-session write's body, which embeds its v1Head.
type v1Body[B any] interface {
	*B
	head() *v1Head
}

// v1Write is an agent-session write's handler: the body decoded into a B (readBody), its project resolved
// (projectV1Name), its call id required, then req's request, with the project's root and the call id in its envelope,
// sent to the project's serve (control). An error from req is a 400 with its text, and serve is not asked.
func v1Write[B any, PB v1Body[B]](req func(b *B) (wire.Req, error)) func(*Server, http.ResponseWriter, *http.Request) {
	return func(s *Server, w http.ResponseWriter, r *http.Request) {
		var b B
		if !readBody(w, r, &b) {
			return
		}
		h := PB(&b).head()
		p, ok := s.projectV1Name(w, h.Project)
		if !ok {
			return
		}
		if h.CallID == "" {
			fail(w, http.StatusBadRequest, "a call_id is required")
			return
		}
		c, err := req(&b)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		env := c.Env()
		env.Root, env.CallID = p.Root, h.CallID
		s.control(w, r, p, c)
	}
}

// promptBody is POST /api/v1/agent/prompt's body: the project and the call id, the agent to prompt, the owner's text
// and whether to replace the input line first (clear).
type promptBody struct {
	v1Head
	Agent string `json:"agent"`
	Text  string `json:"text"`
	Clear bool   `json:"clear,omitempty"`
}

// interruptBody is POST /api/v1/agent/interrupt's body: the project and the call id, and the agent whose turn ends.
type interruptBody struct {
	v1Head
	Agent string `json:"agent"`
}

// answerBody is POST /api/v1/agent/answer's body: the project and the call id, the agent at a dialog, the keys in
// order (serve's closed set) and the text typed with Enter after them ("": none); or, from the keys face, an action
// (choose with its digit, text with its text, go with its step, next, back, submit), each but go with the step the keys
// face showed when it was pressed (step; 0: none said: serve refuses mismatch when its first read shows another). It
// names no other field: a body with one (a question's answers) is a 400 (readBody).
type answerBody struct {
	v1Head
	Agent  string   `json:"agent"`
	Keys   []string `json:"keys"`
	Text   string   `json:"text"`
	Action string   `json:"action"`
	Digit  int      `json:"digit"`
	Step   int      `json:"step"`
}

// startBody is POST /api/v1/agent/start's body: the project and the call id, the stopped agent to start and whether
// to start it fresh (a new session with its role's first prompt; absent: its recorded session resumed).
type startBody struct {
	v1Head
	Agent string `json:"agent"`
	Fresh bool   `json:"fresh,omitempty"`
}

// resumeBody is POST /api/v1/task/resume's body: the project and the call id, the lane worker's task and the owner's
// word.
type resumeBody struct {
	v1Head
	Task string `json:"task"`
	Text string `json:"text"`
}

// refusalStatus is the HTTP status of each of serve's refusal codes for the writes: blocked, stopped, not_identified,
// an answer's not_blocked, no_text, gone, mismatch, busy and unanswered, and a start's running and no_session (the
// agent's state, or its dialog's, refuses the request now) are 409, no_agent (an unknown agent) is 404, worker,
// integrator, a start's lane and disabled are 403, too_long is 413, an answer's bad_key (a key outside its set) is
// 400, a start's no_type (the config lacks the role's type) is 422, a start the launcher failed is 502, and serve_down
// is 503.
var refusalStatus = map[string]int{
	wire.StartRunning:        http.StatusConflict,
	wire.StartNoSession:      http.StatusConflict,
	wire.StartLane:           http.StatusForbidden,
	wire.StartNoType:         http.StatusUnprocessableEntity,
	wire.StartFailed:         http.StatusBadGateway,
	wire.PromptBlocked:       http.StatusConflict,
	wire.AnswerNotBlocked:    http.StatusConflict,
	wire.AnswerNoText:        http.StatusConflict,
	wire.AnswerBadKey:        http.StatusBadRequest,
	wire.AnswerGone:          http.StatusConflict,
	wire.AnswerMismatch:      http.StatusConflict,
	wire.AnswerBusy:          http.StatusConflict,
	wire.AnswerUnanswered:    http.StatusConflict,
	wire.PromptNoAgent:       http.StatusNotFound,
	wire.PromptStopped:       http.StatusConflict,
	wire.PromptNotIdentified: http.StatusConflict,
	wire.PromptWorker:        http.StatusForbidden,
	wire.PromptIntegrator:    http.StatusForbidden,
	wire.Disabled:            http.StatusForbidden,
	wire.PromptTooLong:       http.StatusRequestEntityTooLarge,
	wire.PromptServeDown:     http.StatusServiceUnavailable,
}

// promptReq is POST /api/v1/agent/prompt: the owner's text typed into the named agent's pane by the project's serve,
// from the web, with the input line kept or, when the body asks (clear), replaced first. A refusal is serve's, its
// code unchanged.
func promptReq(b *promptBody) (wire.Req, error) {
	return &wire.OwnerPromptReq{To: b.Agent, Text: b.Text, Source: wire.PromptWeb, Clear: b.Clear}, nil
}

// interruptReq is POST /api/v1/agent/interrupt: the named agent's turn ended by its kind's interrupt keys, through the
// project's serve, from the web; the agent keeps running.
func interruptReq(b *interruptBody) (wire.Req, error) {
	return &wire.InterruptReq{Envelope: wire.Envelope{Agent: b.Agent}, Source: "web"}, nil
}

// answerReq is POST /api/v1/agent/answer: the owner's keys, then the text with Enter, into the named agent's pane at
// the dialog it waits at, through the project's serve, from the web; or a keys-face action, which serve walks into the
// dialog one key at a time (its reply's state: control). Serve decides it (refused unless the agent is blocked at its
// read; a worker takes keys only; a text only into a dialog that takes one; an action only where the dialog's read
// takes it); a refusal is serve's, its code unchanged.
func answerReq(b *answerBody) (wire.Req, error) {
	return &wire.AnswerReq{Envelope: wire.Envelope{Agent: b.Agent}, Keys: b.Keys, Text: b.Text, Action: b.Action,
		Digit: b.Digit, Step: b.Step, Source: wire.PromptWeb}, nil
}

// startReq is POST /api/v1/agent/start: the named stopped agent, the lead or a role agent, started by the project's
// serve, from the web, in its pane or one serve places (obor restart's twin). Serve decides it; a refusal is serve's,
// its code unchanged.
func startReq(b *startBody) (wire.Req, error) {
	return &wire.AgentStartReq{Envelope: wire.Envelope{Agent: b.Agent}, Source: wire.PromptWeb, Fresh: b.Fresh}, nil
}

// resumeReq is POST /api/v1/task/resume: the owner's word to a lane worker's task, obor resume's request from the web
// (the owner's: no agent, no role; source web); a body with no task is a 400. Serve decides it: a repeated call id
// gets its stored reply, and a new call is refused with disabled while web.control is off and with no_agent for a
// task no lane worker holds; it picks the action from the task's state.
func resumeReq(b *resumeBody) (wire.Req, error) {
	if b.Task == "" {
		return nil, errors.New("a task is required")
	}
	return &wire.ResumeReq{Task: b.Task, Text: b.Text, Source: wire.PromptWeb}, nil
}

// questionReply is the answer to an action's walk (POST /api/v1/agent/answer with an action): its state (done,
// partial), and why partial stopped (the sentence the page shows; done carries none).
type questionReply struct {
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

// control sends c to p's serve and writes its answer: 200 with the reply, serve's refusal with its code and the code's
// status (an action's answer: 200 with its state, done or partial, a partial's why: questionReply), 503
// serve_down when serve certainly did not take it, 504 indeterminate when the call's deadline ended it
// unanswered (serve may still complete it: a retry with the same call id gets its first answer), 400 for any other
// error. An answer serve took nudges the answered agent's streams once its reply is flushed: each reads the screen at
// once and sends it (answerNudge). The nudge and the reply reach the page on separate connections, so that screen may
// arrive before or after the reply; the page's Answer panel counts screen events from the press. A keys-face action
// holds its agent (walkMark) from sending it to serve until serve's reply: the agent's terminal takes no typed bytes
// while serve walks the dialog.
func (s *Server) control(w http.ResponseWriter, r *http.Request, p project.Project, c wire.Req) {
	ctx, cancel := context.WithTimeout(r.Context(), callWait(c))
	defer cancel()
	call := s.Call
	if call == nil {
		call = serveCall
	}
	release := func() {}
	if a, ok := c.(*wire.AnswerReq); ok && a.Action != "" {
		release = s.walks.hold(p.Root, a.Agent)
	}
	reply, err := call(ctx, p.Root, c)
	release()
	if err == nil {
		if a, ok := c.(*wire.AnswerReq); ok && a.Action != "" {
			state, why := wire.QuestionState(reply)
			writeJSON(w, http.StatusOK, questionReply{State: state, Why: why})
		} else {
			writeJSON(w, http.StatusOK, replyBody{Reply: reply})
		}
		if a, ok := c.(*wire.AnswerReq); ok {
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			s.answered.nudge(p.Root, a.Agent)
		}
		return
	}
	var gave *wire.GaveUp
	if errors.As(err, &gave) || errors.Is(err, context.DeadlineExceeded) {
		refuseV1(w, http.StatusGatewayTimeout, wire.Indeterminate, fmt.Sprintf("%s: %v", p.Name, err))
		return
	}
	if code := refusalCode(err); code != "" {
		status, ok := refusalStatus[code]
		if !ok {
			status = http.StatusBadRequest
		}
		refuseV1(w, status, code, err.Error())
		return
	}
	if errors.Is(err, errServeDown) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
		refuseV1(w, http.StatusServiceUnavailable, wire.PromptServeDown, fmt.Sprintf("%s: %v", p.Name, err))
		return
	}
	fail(w, http.StatusBadRequest, err.Error())
}

// refusalCode is err's refusal code: serve's wire.Refusal's, "" when err is none.
func refusalCode(err error) string {
	var r *wire.Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

// projectV1Name is the project named by a v1 write's body field: ok false when the refusal is written. A missing
// project is no_project (400), and so is one obor does not register (404).
func (s *Server) projectV1Name(w http.ResponseWriter, name string) (project.Project, bool) {
	p, missing := s.projectNamed(name)
	if missing == "" {
		return p, true
	}
	status := http.StatusNotFound
	if name == "" {
		status = http.StatusBadRequest
	}
	refuseV1(w, status, codeNoProject, missing)
	return project.Project{}, false
}

// projectNamed is the registered project called name, or why there is none (the no_project line; "": found).
func (s *Server) projectNamed(name string) (project.Project, string) {
	if name == "" {
		return project.Project{}, "missing project"
	}
	for _, p := range s.projects() {
		if p.Name == name {
			return p, ""
		}
	}
	return project.Project{}, "no such project: " + name
}

// walkMark is this obor web's mark of the keys-face walks it sends (N21's one writer at a time): an action holds its
// agent, by project root, from sending it to serve until serve's reply (Server.control), and the agent's terminal
// socket refuses typed bytes while it is held (walkHeld). A walk from obor answer or another obor web is not seen:
// its per-key check stops it partial, as for a key typed in the terminal app.
type walkMark struct {
	mu sync.Mutex
	n  map[string]int // by project root and agent: the walks sent and not answered yet
}

// hold marks agent in the project at root held until release is called.
func (m *walkMark) hold(root, agent string) (release func()) {
	key := root + "\x00" + agent
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.n == nil {
		m.n = map[string]int{}
	}
	m.n[key]++
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.n[key]--; m.n[key] <= 0 {
			delete(m.n, key)
		}
	}
}

// held: a walk holds agent in the project at root now.
func (m *walkMark) held(root, agent string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n[root+"\x00"+agent] > 0
}
