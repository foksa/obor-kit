package web

// The internet note: while a Tailscale Funnel rule opens obor web to the internet, the owner has one desktop note
// (osnotify.KindInternetOpen) that says so. WatchInternet sends it once, records that beside the settings file, so an
// obor web that starts again sends none, and withdraws it once the rule is gone.

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"obor/internal/app/port"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

// internetEvery is how long WatchInternet goes without an answer about the way in before it asks itself.
const internetEvery = 5 * time.Minute

// internetNoteWait bounds showing or withdrawing the internet note.
const internetNoteWait = 10 * time.Second

// reachBox hands Reach answers to WatchInternet: it holds the newest one not taken yet, and a put never waits.
type reachBox struct {
	once sync.Once
	ch   chan Reach
}

func (b *reachBox) answers() chan Reach {
	b.once.Do(func() { b.ch = make(chan Reach, 1) })
	return b.ch
}

func (b *reachBox) put(r Reach) {
	ch := b.answers()
	for {
		select {
		case ch <- r:
			return
		default:
		}
		select {
		case <-ch: // an older answer nobody took
		default:
		}
	}
}

// WatchInternet keeps the internet note until ctx ends: it reads every answer about the way in that a page asked for,
// and asks itself at the start and whenever internetEvery passes without one. With no Notify it does nothing.
func (s *Server) WatchInternet(ctx context.Context) {
	if s.Notify == nil {
		return
	}
	n := internetNote{s: s}
	ask := time.NewTimer(0)
	defer ask.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-s.reached.answers():
			n.saw(ctx, r)
		case <-ask.C:
			s.reach(ctx) // the answer arrives through s.reached
		}
		ask.Reset(internetEvery)
	}
}

// internetNote is the note as WatchInternet's goroutine keeps it.
type internetNote struct {
	s      *Server
	posted bool              // this process sent it and has not withdrawn it (the record may have failed to write)
	cfg    settings.Settings // the last settings that loaded, as each serve keeps them
	said   string            // the last line logged: a check that ends the same way says nothing
}

// saw acts on one answer: a Funnel rule that is open and not noted sends the note; one noted and gone withdraws it. Only
// a read of the rules says that it is gone: while Tailscale starts, is signed out or cannot be asked nothing changes, so
// a restart of Tailscale sends no second note.
func (n *internetNote) saw(ctx context.Context, r Reach) {
	open, gone := false, false
	switch r.State {
	case ReachFunnel:
		open = true
	case ReachListen, ReachStopped:
		gone = r.rulesKnown && !hasKind(r.Addresses, ReachKindFunnel)
	case ReachServe, ReachOtherPort, ReachNoRule:
		gone = true
	}
	if !open && !gone {
		return
	}
	path, err := n.s.internetRecord()
	if err != nil {
		n.say("the internet note's record: " + err.Error())
	}
	noted := n.posted
	if !noted && path != "" {
		_, err := os.Stat(path)
		noted = err == nil
	}
	ctx, cancel := context.WithTimeout(ctx, internetNoteWait)
	defer cancel()
	switch {
	case open && !noted:
		n.post(ctx, r, path)
	case gone && noted:
		n.withdraw(ctx, path)
	}
}

// post sends the note unless the settings turn its kind off, and records it. A note that no backend showed is not
// recorded: the next answer tries again.
func (n *internetNote) post(ctx context.Context, r Reach, path string) {
	if cfg, _, err := settings.Load(n.s.envOf()); err == nil {
		n.cfg = cfg
	}
	if outcome, why := settings.Decide(n.cfg, "", osnotify.KindInternetOpen, n.s.feedTime(), false); outcome != settings.OutcomeShown {
		n.say("the internet note is not shown: " + why)
		return
	}
	backend, err := n.s.Notify(ctx, osnotify.Note{
		Key:   n.s.internetKey(),
		Kind:  osnotify.KindInternetOpen,
		Title: "obor: open to the internet",
		Body:  internetBody(r),
	})
	var not *port.NotShown
	if errors.As(err, &not) {
		n.say("the internet note is not shown: " + backend + ": " + not.Reason)
		return
	}
	n.posted = true
	if err != nil { // it may have landed: never sent twice
		n.say("the internet note: " + backend + ": " + err.Error())
	} else {
		n.say("a Funnel rule opens obor web to the internet: noted through " + backend)
	}
	if path == "" {
		return
	}
	if err := project.WritePrivate(path, []byte(n.s.feedTime().UTC().Format(time.RFC3339)+"\n")); err != nil {
		n.say("the internet note's record: " + err.Error())
	}
}

// withdraw ends the record and removes the note where the backend can.
func (n *internetNote) withdraw(ctx context.Context, path string) {
	n.posted = false
	if path != "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			n.say("the internet note's record: " + err.Error())
		}
	}
	if n.s.Withdraw != nil {
		if err := n.s.Withdraw(ctx, n.s.internetKey()); err != nil {
			n.say("the internet note is not withdrawn: " + err.Error())
			return
		}
	}
	n.say("no Funnel rule opens obor web to the internet any more")
}

func (n *internetNote) say(line string) {
	if line != n.said {
		n.said = line
		n.s.logf("%s", line)
	}
}

// internetBody names the first Funnel address; the Settings page has every one's off command.
func internetBody(r Reach) string {
	return "Anyone on the internet can open " + firstFunnel(r.Addresses) + "/ and has full control: there is no login. The command that turns " +
		"it off is in obor web: Settings, Other devices."
}

// internetKey is the note's key and internetRecord the file that says it was sent, both of the address this obor web
// listens on (listenName): a second obor web, on another port or on another address with the same port, has rules of its
// own.
func (s *Server) internetKey() string { return "web/internet/" + s.listenName() }

// listenName is the listen address as a file name part.
func (s *Server) listenName() string { return project.SafeName(cmp.Or(s.Listen, DefaultListen)) }

func (s *Server) internetRecord() (string, error) {
	path, err := settings.Path(s.envOf())
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "internet-open-"+s.listenName()), nil
}
