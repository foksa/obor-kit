package web

// obor web's agent-session writes: POST /api/v1/agent/prompt, /api/v1/agent/interrupt, /api/v1/agent/answer and
// /api/v1/task/resume. Each is one request to the project's serve from the owner on the web, its call id the client's,
// and its refusal serve's code with the code's status; a POST is taken only from the page itself.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/view"
)

// The prompt and the interrupt reach serve as the owner's web request, with the client's call id and the target agent,
// and answer serve's reply.
func TestPromptAndInterruptViaWeb(t *testing.T) {
	p, _, s := fixture(t)
	spy := &callSpy{reply: "PROMPTED pj-lead (typed into pane w1:p1)"}
	s.Call = spy.call
	h := s.Handler()

	w := post(h, "/api/v1/agent/prompt",
		`{"project":"pj","agent":"pj-lead","text":"look at it","call_id":"c-1"}`, DefaultListen)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reply":"PROMPTED pj-lead`) {
		t.Fatalf("prompt: %d %s", w.Code, w.Body.String())
	}
	calls := spy.all()
	if len(calls) != 1 || calls[0].method != wire.MethodOwnerPrompt || calls[0].root != p.Root ||
		calls[0].c.Agent != "" || calls[0].c.Role != "" || calls[0].c.To != "pj-lead" || calls[0].c.CallID != "c-1" ||
		calls[0].c.Note != "look at it" || calls[0].c.Source != "web" || calls[0].c.Clear {
		t.Fatalf("serve was asked %+v, want one owner prompt of pj-lead, call c-1, from the web, no clear", calls)
	}
	// the body's clear is the request's: the page replaces the input line first.
	w = post(h, "/api/v1/agent/prompt",
		`{"project":"pj","agent":"pj-lead","text":"replace it","clear":true,"call_id":"c-3"}`, DefaultListen)
	if w.Code != http.StatusOK {
		t.Fatalf("prompt with clear: %d %s", w.Code, w.Body.String())
	}
	calls = spy.all()
	if len(calls) != 2 || calls[1].method != wire.MethodOwnerPrompt || calls[1].c.Note != "replace it" ||
		!calls[1].c.Clear {
		t.Fatalf("serve was asked %+v, want the second owner prompt with clear", calls)
	}

	spy.reply = "INTERRUPTED pj-lead (pane w1:p1)"
	w = post(h, "/api/v1/agent/interrupt", `{"project":"pj","agent":"pj-lead","call_id":"c-2"}`, DefaultListen)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reply":"INTERRUPTED pj-lead`) {
		t.Fatalf("interrupt: %d %s", w.Code, w.Body.String())
	}
	calls = spy.all()
	if len(calls) != 3 || calls[2].method != wire.MethodInterrupt || calls[2].root != p.Root ||
		calls[2].c.Agent != "pj-lead" || calls[2].c.Role != "" || calls[2].c.CallID != "c-2" ||
		calls[2].c.Source != "web" {
		t.Fatalf("serve was asked %+v, want one interrupt of pj-lead, call c-2, from the web", calls)
	}
}

