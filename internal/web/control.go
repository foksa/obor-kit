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
	"syscall"

	"obor/internal/app/wire"
	"obor/internal/project"
)

// promptBody is POST /api/v1/agent/prompt's body: the project, the agent to prompt, the owner's text, whether to
// replace the input line first (clear) and the client's call id.
type promptBody struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	Text    string `json:"text"`
	Clear   bool   `json:"clear,omitempty"`
	CallID  string `json:"call_id"`
}

// interruptBody is POST /api/v1/agent/interrupt's body: the project, the agent whose turn ends and the client's call
// id.
type interruptBody struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	CallID  string `json:"call_id"`
}

// answerBody is POST /api/v1/agent/answer's body: the project, the agent at a dialog, the keys in order (serve's closed
// set), the text typed with Enter after them ("": none) and the client's call id.
type answerBody struct {
	Project string   `json:"project"`
	Agent   string   `json:"agent"`
	Keys    []string `json:"keys"`
	Text    string   `json:"text"`
	CallID  string   `json:"call_id"`
}

// startBody is POST /api/v1/agent/start's body: the project, the stopped agent to start, whether to start it fresh (a
// new session with its role's first prompt; absent: its recorded session resumed) and the client's call id.
type startBody struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	Fresh   bool   `json:"fresh,omitempty"`
	CallID  string `json:"call_id"`
}

// resumeBody is POST /api/v1/task/resume's body: the project, the lane worker's task, the owner's word and the client's
// call id.
type resumeBody struct {
	Project string `json:"project"`
	Task    string `json:"task"`
	Text    string `json:"text"`
	CallID  string `json:"call_id"`
}

// refusalStatus is the HTTP status of each of serve's refusal codes for the writes: blocked, stopped, not_identified,
// an answer's not_blocked and no_text, and a start's running and no_session (the agent's state, or its dialog's,
// refuses the request now) are 409, no_agent (an unknown agent) is 404, worker, integrator, a start's lane and
// disabled are 403, too_long is 413, an answer's bad_key (a key outside its set) is 400, a start's no_type (the
// config lacks the role's type) is 422, a start the launcher failed is 502, and serve_down is 503.
var refusalStatus = map[string]int{
	wire.StartRunning:     http.StatusConflict,
	wire.StartNoSession:   http.StatusConflict,
	wire.StartLane:        http.StatusForbidden,
	wire.StartNoType:      http.StatusUnprocessableEntity,
	wire.StartFailed:      http.StatusBadGateway,
	codeBlocked:           http.StatusConflict,
	wire.AnswerNotBlocked: http.StatusConflict,
	wire.AnswerNoText:     http.StatusConflict,
	wire.AnswerBadKey:     http.StatusBadRequest,
	codeNoAgent:           http.StatusNotFound,
	codeStopped:           http.StatusConflict,
	codeNotIdentified:     http.StatusConflict,
	codeWorker:            http.StatusForbidden,
	codeIntegrator:        http.StatusForbidden,
	codeDisabled:          http.StatusForbidden,
	codeTooLong:           http.StatusRequestEntityTooLarge,
	codeServeDown:         http.StatusServiceUnavailable,
}

// promptAPI is POST /api/v1/agent/prompt: the owner's text typed into the named agent's pane by the project's serve,
// from the web, with the input line kept or, when the body asks (clear), replaced first. A refusal is serve's, its
// code unchanged.
func (s *Server) promptAPI(w http.ResponseWriter, r *http.Request) {
	var b promptBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.projectV1Name(w, b.Project)
	if !ok {
		return
	}
	if b.CallID == "" {
		fail(w, http.StatusBadRequest, "a call_id is required")
		return
	}
	s.control(w, r, p, &wire.OwnerPromptReq{
		Envelope: wire.Envelope{Root: p.Root, CallID: b.CallID},
		To:       b.Agent,
		Text:     b.Text,
		Source:   wire.PromptWeb,
		Clear:    b.Clear,
	})
}

// interruptAPI is POST /api/v1/agent/interrupt: the named agent's turn ended by its kind's interrupt keys, through the
// project's serve, from the web; the agent keeps running.
func (s *Server) interruptAPI(w http.ResponseWriter, r *http.Request) {
	var b interruptBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.projectV1Name(w, b.Project)
	if !ok {
		return
	}
	if b.CallID == "" {
		fail(w, http.StatusBadRequest, "a call_id is required")
		return
	}
	s.control(w, r, p, &wire.InterruptReq{
		Envelope: wire.Envelope{Root: p.Root, Agent: b.Agent, CallID: b.CallID},
		Source:   "web",
	})
}

