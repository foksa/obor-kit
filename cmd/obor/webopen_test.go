package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"obor/internal/service"
	"obor/internal/web"
)

// obor web open's rule: launchd has obor.web → nothing written or loaded; else one install. Then the page opens after
// obor web's first answer. A failure opens nothing and is one FAIL line, the alert's text too. The clock is the
// bubble's. Not parallel: the launchctl fake is the process's.
func TestWebOpen(t *testing.T) {
	const oldPlist = "a plist of another environment\n"
	refused := errors.New("connection refused")
	for _, c := range []struct {
		name       string
		loaded     bool
		installErr error
		answers    []error // the probe's, the last one repeated
		bootstraps int
		took       time.Duration // the fake clock's, at the end
		fail       string        // in the FAIL line; "": the page opens
	}{
		{name: "loaded", loaded: true, answers: []error{nil}},
		{name: "not loaded", answers: []error{refused, refused, nil}, bootstraps: 1, took: 2 * webOpenEvery},
		{name: "no answer", loaded: true, answers: []error{refused}, took: 10 * time.Second,
			fail: "obor web does not answer at " + web.DefaultListen + " after 10s: connection refused"},
		{name: "another program", loaded: true, answers: []error{refused, errOtherProgram}, took: webOpenEvery,
			fail: "another program answers at " + web.DefaultListen},
		{name: "the install fails", installErr: errors.New("exit status 5"), answers: []error{nil}, bootstraps: 2, // Install tries twice
			fail: "obor.web not installed: launchctl bootstrap"},
	} {
		t.Run(c.name, func(t *testing.T) {
			calls, loaded := webLaunchd(t)
			if c.loaded {
				loaded["obor.web"] = true
			}
			if c.installErr != nil {
				fake := service.ExecLaunchctl // webLaunchd's cleanup puts the real one back
				service.ExecLaunchctl = func(ctx context.Context, args ...string) ([]byte, error) {
					out, err := fake(ctx, args...)
					if args[0] == "bootstrap" {
						delete(loaded, "obor.web")
						return nil, c.installErr
					}
					return out, err
				}
			}
			w := service.Web{Kit: "/kit", Home: t.TempDir(), UID: 501, GOOS: "darwin", Path: "/usr/bin"}
			if err := os.MkdirAll(filepath.Dir(w.File()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(w.File(), []byte(oldPlist), 0o644); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				asked := 0
				var opened, alerts []string
				o := webOpener{w: w,
					probe: func(context.Context) error {
						asked++
						return c.answers[min(asked, len(c.answers))-1]
					},
					open:  func(_ context.Context, url string) error { opened = append(opened, url); return nil },
					alert: func(_ context.Context, line string) error { alerts = append(alerts, line); return nil },
				}
				var stderr bytes.Buffer
				start := time.Now()
				rc := o.run(context.Background(), &stderr)
				if c.installErr == nil && time.Since(start) != c.took {
					t.Errorf("it took %s, want %s", time.Since(start), c.took)
				}
				if c.fail == "" {
					if rc != 0 || stderr.Len() != 0 || len(alerts) != 0 {
						t.Errorf("exit %d, stderr %q, alerts %q; want 0 and nothing said", rc, &stderr, alerts)
					}
					if want := []string{"http://" + web.DefaultListen + "/"}; !slices.Equal(opened, want) || asked != len(c.answers) {
						t.Errorf("opened %q after %d probes, want %q after %d", opened, asked, want, len(c.answers))
					}
					return
				}
				line := strings.TrimSuffix(stderr.String(), "\n")
				if rc != 1 || !strings.HasPrefix(line, "FAIL obor web open: ") || !strings.Contains(line, c.fail) ||
					!strings.Contains(line, "~/.obor/web.log") || strings.Contains(line, "\n") {
					t.Errorf("exit %d, stderr %q; want 1 and one FAIL line with %q and the log", rc, &stderr, c.fail)
				}
				if len(opened) != 0 {
					t.Errorf("a failure opened %q", opened)
				}
				if !slices.Equal(alerts, []string{line}) {
					t.Errorf("alerts = %q, want the FAIL line %q", alerts, line)
				}
			})
			if got := strings.Count(mustRead(t, calls), "bootstrap "); got != c.bootstraps {
				t.Errorf("%d bootstraps, want %d:\n%s", got, c.bootstraps, mustRead(t, calls))
			}
			got := mustRead(t, w.File())
			if c.loaded {
				if got != oldPlist {
					t.Errorf("a loaded agent's definition was rewritten:\n%s", got)
				}
			} else if got == oldPlist || !strings.Contains(got, "<string>web</string>") {
				t.Errorf("the definition after the install is\n%s\nwant the web job's", got)
			}
		})
	}
}

