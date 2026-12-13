//go:build !linux

package osnotify

// Off Linux there is no D-Bus adapter: dbus_linux.go is the only importer of godbus (github.com/godbus/dbus/v5),
// and removing that file and the go.mod requirement is the whole exit from the dependency.

// dialSessionBus is the off-Linux bus: there is none, at once.
func dialSessionBus() (notificationBus, error) {
	return nil, &UnavailableError{Reason: "no session bus"}
}
