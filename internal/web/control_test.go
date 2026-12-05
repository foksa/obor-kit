package web

// obor web's agent-session writes: POST /api/v1/agent/prompt, /api/v1/agent/interrupt and /api/v1/task/resume. Each
// is one request to the project's serve from the owner on the web, its call id the client's, and its refusal serve's
// code with the code's status; a POST is taken only from the page itself.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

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
		calls[0].c.Note != "look at it" || calls[0].c.Source != "web" {
		t.Fatalf("serve was asked %+v, want one owner prompt of pj-lead, call c-1, from the web", calls)
	}

	spy.reply = "INTERRUPTED pj-lead (pane w1:p1)"
	w = post(h, "/api/v1/agent/interrupt", `{"project":"pj","agent":"pj-lead","call_id":"c-2"}`, DefaultListen)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reply":"INTERRUPTED pj-lead`) {
		t.Fatalf("interrupt: %d %s", w.Code, w.Body.String())
	}
	calls = spy.all()
	if len(calls) != 2 || calls[1].method != wire.MethodInterrupt || calls[1].root != p.Root ||
		calls[1].c.Agent != "pj-lead" || calls[1].c.Role != "" || calls[1].c.CallID != "c-2" ||
		calls[1].c.Source != "web" {
		t.Fatalf("serve was asked %+v, want one interrupt of pj-lead, call c-2, from the web", calls)
	}
}

// Each of serve's refusal codes keeps its code and gets the code's status, on both writes.
func TestControlRefusalsKeepServeCode(t *testing.T) {
	for _, c := range []struct {
		code   string
		status int
	}{
		{codeBlocked, http.StatusConflict},
		{codeNoAgent, http.StatusNotFound},
		{codeStopped, http.StatusConflict},
		{codeNotIdentified, http.StatusConflict},
		{codeWorker, http.StatusForbidden},
		{codeIntegrator, http.StatusForbidden},
		{codeDisabled, http.StatusForbidden},
		{codeTooLong, http.StatusRequestEntityTooLarge},
		{codeServeDown, http.StatusServiceUnavailable},
	} {
		for _, route := range []struct{ name, url, body string }{
			{"prompt", "/api/v1/agent/prompt",
				`{"project":"pj","agent":"pj-lead","text":"hi","call_id":"c"}`},
			{"interrupt", "/api/v1/agent/interrupt", `{"project":"pj","agent":"pj-lead","call_id":"c"}`},
		} {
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

// Serve not there is 503 with serve_down, on both writes, even though the transport's error carries no code.
func TestControlServeDownIs503(t *testing.T) {
	for _, route := range []struct{ url, body string }{
		{"/api/v1/agent/prompt", `{"project":"pj","agent":"pj-lead","text":"hi","call_id":"c"}`},
		{"/api/v1/agent/interrupt", `{"project":"pj","agent":"pj-lead","call_id":"c"}`},
	} {
		_, _, s := fixture(t)
		s.Call = func(context.Context, string, wire.Req) (string, error) {
			return "", errors.Join(errServeDown, errors.New("dial unix x: connect: connection refused"))
		}
		w := post(s.Handler(), route.url, route.body, DefaultListen)
		status, code, _ := refusal(t, w)
		if status != http.StatusServiceUnavailable || code != codeServeDown {
			t.Errorf("%s with serve down: %d %q, want 503 %q", route.url, status, code, codeServeDown)
		}
	}
}

// The writes are POST only, and a POST on one from another origin is 403 and asks serve nothing.
func TestControlWritesArePostOnlyFromThePage(t *testing.T) {
	_, _, s := fixture(t)
	spy := &callSpy{reply: "ok"}
	s.Call = spy.call
	h := s.Handler()
	for _, route := range []struct{ url, body string }{
		{"/api/v1/agent/prompt", `{"project":"pj","agent":"pj-lead","text":"hi","call_id":"c"}`},
		{"/api/v1/agent/interrupt", `{"project":"pj","agent":"pj-lead","call_id":"c"}`},
		{"/api/v1/task/resume", `{"project":"pj","task":"T-01","text":"go on","call_id":"c"}`},
	} {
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

// A task no lane worker holds (a waiting task, the nightly) is no_agent and asks serve nothing; serve down is
// serve_down.
func TestResumeRefusesANonWorkerTask(t *testing.T) {
	_, v, s := fixture(t)
	spy := &callSpy{reply: "ok"}
	s.Call = spy.call
	for _, task := range []string{"T-02", "nightly"} {
		w := post(s.Handler(), "/api/v1/task/resume",
			`{"project":"pj","task":"`+task+`","text":"go on","call_id":"c"}`, DefaultListen)
		status, code, msg := refusal(t, w)
		if status != http.StatusNotFound || code != codeNoAgent || !strings.Contains(msg, "no lane worker holds "+task) {
			t.Errorf("resume of %s: %d %q %q, want 404 %q naming the task", task, status, code, msg, codeNoAgent)
		}
	}
	down := v
	down.Serve = view.Serve{Up: false, Error: "obor serve is not running"}
	s.Build = func(context.Context, string) (view.Project, error) { return down, nil }
	w := post(s.Handler(), "/api/v1/task/resume", `{"project":"pj","task":"T-01","text":"go on","call_id":"c"}`,
		DefaultListen)
	if status, code, _ := refusal(t, w); status != http.StatusServiceUnavailable || code != codeServeDown {
		t.Errorf("resume with serve down: %d %q, want 503 %q", status, code, codeServeDown)
	}
	if calls := spy.all(); len(calls) != 0 {
		t.Errorf("a refused resume asked serve: %+v", calls)
	}
}
