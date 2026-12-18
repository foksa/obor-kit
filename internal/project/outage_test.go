package project

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// An outage's record: the first begin's start stays, one of the serves that claim its note at once gets it, its end
// answers what it held, and the next outage starts afresh. Another terminal's record is its own.
func TestOutageRecord(t *testing.T) {
	t.Parallel()
	env := stateEnv(t)
	at := time.Date(2026, 12, 17, 5, 0, 0, 0, time.UTC)
	if ok, err := ClaimOutageNote(env, "herdr", at); ok || err != nil {
		t.Fatalf("a claim with no outage: %v, %v", ok, err)
	}
	for _, since := range []time.Time{at, at.Add(time.Hour)} {
		if o, err := BeginOutage(env, "herdr", since); err != nil || !o.Since.Equal(at) || !o.Noted.IsZero() {
			t.Fatalf("begin at %s: %+v, %v; want the first start, not noted", since, o, err)
		}
	}
	var claims atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			ok, err := ClaimOutageNote(env, "herdr", at.Add(5*time.Minute))
			if err != nil {
				t.Error(err)
			}
			if ok {
				claims.Add(1)
			}
		})
	}
	wg.Wait()
	if n := claims.Load(); n != 1 {
		t.Errorf("%d claims of one note, want 1", n)
	}
	if o, err := EndOutage(env, "hc"); err != nil || !o.Since.IsZero() {
		t.Errorf("hc's outage: %+v, %v; want none", o, err)
	}
	if o, err := EndOutage(env, "herdr"); err != nil || !o.Since.Equal(at) || o.Noted.IsZero() {
		t.Errorf("the end: %+v, %v; want the noted outage", o, err)
	}
	if o, err := BeginOutage(env, "herdr", at.Add(2*time.Hour)); err != nil || !o.Since.Equal(at.Add(2*time.Hour)) || !o.Noted.IsZero() {
		t.Errorf("the next outage: %+v, %v; want its own start, not noted", o, err)
	}
	if _, err := BeginOutage(env, "", at); err == nil {
		t.Error("an outage of no terminal was recorded")
	}
}
