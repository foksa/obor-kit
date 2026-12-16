package osnotify

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBus is a notificationBus over a scripted owner and capabilities: it
// hands out ids (a replacement keeps the replaced id, as servers do), records
// every call and the order subscribe, notify and closeNote happened in, and
// lets a test emit signals, close a note and disconnect. One counter stamps
// replies and emitted signals in the order they happen, as the connection's
// message order does; stamp reserves a place for a signal emitted later
// (queued behind replies). activate is a server the first capabilities call
// starts: the bus's acquisition signal takes its place there (activated).
type fakeBus struct {
	mu        sync.Mutex
	caps      []string
	ownerName string
	ownerErr  error
	calls     []notificationCall
	order     []string
	closed    []uint32
	nextID    uint32
	lastID    uint32
	seq       uint64
	activate  bool
	activated uint64
	isAlive   bool
	sig       chan busSignal
	sigClosed bool
}

func newFakeBus(caps []string, owner string, ownerErr error) *fakeBus {
	return &fakeBus{caps: caps, ownerName: owner, ownerErr: ownerErr, nextID: 1, isAlive: true, sig: make(chan busSignal, 32)}
}

func (b *fakeBus) notify(_ context.Context, call notificationCall) (uint32, uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.order = append(b.order, "notify")
	call.Actions = slices.Clone(call.Actions)
	b.calls = append(b.calls, call)
	b.seq++
	if call.ReplacesID != 0 {
		b.lastID = call.ReplacesID
		return call.ReplacesID, b.seq, nil
	}
	b.lastID = b.nextID
	b.nextID++
	return b.lastID, b.seq, nil
}

func (b *fakeBus) closeNote(_ context.Context, id uint32) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.order = append(b.order, fmt.Sprintf("close %d", id))
	b.closed = append(b.closed, id)
	b.seq++
	return nil
}

func (b *fakeBus) capabilities(context.Context) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.activate && b.activated == 0 {
		b.seq++
		b.activated = b.seq
	}
	b.seq++
	return slices.Clone(b.caps), nil
}

func (b *fakeBus) owner(context.Context) (string, uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	return b.ownerName, b.seq, b.ownerErr
}

// stamp reserves the next place in the message order for a signal emitted later.
func (b *fakeBus) stamp() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	return b.seq
}

func (b *fakeBus) activation() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.activated
}

func (b *fakeBus) closes() []uint32 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.closed)
}

func (b *fakeBus) subscribe(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.order = append(b.order, "subscribe")
	return nil
}

func (b *fakeBus) signals() <-chan busSignal { return b.sig }
func (b *fakeBus) alive() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.isAlive
}

func (b *fakeBus) close() error {
	b.drop()
	return nil
}

// disconnect is the bus going away under the notifier: no more signals, ever.
func (b *fakeBus) disconnect() { b.drop() }

func (b *fakeBus) drop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.isAlive = false
	if !b.sigClosed {
		b.sigClosed = true
		close(b.sig)
	}
}

// emit sends sig, stamped now unless it carries a place reserved by stamp.
func (b *fakeBus) emit(sig busSignal) {
	if sig.Seq == 0 {
		sig.Seq = b.stamp()
	}
	b.sig <- sig
}

func (b *fakeBus) record() ([]notificationCall, []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.calls), slices.Clone(b.order)
}

// dbusRig is one DBusNotifier over a fake-bus factory, its clicks recorded.
type dbusRig struct {
	t     *testing.T
	owner string

	mu     sync.Mutex
	made   []*fakeBus
	opens  []Target
	opened chan Target

	notifier *DBusNotifier
}

type dbusCfg struct {
	caps     []string
	owner    string
	ownerErr error
	dialErr  error
	activate bool // the first post starts the server (its acquisition signal queued)
	noOpener bool // a short-lived notifier: no click listener
}

const defaultDBusOwner = ":1.42"

