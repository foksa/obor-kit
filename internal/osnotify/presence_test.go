package osnotify

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// Captured from macOS 27 (`env -i`), trimmed to the lines around what the read takes.
const (
	capturedFront = "ASN:0x0-0xba1ba1:\n"
	capturedInfo  = "[ NULL ]  ASN:0x0-0xba1ba1: (in front) \n    bundleID=\"com.google.Chrome\"\n" +
		"    bundle path=[ NULL ] \n    executable path=[ NULL ] \n"
	capturedRoot = "+-o Root  <class IORegistryEntry, id 0x100000100, retain 31>\n    {\n" +
		"      \"IOKitBuildVersion\" = \"Darwin Kernel Version 27.2.0\"\n" +
		"      \"IOConsoleLocked\" = No\n" +
		"      \"IOConsoleUsers\" = ({\"kCGSSessionOnConsoleKey\"=Yes,\"kCGSSessionIDKey\"=257})\n    }\n"
	capturedHID = "+-o IOHIDSystem  <class IOHIDSystem, id 0x1000006d5, registered, matched, active, busy 0 (1329 ms)>\n" +
		"    {\n      \"IOClass\" = \"IOHIDSystem\"\n      \"HIDScrollCountMaxTimeDeltaBetween\" = 600\n" +
		"      \"HIDIdleTime\" = 162421250\n      \"HIDScrollCountIgnoreMomentumScrolls\" = Yes\n    }\n"
)

// Each tool's captured answer parses to its value; an answer without it is an error, never a zero value that would
// read as someone looking.
func TestPresenceParse(t *testing.T) {
	t.Parallel()
	if asn, err := frontASN(capturedFront); err != nil || asn != "ASN:0x0-0xba1ba1:" {
		t.Errorf("frontASN(captured) = %q, %v; want ASN:0x0-0xba1ba1:", asn, err)
	}
	if _, err := frontASN("[ NULL ]\n"); err == nil {
		t.Error("frontASN with no app in front = no error, want one")
	}
	for _, out := range []string{capturedInfo, "\"CFBundleIdentifier\"=\"com.google.Chrome\"\n"} {
		if id, err := bundleIDOf(out); err != nil || id != "com.google.Chrome" {
			t.Errorf("bundleIDOf(%q) = %q, %v; want com.google.Chrome", out, id, err)
		}
	}
	for _, out := range []string{"", "    bundleID=[ NULL ]\n", "    bundleID=\"\"\n"} {
		if id, err := bundleIDOf(out); err == nil {
			t.Errorf("bundleIDOf(%q) = %q, no error; want an error", out, id)
		}
	}
	if locked, err := consoleLocked(capturedRoot); err != nil || locked {
		t.Errorf("consoleLocked(captured unlocked) = %v, %v; want false", locked, err)
	}
	if locked, err := consoleLocked(strings.Replace(capturedRoot, `"IOConsoleLocked" = No`, `"IOConsoleLocked" = Yes`, 1)); err != nil || !locked {
		t.Errorf("consoleLocked(locked) = %v, %v; want true", locked, err)
	}
	for _, out := range []string{"", strings.Replace(capturedRoot, "= No", "= Maybe", 1)} {
		if _, err := consoleLocked(out); err == nil {
			t.Errorf("consoleLocked(%.40q…) = no error, want one", out)
		}
	}
	if idle, err := hidIdle(capturedHID); err != nil || idle != 162421250*time.Nanosecond {
		t.Errorf("hidIdle(captured) = %v, %v; want 162.42125ms", idle, err)
	}
	for _, out := range []string{"", strings.Replace(capturedHID, "= 162421250", "= <data>", 1)} {
		if _, err := hidIdle(out); err == nil {
			t.Errorf("hidIdle(%.40q…) = no error, want one", out)
		}
	}
}

// The read runs the four tools by full path, the second with the first's ASN, and answers what they print; a tool
// that fails is the read's error. Off macOS there is no read.
func TestReadPresence(t *testing.T) {
	t.Parallel()
	answers := map[string]string{
		"/usr/bin/lsappinfo front":                                 capturedFront,
		"/usr/bin/lsappinfo info -only bundleID ASN:0x0-0xba1ba1:": capturedInfo,
		"/usr/sbin/ioreg -n Root -d1":                              capturedRoot,
		"/usr/sbin/ioreg -c IOHIDSystem -r -d1":                    capturedHID,
	}
	var ran []string
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		line := strings.Join(append([]string{name}, args...), " ")
		ran = append(ran, line)
		out, ok := answers[line]
		if !ok {
			return nil, errors.New("unexpected call " + line)
		}
		return []byte(out), nil
	}
	p, err := readPresence(context.Background(), run)
	want := Presence{Front: "com.google.Chrome", Locked: false, Idle: 162421250 * time.Nanosecond}
	if err != nil || p != want {
		t.Fatalf("readPresence = %+v, %v; want %+v", p, err, want)
	}
	if len(ran) != 4 {
		t.Errorf("ran %q, want the four reads", ran)
	}

	failing := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, "IOHIDSystem") {
			return nil, errors.New("ioreg: exit 1")
		}
		return run(context.Background(), name, args...)
	}
	if _, err := readPresence(context.Background(), failing); err == nil || !strings.Contains(err.Error(), "exit 1") {
		t.Errorf("readPresence with ioreg failing = %v, want its error", err)
	}

	if _, err := ReadPresence(context.Background(), "linux"); !errors.Is(err, ErrNoPresence) {
		t.Errorf("ReadPresence on linux = %v, want ErrNoPresence", err)
	}
}

// Looking needs each signal: unlocked, input within LookIdle, and the given app in front; an empty app is never in
// front.
func TestPresenceLooking(t *testing.T) {
	t.Parallel()
	at := Presence{Front: "dev.herdr.app", Locked: false, Idle: 3 * time.Second}
	if !at.Looking("dev.herdr.app") {
		t.Fatalf("precondition: %+v is not looking at dev.herdr.app", at)
	}
	for name, c := range map[string]struct {
		p   Presence
		app string
	}{
		"locked":            {Presence{Front: "dev.herdr.app", Locked: true, Idle: 3 * time.Second}, "dev.herdr.app"},
		"idle LookIdle":     {Presence{Front: "dev.herdr.app", Idle: LookIdle}, "dev.herdr.app"},
		"another app front": {Presence{Front: "com.google.Chrome", Idle: 3 * time.Second}, "dev.herdr.app"},
		"no app known":      {Presence{Front: "", Idle: 3 * time.Second}, ""},
	} {
		if c.p.Looking(c.app) {
			t.Errorf("%s: %+v looking at %q = true, want false", name, c.p, c.app)
		}
	}
}
