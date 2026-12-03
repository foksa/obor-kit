//go:build integration

package app_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"obor/internal/app/port"
	"obor/internal/app/wire"
)

func TestStatusSocket(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.setPane("w1:p2", func(p *port.Pane) { p.Status = "working" })
	r.start()
	r.clock.Add(11 * time.Minute)
	r.waitFacts("T-1 stalled{idle}")
	dir, err := os.MkdirTemp("", "app")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "serve.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go r.app.Listen(ln)
	st, err := wire.Ask(context.Background(), sock)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Connected || st.Project == nil || len(st.Project.Agents) != 2 || len(st.Project.Facts) != 1 ||
		st.Project.Agents[1].Status != "working" {
		t.Errorf("status over the socket = %+v", st)
	}
	if a := st.Project.Agents[0]; a.Pane != "w1:p1" || a.Lane != "L-01" || a.Task != "T-1" || a.Status != "idle" || a.Age != 11*60 {
		t.Errorf("status agent = %+v, want w1:p1 L-01 T-1 idle for 11 min", a)
	}
	if _, err := wire.Ask(context.Background(), filepath.Join(dir, "none.sock")); err == nil ||
		!strings.Contains(err.Error(), "not running") {
		t.Errorf("Ask without a server: %v", err)
	}
}
