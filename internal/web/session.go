package web

// The agent-session API (v1): the reads obor web and a later app share. Identity is (project, agent); a row's state is
// the project's rows read (view.LoadRows: serve's answer, the config and the store's lane rows; no git and no ps), and
// its screen is the terminal's one styled read (launch.Styled: the screen as the terminal draws it, with its text). A
// refusal carries a code of the API's closed set so a client decides without reading prose: serve's codes (wire's) and
// the reads' own four. These reads produce no_project (the request names no project, or one obor does not register),
// bad_request (a query value the route cannot take), no_agent (the agent is unknown), not_identified (the agent's pane
// is not identified), unreadable (the read cannot run now: a config that does not load, a terminal or transcript read
// that fails, a response that cannot stream) and no_messages (the messages route's: messages.go); the writes' routes
// pass serve's codes through (blocked, stopped, worker, integrator, disabled for web control off, serve_down, too_long
// and the answer's and start's own), and the outcome indeterminate (no refusal: serve may still complete the call, a
// retry with the same call id gets its first answer). The list and a stream's start refuse serve_down while the project's serve is down
// or answers for another project, and a live stream says unavailable {code, read, error} when a read fails. That event
// invalidates the value of the read it names only (status, screen or messages); each value is current again when its own event
// arrives, and the stream sends the current status and screen again once it can read them. No pane, tab, kind or
// terminal is an input.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/launch"
	"obor/internal/project"
	"obor/internal/version"
	"obor/internal/view"
)

// The reads' own refusal codes, beside serve's (wire's): a project the request does not name or obor does not register
// (no_project, 400 or 404), a query value the route cannot take (bad_request, 400), and a read that cannot run now
// (unreadable, 503: a config that does not load, a terminal or transcript read that fails, a response that cannot
// stream). disabled is serve's alone: web control is off.
const (
	codeNoProject  = "no_project"
	codeBadRequest = "bad_request"
	codeUnreadable = "unreadable"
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

// ScreenText is /api/v1/agent/screen's answer and a stream's screen event: the agent's name, its pane's last lines as
// text, the styled form the text was read from (empty when the terminal gives none) with its format: ansi, vt or
// text, and the TUI's input area on the text (chromeOf; absent when it cannot be told).
type ScreenText struct {
	Agent  string         `json:"agent"`
	Text   string         `json:"text"`
	Styled string         `json:"styled"`
	Format string         `json:"format"`
	Chrome *agents.Chrome `json:"chrome,omitempty"`
}

// chromeRule is the input-area rule the stream runs: Server.chrome when a test supplies one, chromeOf otherwise.
func (s *Server) chromeRule(read view.Rows, agent, text string) *agents.Chrome {
	if s.chrome != nil {
		return s.chrome(read, agent, text)
	}
	return chromeOf(read, agent, text)
}

// kindNameOf is the kind name the status read lists agent as ("": none).
func kindNameOf(read view.Rows, agent string) string {
	for _, a := range read.Project.Agents {
		if a.Name == agent {
			return a.Agent
		}
	}
	return ""
}

// chromeOf is the input area on agent's screen text by the rule of the kind the status read lists the agent as
// (agents.ChromeOf); nil when the read lists no such agent, its kind is unknown or has no rule, or the rule finds no
// frame (a dialog, a shell): the screen is then sent whole, never refused.
func chromeOf(read view.Rows, agent, text string) *agents.Chrome {
	for _, a := range read.Project.Agents {
		if a.Name != agent {
			continue
		}
		k, ok := read.Config.Kind(a.Agent)
		if !ok {
			return nil
		}
		c, ok := agents.ChromeOf(k, text)
		if !ok {
			return nil
		}
		return &c
	}
	return nil
}

// The stream's reads: its want names them, and an unavailable event names the read that failed.
const (
	readStatus   = "status"
	readScreen   = "screen"
	readMessages = "messages"
)

// Unavailable is a stream's unavailable event: the read that could not run now, with its cause's code from the closed
// set and the prose that says why. Project is the feed's project whose read failed; the agent stream leaves it out.
// An unavailable invalidates that read's value only; each value is current again when its own event (status or screen)
// arrives. The stream sends it once per failure spell, and sends the current status and screen again when the read
// recovers.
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
	rows := s.withMessages(read, agentRows(read, time.Now().Unix()))
	if rows == nil {
		rows = []AgentRow{}
	}
	writeJSON(w, http.StatusOK, rows)
}