func newDBusRig(t *testing.T, cfg dbusCfg) *dbusRig {
	t.Helper()
	owner := cfg.owner
	if owner == "" && cfg.ownerErr == nil {
		owner = defaultDBusOwner
	}
	r := &dbusRig{t: t, owner: owner, opened: make(chan Target, 4)}
	r.notifier = NewDBusNotifier(func(_ context.Context, target Target) error {
		r.mu.Lock()
		r.opens = append(r.opens, target)
		r.mu.Unlock()
		r.opened <- target
		return nil
	})
	if cfg.noOpener {
		r.notifier = NewDBusNotifier(nil)
	}
	r.notifier.dial = func() (notificationBus, error) {
		if cfg.dialErr != nil {
			return nil, cfg.dialErr
		}
		b := newFakeBus(cfg.caps, owner, cfg.ownerErr)
		b.activate = cfg.activate
		r.mu.Lock()
		r.made = append(r.made, b)
		r.mu.Unlock()
		return b, nil
	}
	return r
}

func (r *dbusRig) bus() *fakeBus {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.made) == 0 {
		r.t.Fatal("precondition: no bus dialled yet")
	}
	return r.made[len(r.made)-1]
}

func (r *dbusRig) post(n Note) uint32 {
	r.t.Helper()
	if err := r.notifier.Show(context.Background(), n); err != nil {
		r.t.Fatalf("Show(%q) = %v, want posted", n.Key, err)
	}
	return r.bus().lastPosted()
}

func (b *fakeBus) lastPosted() uint32 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastID
}

func (r *dbusRig) postErr(n Note) error {
	r.t.Helper()
	return r.notifier.Show(context.Background(), n)
}

func (r *dbusRig) emit(sig busSignal) { r.bus().emit(sig) }

func (r *dbusRig) click(id uint32) {
	r.t.Helper()
	r.clickFrom(r.owner, notificationsPath, notificationsIface, id, defaultAction)
}

func (r *dbusRig) clickFrom(sender, path, iface string, id uint32, action string) {
	r.t.Helper()
	r.emit(busSignal{Sender: sender, Path: path, Interface: iface, Member: "ActionInvoked",
		Body: []any{id, action}})
}

func (r *dbusRig) waitOpen(want Target) {
	r.t.Helper()
	select {
	case got := <-r.opened:
		if got != want {
			r.t.Fatalf("click opened %+v, want %+v", got, want)
		}
	case <-time.After(2 * time.Second):
		r.t.Fatalf("click opened nothing, want %+v", want)
	}
}

// waitOwner waits until the loop has taken an owner change: the signal itself
// is handled on the loop goroutine, so a post queued behind it must not race it.
func (r *dbusRig) waitOwner(want string) {
	r.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r.notifier.mu.Lock()
		got := r.notifier.owner
		r.notifier.mu.Unlock()
		if got == want {
			return
		}
		runtime.Gosched()
	}
	r.t.Fatalf("owner never became %q", want)
}

func (r *dbusRig) waitLoopDone() {
	r.t.Helper()
	r.notifier.mu.Lock()
	done := r.notifier.loopDone
	r.notifier.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		r.t.Fatal("the signal loop never ended after the disconnect")
	}
}

func (r *dbusRig) counts() (keys, ids int) {
	r.notifier.mu.Lock()
	defer r.notifier.mu.Unlock()
	return len(r.notifier.byKey), len(r.notifier.byID)
}

// finish closes the notifier (draining queued signals and clicks) and checks
// exactly the clicks that opened a page.
func (r *dbusRig) finish(want []Target) {
	r.t.Helper()
	if err := r.notifier.Close(); err != nil {
		r.t.Fatalf("Close = %v, want nil", err)
	}
	r.mu.Lock()
	got := slices.Clone(r.opens)
	r.mu.Unlock()
	if !slices.Equal(got, want) {
		r.t.Errorf("clicks opened %v, want %v", got, want)
	}
}

func taskTarget(id string) Target {
	return Target{Kind: TargetTask, Project: "proj", ID: id}
}

