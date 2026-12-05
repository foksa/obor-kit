package main

// WW-L1's verdict: what became of a prompt typed while the agent worked. This file carries no build tag, so its tests
// run in `go test ./...`; the live row that feeds it (live_working.go) is behind the conformance tag.

import (
	"regexp"
	"strings"
	"time"
)

// The row's marks: the sleep turn answers WWA21, the marker prompt (its text opens with wwEcho) WWB42. Neither prompt's
// own text carries its answer, so an answer in the text is the agent's.
const wwEcho = "WWQ"

var (
	wwAnswerA = regexp.MustCompile(`WWA[\s*]*21`)
	wwAnswerB = regexp.MustCompile(`WWB[\s*]*42`)
)

// The verdicts: the marker ran as a turn of its own after the sleep turn, the agent took it inside the running turn, it
// never reached the agent, or the send was refused.
const (
	wwQueued  = "queued"
	wwSteers  = "steers"
	wwLost    = "lost"
	wwRefused = "refused"
)

// wwSeen is what the row saw of the marker prompt it sent while the agent's sleep ran.
type wwSeen struct {
	SendErr  error         // the send's error: refused before a byte, or the terminal's answer after it
	Began    bool          // the send typed something (the terminal's began)
	Text     string        // the agent's screen or transcript once its turns settled, oldest first
	MarkAt   time.Duration // when the marker's answer first showed, after the send (0: it never did)
	SleepEnd time.Duration // when the sleep ended, after the send (0: not seen)
}

// wwVerdict is s's verdict and the fact behind it: refused when nothing was typed; lost when no marker answer came;
// steers when the answer came before the sleep ended, before the sleep turn's own answer (or in place of it), or when
// the marker's text shows before that answer (the agent read it inside the turn); else queued (the marker ran after
// the sleep turn's answer).
func wwVerdict(s wwSeen) (string, string) {
	if s.SendErr != nil && !s.Began {
		return wwRefused, "the send was refused: " + s.SendErr.Error()
	}
	b := wwAnswerB.FindStringIndex(s.Text)
	if b == nil {
		return wwLost, "no WWB42 answer to the marker"
	}
	if s.MarkAt > 0 && s.SleepEnd > 0 && s.MarkAt < s.SleepEnd {
		return wwSteers, "the marker was answered before the sleep ended"
	}
	a := wwAnswerA.FindStringIndex(s.Text)
	switch {
	case a == nil:
		return wwSteers, "the marker was answered and the sleep turn's WWA21 never was: the marker took the turn over"
	case b[0] < a[0]:
		return wwSteers, "the marker's WWB42 shows before the sleep turn's WWA21"
	}
	if q := strings.Index(s.Text, wwEcho); q >= 0 && q < a[0] {
		return wwSteers, "the marker's text shows before the sleep turn's WWA21: the agent read it inside the turn"
	}
	return wwQueued, "the marker's text and its WWB42 show after the sleep turn's WWA21: a turn of its own"
}