// screenAPI is /api/v1/agent/screen?project=<name>&agent=<name>&lines=<n>: the agent's pane's last lines (60 without
// lines), obor read's read. The default is the stream's read, the terminal's styled form; lines over the viewport are
// answered by the text read, format text, with no styled form. Its chrome is the input area by the kind a rows read
// lists the agent as (chromeOf; none when that read fails). An unknown agent is no_agent, one with no identified pane
// not_identified, and a screen that cannot be read unreadable (lines that is no positive number: bad_request).
func (s *Server) screenAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	agent := r.URL.Query().Get("agent")
	if agent == "" {
		refuseV1(w, http.StatusBadRequest, wire.PromptNoAgent, "missing agent")
		return
	}
	lines := screenLines
	if q := r.URL.Query().Get("lines"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n <= 0 {
			refuseV1(w, http.StatusBadRequest, codeBadRequest, "lines is no positive number: "+q)
			return
		}
		lines = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
	defer cancel()
	screen, err := s.screenRead(ctx, p.Root, agent, lines, lines <= screenLines)
	if err != nil {
		refuseScreen(w, err)
		return
	}
	var chrome *agents.Chrome
	if read, err := s.rowsRead(ctx, p.Root); err == nil {
		chrome = chromeOf(read, agent, screen.Text)
	}
	writeJSON(w, http.StatusOK, ScreenText{Agent: agent, Text: screen.Text, Styled: screen.Styled, Format: screen.Format,
		Chrome: chrome})
}

