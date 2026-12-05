package web

// The agent-session API (v1): the reads obor web and a later app share. Identity is (project, agent); a row's state is
// the project's view, its screen is obor's one screen read (launch.Screen, as `obor read` uses it). A refusal carries
// the closed code set of the API (docs/research/web-control-advice.md §1) so a client decides without reading prose:
// blocked, no_agent, stopped, not_identified, disabled, serve_down and too_long. These reads produce no_agent (the
// agent is unknown), not_identified (the project or the agent's pane is not identified) and disabled (the read cannot
// run: no screen reader, a terminal that is unreachable, or a request it cannot take); the writes' routes add blocked,
// stopped, serve_down and too_long. No pane, tab, kind or terminal is an input.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/roles"
	"obor/internal/version"
	"obor/internal/view"
)

// The refusal codes of /api/v1: the closed set of docs/research/web-control-advice.md §1, by cause.
const (
	codeBlocked       = "blocked"
	codeNoAgent       = "no_agent"
	codeStopped       = "stopped"
	codeNotIdentified = "not_identified"
	codeDisabled      = "disabled"
	codeServeDown     = "serve_down"
	codeTooLong       = "too_long"
)

// The role classes a row carries: what a client acts on, instead of the agent's kind or terminal.
const (
	roleLead   = "lead"
	roleRole   = "role"
	roleDrive  = "drive"
	roleWorker = "worker"
)

// screenLines is the stream's screen read and the screen route's default: what `obor read` shows without --lines.
const screenLines = 60

// Meta is /api/v1/meta's answer: the API version a client speaks, this obor binary's version and the embedded page's
// build (the id X-Obor-Build carries on every /api/ answer).
type Meta struct {
	API   int    `json:"api"`
	Obor  string `json:"obor"`
	Build string `json:"build"`
}

// AgentRow is one agent of /api/v1/agents: its name (with the request's project, its identity), the role class a
// client acts on (lead, role, drive or worker), its lane's task when it has one, its pane's status, note and since
// (epoch seconds; 0: none: no pane, or a stopped agent), and what the API can do with it. A client reads Can, never
// the agent's kind or terminal.
type AgentRow struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	Task   string `json:"task,omitempty"`
	Status string `json:"status,omitempty"`
	Note   string `json:"note,omitempty"`
	Since  int64  `json:"since,omitempty"`
	Can    Can    `json:"can"`
}

// Can is an AgentRow's verbs: screen, prompt, interrupt, answer and messages. Prompt is false for a lane's worker
// (the decision: a worker gets a resume box, never a typed side prompt); answer and messages are false until their
// routes exist.
type Can struct {
	Screen    bool `json:"screen"`
	Prompt    bool `json:"prompt"`
	Interrupt bool `json:"interrupt"`
	Answer    bool `json:"answer"`
	Messages  bool `json:"messages"`
}

// ScreenText is /api/v1/agent/screen's answer and a stream's screen event: the agent's name and its pane's last lines.
type ScreenText struct {
	Agent string `json:"agent"`
	Text  string `json:"text"`
}

// metaAPI is /api/v1/meta: the API's version, this obor build and the page's build, so a client picks the contract it
// speaks before it asks for state.
func (s *Server) metaAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, Meta{API: 1, Obor: version.Version, Build: pageBuild()})
}

// agentsAPI is /api/v1/agents?project=<name>: the project's agents — its lead, its role agents and each lane's agent
// (docs/research/web-control-advice.md §1's list, the same rows the overview's waiting list reads) — with the role
// class, task, status, note and capabilities a session client needs.
func (s *Server) agentsAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	v, err := s.build(ctx, p.Root)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeDisabled, err.Error())
		return
	}
	cfg, err := config.Load(p.Root)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeDisabled, err.Error())
		return
	}
	rows := agentRows(v, cfg, time.Now().Unix())
	if rows == nil {
		rows = []AgentRow{}
	}
	writeJSON(w, http.StatusOK, rows)
}

// screenAPI is /api/v1/agent/screen?project=<name>&agent=<name>&lines=<n>: the agent's pane's last lines (60 without
// lines), obor read's read. An unknown agent is no_agent, one with no identified pane not_identified, and a screen
// that cannot be read disabled.
func (s *Server) screenAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	agent := r.URL.Query().Get("agent")
	if agent == "" {
		refuseV1(w, http.StatusBadRequest, codeNoAgent, "missing agent")
		return
	}
	lines := screenLines
	if q := r.URL.Query().Get("lines"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n <= 0 {
			refuseV1(w, http.StatusBadRequest, codeDisabled, "lines is no positive number: "+q)
			return
		}
		lines = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	text, err := s.screenRead(ctx, p.Root, agent, lines)
	if err != nil {
		refuseScreen(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ScreenText{Agent: agent, Text: text})
}

// streamAPI is /api/v1/agent/stream?project=<name>&agent=<name>: a server-sent stream of the agent's state. It polls
// the view and the screen about once a second while the client stays, sends `status` with an AgentRow (the first, and
// each change), and `screen` with a ScreenText (the first, and only when the text changed). An unknown agent is
// refused before the stream starts.
func (s *Server) streamAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	agent := r.URL.Query().Get("agent")
	if agent == "" {
		refuseV1(w, http.StatusBadRequest, codeNoAgent, "missing agent")
		return
	}
	cfg, err := config.Load(p.Root)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeDisabled, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	v, err := s.build(ctx, p.Root)
	cancel()
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeDisabled, err.Error())
		return
	}
	if _, found := agentRowIn(v, cfg, agent, time.Now().Unix()); !found {
		refuseV1(w, http.StatusNotFound, codeNoAgent, "no such agent: "+agent)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		refuseV1(w, http.StatusServiceUnavailable, codeDisabled, "a stream needs a flushing response")
		return
	}
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	lastStatus, lastScreen := "", ""
	sentStatus, sentScreen := false, false
	for {
		ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
		v, err := s.build(ctx, p.Root)
		cancel()
		if err == nil {
			if row, found := agentRowIn(v, cfg, agent, time.Now().Unix()); found {
				if b, e := json.Marshal(row); e == nil && (string(b) != lastStatus || !sentStatus) {
					if !writeEvent(w, fl, "status", row) {
						return
					}
					lastStatus, sentStatus = string(b), true
				}
			}
		}
		ctx, cancel = context.WithTimeout(r.Context(), askTimeout)
		text, err := s.screenRead(ctx, p.Root, agent, screenLines)
		cancel()
		if err == nil && (text != lastScreen || !sentScreen) {
			if !writeEvent(w, fl, "screen", ScreenText{Agent: agent, Text: text}) {
				return
			}
			lastScreen, sentScreen = text, true
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(s.streamPoll()):
		}
	}
}

