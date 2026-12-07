package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"obor/internal/project"
	"obor/internal/web"
)

// fitWeb is an obor web's fits routes as a stub: fits is what it holds; each request is logged ("GET <query>" or
// "POST <body> <origin>"), and a release answers the held panes of its agent ("": all) and drops them.
type fitWeb struct {
	mu   sync.Mutex
	fits []web.Fitted
	log  []string
}

func (f *fitWeb) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var reply web.FitsReply
	switch {
	case r.Method == http.MethodGet && r.URL.Path == web.FitsPath:
		f.log = append(f.log, "GET "+r.URL.RawQuery)
		reply.Fits = f.fits
	case r.Method == http.MethodPost && r.URL.Path == web.FitsReleasePath:
		b, _ := io.ReadAll(r.Body)
		f.log = append(f.log, "POST "+string(b)+" "+r.Header.Get("Origin")+" "+r.Header.Get("Content-Type"))
		var body struct{ Agent string }
		_ = json.Unmarshal(b, &body)
		var kept []web.Fitted
		for _, x := range f.fits {
			if body.Agent == "" || x.Agent == body.Agent {
				reply.Released = append(reply.Released, x)
			} else {
				kept = append(kept, x)
			}
		}
		f.fits = kept
	default:
		http.Error(w, `{"error":"no such route"}`, http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(reply)
}

func (f *fitWeb) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.log...)
}

// fitRecord writes an obor web's record (pid, addr) into root's state as obor web writes it.
func fitRecord(t *testing.T, root, file string, pid int, addr string) {
	t.Helper()
	dir := filepath.Join(project.StateDir(root), "web")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(web.Web{PID: pid, Addr: addr})
	if err := os.WriteFile(filepath.Join(dir, file), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// fitCall is obor fit for project pj at root: exit code and output.
func fitCall(root string, off bool, agent string) (int, string) {
	var b bytes.Buffer
	rc := fitRun(context.Background(), &b, root, "pj", off, agent)
	return rc, b.String()
}

// obor fit lists the fitted panes of every live obor web the project records; obor fit off <agent> releases that
// agent's pane, obor fit off every fitted pane, each a line; with none fitted both say so. A record whose process is
// gone, or whose address refuses the connection, is skipped: no FAIL, nothing asked there.
func TestFitListAndOff(t *testing.T) {
	root := t.TempDir()
	stub := &fitWeb{fits: []web.Fitted{
		{Agent: "pj-l1", Pane: "w1:p1", Cols: 44, Rows: 30, OwnCols: 80, OwnRows: 24},
		{Agent: "pj-lead", Pane: "w1:p2", Cols: 50, Rows: 22, OwnCols: 120, OwnRows: 40},
	}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	addr := strings.TrimPrefix(srv.URL, "http://")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	fitRecord(t, root, "1.json", os.Getpid(), addr)
	fitRecord(t, root, "2.json", os.Getpid(), closed)     // a live pid, but no obor web there
	fitRecord(t, root, "3.json", 99999999, "127.0.0.1:1") // a crashed obor web

	if rc, got := fitCall(root, false, ""); rc != 0 || got != "pj-l1 (pane w1:p1): fitted at 44x30, its own size 80x24\n"+
		"pj-lead (pane w1:p2): fitted at 50x22, its own size 120x40\n" {
		t.Fatalf("obor fit: exit %d, %q; want both panes listed", rc, got)
	}
	if rc, got := fitCall(root, true, "pj-l1"); rc != 0 || got != "released pj-l1 (pane w1:p1): back to 80x24\n" {
		t.Fatalf("obor fit off pj-l1: exit %d, %q; want its pane released", rc, got)
	}
	if rc, got := fitCall(root, true, ""); rc != 0 || got != "released pj-lead (pane w1:p2): back to 120x40\n" {
		t.Fatalf("obor fit off: exit %d, %q; want every fitted pane left released", rc, got)
	}
	for _, off := range []bool{false, true} {
		if rc, got := fitCall(root, off, ""); rc != 0 || got != fitNone+"\n" {
			t.Errorf("obor fit (off %v) with none fitted: exit %d, %q; want %q", off, rc, got, fitNone)
		}
	}
	origin := "http://" + addr + " application/json"
	want := []string{"GET project=pj", `POST {"agent":"pj-l1","project":"pj"} ` + origin,
		`POST {"agent":"","project":"pj"} ` + origin, "GET project=pj", `POST {"agent":"","project":"pj"} ` + origin}
	if got := stub.calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the live obor web was asked %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(project.StateDir(root), "web", "3.json")); !os.IsNotExist(err) {
		t.Errorf("the crashed obor web's record: %v, want removed", err)
	}
}

// obor fit's argument check ends before the command reads its directory or asks an obor web.
func TestFitArguments(t *testing.T) {
	for _, args := range [][]string{{"on"}, {"off", "a", "b"}, {"off", ""}, {"pj-l1"}} {
		if rc, stdout := callCmd(t, fitCmd, args...); rc != 1 || !strings.HasPrefix(stdout, "FAIL usage: obor fit") {
			t.Errorf("fit %q: exit %d, %q; want 1, FAIL usage", args, rc, stdout)
		}
	}
}
