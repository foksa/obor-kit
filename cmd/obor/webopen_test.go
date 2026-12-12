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
			if err := os.MkdirAll(filepath.Dir(w.PlistPath()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(w.PlistPath(), []byte(oldPlist), 0o644); err != nil {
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
			want := oldPlist
			if !c.loaded {
				want = string(w.Plist())
			}
			if got := mustRead(t, w.PlistPath()); got != want {
				t.Errorf("the plist is\n%s\nwant\n%s", got, want)
			}
		})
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
