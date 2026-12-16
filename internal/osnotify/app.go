package osnotify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// deniedReason is the one line a denied obor.app answer carries: the owner turned obor's notifications off.
const deniedReason = "notifications are off for obor in System Settings"

// DeniedError is why the obor app showed nothing because its notifications are off. The notification chain
// still tries the terminal's own toast after it, but never osascript, which would show the note under Script
// Editor instead of obor.
type DeniedError struct {
	Reason string
}

func (e *DeniedError) Error() string { return e.Reason }

// AppNotifier shows notes through the installed obor app on macOS: it writes the note to a one-use spool file
// under <Home>/.obor/notify (a 0700 directory, a 0600 file, expiring a minute after the write) and opens
// obor://notify?v=1&id=<nonce> at the app, which posts it under obor's own name. The URL carries only the
// nonce, so a web page can open the link but cannot supply the text or the target. It is used only when the
// installed app can take notes (its Info.plist declares OborNotify 1 and the obor URL scheme); otherwise Show
// answers UnavailableError and the chain falls through. A status file saying denied answers DeniedError. Home
// and App are the caller's (DesktopFor's, on macOS only); Open is the open runner (nil: /usr/bin/open -g -a).
// Withdraw hands the key to the same app in a withdraw spool file and obor://withdraw link, only when its
// Info.plist declares OborWithdraw 1 and the obor URL scheme; otherwise it does nothing and is no error.
type AppNotifier struct {
	Home string
	App  string
	Open func(ctx context.Context, app, link string) error
}

// spoolNote is one note's spool file, as written here and read by the app: the nonce is the file's name, never
// a field, and expires is a unix time a minute ahead.
type spoolNote struct {
	V       int         `json:"v"`
	Key     string      `json:"key"`
	Group   string      `json:"group"`
	Title   string      `json:"title"`
	Body    string      `json:"body"`
	Target  spoolTarget `json:"target"`
	Expires int64       `json:"expires"`
}

// spoolWithdraw is one withdraw's spool file, as written here and read by the app: it names only the key and
// expires a minute ahead, with no note text or target.
type spoolWithdraw struct {
	V       int    `json:"v"`
	Key     string `json:"key"`
	Expires int64  `json:"expires"`
}

type spoolTarget struct {
	Kind    string `json:"kind"`
	Project string `json:"project"`
	ID      string `json:"id"`
}

// notifyStatus is the app's status file in the spool directory: its authorization row, as the app last wrote it.
type notifyStatus struct {
	V             int    `json:"v"`
	Authorization string `json:"authorization"`
	Updated       int64  `json:"updated"`
}

// Show hands n to the obor app. No capable app is UnavailableError; off notifications is DeniedError; a spool
// write or open failure is a plain error (the hand-off may have landed, so a chain must not post it again).
func (n AppNotifier) Show(ctx context.Context, note Note) error {
	if n.Home == "" {
		return &UnavailableError{Reason: "no home directory to find the obor app's spool under"}
	}
	if !n.capable() {
		return &UnavailableError{Reason: "no installed obor.app can take notifications"}
	}
	dir := n.spoolDir()
	if statusDenied(dir, time.Now()) {
		return &DeniedError{Reason: deniedReason}
	}
	kind, ok := note.Target.Kind.Route()
	if !ok {
		return fmt.Errorf("obor app: unknown target kind %q", note.Target.Kind)
	}
	return n.handOff(ctx, "notify", spoolNote{
		V: 1, Key: note.Key, Group: note.Group, Title: note.Title, Body: note.Body,
		Target:  spoolTarget{Kind: kind, Project: note.Target.Project, ID: note.Target.ID},
		Expires: time.Now().Add(time.Minute).Unix(),
	})
}

// Withdraw removes the note shown under key from the obor app: it writes a withdraw spool file naming only the
// key and opens obor://withdraw?v=1&id=<nonce>. A key with no notification, an app without OborWithdraw 1 and
// the obor URL scheme, and no home do nothing and are no error.
func (n AppNotifier) Withdraw(ctx context.Context, key string) error {
	if key == "" || n.Home == "" || !n.withdrawCapable() {
		return nil
	}
	return n.handOff(ctx, "withdraw", spoolWithdraw{
		V: 1, Key: key, Expires: time.Now().Add(time.Minute).Unix(),
	})
}

