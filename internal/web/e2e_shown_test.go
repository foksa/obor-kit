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

// e2eShowFile is a file to show: a path in the project, or in the project's scratch folder, and its content, text or
// base64.
type e2eShowFile struct{ File, Text, Base64 string }

// write writes the file under root and returns its path.
func (f e2eShowFile) write(root string) (string, error) {
	data := []byte(f.Text)
	if f.Base64 != "" {
		var err error
		if data, err = base64.StdEncoding.DecodeString(f.Base64); err != nil {
			return "", err
		}
	}
	file := filepath.Join(root, f.File)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	return file, os.WriteFile(file, data, 0o644)
}

// showAPI is POST /e2e/show {project, file, text or base64, more, title, agent, task, ago, scratch}: file, a path in the
// project (with scratch, in a temp folder of its own outside every project), and the further files of more, written and
// shown ago seconds before now; it answers the page's record. The same file again is its next revision.
func (b *e2eBackend) showAPI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		e2eShowFile
		More                        []e2eShowFile
		Project, Title, Agent, Task string
		Ago                         int64
		Scratch                     bool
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
	show := shown.Show{Title: body.Title, Agent: body.Agent, Task: body.Task}
	dir := root
	if body.Scratch {
		dir = filepath.Join(b.base, "scratch", body.Project)
	}
	var err error
	show.File, err = body.write(dir)
	for _, f := range body.More {
		if err != nil {
			break
		}
		var file string
		file, err = f.write(dir)
		show.More = append(show.More, file)
	}
	var page shown.Shown
	if err == nil {
		page, err = shown.Put(root, show, time.Now().Add(-time.Duration(body.Ago)*time.Second))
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
