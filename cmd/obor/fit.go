package main

// obor fit: the panes a terminal view's Fit holds (obor web's Terminal view, internal/web/fit.go), listed or released
// from a shell. The CLI asks every obor web the project's state records (web.Webs) over its listen address: GET
// web.FitsPath for the list, POST web.FitsReleasePath to release (a write route: the CLI sends the Origin and the
// JSON body every write takes).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"syscall"
	"time"

	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/web"
)

// fitWait bounds one obor web's answer: a release gives each pane back within the Fit's own bound (15 s).
const fitWait = 60 * time.Second

// fitClient asks obor web directly, never through a proxy the environment names (its Tailscale address is no
// loopback name a proxy setting skips).
var fitClient = &http.Client{Transport: &http.Transport{}}

// fitNone is what obor fit and obor fit off say when no pane is fitted.
const fitNone = "no pane is fitted"

// fitCmd is `obor fit [off [<agent>]]`: no argument lists the project's fitted panes, one line each; off releases
// them (the agent's pane alone when it names one), one line per pane released. Neither: fitNone. An obor web that
// does not answer, or a release that did not give a pane its size back, is a FAIL line (exit 1).
func fitCmd(args []string) int {
	off := len(args) > 0 && args[0] == "off"
	if len(args) > 0 && !off || len(args) > 2 || len(args) == 2 && args[1] == "" {
		fmt.Fprintln(out, "FAIL "+help.Usage("fit"))
		return 1
	}
	agent := ""
	if len(args) == 2 {
		agent = args[1]
	}
	cwd, _ := os.Getwd()
	repo, err := project.Find(cwd)
	if err != nil {
		errf("obor: not in a git repository (no .obor/config.json)")
		return 3
	}
	name, ok := project.NameAt(repo.Root)
	if !ok {
		errf("obor: no .obor/config.json in %s", repo.Root)
		return 3
	}
	ctx, cancel := context.WithTimeout(context.Background(), fitWait)
	defer cancel()
	return fitRun(ctx, out, repo.Root, name, off, agent)
}

// fitRun is obor fit for the project name at root, its lines to w: every obor web recorded there asked in turn. A
// record whose address refuses the connection is stale (an obor web that crashed, its pid reused) and skipped.
func fitRun(ctx context.Context, w io.Writer, root, name string, off bool, agent string) int {
	rc, n := 0, 0
	for _, wb := range web.Webs(root) {
		fits, err := fitsAt(ctx, wb.Addr, name, off, agent)
		if errors.Is(err, syscall.ECONNREFUSED) {
			continue
		}
		if err != nil {
			fmt.Fprintf(w, "FAIL obor web at %s: %v\n", wb.Addr, err)
			rc = 1
			continue
		}
		for _, f := range fits {
			n++
			switch {
			case !off:
				fmt.Fprintf(w, "%s (pane %s): fitted at %dx%d, its own size %dx%d\n", f.Agent, f.Pane, f.Cols, f.Rows,
					f.OwnCols, f.OwnRows)
			case f.Error != "":
				fmt.Fprintf(w, "FAIL %s (pane %s): Fit released, but %s\n", f.Agent, f.Pane, f.Error)
				rc = 1
			default:
				fmt.Fprintf(w, "released %s (pane %s): back to %dx%d\n", f.Agent, f.Pane, f.OwnCols, f.OwnRows)
			}
		}
	}
	if n == 0 && rc == 0 {
		fmt.Fprintln(w, fitNone)
	}
	return rc
}

// fitsAt asks the obor web at addr for the project's fitted panes (off: releases them, agent's alone when it is not
// ""): the panes listed or released.
func fitsAt(ctx context.Context, addr, name string, off bool, agent string) ([]web.Fitted, error) {
	base := "http://" + addr
	var req *http.Request
	var err error
	if off {
		body, _ := json.Marshal(map[string]string{"project": name, "agent": agent})
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, base+web.FitsReleasePath, bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Origin", base)
			req.Header.Set("Content-Type", "application/json")
		}
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, base+web.FitsPath+"?project="+url.QueryEscape(name), nil)
	}
	if err != nil {
		return nil, err
	}
	resp, err := fitClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var reply struct {
		web.FitsReply
		Error string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&reply); err != nil {
		return nil, fmt.Errorf("%s: %v", resp.Status, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", resp.Status, reply.Error)
	}
	if off {
		return reply.Released, nil
	}
	return reply.Fits, nil
}
