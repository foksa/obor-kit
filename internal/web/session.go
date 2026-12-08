package web

// The agent-session API (v1): the reads obor web and a later app share. Identity is (project, agent); a row's state is
// the project's rows read (view.LoadRows: serve's answer, the config and the store's lane rows; no git and no ps). A
// refusal carries a code of the API's closed set so a client decides without reading prose: serve's codes (wire's) and
// the reads' own three. These reads produce no_project (the request names no project, or one obor does not register),
// bad_request (a query value the route cannot take), no_agent (the agent is unknown), not_identified (the agent's pane
// is not identified) and unreadable (the read cannot run now: a config that does not load, a response that cannot
// stream); the writes' routes
// pass serve's codes through (blocked, stopped, worker, integrator, disabled for web control off, serve_down, too_long
// and start's own), and the outcome indeterminate (no refusal: serve may still complete the call, a
// retry with the same call id gets its first answer). The list and a stream's start refuse serve_down while the project's serve is down
// or answers for another project, and a live stream says unavailable {code, read, error} when a read fails. That event
// invalidates that read's value only; the value is current again when its own event (status) arrives, and the stream
// sends the current status again once it can read it. No pane, tab, kind or terminal is an input.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/version"
	"obor/internal/view"
)

// The reads' own refusal codes, beside serve's (wire's): a project the request does not name or obor does not register
// (no_project, 400 or 404), a query value the route cannot take (bad_request, 400), a read that cannot run now
// (unreadable, 503: a config that does not load, a response that cannot stream) and the terminal view's launch
// refusals (no_agent, not_identified: screenCode). disabled is serve's alone: web control is off.
const (
	codeNoProject  = "no_project"
	codeBadRequest = "bad_request"
	codeUnreadable = "unreadable"
)

// Meta is /api/v1/meta's answer: the API version a client speaks, this obor binary's version and the embedded page's
// build (the id X-Obor-Build carries on every /api/ answer).
type Meta struct {
	API   int    `json:"api"`
	Obor  string `json:"obor"`
	Build string `json:"build"`
}

// The stream's reads: its want names them, and an unavailable event names the read that failed.
const (
	readStatus = "status"
)

// Unavailable is a stream's unavailable event: the read that could not run now, with its cause's code from the closed
// set and the prose that says why. Project is the feed's project whose read failed; the agent stream leaves it out.
// An unavailable invalidates that read's value only; the value is current again when its own event (status) arrives.
// The stream sends it once per failure spell, and sends the current status again when the read recovers.
type Unavailable struct {
	Code    string `json:"code"`
	Read    string `json:"read"`
	Project string `json:"project,omitempty"`
	Error   string `json:"error"`
}

// metaAPI is /api/v1/meta: the API's version, this obor build and the page's build, so a client picks the contract it
// speaks before it asks for state.
func (s *Server) metaAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, Meta{API: 1, Obor: version.Version, Build: pageBuild()})
}

// agentsAPI is /api/v1/agents?project=<name>: the project's agents — its lead, its role agents and each lane's agent
// (the same rows the overview's waiting list reads) — with the role class, task, status, note and capabilities a
// session client needs. Without project it is the machine's list: every
// registered project's rows, each naming its project, read narrow (feedRead); a project whose serve is down contributes
// its rows without status, and one whose read fails is left out. Each project's read has its own askTimeout under the
// request's context: a slow project never spends another's budget.
func (s *Server) agentsAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("project") == "" {
		writeJSON(w, http.StatusOK, s.feedRead(r.Context(), s.feedTime().Unix()).rows)
		return
	}
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	read, err := s.rowsRead(ctx, p.Root)
	if err != nil {
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, err.Error())
		return
	}
	if serveDown(read.Project) {
		refuseV1(w, http.StatusServiceUnavailable, wire.PromptServeDown, serveDownMsg(read.Project))
		return
	}
	rows := agentRows(read, time.Now().Unix())
	if rows == nil {
		rows = []AgentRow{}
	}
	writeJSON(w, http.StatusOK, rows)
}

