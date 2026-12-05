package main

import (
	"errors"
	"testing"
	"time"
)

// wwVerdict reads the four outcomes from the send's error, the answers' order and the marker's place in the text.
func TestWWVerdict(t *testing.T) {
	const (
		first  = "> run the sleep, then reply with only the letters WWA followed by 20+1\n"
		marker = "> WWQ. Reply with only the letters WWB followed by 6*7\n"
	)
	for _, c := range []struct {
		name string
		seen wwSeen
		want string
	}{
		{"nothing typed is refused", wwSeen{SendErr: errors.New("blocked")}, wwRefused},
		{"an error after a byte went out is not a refusal", wwSeen{SendErr: errors.New("lost answer"), Began: true,
			Text: first + "WWA21\n" + marker + "WWB42\n"}, wwQueued},
		{"no marker answer is lost", wwSeen{Began: true, Text: first + "WWA21\n" + marker}, wwLost},
		{"the marker after the sleep turn's answer is queued", wwSeen{Began: true, Text: first + "WWA21\n" + marker + "WWB 42\n",
			MarkAt: 40 * time.Second, SleepEnd: 30 * time.Second}, wwQueued},
		{"an answer before the sleep ended steers", wwSeen{Began: true, Text: first + "WWA21\n" + marker + "WWB42\n",
			MarkAt: 10 * time.Second, SleepEnd: 30 * time.Second}, wwSteers},
		{"the marker's text before the turn's answer steers", wwSeen{Began: true, Text: first + marker + "WWA21 WWB42\n"}, wwSteers},
		{"the marker's answer before the turn's answer steers", wwSeen{Began: true, Text: first + "WWB**42**\nWWA21\n"}, wwSteers},
		{"no turn answer beside the marker's steers", wwSeen{Began: true, Text: first + marker + "WWB42\n"}, wwSteers},
	} {
		got, why := wwVerdict(c.seen)
		if why == "" {
			t.Errorf("%s: no fact with verdict %s", c.name, got)
		}
		if got != c.want {
			t.Errorf("%s: verdict %s (%s), want %s", c.name, got, why, c.want)
		}
	}
}