// TestDBusNotifier is the D-Bus rules over a fake bus: posting, replacement,
// capabilities, clicks, and every clearing of the entries a click may use.
func TestDBusNotifier(t *testing.T) {
	note := func(key, targetID string) Note {
		return Note{Key: key, Title: "title", Body: "body", Target: taskTarget(targetID)}
	}
	for _, c := range []struct {
		name string
		cfg  dbusCfg
		run  func(t *testing.T, r *dbusRig)
	}{
		{
			name: "post without markup or actions shows plain text and no action",
			cfg:  dbusCfg{caps: []string{"body"}},
			run: func(t *testing.T, r *dbusRig) {
				id := r.post(Note{Title: `a <b> & "c"`, Body: "x < y & z", Target: taskTarget("T-1")})
				if id != 1 {
					t.Fatalf("posted id = %d, want the server's first id 1", id)
				}
				calls, order := r.bus().record()
				if len(calls) != 1 {
					t.Fatalf("notify calls = %d, want 1", len(calls))
				}
				call := calls[0]
				if call.AppName != "obor" || call.ReplacesID != 0 || call.Icon != "" || call.ExpireTimeout != 600000 {
					t.Errorf("call = %+v, want app obor, replacing nothing, no icon, expiring after 10 minutes", call)
				}
				if len(call.Hints) != 1 || call.Hints["desktop-entry"] != "dev.foksa.obor" {
					t.Errorf("hints = %v, want only the desktop-entry hint naming obor's launcher entry", call.Hints)
				}
				if call.Summary != `a <b> & "c"` || call.Body != "x < y & z" {
					t.Errorf("summary/body = %q/%q, want the plain text as given", call.Summary, call.Body)
				}
				if len(call.Actions) != 0 {
					t.Errorf("actions = %v, want none without the actions capability", call.Actions)
				}
				if len(order) != 2 || order[0] != "subscribe" || order[1] != "notify" {
					t.Errorf("bus order = %v, want subscribe before the first notify", order)
				}
				r.finish(nil)
			},
		},
		{
			name: "post with markup and actions escapes the text and offers the default action",
			cfg:  dbusCfg{caps: []string{"actions", "body-markup"}},
			run: func(t *testing.T, r *dbusRig) {
				r.post(Note{Title: `a <b> & "c"`, Body: "x < y & z", Target: taskTarget("T-1")})
				calls, _ := r.bus().record()
				if len(calls) != 1 {
					t.Fatalf("notify calls = %d, want 1", len(calls))
				}
				if calls[0].Summary != `a <b> & "c"` || calls[0].Body != "x &lt; y &amp; z" {
					t.Errorf("summary/body = %q/%q, want the plain summary and markup-escaped body", calls[0].Summary, calls[0].Body)
				}
				if !slices.Equal(calls[0].Actions, []string{"default", "Open"}) {
					t.Errorf("actions = %v, want the default action offered", calls[0].Actions)
				}
				r.finish(nil)
			},
		},
		{
			name: "a later note with the same key replaces by its returned id",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				first := r.post(note("proj:T-1", "T-1"))
				again := r.post(note("proj:T-1", "T-1"))
				other := r.post(note("proj:T-2", "T-2"))
				calls, _ := r.bus().record()
				if len(calls) != 3 {
					t.Fatalf("notify calls = %d, want 3", len(calls))
				}
				if calls[0].ReplacesID != 0 || calls[1].ReplacesID != first || calls[2].ReplacesID != 0 {
					t.Errorf("replaces ids = %d, %d, %d; want 0, %d (the first id for the same key), 0 (a new key)",
						calls[0].ReplacesID, calls[1].ReplacesID, calls[2].ReplacesID, first)
				}
				if again != first || other == first {
					t.Errorf("ids = first %d, again %d, other %d; want the replacement to keep the first id only", first, again, other)
				}
				if keys, ids := r.counts(); keys != 2 || ids != 2 {
					t.Errorf("retained keys/ids = %d/%d, want 2/2", keys, ids)
				}
				r.finish(nil)
			},
		},
		{
			name: "withdraw closes the shown key's id, forgets it, and a second withdraw does nothing",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				id := r.post(note("proj:T-1", "T-1"))
				if err := r.notifier.Withdraw(context.Background(), "proj:T-1"); err != nil {
					t.Fatalf("Withdraw = %v, want nil", err)
				}
				if closed := r.bus().closes(); !slices.Equal(closed, []uint32{id}) {
					t.Fatalf("closes = %v, want the shown note's id %d", closed, id)
				}
				if keys, ids := r.counts(); keys != 0 || ids != 0 {
					t.Errorf("retained keys/ids after withdraw = %d/%d, want none", keys, ids)
				}
				if err := r.notifier.Withdraw(context.Background(), "proj:T-1"); err != nil {
					t.Errorf("second Withdraw = %v, want nil", err)
				}
				if closed := r.bus().closes(); !slices.Equal(closed, []uint32{id}) {
					t.Errorf("closes after second withdraw = %v, want still only %d", closed, id)
				}
				r.click(id) // withdrawn: its click opens nothing
				r.finish(nil)
			},
		},
		{
			name: "withdraw of an unknown key closes nothing and leaves the shown note",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				target := taskTarget("T-1")
				id := r.post(note("proj:T-1", "T-1"))
				if err := r.notifier.Withdraw(context.Background(), "proj:nope"); err != nil {
					t.Fatalf("Withdraw(unknown) = %v, want nil", err)
				}
				if closed := r.bus().closes(); len(closed) != 0 {
					t.Fatalf("closes after unknown withdraw = %v, want none", closed)
				}
				if keys, ids := r.counts(); keys != 1 || ids != 1 {
					t.Errorf("retained keys/ids = %d/%d, want the shown note 1/1", keys, ids)
				}
				r.click(id)
				r.waitOpen(target)
				r.finish([]Target{target})
			},
		},
		{
			name: "withdraw before any post dials no bus and is no error",
			cfg:  dbusCfg{},
			run: func(t *testing.T, r *dbusRig) {
				if err := r.notifier.Withdraw(context.Background(), "proj:T-1"); err != nil {
					t.Fatalf("Withdraw = %v, want nil", err)
				}
				r.mu.Lock()
				made := len(r.made)
				r.mu.Unlock()
				if made != 0 {
					t.Errorf("buses dialled = %d, want none", made)
				}
				r.finish(nil)
			},
		},
		{
			name: "a default click opens its target once, then the notifier is closed",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				target := taskTarget("T-1")
				id := r.post(note("proj:T-1", "T-1"))
				r.click(id)
				r.waitOpen(target)
				r.click(id) // a second click for the consumed id
				r.finish([]Target{target})
				var un *UnavailableError
				if err := r.postErr(note("proj:T-2", "T-2")); !errors.As(err, &un) {
					t.Errorf("Show after Close = %v, want unavailable", err)
				}
			},
		},
		{
			name: "a click for an unknown id is ignored and leaves the real entry",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				target := taskTarget("T-1")
				id := r.post(note("proj:T-1", "T-1"))
				r.click(id + 99)
				r.click(id)
				r.waitOpen(target)
				r.finish([]Target{target})
			},
		},
		{
			name: "a click from a wrong sender, interface, path or with another action is ignored",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				target := taskTarget("T-1")
				id := r.post(note("proj:T-1", "T-1"))
				r.clickFrom(":1.999", notificationsPath, notificationsIface, id, defaultAction)
				r.clickFrom(r.owner, "/org/freedesktop/Other", notificationsIface, id, defaultAction)
				r.clickFrom(r.owner, notificationsPath, "org.freedesktop.Other", id, defaultAction)
				r.clickFrom(r.owner, notificationsPath, notificationsIface, id, "open")
				r.click(id)
				r.waitOpen(target)
				r.finish([]Target{target})
			},
		},
		{
			name: "NotificationClosed forgets the entry, so its click opens nothing",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				id := r.post(note("proj:T-1", "T-1"))
				r.emit(busSignal{Sender: r.owner, Path: notificationsPath, Interface: notificationsIface,
					Member: "NotificationClosed", Body: []any{id, uint32(2)}})
				r.click(id)
				r.finish(nil)
			},
		},
		{
			name: "an owner change forgets the old server's entries, and the new owner's notes open",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				old := r.post(note("proj:T-1", "T-1"))
				r.emit(busSignal{Sender: busDest, Path: busPath, Interface: busIface, Member: "NameOwnerChanged",
					Body: []any{notificationsDest, r.owner, ":1.99"}})
				r.click(old) // handled after the owner change on the same loop: cleared
				r.waitOwner(":1.99")
				r.clickFrom(":1.99", notificationsPath, notificationsIface, old, defaultAction)
				target := taskTarget("T-2")
				fresh := r.post(note("proj:T-2", "T-2"))
				r.clickFrom(":1.99", notificationsPath, notificationsIface, fresh, defaultAction)
				r.waitOpen(target)
				r.finish([]Target{target})
			},
		},
		{
			name: "a disconnect forgets the entries and the next post redials and resubscribes",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				r.post(note("proj:T-1", "T-1"))
				r.bus().disconnect()
				r.waitLoopDone()
				if keys, ids := r.counts(); keys != 0 || ids != 0 {
					t.Fatalf("after the disconnect retained keys/ids = %d/%d, want none", keys, ids)
				}
				target := taskTarget("T-2")
				fresh := r.post(note("proj:T-2", "T-2"))
				r.mu.Lock()
				made := len(r.made)
				r.mu.Unlock()
				if made != 2 {
					t.Fatalf("buses dialled = %d, want the disconnect redialled (2)", made)
				}
				_, order := r.bus().record()
				if len(order) != 2 || order[0] != "subscribe" || order[1] != "notify" {
					t.Errorf("new bus order = %v, want subscribe before its first notify", order)
				}
				r.click(fresh)
				r.waitOpen(target)
				r.finish([]Target{target})
			},
		},
		{
			name: "no bus and no server are unavailable at once, with nothing posted",
			cfg:  dbusCfg{dialErr: errors.New("dial refused")},
			run: func(t *testing.T, r *dbusRig) {
				var un *UnavailableError
				if err := r.postErr(note("proj:T-1", "T-1")); !errors.As(err, &un) || !strings.Contains(un.Reason, "no session bus") {
					t.Errorf("no-bus Show = %v, want unavailable for no session bus", err)
				}
				r.mu.Lock()
				made := len(r.made)
				r.mu.Unlock()
				if made != 0 {
					t.Errorf("buses dialled = %d, want none past the failed dial", made)
				}
				r.finish(nil)

				noServer := newDBusRig(t, dbusCfg{caps: []string{"actions"}, ownerErr: errors.New("name has no owner")})
				defer noServer.notifier.Close()
				if err := noServer.postErr(note("proj:T-1", "T-1")); !errors.As(err, &un) {
					t.Errorf("no-server Show = %v, want unavailable", err)
				} else if !strings.Contains(un.Reason, "no notification server") {
					t.Errorf("no-server reason = %q, want it to name the missing server", un.Reason)
				}
				if calls, _ := noServer.bus().record(); len(calls) != 0 {
					t.Errorf("notify calls = %d, want none without a server", len(calls))
				}
				noServer.finish(nil)
			},
		},
		{
			name: "entries past the bound forget the oldest first",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				var firstID, lastID uint32
				last := taskTarget("T-last")
				for i := range maxRetainedNotes + 2 {
					id := fmt.Sprintf("T-%d", i)
					target := taskTarget(id)
					if i == maxRetainedNotes+1 {
						target = last
					}
					got := r.post(Note{Key: "proj:" + id, Title: "t", Body: "b", Target: target})
					if i == 0 {
						firstID = got
					}
					lastID = got
				}
				if _, ids := r.counts(); ids != maxRetainedNotes {
					t.Fatalf("retained ids = %d, want the bound %d", ids, maxRetainedNotes)
				}
				r.click(firstID) // evicted: opens nothing
				r.click(lastID)
				r.waitOpen(last)
				r.finish([]Target{last})
			},
		},
		{
			name: "eviction closes the oldest note on the server before its target is dropped",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				var firstID uint32
				for i := range maxRetainedNotes {
					got := r.post(note(fmt.Sprintf("proj:T-%d", i), fmt.Sprintf("T-%d", i)))
					if i == 0 {
						firstID = got
					}
				}
				if closed := r.bus().closes(); len(closed) != 0 {
					t.Fatalf("precondition: closes at the bound = %v, want none", closed)
				}
				newest := r.post(note("proj:T-new", "T-new"))
				if closed := r.bus().closes(); !slices.Equal(closed, []uint32{firstID}) {
					t.Errorf("closes past the bound = %v, want the oldest note %d only", closed, firstID)
				}
				_, order := r.bus().record()
				if n := len(order); n < 2 || order[n-2] != "notify" || order[n-1] != fmt.Sprintf("close %d", firstID) {
					t.Errorf("bus order ends %v, want the new notify then the oldest's close", order[max(0, len(order)-2):])
				}
				if _, ids := r.counts(); ids != maxRetainedNotes {
					t.Errorf("retained ids = %d, want the bound %d", ids, maxRetainedNotes)
				}
				r.click(firstID) // closed and forgotten: opens nothing
				r.click(newest)
				target := taskTarget("T-new")
				r.waitOpen(target)
				r.finish([]Target{target})
			},
		},
		{
			name: "an acquisition signal queued after a post for the same owner keeps the entry",
			cfg:  dbusCfg{caps: []string{"actions"}, activate: true},
			run: func(t *testing.T, r *dbusRig) {
				first := r.post(note("proj:T-1", "T-1"))
				second := r.post(note("proj:T-2", "T-2"))
				acquired := r.bus().activation()
				if acquired == 0 {
					t.Fatal("precondition: the first post did not activate the server")
				}
				// The bus sent the acquisition before the owner read's reply; it
				// is handled only now, behind the posts.
				r.emit(busSignal{Sender: busDest, Path: busPath, Interface: busIface, Member: "NameOwnerChanged",
					Body: []any{notificationsDest, "", r.owner}, Seq: acquired})
				target := taskTarget("T-2")
				r.click(second) // handled after the acquisition on the same loop
				r.waitOpen(target)
				replaced := r.post(note("proj:T-1", "T-1"))
				calls, _ := r.bus().record()
				if last := calls[len(calls)-1]; last.ReplacesID != first || replaced != first {
					t.Errorf("same-key note replaces %d (id %d), want the kept id %d", last.ReplacesID, replaced, first)
				}
				r.finish([]Target{target})
			},
		},
		{
			name: "a server restart queued before a post's reply clears the old owner's entry and keeps the new one",
			cfg:  dbusCfg{caps: []string{"actions"}},
			run: func(t *testing.T, r *dbusRig) {
				old := r.post(note("proj:T-1", "T-1"))
				lost, acquired := r.bus().stamp(), r.bus().stamp()
				fresh := r.post(note("proj:T-2", "T-2")) // answered by the new server
				r.emit(busSignal{Sender: busDest, Path: busPath, Interface: busIface, Member: "NameOwnerChanged",
					Body: []any{notificationsDest, r.owner, ""}, Seq: lost})
				r.emit(busSignal{Sender: busDest, Path: busPath, Interface: busIface, Member: "NameOwnerChanged",
					Body: []any{notificationsDest, "", ":1.99"}, Seq: acquired})
				r.waitOwner(":1.99")
				if keys, ids := r.counts(); keys != 1 || ids != 1 {
					t.Errorf("retained keys/ids = %d/%d, want only the new server's 1/1", keys, ids)
				}
				r.clickFrom(":1.99", notificationsPath, notificationsIface, old, defaultAction) // the old server's id: cleared
				target := taskTarget("T-2")
				r.clickFrom(":1.99", notificationsPath, notificationsIface, fresh, defaultAction)
				r.waitOpen(target)
				r.finish([]Target{target})
			},
		},
		{
			name: "a short-lived notifier with no listener posts without actions",
			cfg:  dbusCfg{caps: []string{"actions"}, noOpener: true},
			run: func(t *testing.T, r *dbusRig) {
				r.post(note("proj:T-1", "T-1"))
				calls, _ := r.bus().record()
				if len(calls) != 1 {
					t.Fatalf("notify calls = %d, want 1", len(calls))
				}
				if len(calls[0].Actions) != 0 {
					t.Errorf("actions = %v, want none without a click listener", calls[0].Actions)
				}
				r.finish(nil)
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newDBusRig(t, c.cfg)
			defer func() { _ = r.notifier.Close() }()
			c.run(t, r)
		})
	}
}