// streamAPI is /api/v1/agent/stream?project=<name>&agent=<name>&want=<reads>:
// a server-sent stream of the agent's state. want is a comma list of the reads the stream sends, status alone. It polls
// the agent rows read about once a second while the client stays and sends `status` with an AgentRow (the first, and
// each change). A read that fails, a serve that is down or answers for another project, a serve that has not read its
// terminal yet (serveStarting: serve_down, never no_agent for an agent the config names), or a row that leaves the
// read, sends `unavailable` with the cause's code and the read it names (status) once per failure spell. An
// unavailable invalidates that read's value only; the value is current again when its own event arrives, and the first
// successful read after the spell sends the current status again, even unchanged. The poll retries the read, so a
// spell never stops it for the stream, and its first failure is one line on Log, with the error, for the diagnosis the
// spell leaves. The status read reloads the project's config each poll, so can follows a web.control change; a config
// that cannot be loaded is unavailable {unreadable, status}. The start refuses a down, foreign or starting serve with
// serve_down, an agent the read does not list with no_agent and a want that names another read with bad_request.
func (s *Server) streamAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	agent := r.URL.Query().Get("agent")
	if agent == "" {
		refuseV1(w, http.StatusBadRequest, wire.PromptNoAgent, "missing agent")
		return
	}
	want, err := streamWant(r.URL.Query().Get("want"))
	if err != nil {
		refuseV1(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	read, err := s.rowsRead(ctx, p.Root)
	cancel()
	if _, u := agentState(read, err, agent, time.Now().Unix()); u != nil {
		status := http.StatusServiceUnavailable
		if u.Code == wire.PromptNoAgent {
			status = http.StatusNotFound
		}
		refuseV1(w, status, u.Code, u.Error)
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
		refuseV1(w, http.StatusServiceUnavailable, codeUnreadable, "a stream needs a flushing response")
		return
	}
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	lastStatus := ""
	sentStatus := false
	failingStatus := false
	// failStatus is a failed status read: its unavailable once per failure spell, and the spell's first line on Log
	// with the error (the diagnosis a spell leaves; every poll would flood it); false when the client is gone.
	failStatus := func(u Unavailable) bool {
		if !failingStatus {
			s.logf("%s: %s: the status read failed: %s (%s)", p.Name, agent, u.Error, u.Code)
			if !writeEvent(w, fl, "unavailable", u) {
				return false
			}
			lastStatus, sentStatus = "", false
		}
		failingStatus = true
		return true
	}
	for {
		ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
		read, err := s.rowsRead(ctx, p.Root)
		cancel()
		if row, u := agentState(read, err, agent, time.Now().Unix()); u != nil {
			if !failStatus(*u) {
				return
			}
		} else {
			failingStatus = false
			if want.status {
				if b, e := json.Marshal(row); e == nil && (string(b) != lastStatus || !sentStatus) {
					if !writeEvent(w, fl, "status", row) {
						return
					}
					lastStatus, sentStatus = string(b), true
				}
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(s.streamPoll()):
		}
	}
}

// agentState is a rows read's verdict on agent, for the stream's start and each of its polls: its row, or the
// unavailable (read status) that says why there is none: the read failed (err: unreadable), serve is down or answers
// for another project, serve has not read its terminal yet (serveStarting; all three serve_down), or the read does not
// list the agent (no_agent).
func agentState(read view.Rows, err error, agent string, now int64) (AgentRow, *Unavailable) {
	fail := func(code, msg string) (AgentRow, *Unavailable) {
		return AgentRow{}, &Unavailable{Code: code, Read: readStatus, Error: msg}
	}
	if err != nil {
		return fail(codeUnreadable, err.Error())
	}
	if serveDown(read.Project) {
		return fail(wire.PromptServeDown, serveDownMsg(read.Project))
	}
	row, found := agentRowIn(read, agent, now)
	if serveStarting(read, agent, found) {
		return fail(wire.PromptServeDown, errServeStarting)
	}
	if !found {
		return fail(wire.PromptNoAgent, "no such agent: "+agent)
	}
	return row, nil
}

// The reads a stream sends (its want): status when the request names none.
type wants struct{ status bool }

// streamWant is the stream's want query, a comma list of the stream's reads ("": status); an unknown name is an error
// naming it.
func streamWant(q string) (wants, error) {
	if q == "" {
		return wants{status: true}, nil
	}
	var w wants
	for _, name := range strings.Split(q, ",") {
		switch name {
		case readStatus:
			w.status = true
		default:
			return wants{}, fmt.Errorf("want names no read of the stream: %q (status)", name)
		}
	}
	return w, nil
}

// projectV1 is the project a v1 request names: ok false when the refusal is written. A missing project is
// no_project (400), and so is one obor does not register (404).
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

// serveDown is whether the view is not this project's state: the project's serve did not answer, or it answered for
// another project. The view then has no lead or role rows, so a read must refuse instead of calling its list complete.
func serveDown(v view.Project) bool {
	return !v.Serve.Up || !v.Serve.Project
}

// errServeStarting is the serve_down prose for a serve that answers before it has read its terminal (view.Serve.Starting).
const errServeStarting = "obor serve is restarting: it has not read its terminal yet"

// serveStarting is whether read is a serve that has not read its terminal yet (view.Serve.Starting) and agent is one
// the read lists (found) or the config names: the answer cannot list the agent yet, so it is a serve that is not up
// yet, never no_agent. An agent the config does not name is no_agent whether serve is starting or not.
func serveStarting(read view.Rows, agent string, found bool) bool {
	if !read.Project.Serve.Starting {
		return false
	}
	if found {
		return true
	}
	if read.Config == nil {
		return false
	}
	_, known := read.Config.AgentLookup(agent, "")
	return known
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
