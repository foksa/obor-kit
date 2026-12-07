package web

// fitoff.go: a Fit undone from anywhere (`obor fit`, `obor fit off`). obor web records its listen address in the state
// of each project whose terminal view it opens (<root>/.obor/state/web/<pid>.json, record), so the CLI finds every
// obor web that may hold a Fit on the project's panes (Webs), and removes the records when it stops serving (Forget).
// GET /api/v1/fits?project= lists the panes this obor web's Fits hold in the project; POST /api/v1/fits/release
// {project, agent} releases them, agent's alone when it names one, whoever's view holds the Fit: each pane gets its own
// size back and the view whose Fit it was is told fitReleased. The release is a write route (the Host and Origin rules
// of every write; the writes trust the owner's OS user); it is obor web's own state, no serve request, and an undo, so
// web.control does not gate it.

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"obor/internal/project"
)

// FitsPath lists the panes a Fit holds (GET); FitsReleasePath releases them (POST, a write route).
const (
	FitsPath        = "/api/v1/fits"
	FitsReleasePath = "/api/v1/fits/release"
)

// FitsReply is the answer of FitsPath (Fits: the panes held) and of FitsReleasePath (Released: the panes released).
type FitsReply struct {
	Fits     []Fitted `json:"fits,omitempty"`
	Released []Fitted `json:"released,omitempty"`
}

// fitsAPI is GET /api/v1/fits?project=: the panes this obor web's Fits hold in the project.
func (s *Server) fitsAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.projectV1(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, FitsReply{Fits: s.fits.fitted(p.Root)})
}

// fitsReleaseBody is POST /api/v1/fits/release's body: the project, and the agent whose pane to release ("": every
// fitted pane of the project).
type fitsReleaseBody struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
}

// fitsReleaseAPI is POST /api/v1/fits/release: every Fit of the project's panes (the agent's alone when the body
// names one) released, its view told fitReleased; the panes released.
func (s *Server) fitsReleaseAPI(w http.ResponseWriter, r *http.Request) {
	var b fitsReleaseBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.projectV1Name(w, b.Project)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, FitsReply{Released: s.fits.releaseAll(p.Root, b.Agent, fitReleased)})
}

// Web is a running obor web as its record names it: its pid and the address it listens on.
type Web struct {
	PID  int    `json:"pid"`
	Addr string `json:"addr"`
}

// webDir is where obor webs record themselves in the project at root.
func webDir(root string) string { return filepath.Join(project.StateDir(root), "web") }

// webFile is the record of the obor web of pid in the project at root.
func webFile(root string, pid int) string {
	return filepath.Join(webDir(root), strconv.Itoa(pid)+".json")
}

// recorded is the projects whose state holds this obor web's record.
type recorded struct {
	mu    sync.Mutex
	roots map[string]bool
}

// record writes this obor web's record in the project at root once (Listen "": none, a test's server); a write
// that fails is said once in obor web's log and tried again at the next view.
func (s *Server) record(root string) {
	if s.Listen == "" {
		return
	}
	s.recs.mu.Lock()
	defer s.recs.mu.Unlock()
	if s.recs.roots[root] {
		return
	}
	b, _ := json.Marshal(Web{PID: os.Getpid(), Addr: s.Listen})
	path := webFile(root, os.Getpid())
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = project.WriteAtomic(path, b)
	}
	if err != nil {
		s.logf("obor web: `obor fit off` will not find this obor web in %s: %v", root, err)
		return
	}
	if s.recs.roots == nil {
		s.recs.roots = map[string]bool{}
	}
	s.recs.roots[root] = true
}

// Forget removes this obor web's records (record): obor web calls it when it stops serving. The errors, joined.
func (s *Server) Forget() error {
	s.recs.mu.Lock()
	defer s.recs.mu.Unlock()
	var errs []error
	for root := range s.recs.roots {
		if err := os.Remove(webFile(root, os.Getpid())); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	s.recs.roots = nil
	return errors.Join(errs...)
}

// Webs are the obor webs recorded in the project at root, by pid: a record whose process is gone (an obor web that
// crashed) is stale, removed and left out.
func Webs(root string) []Web {
	ents, err := os.ReadDir(webDir(root))
	if err != nil {
		return nil
	}
	var out []Web
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(webDir(root), e.Name())
		b, err := os.ReadFile(path)
		var w Web
		if err != nil || json.Unmarshal(b, &w) != nil || w.Addr == "" {
			continue
		}
		if !project.PIDAlive(w.PID) {
			_ = os.Remove(path)
			continue
		}
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}
