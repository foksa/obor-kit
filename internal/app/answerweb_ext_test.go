package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"obor/internal/app/wire"
	"obor/internal/project"
	"obor/internal/web"
)

// postAnswer posts body to obor web's answer route (POST /api/v1/agent/answer), the page's request, whose serve is
// r's app (its socket in memory): the HTTP status and the body's state (a walk's done or partial) or refusal code.
func (r *loopRig) postAnswer(body string) (int, string) {
	r.t.Helper()
	s := &web.Server{
		Projects: func() []project.Project { return []project.Project{{Name: "pj", Root: r.p.Root}} },
		Call:     func(_ context.Context, _ string, c wire.Req) (string, error) { return r.ask(c) },
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agent/answer", strings.NewReader(body))
	req.Host = web.DefaultListen
	req.Header.Set("Origin", "http://"+web.DefaultListen)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	var out struct {
		State string `json:"state"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		r.t.Fatalf("answer route: %d %q is no JSON: %v", w.Code, w.Body.String(), err)
	}
	return w.Code, out.State + out.Code
}

// The production boundary of the keys face's unanswered refusal and its recovery: the page's requests through obor
// web's answer route into serve's real read and walk, the terminal a fake. A closing action while another question
// reads no answer is 409 unanswered with nothing sent (Claude's submit by the colour's `☐` tab; agy's own text on its
// last question by serve's record, after serve's next left the colour unanswered), and the page's Go to, go with its
// step, walks back to that question (200 done, one Left).
func TestAnswerUnansweredThenGoThroughTheWeb(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, kind string
		held       *wire.Question
		frames     []string
		before     string // a request first ("": none) and the key it sends
		beforeKey  string
		closing    string
	}{
		{"Claude's submit", "claude", colourFruits("toolu_q"), []string{"claude-rightleft-1-right.txt",
			"claude-rightleft-3-left.txt"}, "", "", `"action":"submit"`},
		{"agy's own text on its last question", "agy", agyAsked(false), []string{"agy-act-0-open.txt",
			"agy-act-1-next-right.txt", "agy-act-4-back-left.txt"}, `"action":"next"`, "keys right",
			`"action":"text","text":"Kiwi"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := questionRig(t, c.kind, c.held, probeFrames(t, c.frames...)...)
				r.waitProven(c.held.ID)
				var sent []string
				if c.before != "" {
					if status, state := r.postAnswer(`{"project":"pj","agent":"pj-rev",` + c.before +
						`,"call_id":"w0"}`); status != http.StatusOK || state != wire.AnswerDone {
						t.Fatalf("precondition %s: %d %q; want 200 done", c.before, status, state)
					}
					sent = append(sent, c.beforeKey)
				}
				status, code := r.postAnswer(`{"project":"pj","agent":"pj-rev",` + c.closing + `,"call_id":"w1"}`)
				if status != http.StatusConflict || code != wire.AnswerUnanswered {
					t.Fatalf("%s: %d %q; want 409 unanswered", c.closing, status, code)
				}
				if s := strings.Join(r.sentInto("w1:p6"), " | "); s != strings.Join(sent, " | ") {
					t.Fatalf("the refused action sent into w1:p6: %q", s)
				}
				status, state := r.postAnswer(`{"project":"pj","agent":"pj-rev","action":"go","step":1,"call_id":"w2"}`)
				if status != http.StatusOK || state != wire.AnswerDone {
					t.Fatalf("go to step 1: %d %q; want 200 done", status, state)
				}
				if s := strings.Join(r.sentInto("w1:p6"), " | "); s != strings.Join(append(sent, "keys left"), " | ") {
					t.Errorf("sent into w1:p6: %q; want go's Left after %q", s, sent)
				}
			})
		})
	}
}
