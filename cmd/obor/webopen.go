package main

// obor web open: the page in the browser. Where a service manager keeps obor web (launchd on macOS) it starts it
// first when it does not run; with none known it opens only a page that already answers, and says to run obor web
// otherwise. --target opens one page of obor web's own (a task's, an agent's or a project's), built by obor web's
// route builders from validated fields: no caller-supplied URL, port, file or command reaches the browser. The
// obor app (macos/main.m) runs it on a click, so it needs no project and its failure can show as an alert. On macOS a
// target's click first focuses its pane in the project's terminal when notifications.click says so (clickfocus.go),
// and opens the page only when that pane cannot be focused.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"obor/internal/help"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/service"
	"obor/internal/web"
)

// webOpenWait is how long obor web open waits for obor web's first answer, asking every webOpenEvery; one request
// gets webOpenAsk.
const (
	webOpenWait  = 10 * time.Second
	webOpenEvery = 250 * time.Millisecond
	webOpenAsk   = 2 * time.Second
)

// errOtherProgram is an answer at obor web's address that is not obor web's.
var errOtherProgram = errors.New("another program answers")

// errWebOpenUsage is a malformed `obor web open` argument shape (an unknown or repeated flag, a missing or extra
// token): webOpenCmd answers it with the usage line. A target's values are webTarget.route's to refuse.
var errWebOpenUsage = errors.New("usage")

// webTarget is --target's fields: a task (t), an agent (a) or a project (p) page. set says --target was given; a
// project's id is empty.
type webTarget struct {
	set     bool
	kind    string
	project string
	id      string
}

// route is the target's hash route ("" with no target: the start page), built by obor web's own route builders.
// An unknown kind, a missing project or id (a task's or an agent's), an id on a project, or a value with a path
// separator or a control character is refused: spaces, % and unicode pass and the builders escape them, so what
// opens is exactly one of the page's own routes.
func (t webTarget) route() (string, error) {
	if !t.set {
		return "", nil
	}
	switch t.kind {
	case "t", "a", "p":
	default:
		return "", fmt.Errorf("unknown kind %q", t.kind)
	}
	if t.project == "" {
		return "", errors.New("missing project")
	}
	if err := checkTargetValue("project", t.project); err != nil {
		return "", err
	}
	if t.kind == "p" {
		if t.id != "" {
			return "", fmt.Errorf("a project target takes no id, got %q", t.id)
		}
		return web.ProjectURL(t.project), nil
	}
	if t.id == "" {
		return "", errors.New("missing id")
	}
	if err := checkTargetValue("id", t.id); err != nil {
		return "", err
	}
	if t.kind == "t" {
		return web.TaskURL(t.project, t.id), nil
	}
	return web.AgentURL(t.project, t.id), nil
}

// checkTargetValue refuses one target field with a path separator or a control character (%q keeps the refusal on
// one line whatever the value holds).
func checkTargetValue(name, v string) error {
	control := false
	for _, r := range v {
		if unicode.IsControl(r) {
			control = true
			break
		}
	}
	if control || strings.ContainsAny(v, "/\\") {
		return fmt.Errorf("%s %q has a path separator or a control character", name, v)
	}
	return nil
}

// webOpener is obor web open's work and what it touches outside this process.
type webOpener struct {
	w      service.Web
	target webTarget
	probe  func(ctx context.Context) error              // nil: obor web answers; errOtherProgram: something else does; any other: no answer yet
	open   func(ctx context.Context, url string) error  // the browser
	alert  func(ctx context.Context, line string) error // nil: no alert (no --alert)
	// focus is a click's terminal step before the page (clickFocus.focus): done, no page opens; an error, the page
	// opens after one line on log that says why. nil: no such step.
	focus func(ctx context.Context, t webTarget) (done bool, why error)
	log   io.Writer // the focus step's line
}

// parseWebOpenArgs is `obor web open`'s arguments: [--alert] and [--target <t|a|p> <project> <id>] in either
// order, a project's id token empty or absent. A shape error (an unknown or repeated flag, a missing kind or
// project token, an extra token) is errWebOpenUsage; the target's values are webTarget.route's to refuse.
func parseWebOpenArgs(args []string) (alert bool, target webTarget, err error) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--alert":
			if alert {
				return false, webTarget{}, errWebOpenUsage
			}
			alert = true
		case "--target":
			if target.set || i+2 >= len(args) {
				return false, webTarget{}, errWebOpenUsage
			}
			target = webTarget{set: true, kind: args[i+1], project: args[i+2]}
			i += 2
			if i+1 < len(args) && args[i+1] != "--alert" && args[i+1] != "--target" {
				target.id = args[i+1]
				i++
			}
		default:
			return false, webTarget{}, errWebOpenUsage
		}
	}
	return alert, target, nil
}

// openNotificationTarget is a desktop notification click's opener: `obor web open --alert --target …` done in
// this process for a note's target (a target of no page opens the start page). It is the web opener's own work
// (its service check, its probe, its browser, the click's terminal step), and a failure is one line in serve's log
// with the error.
func openNotificationTarget(ctx context.Context, t osnotify.Target) error {
	kind, ok := t.Kind.Route()
	if !ok {
		return fmt.Errorf("notification target kind %q", t.Kind)
	}
	target := webTarget{set: kind != "", kind: kind, project: t.Project, id: t.ID}
	if kind == "" {
		target = webTarget{}
	}
	w := webOf(nil, project.OSEnv)
	o := webOpener{w: w, target: target, open: openURLFor(w.GOOS),
		probe: func(ctx context.Context) error { return askWeb(ctx, "http://"+web.DefaultListen) },
		focus: clickFocusOf(project.OSEnv, w.GOOS).focus, log: flushWriter{}}
	if err := o.openPage(ctx); err != nil {
		fmt.Fprintf(flushWriter{}, "obor serve: notification click: %s\n", oneLine(err.Error()))
		return err
	}
	return nil
}

