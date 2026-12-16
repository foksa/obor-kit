package osnotify

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// The freedesktop notification service and the bus daemon's own object: the
// names every signal check below compares against.
const (
	notificationsDest  = "org.freedesktop.Notifications"
	notificationsPath  = "/org/freedesktop/Notifications"
	notificationsIface = "org.freedesktop.Notifications"
	busDest            = "org.freedesktop.DBus"
	busPath            = "/org/freedesktop/DBus"
	busIface           = "org.freedesktop.DBus"

	defaultAction = "default"

	// maxRetainedNotes bounds the key → id and id → target entries a click may
	// still arrive for; the oldest are closed on the server and forgotten first.
	maxRetainedNotes = 64

	// noteExpiry is how long the server shows a note before it expires (and
	// sends NotificationClosed, which forgets its entry): a note never lingers
	// on the server for good.
	noteExpiry = 10 * time.Minute

	// clickTimeout bounds one click's opener, so a closing notifier never waits
	// on a web open that outlives it.
	clickTimeout = 20 * time.Second
)

// UnavailableError is why a desktop notifier showed nothing definite enough
// that the notification chain falls through to its next backend: no session
// bus or notification server on it, no capable obor.app, a closed notifier,
// osascript's refusal, or a platform with no desktop backend.
type UnavailableError struct {
	Reason string
}

func (e *UnavailableError) Error() string { return "unavailable: " + e.Reason }

// notificationCall is one Notify call, in the untagged form the bus rules
// build and the platform adapter sends.
type notificationCall struct {
	AppName       string
	ReplacesID    uint32
	Icon          string
	Summary       string
	Body          string
	Actions       []string
	Hints         map[string]string
	ExpireTimeout int32
}

// busSignal is one signal off the bus, in the untagged form the adapter
// delivers: sender, object path, interface and member kept apart so a handler
// checks each of them, the body as the values it carried, and Seq, its place
// in the connection's message order (the order replies are stamped in too).
type busSignal struct {
	Sender    string
	Path      string
	Interface string
	Member    string
	Body      []any
	Seq       uint64
}

// notificationBus is the small bus the rules post through: a Notify call and
// a CloseNotification, the server's capabilities and current owner, the
// signals subscribed to before the first post, and the connection's life.
// notify and owner also answer their reply's place in the connection's
// message order (one counter over replies and signals, increasing as the
// connection reads them), so a signal is ordered against them. The Linux
// adapter is the only implementation off a test fake.
type notificationBus interface {
	notify(ctx context.Context, call notificationCall) (id uint32, seq uint64, err error)
	closeNote(ctx context.Context, id uint32) error
	capabilities(ctx context.Context) ([]string, error)
	owner(ctx context.Context) (name string, seq uint64, err error)
	subscribe(ctx context.Context) error
	signals() <-chan busSignal
	alive() bool
	close() error
}

// DBusNotifier shows notes as desktop notifications over a session-bus
// connection it dials lazily and holds for its life: a note's key replaces its
// earlier notification, and a click on the default action opens the note's
// target through the injected opener, once. Close ends the connection and
// forgets every entry.
//
// Owner changes and posts are ordered by the connection's message order: an
// entry keeps its Notify reply's place (seq), and an owner change forgets only
// the entries whose reply came before it (the old owner's); an owner change
// already reflected in the owner read (ownerSeq) changes nothing.
type DBusNotifier struct {
	open func(ctx context.Context, t Target) error
	dial func() (notificationBus, error)

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	bus      notificationBus
	owner    string
	ownerSeq uint64
	closed   bool
	byKey    map[string]uint32
	byID     map[uint32]dbusEntry
	order    []uint32
	loopDone chan struct{}
	clicks   sync.WaitGroup
}

type dbusEntry struct {
	key    string
	target Target
	seq    uint64 // the Notify reply's place in the connection's message order
}

// NewDBusNotifier is a notifier over the platform's session bus whose clicks
// open their target through open. nil is a notifier with no click listener (a
// short-lived command's, whose connection ends with it): its notes offer no
// action, text only.
func NewDBusNotifier(open func(ctx context.Context, t Target) error) *DBusNotifier {
	ctx, cancel := context.WithCancel(context.Background())
	return &DBusNotifier{
		open:   open,
		dial:   dialSessionBus,
		ctx:    ctx,
		cancel: cancel,
		byKey:  map[string]uint32{},
		byID:   map[uint32]dbusEntry{},
	}
}