// obor web open --target, with the injected opener and no service manager (linux: one bounded probe, no install):
// one row per kind opens that page's route (spaces, % and unicode pass, escaped by the route builders); a refused
// value (an unknown kind, a missing or extra id, a path separator or a control character), a wrong listener, a
// probe timeout and an unsupported GOOS open nothing and say one FAIL line. A down page says to run obor web.
func TestWebOpenTarget(t *testing.T) {
	t.Parallel()
	base := "http://" + web.DefaultListen + "/"
	for _, c := range []struct {
		name       string
		goos       string // "" is linux
		target     webTarget
		probeErr   error
		wantURL    string // "": the FAIL line holds fail instead
		fail       string
		wantProbes int
	}{
		{name: "task with spaces, percent and unicode", target: webTarget{set: true, kind: "t", project: "my prój %", id: "T 1%"},
			wantURL: base + "#/t/my%20pr%C3%B3j%20%25/T%201%25", wantProbes: 1},
		{name: "agent", target: webTarget{set: true, kind: "a", project: "pj", id: "pj-l1"},
			wantURL: base + "#/a/pj/pj-l1", wantProbes: 1},
		{name: "project", target: webTarget{set: true, kind: "p", project: "pj"},
			wantURL: base + "#/p/pj", wantProbes: 1},
		{name: "unknown kind", target: webTarget{set: true, kind: "x", project: "pj", id: "T-1"},
			fail: `invalid --target: unknown kind "x"`},
		{name: "missing id", target: webTarget{set: true, kind: "t", project: "pj"},
			fail: "invalid --target: missing id"},
		{name: "project with an id", target: webTarget{set: true, kind: "p", project: "pj", id: "T-1"},
			fail: "invalid --target: a project target takes no id"},
		{name: "slash in project", target: webTarget{set: true, kind: "t", project: "a/b", id: "T-1"},
			fail: "has a path separator or a control character"},
		{name: "control in id", target: webTarget{set: true, kind: "t", project: "pj", id: "T\t1"},
			fail: "has a path separator or a control character"},
		{name: "linux down", target: webTarget{set: true, kind: "t", project: "pj", id: "T-1"},
			probeErr: errors.New("connection refused"), fail: "run obor web: connection refused", wantProbes: 1},
		{name: "wrong listener", target: webTarget{set: true, kind: "t", project: "pj", id: "T-1"},
			probeErr: errOtherProgram, fail: "another program answers at " + web.DefaultListen, wantProbes: 1},
		{name: "probe timeout", target: webTarget{set: true, kind: "t", project: "pj", id: "T-1"},
			probeErr: context.DeadlineExceeded, fail: "run obor web: context deadline exceeded", wantProbes: 1},
		{name: "unsupported goos", goos: "windows",
			fail: "opening a page is not supported on windows"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			goos := c.goos
			if goos == "" {
				goos = "linux"
			}
			probes := 0
			var opened, alerts []string
			o := webOpener{w: service.Web{GOOS: goos}, target: c.target,
				probe: func(context.Context) error { probes++; return c.probeErr },
				open:  func(_ context.Context, url string) error { opened = append(opened, url); return nil },
				alert: func(_ context.Context, line string) error { alerts = append(alerts, line); return nil },
			}
			var stderr bytes.Buffer
			rc := o.run(context.Background(), &stderr)
			if probes != c.wantProbes {
				t.Errorf("%d probes, want %d", probes, c.wantProbes)
			}
			if c.wantURL != "" {
				if rc != 0 || stderr.Len() != 0 || len(alerts) != 0 || !slices.Equal(opened, []string{c.wantURL}) {
					t.Errorf("exit %d, stderr %q, alerts %q, opened %q; want 0, silence and %q", rc, &stderr, alerts, opened, c.wantURL)
				}
				return
			}
			line := strings.TrimSuffix(stderr.String(), "\n")
			if rc != 1 || !strings.HasPrefix(line, "FAIL obor web open: ") || !strings.Contains(line, c.fail) ||
				strings.Contains(line, "~/.obor/web.log") || strings.Contains(line, "\n") {
				t.Errorf("exit %d, stderr %q; want 1 and one FAIL line with %q and no log", rc, &stderr, c.fail)
			}
			if len(opened) != 0 {
				t.Errorf("a failure opened %q", opened)
			}
			if !slices.Equal(alerts, []string{line}) {
				t.Errorf("alerts = %q, want the FAIL line %q", alerts, line)
			}
		})
	}
}

// browserCommand is the opener by GOOS: open on macOS, xdg-open on Linux, none elsewhere.
func TestBrowserCommand(t *testing.T) {
	t.Parallel()
	for goos, want := range map[string]string{"darwin": "/usr/bin/open", "linux": "xdg-open"} {
		if got, ok := browserCommand(goos); !ok || got != want {
			t.Errorf("browserCommand(%q) = %q, %v; want %q, true", goos, got, ok, want)
		}
	}
	if got, ok := browserCommand("windows"); ok || got != "" {
		t.Errorf("browserCommand(%q) = %q, %v; want no opener", "windows", got, ok)
	}
}

// askWeb tells obor web, by its /api/v1/meta, from another program that answers HTTP on the port, and from no answer.
func TestAskWeb(t *testing.T) {
	t.Parallel()
	obor := httptest.NewServer((&web.Server{}).Handler())
	defer obor.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"ok":true}`) }))
	defer other.Close()
	gone := httptest.NewServer(nil)
	gone.Close()
	if err := askWeb(t.Context(), obor.URL); err != nil {
		t.Errorf("obor web: %v, want nil", err)
	}
	if err := askWeb(t.Context(), other.URL); !errors.Is(err, errOtherProgram) {
		t.Errorf("another program: %v, want %v", err, errOtherProgram)
	}
	if err := askWeb(t.Context(), gone.URL); err == nil || errors.Is(err, errOtherProgram) {
		t.Errorf("a closed port: %v, want the refused connection", err)
	}
}
