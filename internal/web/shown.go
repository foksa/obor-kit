package web

// The Shown pages' routes over internal/shown: GET /api/shown (the project's pages, last shown first), GET
// /api/shown/text ({rev, text} for markdown, text and HTML), GET /api/shown/image (an image's bytes; n is its number on a page of several), POST
// /api/shown/seen and POST /api/shown/delete. The writes go through internal/shown, never serve. The list is cached
// per project: the folder is read again only when its modification time changed or is under two seconds old, so the
// page's 5 s polls cost one stat. No shown content leaves as a page or script: text and HTML are JSON, and an image
// has the Content-Type stored for it, a sandboxing policy and same-origin CORP.

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"obor/internal/project"
	"obor/internal/shown"
)

// The shown routes.
const (
	shownPath       = "/api/shown"
	shownTextPath   = "/api/shown/text"
	shownImagePath  = "/api/shown/image"
	shownSeenPath   = "/api/shown/seen"
	shownDeletePath = "/api/shown/delete"
)

// shownImagePolicy is the image route's policy: an image (an SVG included) has an opaque origin, runs no script and
// loads nothing but data: images and fonts; no page may frame it.
const shownImagePolicy = "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; frame-ancestors 'none'"

// shownCacheAge is how long after a folder's modification time a read must happen before its list is kept: a file
// system with one-second times can stamp a later write in the same second, so the folder is read again until a read
// happens at least two seconds after its modification time.
const shownCacheAge = 2 * time.Second

// shownCache is each project root's parsed shown list and the folder's modification time it was read at.
type shownCache struct {
	mu      sync.Mutex
	entries map[string]shownCacheEntry
}

// shownCacheEntry is a cached shown list: the folder's modification time mod, the clock read taken before the folder
// was read, and pages.
type shownCacheEntry struct {
	mod   time.Time
	read  time.Time
	pages []shown.Shown
}

// shownList is the shown pages of the project at root, last shown first: the cached list when the shown folder's
// modification time is unchanged and the entry was read at least two seconds after that folder time, else a fresh
// read of the folder.
func (s *Server) shownList(root string) ([]shown.Shown, error) {
	s.shown.mu.Lock()
	defer s.shown.mu.Unlock()
	dir := shown.Dir(root)
	fi, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		delete(s.shown.entries, root)
		return []shown.Shown{}, nil
	}
	if err != nil {
		return nil, err
	}
	mod := fi.ModTime()
	if e, ok := s.shown.entries[root]; ok && e.mod.Equal(mod) && e.read.Sub(mod) >= shownCacheAge {
		return e.pages, nil
	}
	read := s.feedTime()
	pages, err := shown.List(root)
	if err != nil {
		return nil, err
	}
	if pages == nil {
		pages = []shown.Shown{}
	}
	if s.shown.entries == nil {
		s.shown.entries = map[string]shownCacheEntry{}
	}
	s.shown.entries[root] = shownCacheEntry{mod: mod, read: read, pages: pages}
	return pages, nil
}

// forgetShown drops root's cached shown list after a seen or delete write, so the next read is fresh.
func (s *Server) forgetShown(root string) {
	s.shown.mu.Lock()
	delete(s.shown.entries, root)
	s.shown.mu.Unlock()
}

// shownNewCount is how many pages have seen_rev below rev.
func shownNewCount(pages []shown.Shown) int {
	n := 0
	for _, p := range pages {
		if p.SeenRev < p.Rev {
			n++
		}
	}
	return n
}

// shownNew is the project at root's count of unseen shown pages (0 when the list cannot be read).
func (s *Server) shownNew(root string) int {
	pages, err := s.shownList(root)
	if err != nil {
		return 0
	}
	return shownNewCount(pages)
}

// shownAPI is GET /api/shown?project=: every shown page of the project, last shown first.
func (s *Server) shownAPI(w http.ResponseWriter, r *http.Request) {
	p, ok := s.project(w, r)
	if !ok {
		return
	}
	pages, err := s.shownList(p.Root)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pages)
}

// ShownText is GET /api/shown/text's answer: the page's revision and its text.
type ShownText struct {
	Rev  int    `json:"rev"`
	Text string `json:"text"`
}

// shownTextAPI is GET /api/shown/text?project=&id=&rev=: the text of a markdown, text or HTML page; an image is
// refused. HTML travels as JSON, never as a page of its own address.
func (s *Server) shownTextAPI(w http.ResponseWriter, r *http.Request) {
	p, id, rev, ok := s.shownOpenRequest(w, r)
	if !ok {
		return
	}
	f, sh, err := shown.Open(p.Root, id, rev)
	if err != nil {
		shownOpenFail(w, err)
		return
	}
	defer f.Close()
	if sh.Kind == "image" {
		fail(w, http.StatusBadRequest, "shown page "+sh.ID+" is an image, not text")
		return
	}
	b, err := io.ReadAll(f)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ShownText{Rev: sh.Rev, Text: string(b)})
}