// projectV1 is the project a v1 request names: ok false when the refusal is written. A missing or unknown project is
// not_identified (there is nothing of that name to identify).
func (s *Server) projectV1(w http.ResponseWriter, r *http.Request) (project.Project, bool) {
	name := r.URL.Query().Get("project")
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

// refuseV1 writes a v1 refusal: the prose a person reads and its code, one of the closed set.
func refuseV1(w http.ResponseWriter, status int, refusal, msg string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}{msg, refusal})
}

// refuseScreen maps the screen read's typed refusals to their v1 codes: launch.ErrUnknownAgent is no_agent, its
// ErrNoPane not_identified, and anything else (the terminal, a config that does not load) disabled.
func refuseScreen(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, launch.ErrUnknownAgent):
		refuseV1(w, http.StatusNotFound, codeNoAgent, err.Error())
	case errors.Is(err, launch.ErrNoPane):
		refuseV1(w, http.StatusNotFound, codeNotIdentified, err.Error())
	default:
		refuseV1(w, http.StatusServiceUnavailable, codeDisabled, err.Error())
	}
}

// screenRead is the one screen read: Server.Screen when a caller supplies it (cmd/obor wires obor's own), a terminal
// refusal otherwise (a server with no terminal has no screen to read).
func (s *Server) screenRead(ctx context.Context, root, agent string, lines int) (string, error) {
	if s.Screen == nil {
		return "", fmt.Errorf("%w: no screen reader", launch.ErrTerminalUnreachable)
	}
	return s.Screen(ctx, root, agent, lines)
}

// streamPoll is how often the stream polls its reads.
func (s *Server) streamPoll() time.Duration {
	if s.StreamPoll > 0 {
		return s.StreamPoll
	}
	return time.Second
}

// writeEvent writes one server-sent event and flushes it: false when the client is gone (the write failed).
func writeEvent(w http.ResponseWriter, fl http.Flusher, event string, v any) bool {
	b, err := json.Marshal(v)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
		return false
	}
	fl.Flush()
	return true
}

// agentRows is v's agents as /api/v1/agents lists them: the lead, then the role agents (role "role"), then each
// lane's agent (role "worker", or "drive" when cfg names it the lane's drive agent). The order is the view's.
func agentRows(v view.Project, cfg *config.Config, now int64) []AgentRow {
	out := []AgentRow{}
	if v.Lead != nil {
		l := v.Lead
		out = append(out, agentRow(l.Agent, roleLead, "", l.Status, l.Note, l.Age, now))
	}
	for _, r := range v.Roles {
		out = append(out, agentRow(r.Agent, roleRole, "", r.Status, r.Note, r.Age, now))
	}
	for _, l := range v.Lanes {
		if l.Agent == "" {
			continue
		}
		out = append(out, agentRow(l.Agent, laneRole(cfg, l), l.Task, l.AgentStatus, l.AgentNote, laneAge(v, l), now))
	}
	return out
}

// agentRowIn is agent's row of v: ok false when the view lists no such agent.
func agentRowIn(v view.Project, cfg *config.Config, agent string, now int64) (AgentRow, bool) {
	for _, row := range agentRows(v, cfg, now) {
		if row.Name == agent {
			return row, true
		}
	}
	return AgentRow{}, false
}

// agentRow is one row: Since is the status's age back from now for a live pane (a stopped agent's stop time is
// unknown, so it has none), and Can is by role class.
func agentRow(name, role, task, status, note string, age, now int64) AgentRow {
	row := AgentRow{Name: name, Role: role, Task: task, Status: status, Note: note, Can: canOf(role)}
	if status != "" && status != view.RoleStopped {
		row.Since = now - age
	}
	return row
}

// canOf is the verbs of a role class: screen and interrupt for every agent, a typed prompt for all but a lane's
// worker (the owner's decision), no answer or messages yet.
func canOf(role string) Can {
	return Can{Screen: true, Prompt: role != roleWorker, Interrupt: true}
}

// laneRole is a lane agent's role class: drive when cfg names it that lane's drive agent, a worker otherwise.
func laneRole(cfg *config.Config, l view.Lane) string {
	if cfg != nil {
		if info, ok := cfg.AgentLookup(l.Agent, ""); ok && info.Role == roles.Driver {
			return roleDrive
		}
	}
	return roleWorker
}

// laneAge is the lane agent's pane status age as serve saw it (0: no entry in the view).
func laneAge(v view.Project, l view.Lane) int64 {
	for _, a := range v.Agents {
		if a.Name == l.Agent && a.Lane == l.Name {
			return a.Age
		}
	}
	for _, a := range v.Agents {
		if a.Name == l.Agent {
			return a.Age
		}
	}
	return 0
}
