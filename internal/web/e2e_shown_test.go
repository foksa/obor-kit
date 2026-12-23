//go:build e2e

package web

// The browser tests' shown pages (web/e2e/shown.spec.ts, hostile.spec.ts): a file shown as an agent shows it, through
// internal/shown, and what a hostile page's requests reached.

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/shown"
)

// showAPI is POST /e2e/show {project, file, text or base64, title, agent, task, ago}: file, a path in the project,
// written and shown ago seconds before now; it answers the page's record. The same file again is its next revision.
func (b *e2eBackend) showAPI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Project, File, Text, Base64, Title, Agent, Task string
		Ago                                             int64
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	root := ""
	for _, p := range b.list() {
		if p.Name == body.Project {
			root = p.Root
		}
	}
	if root == "" || body.File == "" {
		http.Error(w, "no such project, or no file", http.StatusBadRequest)
		return
	}
	data := []byte(body.Text)
	var err error
	if body.Base64 != "" {
		data, err = base64.StdEncoding.DecodeString(body.Base64)
	}
	file := filepath.Join(root, body.File)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(file), 0o755)
	}
	if err == nil {
		err = os.WriteFile(file, data, 0o644)
	}
	var page shown.Shown
	if err == nil {
		page, err = shown.Put(root, shown.Show{File: file, Title: body.Title, Agent: body.Agent, Task: body.Task},
			time.Now().Add(-time.Duration(body.Ago)*time.Second))
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// probed records every request to h with "probe=" in its address (GET /e2e/probes: method and address, in order): a
// hostile page marks each address it tries, so one that arrives, refused or not, is seen here.
func (b *e2eBackend) probed(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "probe=") {
			b.mu.Lock()
			b.probes = append(b.probes, r.Method+" "+r.URL.RequestURI())
			b.mu.Unlock()
		}
		h.ServeHTTP(w, r)
	})
}

// probesAPI is GET /e2e/probes: what probed recorded so far.
func (b *e2eBackend) probesAPI(w http.ResponseWriter, _ *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	writeJSON(w, http.StatusOK, append([]string{}, b.probes...))
}
