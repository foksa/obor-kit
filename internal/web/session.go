package web

// The agent-session API (v1): the reads obor web and a later app share. Identity is (project, agent); a row's state is
// the project's view, its screen is obor's one screen read (launch.Screen, as `obor read` uses it). A refusal carries
// the closed code set of the API (docs/research/web-control-advice.md §1) so a client decides without reading prose:
// blocked, no_agent, stopped, not_identified, disabled, serve_down and too_long. These reads produce no_agent (the
// agent is unknown), not_identified (the project or the agent's pane is not identified) and disabled (the read cannot
// run: no screen reader, a terminal that is unreachable, or a request it cannot take); the writes' routes add blocked,
// stopped, serve_down and too_long, and the outcome indeterminate (no refusal: serve may still complete the call, a
// retry with the same call id gets its first answer). The list and a stream's start refuse serve_down while the project's serve is down
// or answers for another project, and a live stream says unavailable {code, read, error} when a read fails. That event
// invalidates the value of the read it names only (status or screen); each value is current again when its own event
// arrives, and the stream sends the current status and screen again once it can read them. No pane, tab, kind or
// terminal is an input.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/terminal"
	"obor/internal/version"
	"obor/internal/view"
)

// The refusal codes of /api/v1: the closed set of docs/research/web-control-advice.md §1, by cause.
const (
	codeBlocked       = "blocked"
	codeNoAgent       = "no_agent"
	codeStopped       = "stopped"
	codeNotIdentified = "not_identified"
	codeWorker        = "worker"
	codeIntegrator    = "integrator"
	codeDisabled      = "disabled"
	codeServeDown     = "serve_down"
	codeTooLong       = "too_long"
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
// (epoch seconds; 0: none: no pane, or a stopped agent), what the API can do with it, and, when it can be prompted,
// the longest prompt in bytes the project's terminal types whole (terminal.Descriptor.PromptMax; 0: none known, or
// no prompt). A client reads Can, never the agent's kind or terminal.
type AgentRow struct {
	Name      string `json:"name"`
	Role      string `json:"role"`
	Task      string `json:"task,omitempty"`
	Status    string `json:"status,omitempty"`
	Note      string `json:"note,omitempty"`
	Since     int64  `json:"since,omitempty"`
	Can       Can    `json:"can"`
	PromptMax int    `json:"prompt_max,omitempty"`
}

// Can is an AgentRow's verbs: screen, prompt, interrupt, resume, answer and messages. Prompt, interrupt and resume are
// the one web rule's (wire.WebControls), by the row's role class and the project's web.control: none while it is off;
// with it on the lead, a role agent and a drive agent may be prompted and interrupted, a lane's worker interrupted and
// resumed (its task's, /api/v1/task/resume) but never typed to, and the integrator neither (the decision: a worker gets
// a resume box, never a typed side prompt); answer and messages are false until their routes exist.
type Can struct {
	Screen    bool `json:"screen"`
	Prompt    bool `json:"prompt"`
	Interrupt bool `json:"interrupt"`
	Resume    bool `json:"resume"`
	Answer    bool `json:"answer"`
	Messages  bool `json:"messages"`
}

// ScreenText is /api/v1/agent/screen's answer and a stream's screen event: the agent's name and its pane's last lines.
type ScreenText struct {
	Agent string `json:"agent"`
	Text  string `json:"text"`
}

// The stream's reads: an unavailable event names the read that failed.
const (
	readStatus = "status"
	readScreen = "screen"
)

// Unavailable is a stream's unavailable event: the read that could not run now, with its cause's code from the closed
// set and the prose that says why. An unavailable invalidates that read's value only; each value is current again
// when its own event (status or screen) arrives. The stream sends it once per failure spell, and sends the current
// status and screen again when the read recovers.
type Unavailable struct {
	Code  string `json:"code"`
	Read  string `json:"read"`
	Error string `json:"error"`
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
	if serveDown(v) {
		refuseV1(w, http.StatusServiceUnavailable, codeServeDown, serveDownMsg(v))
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
// each change), and `screen` with a ScreenText (the first, and only when the text changed). A read that fails, a serve
// that is down or answers for another project, or a row that leaves the view, sends `unavailable` with the cause's code
// and the read it names (status or screen) once per failure spell. An unavailable invalidates that read's value only;
// each value is current again when its own event arrives, and the first successful read after the spell sends the
// current status and screen again, even unchanged. The status read reloads the project's config each poll, so can
// follows a web.control change; a config that cannot be loaded is unavailable {disabled, status}. The start refuses a
// down or foreign serve with serve_down and an agent the view does not list with no_agent.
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
	if serveDown(v) {
		refuseV1(w, http.StatusServiceUnavailable, codeServeDown, serveDownMsg(v))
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
	reset := func() {
		lastStatus, sentStatus = "", false
		lastScreen, sentScreen = "", false
	}
	failingStatus, failingScreen := false, false
	for {
		cfg, cerr := config.Load(p.Root)
		ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
		var v view.Project
		var err error
		if cerr == nil {
			v, err = s.build(ctx, p.Root)
		} else {
			err = cerr
		}
		cancel()
		row, found := AgentRow{}, false
		if err == nil {
			row, found = agentRowIn(v, cfg, agent, time.Now().Unix())
		}
		switch {
		case err != nil:
			if !failingStatus {
				if !writeEvent(w, fl, "unavailable", Unavailable{Code: codeDisabled, Read: readStatus, Error: err.Error()}) {
					return
				}
				reset()
			}
			failingStatus = true
		case serveDown(v):
			if !failingStatus {
				if !writeEvent(w, fl, "unavailable", Unavailable{Code: codeServeDown, Read: readStatus, Error: serveDownMsg(v)}) {
					return
				}
				reset()
			}
			failingStatus = true
		case !found:
			if !failingStatus {
				if !writeEvent(w, fl, "unavailable", Unavailable{Code: codeNoAgent, Read: readStatus, Error: "no such agent: " + agent}) {
					return
				}
				reset()
			}
			failingStatus = true
		default:
			failingStatus = false
			if b, e := json.Marshal(row); e == nil && (string(b) != lastStatus || !sentStatus) {
				if !writeEvent(w, fl, "status", row) {
					return
				}
				lastStatus, sentStatus = string(b), true
			}
		}
		ctx, cancel = context.WithTimeout(r.Context(), askTimeout)
		text, err := s.screenRead(ctx, p.Root, agent, screenLines)
		cancel()
		if err != nil {
			if !failingScreen {
				if !writeEvent(w, fl, "unavailable", Unavailable{Code: screenCode(err), Read: readScreen, Error: err.Error()}) {
					return
				}
				reset()
			}
			failingScreen = true
		} else {
			failingScreen = false
			if text != lastScreen || !sentScreen {
				if !writeEvent(w, fl, "screen", ScreenText{Agent: agent, Text: text}) {
					return
				}
				lastScreen, sentScreen = text, true
			}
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
	return s.projectV1Name(w, r.URL.Query().Get("project"))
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
	status, code := http.StatusServiceUnavailable, screenCode(err)
	if code != codeDisabled {
		status = http.StatusNotFound
	}
	refuseV1(w, status, code, err.Error())
}

// screenCode is the v1 code of a screen read's refusal: launch.ErrUnknownAgent is no_agent, its ErrNoPane
// not_identified, and anything else (the terminal, a config that does not load) disabled.
func screenCode(err error) string {
	switch {
	case errors.Is(err, launch.ErrUnknownAgent):
		return codeNoAgent
	case errors.Is(err, launch.ErrNoPane):
		return codeNotIdentified
	default:
		return codeDisabled
	}
}

// serveDown is whether the view is not this project's state: the project's serve did not answer, or it answered for
// another project. The view then has no lead or role rows, so a read must refuse instead of calling its list complete.
func serveDown(v view.Project) bool {
	return !v.Serve.Up || !v.Serve.Project
}

// serveDownMsg is a serve_down refusal's prose: serve's own error when it gave none, else that its answer is another
// project's.
func serveDownMsg(v view.Project) string {
	if !v.Serve.Up {
		if v.Serve.Error != "" {
			return v.Serve.Error
		}
		return errServeDown.Error()
	}
	return "obor serve answers for another project"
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

// agentRows is v's agents as /api/v1/agents lists them: the lead, then the role agents (the integrator "integrator",
// every other one "role"), then each lane's agent (role "worker", or "drive" when cfg names it the lane's drive
// agent). The order is the view's.
func agentRows(v view.Project, cfg *config.Config, now int64) []AgentRow {
	out := []AgentRow{}
	if v.Lead != nil {
		l := v.Lead
		out = append(out, agentRow(l.Agent, wire.RoleLead, "", l.Status, l.Note, l.Age, now, cfg))
	}
	for _, r := range v.Roles {
		out = append(out, agentRow(r.Agent, wire.RoleClass(r.Role), "", r.Status, r.Note, r.Age, now, cfg))
	}
	for _, l := range v.Lanes {
		if l.Agent == "" {
			continue
		}
		out = append(out, agentRow(l.Agent, laneRole(cfg, l), l.Task, l.AgentStatus, l.AgentNote, laneAge(v, l), now, cfg))
	}
	if t, ok := terminal.Of(cfg.TerminalKind()); ok {
		for i := range out {
			if out[i].Can.Prompt {
				out[i].PromptMax = t.PromptMax
			}
		}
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
// unknown, so it has none), and Can is by role class and web.control.
func agentRow(name, role, task, status, note string, age, now int64, cfg *config.Config) AgentRow {
	row := AgentRow{Name: name, Role: role, Task: task, Status: status, Note: note, Can: canOf(role, cfg)}
	if status != "" && status != view.RoleStopped {
		row.Since = now - age
	}
	return row
}

// canOf is the verbs of a role class with cfg's web.control: screen for every agent, and prompt, interrupt and resume
// from the one web rule (wire.WebControls); no answer or messages yet.
func canOf(role string, cfg *config.Config) Can {
	web := wire.WebControls(role, cfg)
	return Can{Screen: true, Prompt: web.Prompt, Interrupt: web.Interrupt, Resume: web.Resume}
}

// laneRole is a lane agent's role class: drive when cfg names it that lane's drive agent, a worker otherwise.
func laneRole(cfg *config.Config, l view.Lane) string {
	if cfg != nil {
		if info, ok := cfg.AgentLookup(l.Agent, ""); ok {
			return wire.RoleClass(info.Role)
		}
	}
	return wire.RoleWorker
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
