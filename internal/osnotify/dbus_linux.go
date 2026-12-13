//go:build linux

package osnotify

import (
	"context"
	"strings"

	"github.com/godbus/dbus/v5"
)

// This file is the only importer of godbus (github.com/godbus/dbus/v5): no other file imports it, so no godbus
// type appears outside this adapter. Removing this file and the go.mod requirement is the whole exit from the
// dependency.

// godbusBus adapts one private session-bus connection to notificationBus: the
// connection is this notifier's alone for its life, never the shared one.
type godbusBus struct {
	conn *dbus.Conn
	sig  chan busSignal
}

func dialSessionBus() (notificationBus, error) {
	// No auto-startup: with no session bus there is nothing to show, and
	// launching one here would invent a desktop the user never started. The
	// sequential handler queues signals in the order the connection read them
	// (the default one sends from extra goroutines when a channel is full,
	// out of order), so their Sequence and the replies' stay one order.
	conn, err := dbus.SessionBusPrivateNoAutoStartup(dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
	if err != nil {
		return nil, err
	}
	if err := conn.Auth(nil); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := conn.Hello(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &godbusBus{conn: conn, sig: make(chan busSignal, 32)}, nil
}

// subscribe registers the match rules and the signal channel before the first
// post: ActionInvoked and NotificationClosed from the notification service,
// and the bus daemon's NameOwnerChanged. The rules match on interface,
// member and path only; the sender is checked against the server's owner by
// the rules, whose owner a match rule cannot follow across a change of hands.
func (b *godbusBus) subscribe(ctx context.Context) error {
	for _, member := range []string{"ActionInvoked", "NotificationClosed"} {
		err := b.conn.AddMatchSignalContext(ctx,
			dbus.WithMatchInterface(notificationsIface),
			dbus.WithMatchMember(member),
			dbus.WithMatchObjectPath(notificationsPath))
		if err != nil {
			return err
		}
	}
	if err := b.conn.AddMatchSignalContext(ctx,
		dbus.WithMatchInterface(busIface),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchObjectPath(busPath)); err != nil {
		return err
	}
	raw := make(chan *dbus.Signal, 32)
	b.conn.Signal(raw)
	go func() {
		defer close(b.sig)
		for sig := range raw {
			// The member is after the last dot; the interface before it.
			iface, member := sig.Name, ""
			if i := strings.LastIndex(sig.Name, "."); i >= 0 {
				iface, member = sig.Name[:i], sig.Name[i+1:]
			}
			b.sig <- busSignal{
				Sender:    sig.Sender,
				Path:      string(sig.Path),
				Interface: iface,
				Member:    member,
				Body:      sig.Body,
				Seq:       uint64(sig.Sequence),
			}
		}
	}()
	return nil
}

func (b *godbusBus) signals() <-chan busSignal { return b.sig }

func (b *godbusBus) alive() bool { return b.conn.Connected() }

func (b *godbusBus) close() error { return b.conn.Close() }

func (b *godbusBus) capabilities(ctx context.Context) ([]string, error) {
	var caps []string
	obj := b.conn.Object(notificationsDest, notificationsPath)
	err := obj.CallWithContext(ctx, notificationsIface+".GetCapabilities", 0).Store(&caps)
	return caps, err
}

func (b *godbusBus) owner(ctx context.Context) (string, uint64, error) {
	var owner string
	c := b.conn.BusObject().CallWithContext(ctx, busIface+".GetNameOwner", 0, notificationsDest)
	err := c.Store(&owner)
	return owner, uint64(c.ResponseSequence), err
}

func (b *godbusBus) notify(ctx context.Context, call notificationCall) (uint32, uint64, error) {
	actions := make([]string, len(call.Actions))
	copy(actions, call.Actions)
	hints := make(map[string]dbus.Variant, len(call.Hints))
	for k, v := range call.Hints {
		hints[k] = dbus.MakeVariant(v)
	}
	var id uint32
	obj := b.conn.Object(notificationsDest, notificationsPath)
	c := obj.CallWithContext(ctx, notificationsIface+".Notify", 0,
		call.AppName, call.ReplacesID, call.Icon, call.Summary, call.Body,
		actions, hints, call.ExpireTimeout)
	err := c.Store(&id)
	return id, uint64(c.ResponseSequence), err
}

func (b *godbusBus) closeNote(ctx context.Context, id uint32) error {
	obj := b.conn.Object(notificationsDest, notificationsPath)
	return obj.CallWithContext(ctx, notificationsIface+".CloseNotification", 0, id).Err
}
