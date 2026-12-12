package main

// obor web open: the page in the browser, obor web started first when launchd does not have it. The obor app
// (macos/main.c) runs it on a click, so it needs no project and its failure can show as an alert.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"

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

// webOpener is obor web open's work and what it touches outside this process.
type webOpener struct {
	w     service.Web
	probe func(ctx context.Context) error              // nil: obor web answers; errOtherProgram: something else does; any other: no answer yet
	open  func(ctx context.Context, url string) error  // the browser
	alert func(ctx context.Context, line string) error // nil: no alert (no --alert)
}

// webOpenCmd is `obor web open [--alert]`.
func webOpenCmd(args []string) int {
	alert := len(args) == 1 && args[0] == "--alert"
	if len(args) > 0 && !alert {
		errf("%s", help.Usage("web open"))
		return 2
	}
	o := webOpener{w: webOf(nil, project.OSEnv), open: openURL,
		probe: func(ctx context.Context) error { return askWeb(ctx, "http://"+web.DefaultListen) }}
	if alert {
		o.alert = func(ctx context.Context, line string) error { return osnotify.Alert(ctx, "obor", line) }
	}
	return o.run(context.Background(), os.Stderr)
}

// run opens the page, or says in one line on stderr (and in the alert) why it did not: its exit code.
func (o webOpener) run(ctx context.Context, stderr io.Writer) int {
	if !o.w.Supported() {
		fmt.Fprintln(stderr, "obor web open: launchd is not there (macOS only): run obor web by hand")
		return 1
	}
	err := o.openPage(ctx)
	if err == nil {
		return 0
	}
	line := fmt.Sprintf("FAIL obor web open: %s (log ~/.obor/web.log)", oneLine(err.Error()))
	fmt.Fprintln(stderr, line)
	if o.alert != nil {
		if err := o.alert(ctx, line); err != nil {
			fmt.Fprintf(stderr, "obor web open: no alert: %v\n", err)
		}
	}
	return 1
}

// openPage starts obor web when launchd does not have it, waits for its answer and opens its page.
func (o webOpener) openPage(ctx context.Context) error {
	installCtx, cancel := context.WithTimeout(ctx, service.Deadline)
	defer cancel()
	if _, err := installUnloadedWeb(installCtx, o.w); err != nil {
		return fmt.Errorf("%s not installed: %w", o.w.Label(), err)
	}
	if err := o.wait(ctx); err != nil {
		return err
	}
	return o.open(ctx, "http://"+web.DefaultListen+"/")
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

// openURL opens url in the default browser.
func openURL(ctx context.Context, url string) error {
	if b, err := exec.CommandContext(ctx, "/usr/bin/open", url).CombinedOutput(); err != nil {
		return fmt.Errorf("open %s: %v: %s", url, err, b)
	}
	return nil
}