// The answer reaches serve as the owner's web request: the target agent, the body's keys in order and its text, the
// client's call id and source web, and answers serve's reply.
func TestAnswerViaWeb(t *testing.T) {
	p, _, s := fixture(t)
	spy := &callSpy{reply: "ANSWERED pj-lead (2, text)"}
	s.Call = spy.call
	w := post(s.Handler(), "/api/v1/agent/answer",
		`{"project":"pj","agent":"pj-lead","keys":["down","2"],"text":"blue","call_id":"c-4"}`, DefaultListen)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reply":"ANSWERED pj-lead`) {
		t.Fatalf("answer: %d %s", w.Code, w.Body.String())
	}
	calls := spy.all()
	if len(calls) != 1 || calls[0].method != wire.MethodAnswer || calls[0].root != p.Root ||
		calls[0].c.Agent != "pj-lead" || calls[0].c.Role != "" || calls[0].c.CallID != "c-4" ||
		!slices.Equal(calls[0].c.Keys, []string{"down", "2"}) || calls[0].c.Text != "blue" ||
		calls[0].c.Source != wire.PromptWeb {
		t.Fatalf("serve was asked %+v, want one answer at pj-lead, keys down 2, text blue, call c-4, from the web", calls)
	}
}

// questionReplyBodies reads the shared fixture of a question answer's two 200 bodies (testdata/question-reply.json):
// the page's client test reads the same file, so the route and the page cannot pass on different shapes.
func questionReplyBodies(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "question-reply.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx map[string]json.RawMessage
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatalf("testdata/question-reply.json: %v", err)
	}
	if fx["done"] == nil || fx["partial"] == nil {
		t.Fatalf("testdata/question-reply.json names no done or partial body: %v", fx)
	}
	return fx
}

// The form's answer reaches serve with the question's id and the answers (no keys), and its reply comes back as the
// walk's state (the page's contract): done alone, or partial with serve's why; the route waits past the walk's bound.
func TestAnswerQuestionViaWeb(t *testing.T) {
	p, _, s := fixture(t)
	if callWait(&wire.AnswerReq{}) <= wire.AnswerWalkBound {
		t.Errorf("the answer route waits %s, not past the walk's bound %s", callWait(&wire.AnswerReq{}), wire.AnswerWalkBound)
	}
	body := `{"project":"pj","agent":"pj-lead","question":"toolu_q","answers":[{"options":[1],"text":""},` +
		`{"options":[0,2],"text":"Kiwi"}],"call_id":"c-5"}`
	bodies := questionReplyBodies(t)
	var partial struct {
		Why string `json:"why"`
	}
	if err := json.Unmarshal(bodies["partial"], &partial); err != nil || partial.Why == "" {
		t.Fatalf("the fixture's partial body names no why: %s", bodies["partial"])
	}
	for _, c := range []struct {
		reply string
		want  json.RawMessage
	}{
		{wire.QuestionAnswered("pj-lead", "toolu_q", 7), bodies["done"]},
		{wire.QuestionPartial("pj-lead", "toolu_q", partial.Why), bodies["partial"]},
	} {
		spy := &callSpy{reply: c.reply}
		var got struct {
			Question string                  `json:"question"`
			Answers  []agents.QuestionAnswer `json:"answers"`
		}
		s.Call = func(ctx context.Context, root string, r wire.Req) (string, error) {
			b, _ := json.Marshal(r)
			_ = json.Unmarshal(b, &got)
			return spy.call(ctx, root, r)
		}
		w := post(s.Handler(), "/api/v1/agent/answer", body, DefaultListen)
		var gotBody, wantBody any
		_ = json.Unmarshal(w.Body.Bytes(), &gotBody)
		_ = json.Unmarshal(c.want, &wantBody)
		if w.Code != http.StatusOK || !reflect.DeepEqual(gotBody, wantBody) {
			t.Errorf("reply %q: %d %s, want 200 with %s", c.reply, w.Code, w.Body.String(), c.want)
		}
		calls := spy.all()
		want := []agents.QuestionAnswer{{Options: []int{1}}, {Options: []int{0, 2}, Text: "Kiwi"}}
		if len(calls) != 1 || calls[0].method != wire.MethodAnswer || calls[0].root != p.Root ||
			calls[0].c.Agent != "pj-lead" || calls[0].c.CallID != "c-5" || len(calls[0].c.Keys) != 0 ||
			calls[0].c.Source != wire.PromptWeb || got.Question != "toolu_q" || !reflect.DeepEqual(got.Answers, want) {
			t.Errorf("serve was asked %+v (question %q, answers %+v), want one answer to toolu_q with the two answers",
				calls, got.Question, got.Answers)
		}
	}
}

// A keys-face action reaches serve with the action and its digit or step (no keys, no question), and its reply comes
// back as the walk's state: done alone, or partial with serve's why.
func TestAnswerActionViaWeb(t *testing.T) {
	p, _, s := fixture(t)
	for _, c := range []struct {
		body, action string
		digit, step  int
		reply, want  string
	}{
		{`{"project":"pj","agent":"pj-lead","action":"choose","digit":2,"call_id":"c-6"}`, "choose", 2, 0,
			wire.ActionAnswered("pj-lead", "choose", 1), `{"state":"done"}`},
		{`{"project":"pj","agent":"pj-lead","action":"choose","digit":2,"call_id":"c-6"}`, "choose", 2, 0,
			wire.ActionPartial("pj-lead", "choose", "choose stopped: why"), `{"state":"partial","why":"choose stopped: why"}`},
		{`{"project":"pj","agent":"pj-lead","action":"go","step":1,"call_id":"c-6"}`, "go", 0, 1,
			wire.ActionAnswered("pj-lead", "go", 2), `{"state":"done"}`},
	} {
		spy := &callSpy{reply: c.reply}
		var got wire.AnswerReq
		s.Call = func(ctx context.Context, root string, r wire.Req) (string, error) {
			if a, ok := r.(*wire.AnswerReq); ok {
				got = *a
			}
			return spy.call(ctx, root, r)
		}
		w := post(s.Handler(), "/api/v1/agent/answer", c.body, DefaultListen)
		var gotBody, wantBody any
		_ = json.Unmarshal(w.Body.Bytes(), &gotBody)
		_ = json.Unmarshal([]byte(c.want), &wantBody)
		if w.Code != http.StatusOK || !reflect.DeepEqual(gotBody, wantBody) {
			t.Errorf("reply %q: %d %s, want 200 with %s", c.reply, w.Code, w.Body.String(), c.want)
		}
		if calls := spy.all(); len(calls) != 1 || calls[0].root != p.Root || got.Agent != "pj-lead" ||
			got.Action != c.action || got.Digit != c.digit || got.Step != c.step || len(got.Keys) != 0 ||
			got.Question != "" || got.CallID != "c-6" || got.Source != wire.PromptWeb {
			t.Errorf("serve was asked %+v, want one %s (digit %d, step %d) for pj-lead from the web", got, c.action,
				c.digit, c.step)
		}
	}
}

// The start reaches serve as the owner's web request: the target agent, the body's fresh, the client's call id and
// source web, and answers serve's reply.
func TestStartViaWeb(t *testing.T) {
	p, _, s := fixture(t)
	spy := &callSpy{reply: "RESTARTED pj-lead (pane w1:p3, session new)"}
	s.Call = spy.call
	w := post(s.Handler(), "/api/v1/agent/start", `{"project":"pj","agent":"pj-lead","fresh":true,"call_id":"c-5"}`,
		DefaultListen)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reply":"RESTARTED pj-lead`) {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	calls := spy.all()
	if len(calls) != 1 || calls[0].method != wire.MethodAgentStart || calls[0].root != p.Root ||
		calls[0].c.Agent != "pj-lead" || calls[0].c.Role != "" || calls[0].c.CallID != "c-5" || !calls[0].c.Fresh ||
		calls[0].c.Source != wire.PromptWeb {
		t.Fatalf("serve was asked %+v, want one fresh start of pj-lead, call c-5, from the web", calls)
	}
}