// webOpenCmd is `obor web open [--alert] [--target <t|a|p> <project> <id>]`.
func webOpenCmd(args []string) int {
	alert, target, err := parseWebOpenArgs(args)
	if errors.Is(err, errWebOpenUsage) {
		errf("%s", help.Usage("web open"))
		return 2
	}
	if _, err := target.route(); err != nil {
		errf("obor web open: --target: %v", err)
		return 2
	}
	w := webOf(nil, project.OSEnv)
	o := webOpener{w: w, target: target, open: openURLFor(w.GOOS),
		probe: func(ctx context.Context) error { return askWeb(ctx, "http://"+web.DefaultListen) },
		focus: clickFocusOf(project.OSEnv, w.GOOS).focus, log: os.Stderr}
	if alert {
		o.alert = func(ctx context.Context, line string) error { return osnotify.Alert(ctx, "obor", line) }
	}
	return o.run(context.Background(), os.Stderr)
}

// run opens the page, or says in one line on stderr (and in the alert) why it did not: its exit code.
func (o webOpener) run(ctx context.Context, stderr io.Writer) int {
	err := o.openPage(ctx)
	if err == nil {
		return 0
	}
	line := fmt.Sprintf("FAIL obor web open: %s", oneLine(err.Error()))
	if o.w.Supported() {
		line += " (log ~/.obor/web.log)"
	}
	fmt.Fprintln(stderr, line)
	if o.alert != nil {
		if err := o.alert(ctx, line); err != nil {
			fmt.Fprintf(stderr, "obor web open: no alert: %v\n", err)
		}
	}
	return 1
}

// openPage opens the target's page (the start page with no target). Where a service manager keeps obor web it
// starts obor web when its manager does not have it and waits for its answer; with none it opens only when obor web
// answers the bounded /api/v1/meta check, and says to run obor web otherwise. Nothing opens on a refused target,
// at an address another program answers, or where no opener exists for this GOOS. A valid target first gets the
// click's terminal step (focus): a focused pane opens no page, a pane that cannot be focused is one line on log.
func (o webOpener) openPage(ctx context.Context) error {
	route, err := o.target.route()
	if err != nil {
		return fmt.Errorf("invalid --target: %w", err)
	}
	if o.focus != nil {
		done, why := o.focus(ctx, o.target)
		if done {
			return nil
		}
		if why != nil {
			fmt.Fprintf(o.log, "obor web open: the terminal: %s: obor web opens\n", oneLine(why.Error()))
		}
	}
	if _, ok := browserCommand(o.w.GOOS); !ok {
		return fmt.Errorf("opening a page is not supported on %s", o.w.GOOS)
	}
	if o.w.Supported() {
		installCtx, cancel := context.WithTimeout(ctx, service.Deadline)
		defer cancel()
		if _, err := installUnloadedWeb(installCtx, o.w); err != nil {
			return fmt.Errorf("%s not installed: %w", o.w.Label(), err)
		}
		if err := o.wait(ctx); err != nil {
			return err
		}
	} else if err := o.probe(ctx); err != nil {
		if errors.Is(err, errOtherProgram) {
			return fmt.Errorf("%w at %s, obor web's address", err, web.DefaultListen)
		}
		return fmt.Errorf("obor web does not answer at %s: run obor web: %w", web.DefaultListen, err)
	}
	return o.open(ctx, "http://"+web.DefaultListen+"/"+route)
}

// wait returns once obor web answers; an answer of another program, or none in webOpenWait, is the error.
func (o webOpener) wait(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, webOpenWait)
	defer cancel()
	for {
		err := o.probe(ctx)
		if err == nil {
			return nil
		}
		if errors.Is(err, errOtherProgram) {
			return fmt.Errorf("%w at %s, obor web's address", err, web.DefaultListen)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("obor web does not answer at %s after %s: %w", web.DefaultListen, webOpenWait, err)
		case <-time.After(webOpenEvery):
		}
	}
}

// askWeb asks base for /api/v1/meta, which only obor web answers with its API version and its obor version: nil when
// it does, errOtherProgram for any other HTTP answer (a redirect is one, never followed), else why there is none.
func askWeb(ctx context.Context, base string) error {
	ctx, cancel := context.WithTimeout(ctx, webOpenAsk)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/meta", nil)
	if err != nil {
		return err
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return err
	}
	var m web.Meta
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &m) != nil || m.API < 1 || m.Obor == "" {
		return errOtherProgram
	}
	return nil
}

// browserCommand is the program that opens a page by GOOS: open on macOS, xdg-open on Linux. Elsewhere there is
// no opener (openPage says so).
func browserCommand(goos string) (string, bool) {
	switch goos {
	case "darwin":
		return "/usr/bin/open", true
	case "linux":
		return "xdg-open", true
	}
	return "", false
}

// openURLFor is goos's browser opener: its program with the url as its one argument.
func openURLFor(goos string) func(ctx context.Context, url string) error {
	program, _ := browserCommand(goos)
	return func(ctx context.Context, url string) error {
		if b, err := exec.CommandContext(ctx, program, url).CombinedOutput(); err != nil {
			return fmt.Errorf("open %s: %v: %s", url, err, b)
		}
		return nil
	}
}
