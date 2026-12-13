//go:build linux

package osnotify

import "github.com/godbus/dbus/v5"

// This file is the only importer of godbus (github.com/godbus/dbus/v5): no other file imports it, so no godbus
// type appears outside this adapter. Removing this file and the go.mod requirement is the whole exit from the
// dependency.
var _ *dbus.Conn