// controlRoutes is the five agent-session writes, each with a body serve is asked for.
var controlRoutes = []struct{ name, url, body string }{
	{"prompt", "/api/v1/agent/prompt", `{"project":"pj","agent":"pj-lead","text":"hi","call_id":"c"}`},
	{"interrupt", "/api/v1/agent/interrupt", `{"project":"pj","agent":"pj-lead","call_id":"c"}`},
	{"answer", "/api/v1/agent/answer", `{"project":"pj","agent":"pj-lead","keys":["1"],"call_id":"c"}`},
	{"start", "/api/v1/agent/start", `{"project":"pj","agent":"pj-lead","call_id":"c"}`},
	{"resume", "/api/v1/task/resume", `{"project":"pj","task":"T-01","text":"go on","call_id":"c"}`},
}

// Each of serve's refusal codes keeps its code and gets the code's status, on every write.
func TestControlRefusalsKeepServeCode(t *testing.T) {
	for _, c := range []struct {
		code   string
		status int
	}{
		{wire.PromptBlocked, http.StatusConflict},
		{wire.PromptNoAgent, http.StatusNotFound},
		{wire.PromptStopped, http.StatusConflict},
		{wire.PromptNotIdentified, http.StatusConflict},
		{wire.PromptWorker, http.StatusForbidden},
		{wire.PromptIntegrator, http.StatusForbidden},
		{wire.Disabled, http.StatusForbidden},
		{wire.PromptTooLong, http.StatusRequestEntityTooLarge},
		{wire.PromptServeDown, http.StatusServiceUnavailable},
		{wire.AnswerNotBlocked, http.StatusConflict},
		{wire.AnswerGone, http.StatusConflict},
		{wire.AnswerMismatch, http.StatusConflict},
		{wire.AnswerBusy, http.StatusConflict},
		{wire.AnswerUnanswered, http.StatusConflict},
		{wire.StartNoSession, http.StatusConflict},
		{wire.StartFailed, http.StatusBadGateway},
	} {
		for _, route := range controlRoutes {
			_, _, s := fixture(t)
			s.Call = func(context.Context, string, wire.Req) (string, error) {
				return "", &wire.Refusal{Code: c.code, Text: "refused: " + c.code}
			}
			w := post(s.Handler(), route.url, route.body, DefaultListen)
			status, code, msg := refusal(t, w)
			if status != c.status || code != c.code || msg != "refused: "+c.code {
				t.Errorf("%s, %s: %d %q %q, want %d %q its prose", route.name, c.code, status, code, msg,
					c.status, c.code)
			}
		}
	}
}