// streamAPI is /api/v1/agent/stream?project=<name>&agent=<name>&want=<reads>&messages_from=<offset>&messages_session=<id>:
// a server-sent stream of the agent's state. want is a comma list of status, screen and messages (absent: status and
// screen). It polls the agent rows read about once a second while the client stays, and the screen at most once a poll:
// when want names it, or when the status row is blocked at a dialog its note names no type of (herdr), which takes its
// type from that read's last port.AnswerScreen rows before the status is sent, so the row and the screen describe one
// frame. It sends `status` with an AgentRow (the first, and each change) when want names it, `screen` with a ScreenText
// (the first, and only when its read changed: the styled form, or the text where the terminal gives none, or its chrome
// by the kind of that poll's status read, found again only when the text or that kind changed; an answer to the agent
// that obor web took polls at once and sends the screen even unchanged: answerNudge), and with messages
// `message` with a MessageEvent, each event carrying the agent's session id: messages_from, the end of the client's last
// page, starts the first poll there and sends the whole lines after it, and without it the first event has no rows and
// the transcript's end, so the client pages back from there; then each poll sends the rows of each whole line the file
// gains, and a reset when the file shrinks, the session is another one, or messages_from is past the file or not at a
// line start (messageFollow). A messages_session that is not the agent's current session is a reset too. The status
// read runs whatever want names: its failures are the stream's. A read that fails, a serve that is down or answers for
// another project, a serve that has not read its terminal yet (serveStarting: serve_down, never no_agent for an agent
// the config names), or a row that leaves the read, sends `unavailable` with
// the cause's code and the read it names (status, screen or messages) once per failure spell. An unavailable invalidates that
// read's value only; each value is current again when its own event arrives, and the first successful read after the
// spell sends the current status and screen again, even unchanged, and a messages read that recovers with nothing
// gained a message event with no rows at the current end. The poll retries every read, so a spell never stops a read
// for the stream, and its first status failure is one line on Log, with the error, for the diagnosis the spell leaves.
// The status read reloads the project's config each poll, so can follows a web.control change; a config that cannot be
// loaded is unavailable {unreadable, status}. The
// start refuses a down, foreign or starting serve with serve_down, an agent the read does not list with no_agent, a want that
// names another read and a messages_from that is no offset with bad_request.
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
	from, hasFrom := int64(0), false
	if v := r.URL.Query().Get("messages_from"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			refuseV1(w, http.StatusBadRequest, codeBadRequest, "messages_from is no offset: "+v)
			return
		}
		from, hasFrom = n, true
	}
	clientSession := r.URL.Query().Get("messages_session")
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
	lastScreen := ""
	sentStatus, sentScreen := false, false
	reset := func() {
		lastStatus, sentStatus = "", false
		lastScreen, sentScreen = "", false
	}
	failingStatus, failingScreen, failingMessages := false, false, false
	follow := messageFollow{from: from, hasFrom: hasFrom, client: clientSession, hasClient: clientSession != ""}
	listed := view.Rows{} // the last status read that listed the agent: the screen's kind
	// The input area of the last screen text by the kind it was found by (chromeOf runs again only when either changed).
	chromeText, chromeKind, chromed := "", "", false
	var chrome *agents.Chrome
	// sendScreen is the poll's screen read as the stream sends it: the screen event when the read changed (the styled
	// form, or the text where the terminal gives none) or its input area did (chromeOf, by the kind of the last status
	// read that listed the agent: read, so a failed status read leaves the screen as it was), or the read's unavailable
	// once per failure spell; false when the client is gone.
	// force sends the poll's screen even when it did not change: the poll right after an answer (answerNudge).
	sendScreen := func(read view.Rows, screen launch.Screen, err error, force bool) bool {
		if err != nil {
			if !failingScreen {
				if !writeEvent(w, fl, "unavailable", Unavailable{Code: screenCode(err), Read: readScreen, Error: err.Error()}) {
					return false
				}
				reset()
			}
			failingScreen = true
			return true
		}
		failingScreen = false
		if kind := kindNameOf(read, agent); !chromed || screen.Text != chromeText || kind != chromeKind {
			chrome, chromeText, chromeKind, chromed = s.chromeRule(read, agent, screen.Text), screen.Text, kind, true
		}
		b, err := json.Marshal(ScreenText{Agent: agent, Text: screen.Text, Styled: screen.Styled, Format: screen.Format,
			Chrome: chrome})
		if err == nil && (string(b) != lastScreen || !sentScreen || force) {
			if !writeEvent(w, fl, "screen", json.RawMessage(b)) {
				return false
			}
			lastScreen, sentScreen = string(b), true
		}
		return true
	}
	// pollMessages is one transcript read: the message event of what it gained (or its reset), or the read's
	// unavailable once per failure spell; nothing while serve's status names no transcript the agent's kind reads. The
	// first read after a failure spell that gains nothing sends a message event with no rows at the current end, so the
	// client knows its messages are current again. false when the client is gone.
	pollMessages := func(read view.Rows) bool {
		path, session, k, err := transcriptOf(read, agent)
		if err != nil {
			return true
		}
		ev, err := follow.poll(agent, session, path, k)
		if err != nil {
			if !failingMessages {
				if !writeEvent(w, fl, "unavailable", Unavailable{Code: codeUnreadable, Read: readMessages, Error: err.Error()}) {
					return false
				}
				reset()
			}
			failingMessages = true
			return true
		}
		recovered := failingMessages
		failingMessages = false
		if ev == nil && recovered {
			ev = &MessageEvent{Agent: agent, Session: follow.session, End: follow.end}
		}
		return ev == nil || writeEvent(w, fl, "message", ev)
	}
	// failStatus is a failed status read: its unavailable once per failure spell, and the spell's first line on Log
	// with the error (the diagnosis a spell leaves; every poll would flood it); false when the client is gone.
	failStatus := func(u Unavailable) bool {
		if !failingStatus {
			s.logf("%s: %s: the status read failed: %s (%s)", p.Name, agent, u.Error, u.Code)
			if !writeEvent(w, fl, "unavailable", u) {
				return false
			}
			reset()
		}
		failingStatus = true
		return true
	}
	nudged := false // this poll follows an answer to the agent: its screen goes even unchanged
	for {
		// Taken before the poll's reads: an answer during them nudges the next poll at once.
		answered := s.answered.after(p.Root, agent)
		ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
		read, err := s.rowsRead(ctx, p.Root)
		cancel()
		// The poll's one screen read, run on first use: a blocked row's dialog and the screen event read the same frame.
		var screen launch.Screen
		var screenErr error
		screenDone := false
		readScreen := func() (launch.Screen, error) {
			if !screenDone {
				ctx, cancel := context.WithTimeout(r.Context(), askTimeout)
				screen, screenErr = s.screenRead(ctx, p.Root, agent, screenLines, true)
				cancel()
				screenDone = true
			}
			return screen, screenErr
		}
		if row, u := agentState(read, err, agent, time.Now().Unix()); u != nil {
			if !failStatus(*u) {
				return
			}
		} else {
			failingStatus = false
			listed = read
			if want.status {
				row = s.withMessages(read, []AgentRow{row})[0]
				if row.Dialog != nil { // the screen names the free-text choice, and the type when the note names none
					answerScreen := func() (string, error) {
						sc, err := readScreen()
						return answerRows(sc.Text), err
					}
					row.Dialog = dialogOf(read, row.Name, row.Role, row.Status, row.Note, answerScreen)
					// serve's question, when the same frame shows one of its questions (start: its first, untouched)
					row.Question = questionOf(read, row.Name, row.Role, answerScreen)
				}
				if b, e := json.Marshal(row); e == nil && (string(b) != lastStatus || !sentStatus) {
					if !writeEvent(w, fl, "status", row) {
						return
					}
					lastStatus, sentStatus = string(b), true
				}
			}
			if want.messages && !pollMessages(read) {
				return
			}
		}
		if want.screen {
			if sc, err := readScreen(); !sendScreen(listed, sc, err, nudged) {
				return
			}
		}
		nudged = false
		select {
		case <-r.Context().Done():
			return
		case <-answered:
			nudged = true
		case <-time.After(s.streamPoll()):
		}
	}
}

