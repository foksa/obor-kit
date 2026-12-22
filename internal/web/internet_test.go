package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/app/port"
	"obor/internal/osnotify"
	"obor/internal/testkit"
)

// internetRig is WatchInternet on a scripted way in and a recorded desktop, its state home kept over a restart of obor
// web. It runs in a synctest bubble: the minutes are the fake clock's.
type internetRig struct {
	t     *testing.T
	home  string
	mu    sync.Mutex
	reach Reach
	show  error // what the desktop answers a note with
	asked int
	did   []string // "note <key>" and "withdraw <key>", in order
	notes []osnotify.Note
	log   bytes.Buffer
}

// start is one obor web of the rig: its server, and the end of it.
func (g *internetRig) start(listen string) (*Server, func()) {
	s := &Server{Listen: listen, Log: &g.log, Env: testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": g.home, "HOME": g.home}),
		Reach: func(context.Context, string) Reach {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.asked++
			return g.reach
		},
		Notify: func(_ context.Context, n osnotify.Note) (string, error) {
			g.mu.Lock()
			g.did, g.notes = append(g.did, "note "+n.Key), append(g.notes, n)
			g.mu.Unlock()
			return "app", g.show
		},
		Withdraw: func(_ context.Context, key string) error {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.did = append(g.did, "withdraw "+key)
			return nil
		}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.WatchInternet(ctx) }()
	synctest.Wait()
	return s, func() { cancel(); <-done }
}

// setReach makes the way in answer r.
func (g *internetRig) setReach(r Reach) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reach = r
}

// askedCount is how many times obor web asked its way in.
func (g *internetRig) askedCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.asked
}

// noted is the notes the desktop was handed, in order.
func (g *internetRig) noted() []osnotify.Note {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.notes)
}

// is makes the way in r and lets one interval pass.
func (g *internetRig) is(r Reach) {
	g.setReach(r)
	time.Sleep(internetEvery)
	synctest.Wait()
}

func (g *internetRig) want(when string, did ...string) {
	g.t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	if !slices.Equal(g.did, did) {
		g.t.Errorf("%s: the desktop got %q, want %q", when, g.did, did)
	}
}

var (
	funnelOpen    = Reach{State: ReachFunnel, Addresses: []ReachAddress{{Address: "https://" + rvName + ":8443", Kind: ReachKindServe}, {Address: "https://" + rvName, Kind: ReachKindFunnel}}}
	funnelStopped = Reach{State: ReachStopped, rulesKnown: true, Addresses: funnelOpen.Addresses}
)

const (
	internetNoted = "note web/internet/127.0.0.1_6267"
	internetTaken = "withdraw web/internet/127.0.0.1_6267"
)

// TestInternetNoteOnceAcrossRestart: a Funnel rule that opens obor web sends one note that names its address; the rule
// staying, and obor web starting again, send none; the rule gone withdraws it, also from an obor web that did not send
// it; a rule that comes back is noted anew.
func TestInternetNoteOnceAcrossRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &internetRig{t: t, home: t.TempDir(), reach: Reach{State: ReachServe, Addresses: funnelOpen.Addresses[:1]}}
		_, stop := g.start("")
		g.want("a serve rule alone")
		g.is(funnelOpen)
		g.want("the Funnel rule found", internetNoted)
		if n := g.noted()[0]; n.Kind != osnotify.KindInternetOpen || n.Title != "obor: open to the internet" ||
			!strings.Contains(n.Body, "Anyone on the internet can open https://"+rvName+"/ and has full control") {
			t.Errorf("the note = %+v, want its kind and the Funnel rule's address", n)
		}
		g.is(funnelOpen)
		g.want("the rule stays", internetNoted)
		stop()

		_, stop = g.start("")
		g.is(funnelOpen)
		g.want("obor web started again", internetNoted)
		g.is(Reach{State: ReachNoRule})
		g.want("the rule gone", internetNoted, internetTaken)
		g.is(Reach{State: ReachNoRule})
		g.want("still gone", internetNoted, internetTaken)
		g.is(funnelOpen)
		g.want("the rule back", internetNoted, internetTaken, internetNoted)
		stop()
	})
}

// TestInternetNoteWithdrawnOnlyWhenTheRuleIsGone: from a note sent, each answer either says that the rule is gone, which
// withdraws it, or does not, which changes nothing: the open rule found again then sends no second note.
func TestInternetNoteWithdrawnOnlyWhenTheRuleIsGone(t *testing.T) {
	for _, c := range []struct {
		name string
		then Reach
		gone bool
	}{
		{"a serve rule left", Reach{State: ReachServe, Addresses: funnelOpen.Addresses[:1]}, true},
		{"a direct listener left", Reach{State: ReachListen, rulesKnown: true}, true},
		{"a direct listener, rules not known", Reach{State: ReachListen}, false},
		{"the rule leads to another port", Reach{State: ReachOtherPort}, true},
		{"stopped, the rule removed", Reach{State: ReachStopped, rulesKnown: true}, true},
		{"stopped, the rule there", funnelStopped, false},
		{"stopped, the rules not read", Reach{State: ReachStopped}, false},
		{"starting", Reach{State: ReachStarting, rulesKnown: true}, false},
		{"signed out", Reach{State: ReachSignedOut, rulesKnown: true}, false},
		{"could not ask", Reach{State: ReachCouldNotAsk}, false},
		{"no CLI found", Reach{State: ReachNotInstalled}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &internetRig{t: t, home: t.TempDir(), reach: funnelOpen}
				_, stop := g.start("")
				defer stop()
				g.want("the precondition", internetNoted)
				g.is(c.then)
				want := []string{internetNoted}
				if c.gone {
					want = append(want, internetTaken)
				}
				g.want(c.name, want...)
				if !c.gone {
					g.is(funnelOpen)
					g.want("open again", internetNoted)
				}
			})
		})
	}
}