// A body with no project is 400 no_project and one naming a project obor does not register 404 no_project, on every
// write, and serve is never asked.
func TestControlProjectRefusalsAreNoProject(t *testing.T) {
	for _, route := range controlRoutes {
		for _, c := range []struct {
			name, project string
			status        int
		}{
			{"missing", "", http.StatusBadRequest},
			{"unknown", "nope", http.StatusNotFound},
		} {
			_, _, s := fixture(t)
			called := false
			s.Call = func(context.Context, string, wire.Req) (string, error) {
				called = true
				return "ok", nil
			}
			body := strings.Replace(route.body, `"project":"pj"`, `"project":"`+c.project+`"`, 1)
			if body == route.body {
				t.Fatalf("%s: the body %s names no project pj to replace", route.name, route.body)
			}
			status, code, msg := refusal(t, post(s.Handler(), route.url, body, DefaultListen))
			if status != c.status || code != codeNoProject || msg == "" {
				t.Errorf("%s, %s project: %d %q %q, want %d %q and its prose", route.name, c.name, status, code, msg,
					c.status, codeNoProject)
			}
			if called {
				t.Errorf("%s, %s project: serve was asked", route.name, c.name)
			}
		}
	}
}

// A body with no call id is 400 on every write, as is a resume with no task, and serve is never asked.
func TestControlBodyWithoutCallIDIs400(t *testing.T) {
	_, _, s := fixture(t)
	spy := &callSpy{reply: "ok"}
	s.Call = spy.call
	h := s.Handler()
	bodies := map[string]string{"resume without a task": strings.Replace(controlRoutes[4].body, `"task":"T-01",`, "", 1)}
	if bodies["resume without a task"] == controlRoutes[4].body {
		t.Fatalf("precondition: the resume body %s names the task T-01", controlRoutes[4].body)
	}
	for _, route := range controlRoutes {
		body := strings.Replace(route.body, `,"call_id":"c"`, "", 1)
		if body == route.body {
			t.Fatalf("precondition: the %s body %s ends with its call id", route.name, route.body)
		}
		bodies[route.name+" without a call id"] = body
	}
	urls := map[string]string{"resume without a task": controlRoutes[4].url}
	for _, route := range controlRoutes {
		urls[route.name+" without a call id"] = route.url
	}
	for name, body := range bodies {
		if w := post(h, urls[name], body, DefaultListen); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, w.Code, w.Body.String())
		}
	}
	if calls := spy.all(); len(calls) != 0 {
		t.Errorf("a body the write refuses asked serve: %+v", calls)
	}
}

