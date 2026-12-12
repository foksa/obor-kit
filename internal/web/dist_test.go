package web

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// webSource is web/ (the page's source) from this package's directory.
var webSource = filepath.Join("..", "..", "web")

// sourceHash is web/stamp.ts's hash in Go, the two alike: every regular file under root, skipping node_modules and any
// name starting with "."; per file "<slash path>\0<sha256 hex>\n", sorted by path; the sha256 hex of all of it.
func sourceHash(root string) (string, error) {
	type file struct{ path, sum string }
	var files []file
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		sum := sha256.Sum256(b)
		files = append(files, file{filepath.ToSlash(rel), hex.EncodeToString(sum[:])})
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.SortFunc(files, func(a, b file) int { return strings.Compare(a.path, b.path) })
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\n", f.path, f.sum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// TestDistFresh: the embedded page was built from web/ as it is — the stamp `vite build` wrote is the hash of
// web/'s sources now. A change to web/ without `make web` fails here (the gate never builds the page: no network).
func TestDistFresh(t *testing.T) {
	stamp, err := fs.ReadFile(distFS, "source.sha256")
	if err != nil {
		t.Fatalf("dist/ has no source.sha256: run make web (%v)", err)
	}
	want, err := sourceHash(webSource)
	if err != nil {
		t.Fatalf("hashing web/: %v", err)
	}
	if got := strings.TrimSpace(string(stamp)); got != want {
		t.Errorf("internal/web/dist is stale: built from web/ at %s, web/ is %s now: run make web and commit dist/",
			got[:min(12, len(got))], want[:12])
	}
}

// TestBuildID: the page's build id is its index.html's hash — another page is another id, the same page the same one.
func TestBuildID(t *testing.T) {
	page := func(script string) fs.FS {
		return fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(`<script src="/assets/` + script + `"></script>`)}}
	}
	a := buildID(page("index-a.js"))
	if a == "" || len(a) != 12 {
		t.Fatalf("buildID: %q, want a 12 hex digit id", a)
	}
	if got := buildID(page("index-a.js")); got != a {
		t.Errorf("buildID of one page = %q, then %q", a, got)
	}
	if b := buildID(page("index-b.js")); b == a {
		t.Errorf("buildID of two pages = %q twice", a)
	}
	if got := buildID(fstest.MapFS{}); got != "" {
		t.Errorf("buildID without index.html = %q, want none", got)
	}
	if pageBuild() != buildID(distFS) {
		t.Errorf("pageBuild() = %q, dist/index.html is %q", pageBuild(), buildID(distFS))
	}
}

// bundle is the built page's scripts, concatenated: what a test greps for the routes and fields the page reads.
func bundle(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	err := fs.WalkDir(distFS, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		data, err := fs.ReadFile(distFS, p)
		b.Write(data)
		return err
	})
	if err != nil || b.Len() == 0 {
		t.Fatalf("no script in dist/assets: %v", err)
	}
	return b.String()
}

// lazyChunkOnly: of the assets index.html does not load (lazy), there is exactly one, ghostty-web's chunk: the page's
// script fetches it with import() alone (no static import, no modulepreload), and ghostty-web's code (its inlined
// wasm) is in that chunk, never in a script every page load fetches.
func lazyChunkOnly(t *testing.T, index string, lazy []string) {
	t.Helper()
	if len(lazy) != 1 || !strings.HasPrefix(lazy[0], "ghostty-web-") || !strings.HasSuffix(lazy[0], ".js") {
		t.Fatalf("assets index.html does not load: %q, want ghostty-web's chunk alone", lazy)
	}
	chunk := lazy[0]
	var loaded strings.Builder
	scripts := 0
	for _, m := range regexp.MustCompile(`/assets/([^"]+\.js)"`).FindAllStringSubmatch(index, -1) {
		data, err := fs.ReadFile(distFS, "assets/"+m[1])
		if err != nil {
			t.Fatalf("index.html loads %s: %v", m[1], err)
		}
		loaded.Write(data)
		scripts++
	}
	if scripts != 1 {
		t.Errorf("index.html loads %d scripts, want the page's one", scripts)
	}
	page := loaded.String()
	if !strings.Contains(page, "import(`./"+chunk+"`)") && !strings.Contains(page, `import("./`+chunk+`")`) {
		t.Errorf("the page's script never imports %s with import()", chunk)
	}
	if regexp.MustCompile(`from\s*["'` + "`" + `]\./` + regexp.QuoteMeta(chunk)).MatchString(page) {
		t.Errorf("the page's script imports %s statically: every page load fetches it", chunk)
	}
	lazyJS, err := fs.ReadFile(distFS, "assets/"+chunk)
	if err != nil {
		t.Fatalf("%s: %v", chunk, err)
	}
	const wasm = "data:application/wasm;base64,"
	if !strings.Contains(string(lazyJS), wasm) {
		t.Errorf("%s holds no inlined wasm: ghostty-web is not in it", chunk)
	}
	if strings.Contains(page, wasm) {
		t.Errorf("the page's script holds ghostty-web's wasm: every page load fetches it")
	}
}

