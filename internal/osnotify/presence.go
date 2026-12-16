package osnotify

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Presence is what this Mac says about its owner now: the bundle id of the app in front, whether the console is
// locked, and how long since the last keyboard, mouse or trackpad input.
type Presence struct {
	Front  string
	Locked bool
	Idle   time.Duration
}

// LookIdle is how long without input still counts as someone at the Mac (Presence.Looking).
const LookIdle = 60 * time.Second

// Looking is whether p shows someone at the Mac with app in front: the console unlocked, input within LookIdle, and app
// (a bundle id, never "") the front app.
func (p Presence) Looking(app string) bool {
	return !p.Locked && p.Idle < LookIdle && app != "" && p.Front == app
}

// ErrNoPresence is ReadPresence's answer off macOS: no presence read exists there.
var ErrNoPresence = errors.New("no presence read on this platform")

// The macOS tools the read runs, by full path: serve runs under launchd with no shell PATH.
const (
	lsappinfo = "/usr/bin/lsappinfo"
	ioreg     = "/usr/sbin/ioreg"
)

// runFunc runs one tool with args and answers its stdout.
type runFunc func(ctx context.Context, name string, args ...string) ([]byte, error)

// ReadPresence is this Mac's presence on goos "darwin" (lsappinfo for the front app, ioreg for the lock and the idle
// time; none asks for a permission), ErrNoPresence elsewhere. Any tool that fails or prints what the read does not
// know is an error: the caller counts an error as nobody looking.
func ReadPresence(ctx context.Context, goos string) (Presence, error) {
	if goos != "darwin" {
		return Presence{}, ErrNoPresence
	}
	return readPresence(ctx, runBare)
}

// runBare runs name with args and an empty environment (the tools need none, and serve's is launchd's).
func runBare(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}

// readPresence is the three reads through run: the front app's ASN, its bundle id, the root's lock and the HID idle
// time.
func readPresence(ctx context.Context, run runFunc) (Presence, error) {
	out, err := run(ctx, lsappinfo, "front")
	if err != nil {
		return Presence{}, err
	}
	asn, err := frontASN(string(out))
	if err != nil {
		return Presence{}, err
	}
	if out, err = run(ctx, lsappinfo, "info", "-only", "bundleID", asn); err != nil {
		return Presence{}, err
	}
	front, err := bundleIDOf(string(out))
	if err != nil {
		return Presence{}, err
	}
	if out, err = run(ctx, ioreg, "-n", "Root", "-d1"); err != nil {
		return Presence{}, err
	}
	locked, err := consoleLocked(string(out))
	if err != nil {
		return Presence{}, err
	}
	if out, err = run(ctx, ioreg, "-c", "IOHIDSystem", "-r", "-d1"); err != nil {
		return Presence{}, err
	}
	idle, err := hidIdle(string(out))
	if err != nil {
		return Presence{}, err
	}
	return Presence{Front: front, Locked: locked, Idle: idle}, nil
}

// frontASN is `lsappinfo front`'s answer: the front app's ASN ("ASN:0x0-0xba1ba1:"). Anything else (no app in front
// prints "[ NULL ]") is an error.
func frontASN(out string) (string, error) {
	asn := strings.TrimSpace(out)
	if !strings.HasPrefix(asn, "ASN:") || strings.ContainsAny(asn, " \n") {
		return "", fmt.Errorf("lsappinfo front: no app in front (%.80q)", asn)
	}
	return asn, nil
}

// bundleIDOf is the bundle id in `lsappinfo info -only bundleID <asn>`'s answer: its `bundleID="<id>"` line, or the
// `"CFBundleIdentifier"="<id>"` other macOS versions print. None, or an empty one, is an error.
func bundleIDOf(out string) (string, error) {
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		for _, key := range []string{`bundleID=`, `"CFBundleIdentifier"=`} {
			v, ok := strings.CutPrefix(l, key)
			if !ok {
				continue
			}
			if id := strings.Trim(v, `"`); id != "" && !strings.HasPrefix(v, "[") {
				return id, nil
			}
		}
	}
	return "", fmt.Errorf("lsappinfo info: no bundle id in %.80q", strings.TrimSpace(out))
}

// consoleLocked is the root's `"IOConsoleLocked" = Yes|No` in `ioreg -n Root -d1`. No such line, or another value, is
// an error.
func consoleLocked(out string) (bool, error) {
	v, ok := ioregValue(out, "IOConsoleLocked")
	switch {
	case ok && v == "Yes":
		return true, nil
	case ok && v == "No":
		return false, nil
	}
	return false, errors.New("ioreg: no IOConsoleLocked Yes or No")
}

// hidIdle is the first `"HIDIdleTime" = <ns>` in `ioreg -c IOHIDSystem -r -d1`. No such line, or a value that is no
// count of nanoseconds, is an error.
func hidIdle(out string) (time.Duration, error) {
	v, ok := ioregValue(out, "HIDIdleTime")
	if !ok {
		return 0, errors.New("ioreg: no HIDIdleTime")
	}
	ns, err := strconv.ParseInt(v, 10, 64)
	if err != nil || ns < 0 {
		return 0, fmt.Errorf("ioreg: HIDIdleTime %q is no count of nanoseconds", v)
	}
	return time.Duration(ns), nil
}

// ioregValue is the value of the first `"<key>" = <value>` line in ioreg's text (false when none).
func ioregValue(out, key string) (string, bool) {
	prefix := `"` + key + `" = `
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), prefix); ok {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}
