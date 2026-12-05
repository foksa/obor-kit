package web

// The agent-session writes (v1): the owner's prompt typed into an agent's pane and the interrupt that ends an agent's
// turn. Both are requests to the project's serve, which resolves the agent to a pane through its identity table and
// records the fact; obor web writes nothing itself. The body names the project and the agent, and its call_id is the
// client's, so a retry with the same id gets serve's first answer. A refusal is serve's code passed through unchanged
// {error, code}, with one HTTP status per code (refusalStatus).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"syscall"

	"obor/internal/app/wire"
	"obor/internal/project"
)

// promptBody is POST /api/v1/agent/prompt's body: the project, the agent to prompt, the owner's text and the client's
// call id.
type promptBody struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	Text    string `json:"text"`
	CallID  string `json:"call_id"`
}

// interruptBody is POST /api/v1/agent/interrupt's body: the project, the agent whose turn ends and the client's call
// id.
type interruptBody struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	CallID  string `json:"call_id"`
}

// refusalStatus is the HTTP status of each of serve's refusal codes for the writes: blocked, stopped and
// not_identified (the agent's state refuses the request now) are 409, no_agent (an unknown agent) is 404, worker,
// integrator and disabled are 403, too_long is 413, and serve_down is 503.
var refusalStatus = map[string]int{
	codeBlocked:       http.StatusConflict,
	codeNoAgent:       http.StatusNotFound,
	codeStopped:       http.StatusConflict,
	codeNotIdentified: http.StatusConflict,
	codeWorker:        http.StatusForbidden,
	codeIntegrator:    http.StatusForbidden,
	codeDisabled:      http.StatusForbidden,
	codeTooLong:       http.StatusRequestEntityTooLarge,
	codeServeDown:     http.StatusServiceUnavailable,
}

// promptAPI is POST /api/v1/agent/prompt: the owner's text typed into the named agent's pane by the project's serve,
// from the web. A refusal is serve's, its code unchanged.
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

// control sends c to p's serve and writes its answer: 200 with the reply, serve's refusal with its code and the code's
// status, 503 when serve is not there, 400 for any other error.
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
	if code := refusalCode(err); code != "" {
		status, ok := refusalStatus[code]
		if !ok {
			status = http.StatusBadRequest
		}
		refuseV1(w, status, code, err.Error())
		return
	}
	if errors.Is(err, errServeDown) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) ||
		errors.Is(err, context.DeadlineExceeded) {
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
