package osnotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const capablePlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key>
	<string>dev.foksa.obor.app</string>
	<key>OborNotify</key>
	<integer>1</integer>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLName</key>
			<string>dev.foksa.obor.app</string>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>obor</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
`

const noSchemePlist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>OborNotify</key>
	<integer>1</integer>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>other</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
`

const noSchemeWithdrawPlist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>OborNotify</key>
	<integer>1</integer>
	<key>OborWithdraw</key>
	<integer>1</integer>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>other</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
`

const withdrawPlist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>OborNotify</key>
	<integer>1</integer>
	<key>OborWithdraw</key>
	<integer>1</integer>
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>obor</string>
			</array>
		</dict>
	</array>
</dict>
</plist>
`

// TestAppNotifier is the one table of the app backend on a temp HOME and a fake open runner: capability
// present or absent, the status file authorized, denied or missing, the spool file's name, modes and JSON
// and the exact link it opens, reaping, and a write failure. Nothing here runs the real open.
func TestAppNotifier(t *testing.T) {
	note := Note{Key: "k1", Group: "proj", Title: "obor: T-1 needs you", Body: "blocked",
		Target: Target{Kind: TargetTask, Project: "proj", ID: "T-1"}}
	for _, c := range []struct {
		name     string
		plist    string        // "": no Info.plist at all
		status   string        // "": no status file; else the authorization it writes
		ago      time.Duration // how long before now the status file was written
		wantJSON string        // a substring the spool file's JSON must hold, when set
		reap     bool          // seed expired, fresh and other spool-dir files
		writeBad bool          // the spool path is a regular file
		openErr  error
		note     Note
		wantKind string // the spool JSON's target kind, when the note is written
		want     string // shown, unavailable, denied or error
	}{
		{name: "capable and authorized shows a task note", plist: capablePlist, status: "authorized",
			note: note, wantKind: "t", want: "shown"},
		{name: "capable with no status shows a project note", plist: capablePlist,
			note:     Note{Title: "t", Body: "b", Target: Target{Kind: TargetProject, Project: "proj"}},
			wantKind: "p", want: "shown",
			wantJSON: `"target":{"kind":"p","project":"proj","id":""}`},
		{name: "status denied shows nothing and opens nothing", plist: capablePlist, status: "denied",
			note: note, want: "denied"},
		{name: "a denial just under ten minutes old still skips", plist: capablePlist, status: "denied",
			ago: 9 * time.Minute, note: note, want: "denied"},
		{name: "an old denial hands the note to the app", plist: capablePlist, status: "denied",
			ago: 11 * time.Minute, note: note, wantKind: "t", want: "shown"},
		{name: "no app plist is unavailable", note: note, want: "unavailable"},
		{name: "OborNotify without the obor scheme is unavailable", plist: noSchemePlist, status: "authorized",
			note: note, want: "unavailable"},
		{name: "reaps expired own files and keeps the rest", plist: capablePlist, status: "authorized", reap: true,
			note:     Note{Title: "t2", Body: "b2", Target: Target{Kind: TargetAgent, Project: "proj", ID: "w1"}},
			wantKind: "a", want: "shown"},
		{name: "a spool write failure is an error and opens nothing", plist: capablePlist, status: "authorized",
			writeBad: true, note: note, want: "error"},
		{name: "an open failure is an error with the spool file written", plist: capablePlist, status: "authorized",
			openErr:  errors.New("boom"),
			note:     Note{Title: "t", Body: "b"},
			wantKind: "", want: "error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			home := t.TempDir()
			app := filepath.Join(home, "Applications", "obor.app")
			if c.plist != "" {
				contents := filepath.Join(app, "Contents")
				if err := os.MkdirAll(contents, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(c.plist), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Join(home, ".obor", "notify")
			expired := strings.Repeat("a", 32) + ".json"
			fresh := strings.Repeat("b", 32) + ".json"
			if (c.status != "" || c.reap) && !c.writeBad {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if c.status != "" && !c.writeBad {
				status := fmt.Sprintf(`{"v":1,"authorization":%q,"updated":%d}`, c.status, time.Now().Add(-c.ago).Unix())
				if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(status), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now()
			if c.reap {
				past := fmt.Sprintf(`{"v":1,"expires":%d}`, now.Add(-time.Minute).Unix())
				ahead := fmt.Sprintf(`{"v":1,"expires":%d}`, now.Add(time.Hour).Unix())
				for name, body := range map[string]string{
					expired: past, fresh: ahead, "keep.txt": "keep",
				} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			if c.writeBad {
				if err := os.MkdirAll(filepath.Join(home, ".obor"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			type call struct {
				app, link string
				fileThere bool
			}
			var calls []call
			runner := func(_ context.Context, appPath, link string) error {
				found := false
				if strings.HasPrefix(link, "obor://notify?v=1&id=") {
					nonce := strings.TrimPrefix(link, "obor://notify?v=1&id=")
					if _, err := os.Stat(filepath.Join(dir, nonce+".json")); err == nil {
						found = true
					}
				}
				calls = append(calls, call{appPath, link, found})
				return c.openErr
			}
			before := time.Now().Unix()
			err := (AppNotifier{Home: home, App: app, Open: runner}).Show(ctx, c.note)
			after := time.Now().Unix()

			spoolFiles := func() []string {
				entries, rerr := os.ReadDir(dir)
				if rerr != nil {
					return nil
				}
				var names []string
				for _, e := range entries {
					if spoolName(e.Name()) {
						names = append(names, e.Name())
					}
				}
				return names
			}
			switch c.want {
			case "unavailable":
				var un *UnavailableError
				if !errors.As(err, &un) {
					t.Fatalf("Show = %v, want an UnavailableError (not available)", err)
				}
			case "denied":
				var dn *DeniedError
				if !errors.As(err, &dn) {
					t.Fatalf("Show = %v, want a DeniedError", err)
				}
				if dn.Reason != "notifications are off for obor in System Settings" || err.Error() != dn.Reason {
					t.Errorf("denied reason = %q, want the System Settings line", dn.Reason)
				}
			case "error":
				if err == nil {
					t.Fatalf("Show = nil, want an error")
				}
				var un *UnavailableError
				var dn *DeniedError
				if errors.As(err, &un) || errors.As(err, &dn) {
					t.Fatalf("Show = %v, want a plain error (a write or open failure)", err)
				}
				if c.openErr != nil && !strings.Contains(err.Error(), c.openErr.Error()) {
					t.Errorf("Show = %v, want the open runner's error in it", err)
				}
			case "shown":
				if err != nil {
					t.Fatalf("Show = %v, want shown", err)
				}
			}
			if c.want == "unavailable" || c.want == "denied" || (c.want == "error" && c.openErr == nil) {
				if len(calls) != 0 {
					t.Fatalf("open calls = %v, want none", calls)
				}
			}
			if c.want != "shown" && c.openErr == nil && !c.reap {
				if names := spoolFiles(); len(names) != 0 {
					t.Errorf("spool files = %v, want none written", names)
				}
				return
			}

			// Shown (or written before a failed open): exactly one call, at the app, with the exact link, the
			// spool file already in place, 0600 in a 0700 directory, the note as JSON expiring in a minute.
			if len(calls) != 1 {
				t.Fatalf("open calls = %v, want one", calls)
			}
			opened := calls[0]
			if opened.app != app {
				t.Errorf("open app = %q, want %q", opened.app, app)
			}
			const prefix = "obor://notify?v=1&id="
			if !strings.HasPrefix(opened.link, prefix) {
				t.Fatalf("open link = %q, want %q followed by the nonce", opened.link, prefix)
			}
			nonce := strings.TrimPrefix(opened.link, prefix)
			if !spoolName(nonce + ".json") {
				t.Fatalf("link nonce %q is not 32 lowercase hex characters", nonce)
			}
			if !opened.fileThere {
				t.Error("the spool file was not in place when open ran")
			}
			fi, serr := os.Stat(dir)
			if serr != nil {
				t.Fatalf("spool directory: %v", serr)
			}
			if fi.Mode().Perm() != 0o700 {
				t.Errorf("spool directory mode = %v, want 0700", fi.Mode().Perm())
			}
			file := filepath.Join(dir, nonce+".json")
			ffi, serr := os.Stat(file)
			if serr != nil {
				t.Fatalf("spool file: %v", serr)
			}
			if ffi.Mode().Perm() != 0o600 {
				t.Errorf("spool file mode = %v, want 0600", ffi.Mode().Perm())
			}
			data, rerr := os.ReadFile(file)
			if rerr != nil {
				t.Fatal(rerr)
			}
			if c.wantJSON != "" && !strings.Contains(string(data), c.wantJSON) {
				t.Errorf("spool JSON = %s, want it to hold %s", data, c.wantJSON)
			}
			var got struct {
				V      int    `json:"v"`
				Key    string `json:"key"`
				Group  string `json:"group"`
				Title  string `json:"title"`
				Body   string `json:"body"`
				Target struct {
					Kind    string `json:"kind"`
					Project string `json:"project"`
					ID      string `json:"id"`
				} `json:"target"`
				Expires int64 `json:"expires"`
			}
			if jerr := json.Unmarshal(data, &got); jerr != nil {
				t.Fatalf("spool JSON %q: %v", data, jerr)
			}
			if got.V != 1 || got.Key != c.note.Key || got.Group != c.note.Group ||
				got.Title != c.note.Title || got.Body != c.note.Body ||
				got.Target.Kind != c.wantKind || got.Target.Project != c.note.Target.Project ||
				got.Target.ID != c.note.Target.ID {
				t.Errorf("spool JSON = %+v, want v1 with the note's key, group, title, body and target kind %q", got, c.wantKind)
			}
			if got.Expires < before+60 || got.Expires > after+60 {
				t.Errorf("spool expires = %d, want now+60 (between %d and %d)", got.Expires, before+60, after+60)
			}
			if c.reap {
				if _, serr := os.Stat(filepath.Join(dir, expired)); !os.IsNotExist(serr) {
					t.Errorf("expired spool file: stat err = %v, want it reaped", serr)
				}
				for _, kept := range []string{fresh, "status.json", "keep.txt"} {
					if _, serr := os.Stat(filepath.Join(dir, kept)); serr != nil {
						t.Errorf("kept file %s: %v, want it left", kept, serr)
					}
				}
			}
		})
	}
}

// TestAppWithdraw is the one table of the app backend's withdraw on a temp HOME and a fake open runner: an app
// declaring OborWithdraw 1 and the obor URL scheme gets a withdraw spool file naming only the key and the
// withdraw URL; an app without the capability, and an empty key, do nothing and open nothing.
func TestAppWithdraw(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name     string
		plist    string // "": no Info.plist at all
		key      string
		wantOpen bool
	}{
		{name: "capable app writes a spool naming only the key and opens the withdraw URL", plist: withdrawPlist,
			key: "proj/needs/T-1/7", wantOpen: true},
		{name: "an app without OborWithdraw does nothing", plist: capablePlist, key: "proj/needs/T-1/7"},
		{name: "OborWithdraw without the obor scheme does nothing", plist: noSchemeWithdrawPlist, key: "proj/needs/T-1/7"},
		{name: "no app does nothing", key: "proj/needs/T-1/7"},
		{name: "an empty key does nothing", plist: withdrawPlist},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			app := filepath.Join(home, "Applications", "obor.app")
			if c.plist != "" {
				contents := filepath.Join(app, "Contents")
				if err := os.MkdirAll(contents, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(c.plist), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			type call struct {
				app, link string
				fileThere bool
			}
			var calls []call
			runner := func(_ context.Context, appPath, link string) error {
				nonce := strings.TrimPrefix(link, "obor://withdraw?v=1&id=")
				_, serr := os.Stat(filepath.Join(home, ".obor", "notify", nonce+".json"))
				calls = append(calls, call{appPath, link, serr == nil})
				return nil
			}
			before := time.Now().Unix()
			err := (AppNotifier{Home: home, App: app, Open: runner}).Withdraw(ctx, c.key)
			after := time.Now().Unix()
			if err != nil {
				t.Fatalf("Withdraw(%q) = %v, want nil", c.key, err)
			}
			if !c.wantOpen {
				if len(calls) != 0 {
					t.Fatalf("open calls = %v, want none", calls)
				}
				entries, rerr := os.ReadDir(filepath.Join(home, ".obor", "notify"))
				if rerr == nil {
					for _, e := range entries {
						if spoolName(e.Name()) {
							t.Errorf("spool files include %s, want none written", e.Name())
						}
					}
				}
				return
			}
			if len(calls) != 1 {
				t.Fatalf("open calls = %v, want one", calls)
			}
			opened := calls[0]
			if opened.app != app {
				t.Errorf("open app = %q, want %q", opened.app, app)
			}
			const prefix = "obor://withdraw?v=1&id="
			if !strings.HasPrefix(opened.link, prefix) {
				t.Fatalf("open link = %q, want %q followed by the nonce", opened.link, prefix)
			}
			nonce := strings.TrimPrefix(opened.link, prefix)
			if !spoolName(nonce + ".json") {
				t.Fatalf("link nonce %q is not 32 lowercase hex characters", nonce)
			}
			if !opened.fileThere {
				t.Error("the spool file was not in place when open ran")
			}
			dir := filepath.Join(home, ".obor", "notify")
			fi, serr := os.Stat(dir)
			if serr != nil {
				t.Fatalf("spool directory: %v", serr)
			}
			if fi.Mode().Perm() != 0o700 {
				t.Errorf("spool directory mode = %v, want 0700", fi.Mode().Perm())
			}
			file := filepath.Join(dir, nonce+".json")
			ffi, serr := os.Stat(file)
			if serr != nil {
				t.Fatalf("spool file: %v", serr)
			}
			if ffi.Mode().Perm() != 0o600 {
				t.Errorf("spool file mode = %v, want 0600", ffi.Mode().Perm())
			}
			data, rerr := os.ReadFile(file)
			if rerr != nil {
				t.Fatal(rerr)
			}
			var got map[string]any
			if jerr := json.Unmarshal(data, &got); jerr != nil {
				t.Fatalf("spool JSON %q: %v", data, jerr)
			}
			if len(got) != 3 {
				t.Errorf("spool JSON = %s, want only v, key and expires", data)
			}
			if got["v"] != float64(1) || got["key"] != c.key {
				t.Errorf("spool JSON = %s, want v 1 and key %q", data, c.key)
			}
			expires, ok := got["expires"].(float64)
			if !ok || expires < float64(before+60) || expires > float64(after+60) {
				t.Errorf("spool expires = %v, want now+60 (between %d and %d)", got["expires"], before+60, after+60)
			}
		})
	}
}

// The app's passive state behind the Settings page's head card: the plist capability and the status file's last
// reported authorization with its time (the same decoder Show's denial check reads), neither when there is no
// capable app or no status file. With no home there is no spool to read and nothing to show through.
func TestAppState(t *testing.T) {
	home := t.TempDir()
	app := filepath.Join(home, "Applications", "obor.app")
	contents := filepath.Join(app, "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(capablePlist), 0o644); err != nil {
		t.Fatal(err)
	}
	n := AppNotifier{Home: home, App: app}
	if st := n.state(); st.Capable == nil || !*st.Capable || st.Authorization != "" || st.Updated != 0 {
		t.Errorf("state with no status file = %+v, want capable and no authorization", st)
	}
	updated := time.Now().Add(-2 * time.Minute).Unix()
	dir := filepath.Join(home, ".obor", "notify")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	status := fmt.Sprintf(`{"v":1,"authorization":"denied","updated":%d}`, updated)
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(status), 0o600); err != nil {
		t.Fatal(err)
	}
	if st := n.state(); st.Authorization != "denied" || st.Updated != updated {
		t.Errorf("state = %+v, want denied as of %d", st, updated)
	}
	if st := (AppNotifier{Home: home}).state(); st.Capable == nil || *st.Capable {
		t.Errorf("state with no app = %+v, want not capable", st)
	}
	if st := (AppNotifier{Home: home, App: filepath.Join(home, "nope.app")}).state(); st.Capable == nil || *st.Capable {
		t.Errorf("state with no plist = %+v, want not capable", st)
	}
	homeless := AppNotifier{App: app}
	if st := homeless.state(); st.Authorization != "" {
		t.Errorf("state with no home = %+v, want no authorization", st)
	}
	var un *UnavailableError
	if err := homeless.Show(context.Background(), Note{Title: "t", Body: "b"}); !errors.As(err, &un) {
		t.Errorf("Show with no home = %v, want unavailable", err)
	}
}