// Serve not there is 503 with serve_down, on every write, even though the transport's error carries no code.
func TestControlServeDownIs503(t *testing.T) {
	for _, route := range controlRoutes {
		_, _, s := fixture(t)
		s.Call = func(context.Context, string, wire.Req) (string, error) {
			return "", errors.Join(errServeDown, errors.New("dial unix x: connect: connection refused"))
		}
		w := post(s.Handler(), route.url, route.body, DefaultListen)
		status, code, _ := refusal(t, w)
		if status != http.StatusServiceUnavailable || code != wire.PromptServeDown {
			t.Errorf("%s with serve down: %d %q, want 503 %q", route.url, status, code, wire.PromptServeDown)
		}
	}
}

// A call its deadline ended before serve answered (wire's GaveUp, or a deadline the transport wraps) is 504 with code
// indeterminate and serve's prose, on every write: no refusal code and no serve_down, since serve may still complete
// it.
func TestControlServeDeadlineIsIndeterminate(t *testing.T) {
	const gave = "obor serve did not answer resume in 12s: it may still be working on it"
	for _, route := range controlRoutes {
		for _, e := range []error{
			&wire.GaveUp{Text: gave},
			fmt.Errorf("read unix x: %w", context.DeadlineExceeded),
		} {
			_, _, s := fixture(t)
			s.Call = func(context.Context, string, wire.Req) (string, error) { return "", e }
			w := post(s.Handler(), route.url, route.body, DefaultListen)
			status, code, msg := refusal(t, w)
			if status != http.StatusGatewayTimeout || code != wire.Indeterminate || msg != "pj: "+e.Error() {
				t.Errorf("%s, serve deadline %v: %d %q %q, want 504 %q with serve's prose", route.name, e, status, code,
					msg, wire.Indeterminate)
			}
		}
	}
}

// A POST on a route that takes none is 405 with Allow GET, HEAD, and its text names every write route of the table:
// the start's included.
func TestPostElsewhereNamesEveryWriteRoute(t *testing.T) {
	_, _, s := fixture(t)
	w := post(s.Handler(), "/api/view?project=pj", `{}`, DefaultListen)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST /api/view: %d (Allow %q), want 405 with Allow GET, HEAD", w.Code, w.Header().Get("Allow"))
	}
	paths := WritePaths()
	if len(paths) != 7 || !slices.Contains(paths, "/api/v1/agent/start") {
		t.Fatalf("precondition: the table's seven write routes, the start's among them: %q", paths)
	}
	for _, path := range paths {
		if !strings.Contains(w.Body.String(), path+",") && !strings.Contains(w.Body.String(), path+" ") {
			t.Errorf("the 405 %s does not name the write route %s", w.Body.String(), path)
		}
	}
}