// answerAPI is POST /api/v1/agent/answer: the owner's keys, then the text with Enter, into the named agent's pane at
// the dialog it waits at, through the project's serve, from the web. Serve decides it (refused unless the agent is
// blocked at its read; a worker takes keys only; a text only into a dialog that takes one); a refusal is serve's, its
// code unchanged.
func (s *Server) answerAPI(w http.ResponseWriter, r *http.Request) {
	var b answerBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.projectV1Name(w, b.Project)
	if !ok {
		return
	}
	if b.CallID == "" {
		fail(w, http.StatusBadRequest, "a call_id is required")
		return
	}
	s.control(w, r, p, &wire.AnswerReq{
		Envelope: wire.Envelope{Root: p.Root, Agent: b.Agent, CallID: b.CallID},
		Keys:     b.Keys,
		Text:     b.Text,
		Source:   wire.PromptWeb,
	})
}

// startAPI is POST /api/v1/agent/start: the named stopped agent, the lead or a role agent, started by the project's
// serve, from the web, in its pane or one serve places (obor restart's twin). Serve decides it; a refusal is serve's,
// its code unchanged.
func (s *Server) startAPI(w http.ResponseWriter, r *http.Request) {
	var b startBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.projectV1Name(w, b.Project)
	if !ok {
		return
	}
	if b.CallID == "" {
		fail(w, http.StatusBadRequest, "a call_id is required")
		return
	}
	s.control(w, r, p, &wire.AgentStartReq{
		Envelope: wire.Envelope{Root: p.Root, Agent: b.Agent, CallID: b.CallID},
		Source:   wire.PromptWeb,
		Fresh:    b.Fresh,
	})
}

// resumeAPI is POST /api/v1/task/resume: the owner's word to a lane worker's task, obor resume's request from the web
// (the owner's: no agent, no role; source web). Serve decides it: a repeated call id gets its stored reply, and a new
// call is refused with disabled while web.control is off and with no_agent for a task no lane worker holds; it picks
// the action from the task's state.
func (s *Server) resumeAPI(w http.ResponseWriter, r *http.Request) {
	var b resumeBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.projectV1Name(w, b.Project)
	if !ok {
		return
	}
	if b.CallID == "" || b.Task == "" {
		fail(w, http.StatusBadRequest, "a task and a call_id are required")
		return
	}
	s.control(w, r, p, &wire.ResumeReq{
		Envelope: wire.Envelope{Root: p.Root, CallID: b.CallID},
		Task:     b.Task,
		Text:     b.Text,
		Source:   wire.PromptWeb,
	})
}

// control sends c to p's serve and writes its answer: 200 with the reply, serve's refusal with its code and the code's
// status, 503 serve_down when serve certainly did not take it, 504 indeterminate when the call's deadline ended it
// unanswered (serve may still complete it: a retry with the same call id gets its first answer), 400 for any other
// error.
func (s *Server) control(w http.ResponseWriter, r *http.Request, p project.Project, c wire.Req) {
	ctx, cancel := context.WithTimeout(r.Context(), callWait(c))
	defer cancel()
	call := s.Call
	if call == nil {
		call = serveCall
	}
	reply, err := call(ctx, p.Root, c)
	if err == nil {
		writeJSON(w, http.StatusOK, replyBody{Reply: reply})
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
		refuseV1(w, http.StatusServiceUnavailable, codeServeDown, fmt.Sprintf("%s: %v", p.Name, err))
		return
	}
	fail(w, http.StatusBadRequest, err.Error())
}

// refusalCode is err's refusal code (wire.Refusal's, or any coded error's; "" when it carries none).
func refusalCode(err error) string {
	var r *wire.Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	var coded interface{ Code() string }
	if errors.As(err, &coded) {
		return coded.Code()
	}
	return ""
}

// projectV1Name is the project named by a v1 write's body field: ok false when the refusal is written. A missing or
// unknown project is not_identified (there is nothing of that name to identify).
func (s *Server) projectV1Name(w http.ResponseWriter, name string) (project.Project, bool) {
	if name == "" {
		refuseV1(w, http.StatusBadRequest, codeNotIdentified, "missing project")
		return project.Project{}, false
	}
	for _, p := range s.projects() {
		if p.Name == name {
			return p, true
		}
	}
	refuseV1(w, http.StatusNotFound, codeNotIdentified, "no such project: "+name)
	return project.Project{}, false
}