// Show posts n as one notification, replacing the notification of the same
// key when n has one. With no bus or no server it answers UnavailableError at
// once and posts nothing; a Notify the server refuses is a plain error (the
// note may have landed, so a chain must not post it again elsewhere).
func (d *DBusNotifier) Show(ctx context.Context, n Note) error {
	bus, err := d.ensure(ctx)
	if err != nil {
		return err
	}
	caps, err := bus.capabilities(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &UnavailableError{Reason: "no notification server: " + err.Error()}
	}
	summary, body := n.Title, n.Body
	if slices.Contains(caps, "body-markup") { // the capability is for the body text; the summary is plain
		body = escapeMarkup(body)
	}
	var actions []string
	if d.open != nil && slices.Contains(caps, "actions") { // a click is offered only where a listener lives
		actions = []string{defaultAction, "Open"}
	}
	call := notificationCall{
		AppName:       "obor",
		Icon:          "",
		Summary:       summary,
		Body:          body,
		Actions:       actions,
		Hints:         map[string]string{"desktop-entry": "dev.foksa.obor"},
		ExpireTimeout: int32(noteExpiry / time.Millisecond),
	}
	// The lock is held across the call and its registration, so a click the
	// server sends the moment the note lands cannot be handled before the
	// entry it names exists.
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return &UnavailableError{Reason: "closed"}
	}
	if d.bus != bus { // the bus died (and was dropped) while the call was built
		return &UnavailableError{Reason: "no notification server"}
	}
	if n.Key != "" {
		call.ReplacesID = d.byKey[n.Key]
	}
	id, seq, err := bus.notify(ctx, call)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("dbus notify: %w", err)
	}
	if id == 0 {
		return errors.New("dbus notify: the server returned notification id 0")
	}
	d.registerLocked(n, id, seq)
	// Past the bound the oldest note is closed on the server before its
	// target is dropped, so no note obor still shows lacks its target. A
	// close the server refuses (the note already gone) changes nothing.
	for len(d.order) > maxRetainedNotes {
		oldest := d.order[0]
		_ = bus.closeNote(ctx, oldest)
		d.removeLocked(oldest)
	}
	return nil
}

// Withdraw closes the notification shown under key on the server and forgets its entry, so a click on it
// opens nothing and a second withdraw does nothing. A key with no shown note (never posted, already closed or
// removed, or on a closed notifier) is no error.
func (d *DBusNotifier) Withdraw(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.bus == nil {
		return nil
	}
	id, ok := d.byKey[key]
	if !ok {
		return nil
	}
	if err := d.bus.closeNote(ctx, id); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("dbus withdraw: %w", err)
	}
	d.removeLocked(id)
	return nil
}

// Close forgets every entry, ends the bus connection and waits for the signal
// loop and any click already opening its page. It is idempotent.
func (d *DBusNotifier) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	bus, done := d.bus, d.loopDone
	d.bus, d.owner = nil, ""
	d.clearLocked()
	d.mu.Unlock()

	d.cancel()
	var err error
	if bus != nil {
		err = bus.close()
	}
	if done != nil {
		<-done
	}
	d.clicks.Wait()
	return err
}

// ensure is d's bus, dialled, subscribed and owned on first use: the signal
// matches are in before the first post, and the owner the signals must come
// from is the server's current one. A bus that died is dropped (its entries
// with it) and redialled here, on the next post.
func (d *DBusNotifier) ensure(ctx context.Context) (notificationBus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, &UnavailableError{Reason: "closed"}
	}
	if d.bus != nil && d.bus.alive() {
		return d.bus, nil
	}
	if d.bus != nil {
		d.bus, d.owner = nil, ""
		d.clearLocked()
	}
	bus, err := d.dial()
	if err != nil {
		var un *UnavailableError
		if errors.As(err, &un) {
			return nil, un
		}
		return nil, &UnavailableError{Reason: "no session bus: " + err.Error()}
	}
	if err := bus.subscribe(ctx); err != nil {
		_ = bus.close()
		return nil, &UnavailableError{Reason: "no session bus: subscribe: " + err.Error()}
	}
	// A capabilities call first: it starts a server the bus can activate, so
	// the owner read under it finds the server that will answer posts.
	if _, err := bus.capabilities(ctx); err != nil {
		_ = bus.close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &UnavailableError{Reason: "no notification server: " + err.Error()}
	}
	owner, ownerSeq, err := bus.owner(ctx)
	if err != nil {
		_ = bus.close()
		return nil, &UnavailableError{Reason: "no notification server: " + err.Error()}
	}
	if owner == "" {
		_ = bus.close()
		return nil, &UnavailableError{Reason: "no notification server"}
	}
	done := make(chan struct{})
	d.bus, d.owner, d.ownerSeq, d.loopDone = bus, owner, ownerSeq, done
	go d.runLoop(bus, bus.signals(), done)
	return bus, nil
}

// runLoop handles one bus's signals until its channel closes (a disconnect, or
// Close), then forgets that bus's entries: a click for a note of a server that
// is gone opens nothing.
func (d *DBusNotifier) runLoop(bus notificationBus, signals <-chan busSignal, done chan struct{}) {
	defer close(done)
	for sig := range signals {
		d.handle(bus, sig)
	}
	d.mu.Lock()
	if d.bus == bus {
		d.bus, d.owner = nil, ""
		d.clearLocked()
	}
	d.mu.Unlock()
}

