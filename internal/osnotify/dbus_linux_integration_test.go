//go:build linux && integration

package osnotify

import (
	"context"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// liveNotificationService is the test's own org.freedesktop.Notifications
// service on the session bus: it records every Notify it receives, offers
// the actions capability, and emits the ActionInvoked and
// NotificationClosed signals a real server sends.
type liveNotificationService struct {
	conn *dbus.Conn

	mu     sync.Mutex
	calls  []liveNotifyCall
	nextID uint32
}

type liveNotifyCall struct {
	ID            uint32
	AppName       string
	ReplacesID    uint32
	Icon          string
	Summary       string
	Body          string
	Actions       []string
	Hints         map[string]dbus.Variant
	ExpireTimeout int32
}

func (s *liveNotificationService) Notify(appName string, replacesID uint32, appIcon, summary, body string,
	actions []string, hints map[string]dbus.Variant, expireTimeout int32) (uint32, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	id := s.nextID
	if replacesID != 0 {
		id = replacesID
	}
	s.calls = append(s.calls, liveNotifyCall{
		ID:            id,
		AppName:       appName,
		ReplacesID:    replacesID,
		Icon:          appIcon,
		Summary:       summary,
		Body:          body,
		Actions:       slices.Clone(actions),
		Hints:         hints,
		ExpireTimeout: expireTimeout,
	})
	return id, nil
}

func (s *liveNotificationService) GetCapabilities() ([]string, *dbus.Error) {
	return []string{"actions"}, nil
}

func (s *liveNotificationService) CloseNotification(uint32) *dbus.Error { return nil }

func (s *liveNotificationService) recorded() []liveNotifyCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func (s *liveNotificationService) emitActionInvoked(id uint32) error {
	return s.conn.Emit(dbus.ObjectPath(notificationsPath),
		notificationsIface+".ActionInvoked", id, defaultAction)
}

func (s *liveNotificationService) emitNotificationClosed(id uint32) error {
	return s.conn.Emit(dbus.ObjectPath(notificationsPath),
		notificationsIface+".NotificationClosed", id, uint32(2))
}

// TestDBusNotifierLive drives the real session-bus adapter against the
// service above: one post, asserting the call the service receives, and one
// click signal, asserting the notifier's listener reports the note's target.
// A host whose session bus does not answer skips; the machine run, which has
// a user session, fails on that skip.
func TestDBusNotifierLive(t *testing.T) {
	conn, err := dbus.SessionBusPrivateNoAutoStartup()
	if err != nil {
		t.Skipf("no session bus answers (DBUS_SESSION_BUS_ADDRESS=%q): %v", os.Getenv("DBUS_SESSION_BUS_ADDRESS"), err)
	}
	if err := conn.Auth(nil); err != nil {
		_ = conn.Close()
		t.Skipf("no session bus answers auth (DBUS_SESSION_BUS_ADDRESS=%q): %v", os.Getenv("DBUS_SESSION_BUS_ADDRESS"), err)
	}
	if err := conn.Hello(); err != nil {
		_ = conn.Close()
		t.Skipf("no session bus answers hello (DBUS_SESSION_BUS_ADDRESS=%q): %v", os.Getenv("DBUS_SESSION_BUS_ADDRESS"), err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	svc := &liveNotificationService{conn: conn}
	if err := conn.Export(svc, dbus.ObjectPath(notificationsPath), notificationsIface); err != nil {
		t.Fatalf("exporting the notification service = %v", err)
	}
	reply, err := conn.RequestName(notificationsDest, dbus.NameFlagDoNotQueue)
	if err != nil {
		t.Fatalf("requesting %s = %v", notificationsDest, err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		t.Skipf("%s is already owned on this session bus (%v), so no test service can be exported", notificationsDest, reply)
	}

	opened := make(chan Target, 1)
	var mu sync.Mutex
	var opens []Target
	notifier := NewDBusNotifier(func(_ context.Context, target Target) error {
		mu.Lock()
		opens = append(opens, target)
		mu.Unlock()
		opened <- target
		return nil
	})
	defer func() { _ = notifier.Close() }()

	want := taskTarget("T-1")
	note := Note{Key: "proj:T-1", Title: "live title", Body: "live body", Target: want}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := notifier.Show(ctx, note); err != nil {
		t.Fatalf("Show over the session bus = %v, want posted", err)
	}

	calls := svc.recorded()
	if len(calls) != 1 {
		t.Fatalf("the service received %d Notify calls, want the one post", len(calls))
	}
	call := calls[0]
	if call.ID == 0 || call.AppName != "obor" || call.ReplacesID != 0 || call.Icon != "" || call.ExpireTimeout != 600000 {
		t.Errorf("Notify = %+v, want a fresh note from obor, no icon, expiring after 10 minutes", call)
	}
	if call.Summary != note.Title || call.Body != note.Body {
		t.Errorf("Notify summary/body = %q/%q, want %q/%q", call.Summary, call.Body, note.Title, note.Body)
	}
	if !slices.Equal(call.Actions, []string{defaultAction, "Open"}) {
		t.Errorf("Notify actions = %v, want the default action offered", call.Actions)
	}
	hint, ok := call.Hints["desktop-entry"]
	if len(call.Hints) != 1 || !ok || hint.Value() != "dev.foksa.obor" || hint.Signature().String() != "s" {
		t.Errorf("Notify hints = %v, want only the desktop-entry string hint naming obor's launcher entry", call.Hints)
	}

	if err := svc.emitActionInvoked(call.ID); err != nil {
		t.Fatalf("emitting ActionInvoked = %v", err)
	}
	select {
	case got := <-opened:
		if got != want {
			t.Fatalf("the click opened %+v, want %+v", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("the click opened nothing, want %+v", want)
	}
	// The service closes the note after the click; the entry it named is
	// already consumed, so this opens nothing more.
	if err := svc.emitNotificationClosed(call.ID); err != nil {
		t.Fatalf("emitting NotificationClosed = %v", err)
	}

	if err := notifier.Close(); err != nil {
		t.Fatalf("Close = %v, want nil", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(opens, []Target{want}) {
		t.Errorf("the listener reported %v, want exactly the clicked target %v", opens, []Target{want})
	}
}