// The writes are POST only, and a POST on one from another origin is 403 and asks serve nothing.
func TestControlWritesArePostOnlyFromThePage(t *testing.T) {
	_, _, s := fixture(t)
	spy := &callSpy{reply: "ok"}
	s.Call = spy.call
	h := s.Handler()
	for _, route := range controlRoutes {
		for _, m := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
			w := at(h, m, route.url, DefaultListen)
			if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
				t.Errorf("%s %s: %d (Allow %q), want 405 with Allow POST", m, route.url, w.Code,
					w.Header().Get("Allow"))
			}
		}
		for _, edit := range []func(*http.Request){
			func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
			func(r *http.Request) { r.Header.Del("Origin") },
			func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
			func(r *http.Request) { r.Host = "evil.example:8787" },
		} {
			w := post(h, route.url, route.body, DefaultListen, edit)
			if w.Code != http.StatusForbidden {
				t.Errorf("%s from another origin: %d %s, want 403", route.url, w.Code, w.Body.String())
			}
		}
	}
	if calls := spy.all(); len(calls) != 0 {
		t.Errorf("a refused POST asked serve: %+v", calls)
	}
}

// The resume of a lane worker's task reaches serve as the owner's resume from the web (no agent, no role, source web),
// with the client's call id, the task and the owner's word, and answers serve's reply.
func TestResumeWorkerTaskViaWeb(t *testing.T) {
	p, v, s := fixture(t)
	if len(v.Lanes) != 1 || v.Lanes[0].Task != "T-01" || v.Lanes[0].Agent != "pj-l1" {
		t.Fatalf("precondition: L-01's worker pj-l1 holds T-01: %+v", v.Lanes)
	}
	spy := &callSpy{reply: "RESUMED T-01: line (-)"}
	s.Call = spy.call
	w := post(s.Handler(), "/api/v1/task/resume", `{"project":"pj","task":"T-01","text":"go on","call_id":"c-3"}`,
		DefaultListen)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reply":"RESUMED T-01`) {
		t.Fatalf("resume: %d %s", w.Code, w.Body.String())
	}
	calls := spy.all()
	if len(calls) != 1 || calls[0].method != wire.MethodResume || calls[0].root != p.Root ||
		calls[0].c.Agent != "" || calls[0].c.Role != "" || calls[0].c.Task != "T-01" || calls[0].c.Note != "go on" ||
		calls[0].c.CallID != "c-3" || calls[0].c.Source != "web" {
		t.Fatalf("serve was asked %+v, want one owner's resume of T-01 from the web, call c-3, the word go on", calls)
	}
}

// The resume route decides nothing from the view: a task no lane worker holds in it (a waiting task, the nightly), with
// the view's serve down too, is asked of serve, and serve's reply (a retry's stored one) is the answer.
func TestResumeForwardsWhatTheViewDoesNotHold(t *testing.T) {
	_, v, s := fixture(t)
	if len(v.Lanes) != 1 || v.Lanes[0].Task != "T-01" {
		t.Fatalf("precondition: the view's only lane worker holds T-01: %+v", v.Lanes)
	}
	down := v
	down.Serve = view.Serve{Up: false, Error: "obor serve is not running"}
	s.Build = func(context.Context, string) (view.Project, error) { return down, nil }
	spy := &callSpy{reply: "RESUMED T-02: line (-)"}
	s.Call = spy.call
	for _, task := range []string{"T-02", "nightly"} {
		w := post(s.Handler(), "/api/v1/task/resume",
			`{"project":"pj","task":"`+task+`","text":"go on","call_id":"c-`+task+`"}`, DefaultListen)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reply":"RESUMED T-02: line (-)"`) {
			t.Errorf("resume of %s: %d %s, want 200 with serve's reply", task, w.Code, w.Body.String())
		}
	}
	calls := spy.all()
	if len(calls) != 2 || calls[0].c.Task != "T-02" || calls[0].c.CallID != "c-T-02" || calls[1].c.Task != "nightly" ||
		calls[1].c.CallID != "c-nightly" {
		t.Errorf("serve was asked %+v, want the resume of T-02 and of nightly, each with its call id", calls)
	}
}