func (d *DBusNotifier) handle(bus notificationBus, sig busSignal) {
	switch {
	case sig.Interface == notificationsIface && sig.Path == notificationsPath && sig.Member == "ActionInvoked":
		d.handleAction(sig)
	case sig.Interface == notificationsIface && sig.Path == notificationsPath && sig.Member == "NotificationClosed":
		d.handleClosed(sig)
	case sig.Interface == busIface && sig.Path == busPath && sig.Member == "NameOwnerChanged":
		d.handleOwnerChange(bus, sig)
	}
}

// fromServerLocked is the sender check every notification signal must pass:
// the server's current unique owner, as ensure read it and owner changes
// update. The caller holds d.mu.
func (d *DBusNotifier) fromServerLocked(sig busSignal) bool {
	return !d.closed && d.owner != "" && sig.Sender == d.owner
}

func (d *DBusNotifier) handleAction(sig busSignal) {
	id, okID := uint32Arg(sig.Body, 0)
	action, okAction := stringArg(sig.Body, 1)
	if !okID || !okAction || action != defaultAction {
		return
	}
	d.mu.Lock()
	if !d.fromServerLocked(sig) {
		d.mu.Unlock()
		return
	}
	entry, ok := d.byID[id]
	if !ok {
		d.mu.Unlock()
		return
	}
	d.removeLocked(id) // one-shot: a second click for this id finds nothing
	open := d.open
	if open != nil {
		d.clicks.Add(1)
	}
	d.mu.Unlock()
	if open == nil {
		return
	}
	// Outside the bus loop and its lock: a slow page opening must not hold
	// the signals behind it.
	go func() {
		defer d.clicks.Done()
		ctx, cancel := context.WithTimeout(d.ctx, clickTimeout)
		defer cancel()
		_ = open(ctx, entry.target)
	}()
}

func (d *DBusNotifier) handleClosed(sig busSignal) {
	id, ok := uint32Arg(sig.Body, 0)
	if !ok {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.fromServerLocked(sig) {
		return
	}
	d.removeLocked(id)
}

// handleOwnerChange follows the notification service changing hands, in the
// connection's message order: a change at or before the owner read (an
// activation the read already reflects, queued behind it) or naming the owner
// already held changes nothing; a later change to another owner forgets the
// entries whose Notify reply came before it (their ids belonged to the old
// owner's server) and keeps the ones the new owner answered. A signal off a
// bus no longer held changes nothing: its order is another connection's.
func (d *DBusNotifier) handleOwnerChange(bus notificationBus, sig busSignal) {
	if sig.Sender != busDest {
		return
	}
	name, okName := stringArg(sig.Body, 0)
	newOwner, okNew := stringArg(sig.Body, 2)
	if !okName || !okNew || name != notificationsDest {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || d.bus != bus || sig.Seq <= d.ownerSeq {
		return
	}
	d.ownerSeq = sig.Seq
	if newOwner == d.owner {
		return
	}
	d.owner = newOwner
	for _, id := range slices.Clone(d.order) {
		if d.byID[id].seq < sig.Seq {
			d.removeLocked(id)
		}
	}
}

// registerLocked records id for n with its Notify reply's place seq, dropping
// whatever id n's key held before and whatever key held id before.
func (d *DBusNotifier) registerLocked(n Note, id uint32, seq uint64) {
	if _, ok := d.byID[id]; ok {
		d.removeLocked(id)
	}
	if n.Key != "" {
		if prev, ok := d.byKey[n.Key]; ok && prev != id {
			d.removeLocked(prev)
		}
	}
	d.byID[id] = dbusEntry{key: n.Key, target: n.Target, seq: seq}
	if n.Key != "" {
		d.byKey[n.Key] = id
	}
	d.order = append(d.order, id)
}

func (d *DBusNotifier) removeLocked(id uint32) {
	entry, ok := d.byID[id]
	if !ok {
		return
	}
	delete(d.byID, id)
	if entry.key != "" && d.byKey[entry.key] == id {
		delete(d.byKey, entry.key)
	}
	for i, kept := range d.order {
		if kept == id {
			d.order = slices.Delete(d.order, i, i+1)
			break
		}
	}
}

func (d *DBusNotifier) clearLocked() {
	d.byKey = map[string]uint32{}
	d.byID = map[uint32]dbusEntry{}
	d.order = nil
}

func uint32Arg(body []any, i int) (uint32, bool) {
	if i >= len(body) {
		return 0, false
	}
	v, ok := body[i].(uint32)
	return v, ok
}

func stringArg(body []any, i int) (string, bool) {
	if i >= len(body) {
		return "", false
	}
	v, ok := body[i].(string)
	return v, ok
}

var markupEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func escapeMarkup(s string) string { return markupEscaper.Replace(s) }