// shownImageAPI is GET /api/shown/image?project=&id=&rev=[&n=]: an image page's bytes, or those of image n (from 1) of
// a page of several; an n the page lacks is 404. Its Content-Type is the type stored with the page, never from the
// request and never detected; the response carries the sandboxing policy and same-origin CORP, serves Range and
// If-Modified-Since, and is cached for good for one address.
func (s *Server) shownImageAPI(w http.ResponseWriter, r *http.Request) {
	p, id, rev, ok := s.shownOpenRequest(w, r)
	if !ok {
		return
	}
	var f *os.File
	var im shown.Image
	var err error
	if q := r.URL.Query(); q.Has("n") {
		n, bad := strconv.Atoi(q.Get("n"))
		if bad != nil || n < 1 {
			fail(w, http.StatusBadRequest, "n "+strconv.Quote(q.Get("n"))+" is not a positive integer")
			return
		}
		f, im, err = shown.OpenImage(p.Root, id, rev, n)
	} else {
		var sh shown.Shown
		f, sh, err = shown.Open(p.Root, id, rev)
		if err == nil && sh.Kind != "image" {
			f.Close()
			fail(w, http.StatusBadRequest, "shown page "+sh.ID+" is "+sh.Kind+", not an image")
			return
		}
		im = shown.Image{Type: sh.ImageType, Path: sh.Path}
	}
	if err != nil {
		shownOpenFail(w, err)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", im.Type)
	w.Header().Set("Content-Security-Policy", shownImagePolicy)
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, filepath.Base(im.Path), fi.ModTime(), f)
}

// shownOpenRequest reads the project, id and rev of a shown text or image request; ok false when the refusal is
// written.
func (s *Server) shownOpenRequest(w http.ResponseWriter, r *http.Request) (project.Project, string, int, bool) {
	p, ok := s.project(w, r)
	if !ok {
		return project.Project{}, "", 0, false
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		fail(w, http.StatusBadRequest, "missing id")
		return project.Project{}, "", 0, false
	}
	revText := r.URL.Query().Get("rev")
	if revText == "" {
		fail(w, http.StatusBadRequest, "missing rev")
		return project.Project{}, "", 0, false
	}
	rev, err := strconv.Atoi(revText)
	if err != nil || rev < 1 {
		fail(w, http.StatusBadRequest, "rev "+strconv.Quote(revText)+" is not a positive integer")
		return project.Project{}, "", 0, false
	}
	return p, id, rev, true
}

// shownOpenFail writes the refusal for a failed shown.Open: 404 for ErrNone, 500 otherwise.
func shownOpenFail(w http.ResponseWriter, err error) {
	if errors.Is(err, shown.ErrNone) {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	fail(w, http.StatusInternalServerError, err.Error())
}

// shownSeenBody is POST /api/shown/seen's body.
type shownSeenBody struct {
	Project string `json:"project"`
	ID      string `json:"id"`
	Rev     int    `json:"rev"`
}

// shownDeleteBody is POST /api/shown/delete's body.
type shownDeleteBody struct {
	Project string   `json:"project"`
	IDs     []string `json:"ids"`
}

// shownBodyProject is the registered project the body names; ok false when the refusal is written.
func (s *Server) shownBodyProject(w http.ResponseWriter, name string) (project.Project, bool) {
	p, missing := s.projectNamed(name)
	if missing == "" {
		return p, true
	}
	if name == "" {
		fail(w, http.StatusBadRequest, missing)
	} else {
		fail(w, http.StatusNotFound, missing)
	}
	return project.Project{}, false
}

// shownSeenAPI is POST /api/shown/seen {project, id, rev}: records that the owner opened revision rev of the page in
// internal/shown; an unknown page or revision is 404.
func (s *Server) shownSeenAPI(w http.ResponseWriter, r *http.Request) {
	var b shownSeenBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.shownBodyProject(w, b.Project)
	if !ok {
		return
	}
	if b.ID == "" {
		fail(w, http.StatusBadRequest, "missing id")
		return
	}
	if b.Rev < 1 {
		fail(w, http.StatusBadRequest, "rev must be positive")
		return
	}
	if err := shown.Seen(p.Root, b.ID, b.Rev); err != nil {
		if errors.Is(err, shown.ErrNone) {
			fail(w, http.StatusNotFound, err.Error())
			return
		}
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.forgetShown(p.Root)
	writeJSON(w, http.StatusOK, struct{}{})
}

// shownDeleteAPI is POST /api/shown/delete {project, ids}: deletes the pages' files through internal/shown; no ids, or
// one not in the alphabet, is 400 and deletes nothing, and an unknown valid id is a no-op. The cached list goes after a
// failure too: part of the pages may be gone.
func (s *Server) shownDeleteAPI(w http.ResponseWriter, r *http.Request) {
	var b shownDeleteBody
	if !readBody(w, r, &b) {
		return
	}
	p, ok := s.shownBodyProject(w, b.Project)
	if !ok {
		return
	}
	if len(b.IDs) == 0 {
		fail(w, http.StatusBadRequest, "missing ids")
		return
	}
	err := shown.Delete(p.Root, b.IDs)
	s.forgetShown(p.Root)
	switch {
	case errors.Is(err, shown.ErrNone):
		fail(w, http.StatusBadRequest, err.Error())
	case err != nil:
		fail(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, struct{}{})
	}
}