// handOff writes payload as one spool file under the spool directory and opens the app's URL for host with
// the file's nonce. The file and the directory keep their 0700/0600 modes and old spool files are reaped.
func (n AppNotifier) handOff(ctx context.Context, host string, payload any) error {
	dir := n.spoolDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("obor app: spool directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("obor app: spool directory: %w", err)
	}
	reapSpool(dir, time.Now())
	nonce, err := newNonce()
	if err != nil {
		return fmt.Errorf("obor app: nonce: %w", err)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("obor app: spool file: %w", err)
	}
	if err := writeSpool(dir, nonce, data); err != nil {
		return err
	}
	open := n.Open
	if open == nil {
		open = openApp
	}
	if err := open(ctx, n.App, "obor://"+host+"?v=1&id="+nonce); err != nil {
		return fmt.Errorf("obor app: open: %w", err)
	}
	return nil
}

// capable is whether the installed app at App can take notes (its Info.plist declares OborNotify 1 and the
// obor URL scheme): false with no app, or a plist that does not parse to capable.
func (n AppNotifier) capable() bool {
	return n.App != "" && appNotifyCapable(n.App)
}

// withdrawCapable is whether the installed app at App can withdraw notes (its Info.plist declares
// OborWithdraw 1 and the obor URL scheme): false with no app, or a plist that does not parse to capable.
func (n AppNotifier) withdrawCapable() bool {
	return n.App != "" && appWithdrawCapable(n.App)
}

// spoolDir is the spool directory under Home, where the app's status file is too.
func (n AppNotifier) spoolDir() string { return filepath.Join(n.Home, ".obor", "notify") }

// state is the passive state behind the Settings page's head card: whether the app can take notes, and the
// last authorization the app reported in its status file (authorized, denied, provisional, notDetermined)
// with when it reported it (Unix seconds); none with no home, no status file, or an unreadable or foreign one.
// It reads files only; nothing is asked of the app.
func (n AppNotifier) state() DesktopState {
	capable := n.capable()
	st := DesktopState{Capable: &capable}
	if n.Home == "" {
		return st
	}
	if s, ok := readStatus(n.spoolDir()); ok {
		st.Authorization, st.Updated = s.Authorization, s.Updated
	}
	return st
}