// TestPageIsEmbedded: "/" (and any other page path) is the built index.html, which loads its hashed assets but
// ghostty-web's lazy chunk; an asset is served with its type and cached for good; an unknown asset is 404; and the page
// calls every read route.
func TestPageIsEmbedded(t *testing.T) {
	_, _, s := fixture(t)
	h := s.Handler()
	for _, path := range []string{"/", "/index.html", "/anything"} {
		r := get(t, h, path)
		body := r.Body.String()
		if r.Code != http.StatusOK || !strings.HasPrefix(strings.ToLower(body), "<!doctype html>") {
			t.Fatalf("%s: %d, %.60q", path, r.Code, body)
		}
		if r.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q, want no-store (a new build shows at once)", path, r.Header().Get("Cache-Control"))
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: Content-Type %q, want text/html", path, ct)
		}
	}
	index := get(t, h, "/").Body.String()
	entries, err := fs.ReadDir(distFS, "assets")
	if err != nil || len(entries) == 0 {
		t.Fatalf("dist/assets: %v", err)
	}
	var lazy []string
	for _, e := range entries {
		if !strings.Contains(index, "/assets/"+e.Name()) {
			lazy = append(lazy, e.Name())
		}
		r := get(t, h, "/assets/"+e.Name())
		if r.Code != http.StatusOK {
			t.Errorf("/assets/%s: %d", e.Name(), r.Code)
		}
		want := map[string]string{".js": "javascript", ".css": "text/css"}[filepath.Ext(e.Name())]
		if ct := r.Header().Get("Content-Type"); want != "" && !strings.Contains(ct, want) {
			t.Errorf("/assets/%s: Content-Type %q, want %s", e.Name(), ct, want)
		}
		if !strings.Contains(r.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("/assets/%s: Cache-Control %q, want immutable", e.Name(), r.Header().Get("Cache-Control"))
		}
	}
	if r := get(t, h, "/assets/nope.js"); r.Code != http.StatusNotFound {
		t.Errorf("/assets/nope.js: %d, want 404", r.Code)
	}
	lazyChunkOnly(t, index, lazy)
	js := bundle(t)
	for _, route := range []string{"/api/projects", "/api/machine", "/api/view", "/api/setup", "/api/cursor", "/api/task", "/api/tasks",
		"/api/agent", "/api/job", "/api/config", "/api/pause", "/api/docs", "/api/doc?"} {
		if !strings.Contains(js, route) {
			t.Errorf("the page never calls %s", route)
		}
	}
	// the nav's Tasks entry under a project links its tasks page
	if !strings.Contains(js, "#/tasks/") || !strings.Contains(js, "Tasks</a>") {
		t.Errorf("the page has no Tasks entry linking #/tasks/<project>")
	}
	// the nav's Docs entry under a project links its docs page
	if !strings.Contains(js, "#/docs/") || !strings.Contains(js, "Docs</a>") {
		t.Errorf("the page has no Docs entry linking #/docs/<project>")
	}
}