// answerNudge is the agent streams' read at once after an answer obor web took (Server.control): a stream takes
// after's channel before each poll, and nudge closes the channels of the answered agent's streams, so each polls
// again at once and sends its screen even unchanged. The forced screen may reach the page before or after serve's
// reply; the page's Answer panel counts screen events from the press, so a press waits for this screen and not for one
// after the reply; the poll interval stays the stream's own.
type answerNudge struct {
	mu   sync.Mutex
	wait map[string]chan struct{} // by project root and agent: closed at the next answer to that agent
}

// after is the channel the next answer to agent in the project at root closes.
func (n *answerNudge) after(root, agent string) <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	key := root + "\x00" + agent
	c, ok := n.wait[key]
	if !ok {
		if n.wait == nil {
			n.wait = map[string]chan struct{}{}
		}
		c = make(chan struct{})
		n.wait[key] = c
	}
	return c
}

// nudge wakes the streams waiting on an answer to agent in the project at root (after); none waits: nothing.
func (n *answerNudge) nudge(root, agent string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	key := root + "\x00" + agent
	if c, ok := n.wait[key]; ok {
		close(c)
		delete(n.wait, key)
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

// answerRows is a screen text's last port.AnswerScreen rows (agents.ScreenRows): the bottom of the screen, where a
// kind's rule finds a dialog.
func answerRows(text string) string {
	rows := agents.ScreenRows(text)
	if len(rows) > port.AnswerScreen {
		rows = rows[len(rows)-port.AnswerScreen:]
	}
	return strings.Join(rows, "\n")
}

// The reads a stream sends (its want): status and screen when the request names none.
type wants struct{ status, screen, messages bool }

// streamWant is the stream's want query, a comma list of status, screen and messages ("": status and screen); an
// unknown name is an error naming it.
func streamWant(q string) (wants, error) {
	if q == "" {
		return wants{status: true, screen: true}, nil
	}
	var w wants
	for _, name := range strings.Split(q, ",") {
		switch name {
		case readStatus:
			w.status = true
		case readScreen:
			w.screen = true
		case readMessages:
			w.messages = true
		default:
			return wants{}, fmt.Errorf("want names no read of the stream: %q (status, screen, messages)", name)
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

// refuseScreen maps the screen read's typed refusals to their v1 codes: launch.ErrUnknownAgent is no_agent, its
// ErrNoPane not_identified, and anything else (the terminal, a config that does not load) unreadable.
func refuseScreen(w http.ResponseWriter, err error) {
	status, code := http.StatusServiceUnavailable, screenCode(err)
	if code != codeUnreadable {
		status = http.StatusNotFound
	}
	refuseV1(w, status, code, err.Error())
}

// screenCode is the v1 code of a screen read's refusal: launch.ErrUnknownAgent is no_agent, its ErrNoPane
// not_identified, and anything else (the terminal, a config that does not load) unreadable.
func screenCode(err error) string {
	switch {
	case errors.Is(err, launch.ErrUnknownAgent):
		return wire.PromptNoAgent
	case errors.Is(err, launch.ErrNoPane):
		return wire.PromptNotIdentified
	default:
		return codeUnreadable
	}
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

// screenRead is one screen read: Server.Screen when a caller supplies it (cmd/obor wires obor's own), a terminal
// refusal otherwise (a server with no terminal has no screen to read). styled asks for the terminal's styled form; a
// text read has no styled form, so its styled is empty and its format text.
func (s *Server) screenRead(ctx context.Context, root, agent string, lines int, styled bool) (launch.Screen, error) {
	if s.Screen == nil {
		return launch.Screen{}, fmt.Errorf("%w: no screen reader", launch.ErrTerminalUnreachable)
	}
	screen, err := s.Screen(ctx, root, agent, lines, styled)
	if !styled || screen.Format == port.FormatText {
		screen.Styled, screen.Format = "", port.FormatText
	}
	return screen, err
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