// newNonce is a spool file's nonce: 16 random bytes as 32 lowercase hex characters.
func newNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// writeSpool puts data at dir/<nonce>.json (mode 0600), written to a temp name in dir and renamed into place,
// so the app never reads a half-written note.
func writeSpool(dir, nonce string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("obor app: spool file: %w", err)
	}
	tmpName := tmp.Name()
	written := false
	defer func() {
		if !written {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("obor app: spool file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("obor app: spool file: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("obor app: spool file: %w", err)
	}
	if err := os.Rename(tmpName, filepath.Join(dir, nonce+".json")); err != nil {
		return fmt.Errorf("obor app: spool file: %w", err)
	}
	written = true
	return nil
}

// reapSpool removes this sender's own spool files past their expiry: <nonce>.json names only, so the app's
// status file and anything else in the directory stay.
func reapSpool(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !spoolName(e.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var s struct {
			Expires int64 `json:"expires"`
		}
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		if s.Expires <= now.Unix() {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// spoolName is whether name is a spool file's: 32 lowercase hex characters and .json.
func spoolName(name string) bool {
	if len(name) != 37 || !strings.HasSuffix(name, ".json") {
		return false
	}
	for _, c := range name[:32] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// deniedFresh is how long a denial in status.json is believed: an older one is handed to the app, which reads the
// authorization again (the owner may have turned notifications back on in System Settings), writes status.json,
// and posts only when allowed.
const deniedFresh = 10 * time.Minute

// statusDenied is whether dir's status file says the app's notifications are denied, as of the last 10 minutes at
// now. No status the app wrote (readStatus), and an older denial, are not denied: the app is tried.
func statusDenied(dir string, now time.Time) bool {
	st, ok := readStatus(dir)
	return ok && st.Authorization == "denied" && now.Sub(time.Unix(st.Updated, 0)) < deniedFresh
}

// readStatus is the app's status file in dir, the one decoder of it: ok false when it is missing or unreadable,
// not the app's form (v 1), or names no authorization.
func readStatus(dir string) (notifyStatus, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "status.json"))
	if err != nil {
		return notifyStatus{}, false
	}
	var st notifyStatus
	if json.Unmarshal(data, &st) != nil || st.V != 1 || st.Authorization == "" {
		return notifyStatus{}, false
	}
	return st, true
}

// appNotifyCapable is whether the app at app can take notes: its Contents/Info.plist has OborNotify 1 (an
// integer) and the obor URL scheme. Any read or parse failure is not capable.
func appNotifyCapable(app string) bool {
	data, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return false
	}
	return notifyCapable(data)
}

// appWithdrawCapable is whether the app at app can withdraw notes: its Contents/Info.plist has OborWithdraw 1
// (an integer) and the obor URL scheme. Any read or parse failure is not capable.
func appWithdrawCapable(app string) bool {
	data, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return false
	}
	return withdrawCapable(data)
}

func notifyCapable(data []byte) bool {
	return capability(data, "OborNotify")
}

func withdrawCapable(data []byte) bool {
	return capability(data, "OborWithdraw")
}

// capability is whether the plist data declares capability key as the integer 1 and registers the obor URL
// scheme.
func capability(data []byte, key string) bool {
	v, err := parsePlist(data)
	if err != nil {
		return false
	}
	dict, ok := v.(map[string]any)
	if !ok {
		return false
	}
	if is, ok := dict[key].(int64); !ok || is != 1 {
		return false
	}
	types, ok := dict["CFBundleURLTypes"].([]any)
	if !ok {
		return false
	}
	for _, t := range types {
		td, ok := t.(map[string]any)
		if !ok {
			continue
		}
		schemes, ok := td["CFBundleURLSchemes"].([]any)
		if !ok {
			continue
		}
		for _, s := range schemes {
			if s == "obor" {
				return true
			}
		}
	}
	return false
}

// plistElem is one element of a plist document, as the capability check reads it.
type plistElem struct {
	name     string
	text     string
	children []*plistElem
}

// parsePlist reads a plist document's one value (a dict, an array, a string, an integer, a boolean), the
// part of a plist the capability check needs.
func parsePlist(data []byte) (any, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*plistElem
	var root *plistElem
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			e := &plistElem{name: t.Name.Local}
			if len(stack) > 0 {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, e)
			} else if root == nil {
				root = e
			}
			stack = append(stack, e)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, fmt.Errorf("plist: unexpected closing %s", t.Name.Local)
			}
			stack = stack[:len(stack)-1]
		}
	}
	if root == nil || len(stack) != 0 || root.name != "plist" || len(root.children) != 1 {
		return nil, fmt.Errorf("plist: no one value")
	}
	return plistValue(root.children[0])
}

func plistValue(e *plistElem) (any, error) {
	switch e.name {
	case "dict":
		if len(e.children)%2 != 0 {
			return nil, fmt.Errorf("plist: a dict with an odd number of elements")
		}
		m := make(map[string]any, len(e.children)/2)
		for i := 0; i < len(e.children); i += 2 {
			if e.children[i].name != "key" {
				return nil, fmt.Errorf("plist: a dict key is a %s", e.children[i].name)
			}
			v, err := plistValue(e.children[i+1])
			if err != nil {
				return nil, err
			}
			m[strings.TrimSpace(e.children[i].text)] = v
		}
		return m, nil
	case "array":
		vals := make([]any, 0, len(e.children))
		for _, c := range e.children {
			v, err := plistValue(c)
			if err != nil {
				return nil, err
			}
			vals = append(vals, v)
		}
		return vals, nil
	case "string":
		return strings.TrimSpace(e.text), nil
	case "integer":
		return strconv.ParseInt(strings.TrimSpace(e.text), 10, 64)
	case "real", "date", "data":
		return strings.TrimSpace(e.text), nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return nil, fmt.Errorf("plist: a %s value", e.name)
}

// openApp opens link at the obor app without bringing it to the front.
func openApp(ctx context.Context, app, link string) error {
	out, err := exec.CommandContext(ctx, "/usr/bin/open", "-g", "-a", app, link).CombinedOutput()
	if err != nil {
		if m := strings.TrimSpace(string(out)); m != "" {
			return errors.New(m)
		}
		return err
	}
	return nil
}
