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
	// still arrive for; the oldest are forgotten first.
	maxRetainedNotes = 64

	// clickTimeout bounds one click's opener, so a closing notifier never waits
	// on a web open that outlives it.
	clickTimeout = 20 * time.Second
)

// UnavailableError is why a desktop notifier showed nothing definite enough
// that the notification chain falls through to its next backend: no session
// bus or notification server on it, no capable obor.app, or a closed notifier.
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
	ExpireTimeout int32
}

// busSignal is one signal off the bus, in the untagged form the adapter
// delivers: sender, object path, interface and member kept apart so a handler
// checks each of them, and the body as the values it carried.
type busSignal struct {
	Sender    string
	Path      string
	Interface string
	Member    string
	Body      []any
}

// notificationBus is the small bus the rules post through: a Notify call, the
// server's capabilities and current owner, the signals subscribed to before
// the first post, and the connection's life. The Linux adapter is the only
// implementation off a test fake.
type notificationBus interface {
	notify(ctx context.Context, call notificationCall) (uint32, error)
	capabilities(ctx context.Context) ([]string, error)
	owner(ctx context.Context) (string, error)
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
type DBusNotifier struct {
	open func(ctx context.Context, t Target) error
	dial func() (notificationBus, error)

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	bus      notificationBus
	owner    string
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
}

// NewDBusNotifier is a notifier over the platform's session bus whose clicks
// open their target through open (nil: a click is consumed and opens nothing).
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
	if slices.Contains(caps, "actions") {
		actions = []string{defaultAction, "Open"}
	}
	call := notificationCall{
		AppName:       "obor",
		Icon:          "",
		Summary:       summary,
		Body:          body,
		Actions:       actions,
		ExpireTimeout: 0,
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
	id, err := bus.notify(ctx, call)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("dbus notify: %w", err)
	}
	if id == 0 {
		return errors.New("dbus notify: the server returned notification id 0")
	}
	d.registerLocked(n, id)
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
	owner, err := bus.owner(ctx)
	if err != nil {
		_ = bus.close()
		return nil, &UnavailableError{Reason: "no notification server: " + err.Error()}
	}
	if owner == "" {
		_ = bus.close()
		return nil, &UnavailableError{Reason: "no notification server"}
	}
	done := make(chan struct{})
	d.bus, d.owner, d.loopDone = bus, owner, done
	go d.runLoop(bus, bus.signals(), done)
	return bus, nil
}

// runLoop handles one bus's signals until its channel closes (a disconnect, or
// Close), then forgets that bus's entries: a click for a note of a server that
// is gone opens nothing.
func (d *DBusNotifier) runLoop(bus notificationBus, signals <-chan busSignal, done chan struct{}) {
	defer close(done)
	for sig := range signals {
		d.handle(sig)
	}
	d.mu.Lock()
	if d.bus == bus {
		d.bus, d.owner = nil, ""
		d.clearLocked()
	}
	d.mu.Unlock()
}

func (d *DBusNotifier) handle(sig busSignal) {
	switch {
	case sig.Interface == notificationsIface && sig.Path == notificationsPath && sig.Member == "ActionInvoked":
		d.handleAction(sig)
	case sig.Interface == notificationsIface && sig.Path == notificationsPath && sig.Member == "NotificationClosed":
		d.handleClosed(sig)
	case sig.Interface == busIface && sig.Path == busPath && sig.Member == "NameOwnerChanged":
		d.handleOwnerChange(sig)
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

// handleOwnerChange forgets every entry when the notification service changes
// hands: the ids belonged to the old owner's server.
func (d *DBusNotifier) handleOwnerChange(sig busSignal) {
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
	if d.closed {
		return
	}
	d.clearLocked()
	d.owner = newOwner
}

// registerLocked records id for n, dropping whatever id n's key held before
// and whatever key held id before, then bounds the retained entries.
func (d *DBusNotifier) registerLocked(n Note, id uint32) {
	if _, ok := d.byID[id]; ok {
		d.removeLocked(id)
	}
	if n.Key != "" {
		if prev, ok := d.byKey[n.Key]; ok && prev != id {
			d.removeLocked(prev)
		}
	}
	d.byID[id] = dbusEntry{key: n.Key, target: n.Target}
	if n.Key != "" {
		d.byKey[n.Key] = id
	}
	d.order = append(d.order, id)
	for len(d.order) > maxRetainedNotes {
		d.removeLocked(d.order[0])
	}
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