// TestInternetNoteFollowsSettings: the kind switched off sends nothing until it is on again; quiet hours do not hold the
// note; a note no backend showed is sent again at the next check, and one that may have landed is not.
func TestInternetNoteFollowsSettings(t *testing.T) {
	file := func(t *testing.T, g *internetRig, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(g.home, "settings.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, settings string
		show           error
		first, second  int // the notes handed to the desktop after the start, and after one more check
	}{
		{name: "the kind off", settings: `{"notifications":{"kinds":{"internet_open":false}}}`},
		{name: "quiet hours now", settings: `{"notifications":{"quiet":{"from":"00:00","to":"23:59"}}}`, first: 1, second: 1},
		{name: "nothing showed", settings: `{}`, show: &port.NotShown{Reason: "no app"}, first: 1, second: 2},
		{name: "it may have landed", settings: `{}`, show: errors.New("open failed"), first: 1, second: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &internetRig{t: t, home: t.TempDir(), reach: funnelOpen, show: c.show}
				file(t, g, c.settings)
				_, stop := g.start("")
				defer stop()
				if n := len(g.noted()); n != c.first {
					t.Errorf("at the start: %d notes, want %d", n, c.first)
				}
				g.is(funnelOpen)
				if n := len(g.noted()); n != c.second {
					t.Errorf("at the next check: %d notes, want %d", n, c.second)
				}
				if c.first == 0 {
					if !strings.Contains(g.log.String(), "the internet note is not shown: off in settings") {
						t.Errorf("the log %q does not say why no note went", g.log.String())
					}
					file(t, g, `{}`)
					g.is(funnelOpen)
					g.want("the kind on again", internetNoted)
				}
			})
		})
	}
}

// TestWatchInternetAsksWhenNothingElseDoes: a page's read of /api/reach is the watch's answer too, and puts its own next
// question off by internetEvery; with no page it asks once every internetEvery.
func TestWatchInternetAsksWhenNothingElseDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &internetRig{t: t, home: t.TempDir(), reach: Reach{State: ReachNoRule}}
		s, stop := g.start("")
		defer stop()
		if n := g.askedCount(); n != 1 {
			t.Fatalf("the precondition: asked %d times at the start, want once", n)
		}
		time.Sleep(internetEvery - time.Minute)
		g.setReach(funnelOpen)
		if r := get(t, s.Handler(), "/api/reach"); r.Code != http.StatusOK {
			t.Fatalf("GET /api/reach: %d", r.Code)
		}
		synctest.Wait()
		g.want("the page's read found the rule", internetNoted)
		time.Sleep(internetEvery - time.Second)
		synctest.Wait()
		if n := g.askedCount(); n != 2 {
			t.Errorf("asked %d times within %s of the page's read, want its own question put off (2)", n, internetEvery)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if n := g.askedCount(); n != 3 {
			t.Errorf("asked %d times %s after the page's read, want 3", n, internetEvery)
		}
	})
}

// TestInternetNotePerListenAddress: a second obor web, on another port or on another address with the same port, which
// no Funnel rule opens, leaves the first one's note; opened by one, it has its own and withdraws only that.
func TestInternetNotePerListenAddress(t *testing.T) {
	for _, c := range []struct {
		listen, name string
		closed       Reach // its answer while no Funnel rule opens it
	}{
		{"127.0.0.1:8787", "127.0.0.1_8787", Reach{State: ReachOtherPort, rulesKnown: true}},
		{rvListen, "100.101.102.103_6267", Reach{State: ReachListen, rulesKnown: true}},
	} {
		t.Run(c.listen, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &internetRig{t: t, home: t.TempDir(), reach: funnelOpen}
				_, stop := g.start("")
				stop()
				g.want("the precondition", internetNoted)
				g.setReach(c.closed)
				_, stop = g.start(c.listen)
				defer stop()
				g.is(c.closed)
				g.want("the other obor web, not open", internetNoted)
				g.is(funnelOpen)
				g.want("the other obor web, open", internetNoted, "note web/internet/"+c.name)
				g.is(c.closed)
				g.want("closed again", internetNoted, "note web/internet/"+c.name, "withdraw web/internet/"+c.name)
				if _, err := os.Stat(filepath.Join(g.home, "internet-open-127.0.0.1_6267")); err != nil {
					t.Errorf("the first obor web's record: %v, want it kept", err)
				}
			})
		})
	}
}
