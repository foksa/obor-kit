package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"obor/internal/shown"
)

var shownTestPNG = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)

var shownTestSVG = []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)

func shownWrite(t *testing.T, root, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func putShown(t *testing.T, root, file, title string, at time.Time) shown.Shown {
	t.Helper()
	sh, err := shown.Put(root, shown.Show{File: file, Title: title, Agent: "pj-l1", Task: "T-01"}, at)
	if err != nil {
		t.Fatalf("shown.Put %s: %v", file, err)
	}
	return sh
}

func shownQuery(id string, rev int) string {
	q := url.Values{"project": {"pj"}, "id": {id}}
	if rev >= 0 {
		q.Set("rev", strconv.Itoa(rev))
	}
	return q.Encode()
}

func getShownList(t *testing.T, h http.Handler) []shown.Shown {
	t.Helper()
	r := get(t, h, shownPath+"?project=pj")
	if r.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", shownPath, r.Code, r.Body.String())
	}
	var pages []shown.Shown
	decode(t, r, &pages)
	if pages == nil {
		t.Fatalf("GET %s: body %q, want a JSON array", shownPath, r.Body.String())
	}
	return pages
}

func shownProjectsEntry(t *testing.T, h http.Handler) ProjectsEntry {
	t.Helper()
	r := get(t, h, "/api/projects")
	if r.Code != http.StatusOK {
		t.Fatalf("GET /api/projects: %d %s", r.Code, r.Body.String())
	}
	var entries []ProjectsEntry
	decode(t, r, &entries)
	if len(entries) != 1 || entries[0].Name != "pj" {
		t.Fatalf("GET /api/projects: %+v, want the pj row", entries)
	}
	return entries[0]
}

func retitleShown(t *testing.T, root, id, title string) {
	t.Helper()
	path := filepath.Join(shown.Dir(root), id+".json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatal(err)
	}
	rec["title"] = title
	b, err = json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// GET /api/shown is the project's pages, last shown first, each with how many of its originals a delete leaves (here all:
// they lie in the project), and empty as []; an unknown or missing project is refused.
func TestShownList(t *testing.T) {
	p, _, s := fixture(t)
	h := s.Handler()
	r := get(t, h, shownPath+"?project=pj")
	if r.Code != http.StatusOK || strings.TrimSpace(r.Body.String()) != "[]" {
		t.Fatalf("an empty list: %d %q, want 200 []", r.Code, r.Body.String())
	}
	for _, c := range []struct {
		url  string
		code int
	}{
		{shownPath, http.StatusBadRequest},
		{shownPath + "?project=nope", http.StatusNotFound},
	} {
		if r := get(t, h, c.url); r.Code != c.code {
			t.Errorf("GET %s: %d, want %d", c.url, r.Code, c.code)
		}
	}

	t1 := time.Unix(1_700_000_000, 0)
	md := putShown(t, p.Root, shownWrite(t, p.Root, "draft.md", []byte("# Draft\nbody\n")), "Draft", t1)
	png := putShown(t, p.Root, shownWrite(t, p.Root, "shot.png", shownTestPNG), "Shot", t1.Add(10*time.Second))
	got := getShownList(t, h)
	png.Stays, md.Stays = 1, 1
	want := []shown.Shown{png, md}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GET %s = %+v, want %+v", shownPath, got, want)
	}
}

// GET /api/shown/text answers {rev, text} as JSON for markdown, text and HTML; an image, an unknown page or
// revision, and an id with a slash or dots are refused.
func TestShownTextRoute(t *testing.T) {
	p, _, s := fixture(t)
	h := s.Handler()
	t1 := time.Unix(1_700_000_000, 0)
	files := []struct {
		name, content, kind string
	}{
		{"draft.md", "# Draft\nbody\n", "markdown"},
		{"notes.txt", "one\ntwo\n", "text"},
		{"page.html", "<!doctype html><title>Page</title><script>alert(1)</script>", "html"},
	}
	pages := map[string]shown.Shown{}
	for _, f := range files {
		sh := putShown(t, p.Root, shownWrite(t, p.Root, f.name, []byte(f.content)), "", t1)
		if sh.Kind != f.kind {
			t.Fatalf("%s kind = %q, want %q", f.name, sh.Kind, f.kind)
		}
		pages[f.kind] = sh
	}
	img := putShown(t, p.Root, shownWrite(t, p.Root, "shot.png", shownTestPNG), "", t1.Add(time.Second))

	for _, f := range files {
		sh := pages[f.kind]
		r := get(t, h, shownTextPath+"?"+shownQuery(sh.ID, 1))
		if r.Code != http.StatusOK {
			t.Fatalf("%s text: %d %s", f.kind, r.Code, r.Body.String())
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s text Content-Type %q, want application/json", f.kind, ct)
		}
		var got ShownText
		decode(t, r, &got)
		if got.Rev != 1 || got.Text != f.content {
			t.Errorf("%s text = %+v, want rev 1 and the stored content", f.kind, got)
		}
	}

	refusals := []struct {
		name string
		url  string
		code int
	}{
		{"image", shownTextPath + "?" + shownQuery(img.ID, 1), http.StatusBadRequest},
		{"missing id", shownTextPath + "?project=pj&rev=1", http.StatusBadRequest},
		{"missing rev", shownTextPath + "?project=pj&id=" + url.QueryEscape(pages["text"].ID), http.StatusBadRequest},
		{"bad rev", shownTextPath + "?" + shownQuery(pages["text"].ID, 0), http.StatusBadRequest},
		{"non-numeric rev", shownTextPath + "?project=pj&id=" + url.QueryEscape(pages["text"].ID) + "&rev=abc", http.StatusBadRequest},
		{"wrong rev", shownTextPath + "?" + shownQuery(pages["text"].ID, 2), http.StatusNotFound},
		{"unknown id", shownTextPath + "?" + shownQuery("wxyz", 1), http.StatusNotFound},
		{"id with slash", shownTextPath + "?" + shownQuery("ab/cd", 1), http.StatusNotFound},
		{"id with dots", shownTextPath + "?" + shownQuery("a.bc", 1), http.StatusNotFound},
		{"traversal id", shownTextPath + "?" + shownQuery("../..", 1), http.StatusNotFound},
		{"unknown project", shownTextPath + "?project=nope&id=" + url.QueryEscape(pages["text"].ID) + "&rev=1", http.StatusNotFound},
	}
	for _, c := range refusals {
		if r := get(t, h, c.url); r.Code != c.code {
			t.Errorf("%s: GET %s: %d %s, want %d", c.name, c.url, r.Code, r.Body.String(), c.code)
		}
	}
}

// GET /api/shown/image serves the bytes with the type stored for the page (a PNG, an SVG, and symlinks to an
// extensionless file and to a file with another image extension checked), the one sandboxing policy with
// frame-ancestors 'none', same-origin CORP, nosniff, an immutable cache, ServeContent's range read, no gzip; a
// non-image, a record with an unknown type and a bad id are refused.
func TestShownImageRoute(t *testing.T) {
	p, _, s := fixture(t)
	h := s.Handler()
	t1 := time.Unix(1_700_000_000, 0)
	png := putShown(t, p.Root, shownWrite(t, p.Root, "shot.png", shownTestPNG), "", t1)
	svg := putShown(t, p.Root, shownWrite(t, p.Root, "diagram.svg", shownTestSVG), "", t1.Add(time.Second))
	extensionlessTarget := shownWrite(t, p.Root, "image", shownTestPNG)
	if err := os.Symlink(extensionlessTarget, filepath.Join(p.Root, "plain.png")); err != nil {
		t.Fatal(err)
	}
	viaExtensionless := putShown(t, p.Root, filepath.Join(p.Root, "plain.png"), "", t1.Add(2*time.Second))
	otherExtTarget := shownWrite(t, p.Root, "source.jpg", shownTestPNG)
	if err := os.Symlink(otherExtTarget, filepath.Join(p.Root, "source.png")); err != nil {
		t.Fatal(err)
	}
	viaOtherExt := putShown(t, p.Root, filepath.Join(p.Root, "source.png"), "", t1.Add(3*time.Second))

	const policy = "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; frame-ancestors 'none'"

	for _, c := range []struct {
		kind string
		sh   shown.Shown
		body []byte
		ct   string
	}{
		{"png", png, shownTestPNG, "image/png"},
		{"svg", svg, shownTestSVG, "image/svg+xml"},
		{"symlink to extensionless", viaExtensionless, shownTestPNG, "image/png"},
		{"symlink to another extension", viaOtherExt, shownTestPNG, "image/png"},
	} {
		r := httptest.NewRequest(http.MethodGet, shownImagePath+"?"+shownQuery(c.sh.ID, 1), nil)
		r.Host = DefaultListen
		r.Header.Set("Accept-Encoding", "gzip")
		r.Header.Set("Content-Type", "text/html")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s image: %d %s", c.kind, w.Code, w.Body.String())
		}
		if w.Body.Bytes() == nil || string(w.Body.Bytes()) != string(c.body) {
			t.Errorf("%s image body = %d bytes, want the stored %d", c.kind, w.Body.Len(), len(c.body))
		}
		for header, want := range map[string]string{
			"Content-Type":                 c.ct,
			"Content-Security-Policy":      policy,
			"Cross-Origin-Resource-Policy": "same-origin",
			"X-Content-Type-Options":       "nosniff",
			"X-Frame-Options":              "DENY",
			"Cache-Control":                "private, max-age=31536000, immutable",
		} {
			if got := w.Header().Get(header); got != want {
				t.Errorf("%s image %s = %q, want %q", c.kind, header, got, want)
			}
		}
		if enc := w.Header().Get("Content-Encoding"); enc != "" {
			t.Errorf("%s image Content-Encoding = %q, want none (not gzipped)", c.kind, enc)
		}
		if vary := w.Header().Values("Vary"); len(vary) != 0 {
			t.Errorf("%s image Vary = %v, want none (not gzipped)", c.kind, vary)
		}
	}

	rangeReq := httptest.NewRequest(http.MethodGet, shownImagePath+"?"+shownQuery(png.ID, 1), nil)
	rangeReq.Host = DefaultListen
	rangeReq.Header.Set("Range", "bytes=0-3")
	rangeRec := httptest.NewRecorder()
	h.ServeHTTP(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent || !reflect.DeepEqual(rangeRec.Body.Bytes(), shownTestPNG[:4]) {
		t.Errorf("range read: %d %v, want 206 and %v", rangeRec.Code, rangeRec.Body.Bytes(), shownTestPNG[:4])
	}

	text := putShown(t, p.Root, shownWrite(t, p.Root, "notes.txt", []byte("hello")), "", t1.Add(4*time.Second))
	// A record claiming an image with a type outside the table is left out by the reader, so its route is 404.
	dir := shown.Dir(p.Root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	rec, err := json.Marshal(shown.Shown{ID: "wxyz", Kind: "image", ImageType: "image/tiff", Path: filepath.Join(p.Root, "page.html"), Agent: "ag",
		Task: "T-01", Shown: 1, Updated: 1, Rev: 1, Bytes: 4})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wxyz.json"), rec, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wxyz.1"), []byte("html"), 0o644); err != nil {
		t.Fatal(err)
	}

	refusals := []struct {
		name string
		url  string
		code int
	}{
		{"not an image", shownImagePath + "?" + shownQuery(text.ID, 1), http.StatusBadRequest},
		{"unknown image type", shownImagePath + "?" + shownQuery("wxyz", 1), http.StatusNotFound},
		{"missing id", shownImagePath + "?project=pj&rev=1", http.StatusBadRequest},
		{"missing rev", shownImagePath + "?project=pj&id=" + url.QueryEscape(png.ID), http.StatusBadRequest},
		{"bad rev", shownImagePath + "?" + shownQuery(png.ID, 0), http.StatusBadRequest},
		{"wrong rev", shownImagePath + "?" + shownQuery(png.ID, 2), http.StatusNotFound},
		{"unknown id", shownImagePath + "?" + shownQuery("zzzz", 1), http.StatusNotFound},
		{"id with slash", shownImagePath + "?" + shownQuery("ab/cd", 1), http.StatusNotFound},
		{"id with dots", shownImagePath + "?" + shownQuery("a.bc", 1), http.StatusNotFound},
		{"unknown project", shownImagePath + "?project=nope&id=" + url.QueryEscape(png.ID) + "&rev=1", http.StatusNotFound},
	}
	for _, c := range refusals {
		r := get(t, h, c.url)
		if r.Code != c.code {
			t.Errorf("%s: GET %s: %d %s, want %d", c.name, c.url, r.Code, r.Body.String(), c.code)
		}
		if strings.HasPrefix(r.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s: refusal Content-Type %q, want JSON", c.name, r.Header().Get("Content-Type"))
		}
	}
}

// GET /api/shown/image serves image n of a page of several with its own type and the headers of every shown image; an n
// the page lacks, no n, and an n of a page of one are 404, and an n that is no number is 400. The list and the unseen
// count have the page once.
func TestShownImageRouteOfSeveral(t *testing.T) {
	p, _, s := fixture(t)
	h := s.Handler()
	png := shownWrite(t, p.Root, "shot.png", shownTestPNG)
	svg := shownWrite(t, p.Root, "diagram.svg", shownTestSVG)
	sh, err := shown.Put(p.Root, shown.Show{File: png, More: []string{svg}, Agent: "ag"}, time.Unix(1_700_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	sh.Stays = 2
	if list := getShownList(t, h); len(list) != 1 || !reflect.DeepEqual(list[0], sh) {
		t.Errorf("list = %+v, want the one page %+v", list, sh)
	}
	if n := shownProjectsEntry(t, h).ShownNew; n != 1 {
		t.Errorf("shown_new = %d, want 1", n)
	}
	of := func(id, n string) string { return shownImagePath + "?" + shownQuery(id, 1) + "&n=" + n }
	for i, c := range []struct {
		body []byte
		ct   string
	}{{shownTestPNG, "image/png"}, {shownTestSVG, "image/svg+xml"}} {
		w := get(t, h, of(sh.ID, strconv.Itoa(i+1)))
		if w.Code != http.StatusOK || w.Body.String() != string(c.body) {
			t.Fatalf("image %d: %d, %d bytes; want its %d", i+1, w.Code, w.Body.Len(), len(c.body))
		}
		for header, want := range map[string]string{
			"Content-Type":                 c.ct,
			"Content-Security-Policy":      shownImagePolicy,
			"Cross-Origin-Resource-Policy": "same-origin",
			"X-Content-Type-Options":       "nosniff",
			"X-Frame-Options":              "DENY",
			"Cache-Control":                "private, max-age=31536000, immutable",
		} {
			if got := w.Header().Get(header); got != want {
				t.Errorf("image %d %s = %q, want %q", i+1, header, got, want)
			}
		}
	}
	one := putShown(t, p.Root, png, "", time.Unix(1_700_000_001, 0))
	for _, c := range []struct {
		name, url string
		code      int
	}{
		{"past the last", of(sh.ID, "3"), http.StatusNotFound},
		{"no n", shownImagePath + "?" + shownQuery(sh.ID, 1), http.StatusNotFound},
		{"n of a page of one", of(one.ID, "1"), http.StatusNotFound},
		{"n 0", of(sh.ID, "0"), http.StatusBadRequest},
		{"n no number", of(sh.ID, "x"), http.StatusBadRequest},
		{"text", shownTextPath + "?" + shownQuery(sh.ID, 1), http.StatusNotFound},
	} {
		if w := get(t, h, c.url); w.Code != c.code {
			t.Errorf("%s: %d %s, want %d", c.name, w.Code, w.Body.String(), c.code)
		}
	}
}

// POST /api/shown/seen and POST /api/shown/delete write through internal/shown (not serve), need the page's Origin
// and a JSON body, count unseen pages in /api/projects shown_new, and refuse bad ids including a slash or dots.
func TestShownWrites(t *testing.T) {
	p, _, s := fixture(t)
	spy := &callSpy{}
	s.Call = spy.call
	h := s.Handler()
	t1 := time.Unix(1_700_000_000, 0)
	file := shownWrite(t, p.Root, "notes.txt", []byte("hello"))
	sh := putShown(t, p.Root, file, "Notes", t1)

	if e := shownProjectsEntry(t, h); e.ShownNew != 1 {
		t.Errorf("/api/projects shown_new = %d, want 1 before the page is seen", e.ShownNew)
	}

	seenBody := func(id string, rev int) string {
		b, _ := json.Marshal(shownSeenBody{Project: "pj", ID: id, Rev: rev})
		return string(b)
	}
	// A POST without the page's Origin is refused and writes nothing.
	for _, c := range []struct {
		name string
		url  string
		body string
		edit func(*http.Request)
	}{
		{"seen without Origin", shownSeenPath, seenBody(sh.ID, 1), func(r *http.Request) { r.Header.Del("Origin") }},
		{"delete without Origin", shownDeletePath, `{"project":"pj","ids":["` + sh.ID + `"]}`, func(r *http.Request) { r.Header.Del("Origin") }},
		{"seen foreign Origin", shownSeenPath, seenBody(sh.ID, 1), func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }},
	} {
		w := post(h, c.url, c.body, DefaultListen, c.edit)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s, want 403", c.name, w.Code, w.Body.String())
		}
	}
	if pages := getShownList(t, h); len(pages) != 1 || pages[0].SeenRev != 0 {
		t.Fatalf("a refused write changed the page: %+v", pages)
	}
	if e := shownProjectsEntry(t, h); e.ShownNew != 1 {
		t.Errorf("/api/projects shown_new = %d after refused writes, want 1", e.ShownNew)
	}

	if w := post(h, shownSeenPath, seenBody(sh.ID, 1), DefaultListen); w.Code != http.StatusOK {
		t.Fatalf("POST %s: %d %s", shownSeenPath, w.Code, w.Body.String())
	}
	if pages := getShownList(t, h); len(pages) != 1 || pages[0].SeenRev != 1 {
		t.Errorf("after seen: %+v, want seen_rev 1", pages)
	}
	if e := shownProjectsEntry(t, h); e.ShownNew != 0 {
		t.Errorf("/api/projects shown_new = %d after seen, want 0", e.ShownNew)
	}

	// An update makes the page unseen again (seen_rev 1 < rev 2) and the text route follows the revision.
	shownWrite(t, p.Root, "notes.txt", []byte("hello again"))
	upd := putShown(t, p.Root, file, "", t1.Add(10*time.Second))
	if upd.ID != sh.ID || upd.Rev != 2 {
		t.Fatalf("update = %+v, want page %s rev 2", upd, sh.ID)
	}
	if pages := getShownList(t, h); len(pages) != 1 || pages[0].Rev != 2 || pages[0].SeenRev != 1 {
		t.Errorf("after update: %+v, want rev 2 seen_rev 1", pages)
	}
	if e := shownProjectsEntry(t, h); e.ShownNew != 1 {
		t.Errorf("/api/projects shown_new = %d after update, want 1", e.ShownNew)
	}
	r := get(t, h, shownTextPath+"?"+shownQuery(sh.ID, 2))
	if r.Code != http.StatusOK {
		t.Fatalf("text rev 2: %d %s", r.Code, r.Body.String())
	}
	var text ShownText
	decode(t, r, &text)
	if text.Rev != 2 || text.Text != "hello again" {
		t.Errorf("text rev 2 = %+v, want the updated content", text)
	}

	badBodies := []struct {
		name, url, body string
		code            int
	}{
		{"seen unknown rev", shownSeenPath, seenBody(sh.ID, 999), http.StatusNotFound},
		{"seen unknown id", shownSeenPath, seenBody("wxyz", 2), http.StatusNotFound},
		{"seen id with slash", shownSeenPath, seenBody("ab/cd", 2), http.StatusNotFound},
		{"seen id with dots", shownSeenPath, seenBody("a.bc", 2), http.StatusNotFound},
		{"seen missing id", shownSeenPath, `{"project":"pj","rev":2}`, http.StatusBadRequest},
		{"seen bad rev", shownSeenPath, seenBody(sh.ID, 0), http.StatusBadRequest},
		{"seen missing project", shownSeenPath, `{"id":"` + sh.ID + `","rev":2}`, http.StatusBadRequest},
		{"seen unknown project", shownSeenPath, `{"project":"nope","id":"` + sh.ID + `","rev":2}`, http.StatusNotFound},
		{"delete id with slash", shownDeletePath, `{"project":"pj","ids":["ab/cd"]}`, http.StatusBadRequest},
		{"delete id with dots", shownDeletePath, `{"project":"pj","ids":["a.bc"]}`, http.StatusBadRequest},
		{"delete dotted id after a good one", shownDeletePath, `{"project":"pj","ids":["` + sh.ID + `","...."]}`, http.StatusBadRequest},
		{"delete missing ids", shownDeletePath, `{"project":"pj"}`, http.StatusBadRequest},
		{"delete empty ids", shownDeletePath, `{"project":"pj","ids":[]}`, http.StatusBadRequest},
		{"delete missing project", shownDeletePath, `{"ids":["` + sh.ID + `"]}`, http.StatusBadRequest},
		{"delete unknown project", shownDeletePath, `{"project":"nope","ids":["` + sh.ID + `"]}`, http.StatusNotFound},
	}
	for _, c := range badBodies {
		if w := post(h, c.url, c.body, DefaultListen); w.Code != c.code {
			t.Errorf("%s: %d %s, want %d", c.name, w.Code, w.Body.String(), c.code)
		}
	}
	if pages := getShownList(t, h); len(pages) != 1 || pages[0].Rev != 2 {
		t.Errorf("bad writes changed the page: %+v", pages)
	}

	if w := post(h, shownDeletePath, `{"project":"pj","ids":["wxyz"]}`, DefaultListen); w.Code != http.StatusOK {
		t.Errorf("delete an unknown valid id: %d %s, want 200 no-op", w.Code, w.Body.String())
	}
	two := putShown(t, p.Root, shownWrite(t, p.Root, "two.txt", []byte("two")), "Two", t1)
	if pages := getShownList(t, h); len(pages) != 2 {
		t.Fatalf("precondition: %+v, want two pages", pages)
	}
	// A page whose content cannot be removed is a 500 that says so, and the next read lacks it all the same.
	stuck := filepath.Join(shown.Dir(p.Root), two.ID+".9")
	if err := os.Mkdir(stuck, 0o755); err != nil {
		t.Fatal(err)
	}
	shownWrite(t, stuck, "in", nil)
	if w := post(h, shownDeletePath, `{"project":"pj","ids":["`+two.ID+`"]}`, DefaultListen); w.Code != http.StatusInternalServerError ||
		!strings.Contains(w.Body.String(), two.ID+".9") {
		t.Errorf("delete with a file that stays: %d %s, want 500 naming it", w.Code, w.Body.String())
	}
	if pages := getShownList(t, h); len(pages) != 1 || pages[0].ID != sh.ID {
		t.Errorf("after a delete that failed in part: %+v, want %s alone", pages, sh.ID)
	}
	three := putShown(t, p.Root, shownWrite(t, p.Root, "three.txt", []byte("three")), "Three", t1)
	if e := shownProjectsEntry(t, h); e.ShownNew != 2 {
		t.Fatalf("precondition: shown_new = %d, want 2", e.ShownNew)
	}
	if w := post(h, shownDeletePath, `{"project":"pj","ids":["`+sh.ID+`","`+three.ID+`"]}`, DefaultListen); w.Code != http.StatusOK {
		t.Fatalf("POST %s: %d %s", shownDeletePath, w.Code, w.Body.String())
	}
	if pages := getShownList(t, h); len(pages) != 0 {
		t.Errorf("after delete: %+v, want no pages", pages)
	}
	if r := get(t, h, shownTextPath+"?"+shownQuery(sh.ID, 2)); r.Code != http.StatusNotFound {
		t.Errorf("text after delete: %d, want 404", r.Code)
	}
	if r := get(t, h, shownImagePath+"?"+shownQuery(sh.ID, 2)); r.Code != http.StatusNotFound {
		t.Errorf("image after delete: %d, want 404", r.Code)
	}
	if e := shownProjectsEntry(t, h); e.ShownNew != 0 {
		t.Errorf("/api/projects shown_new = %d after delete, want 0", e.ShownNew)
	}
	if calls := spy.all(); len(calls) != 0 {
		t.Errorf("the shown writes asked serve %+v, want none", calls)
	}
}

// The list cache: an unchanged folder whose modification time is at least two seconds old is not read again; a new
// show or a changed modification time is seen at the next read; a folder under two seconds old is read again even
// when its time is unchanged.
func TestShownListCache(t *testing.T) {
	t.Run("an unchanged old folder is not read again", func(t *testing.T) {
		p, _, s := fixture(t)
		now := time.Unix(1_700_000_000, 0)
		s.clock = func() time.Time { return now }
		file := shownWrite(t, p.Root, "notes.txt", []byte("hello"))
		sh := putShown(t, p.Root, file, "Old", now)
		dir := shown.Dir(p.Root)
		old := now.Add(-time.Hour)
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
		h := s.Handler()
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].Title != "Old" {
			t.Fatalf("first read = %+v, want the Old page", pages)
		}
		before, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		retitleShown(t, p.Root, sh.ID, "New")
		after, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !after.ModTime().Equal(before.ModTime()) {
			t.Fatal("precondition: rewriting a record in place changed the folder's time")
		}
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].Title != "Old" {
			t.Errorf("an unchanged old folder was read again: %+v, want the cached Old title", pages)
		}
		changed := now.Add(-2 * time.Hour)
		if err := os.Chtimes(dir, changed, changed); err != nil {
			t.Fatal(err)
		}
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].Title != "New" {
			t.Errorf("a changed folder time was not read: %+v, want the New title", pages)
		}
	})

	t.Run("a recent folder is read again until it is old", func(t *testing.T) {
		p, _, s := fixture(t)
		now := time.Unix(1_700_000_000, 0)
		s.clock = func() time.Time { return now }
		file := shownWrite(t, p.Root, "notes.txt", []byte("hello"))
		sh := putShown(t, p.Root, file, "Old", now)
		dir := shown.Dir(p.Root)
		recent := now.Add(-time.Second)
		if err := os.Chtimes(dir, recent, recent); err != nil {
			t.Fatal(err)
		}
		h := s.Handler()
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].Title != "Old" {
			t.Fatalf("first read = %+v, want the Old page", pages)
		}
		before, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		retitleShown(t, p.Root, sh.ID, "New")
		after, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if !after.ModTime().Equal(before.ModTime()) {
			t.Fatal("precondition: rewriting a record in place changed the folder's time")
		}
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].Title != "New" {
			t.Errorf("a folder under two seconds old was not read again: %+v, want the New title", pages)
		}
		retitleShown(t, p.Root, sh.ID, "Newer")
		now = now.Add(3 * time.Second)
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].Title != "Newer" {
			t.Errorf("a folder whose cached read was under two seconds old was not read again: %+v, want the Newer title", pages)
		}
		retitleShown(t, p.Root, sh.ID, "Not read")
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].Title != "Newer" {
			t.Errorf("a folder read at least two seconds after its time was read again: %+v, want the cached Newer title", pages)
		}
	})

	t.Run("a new show is seen at the next read", func(t *testing.T) {
		p, _, s := fixture(t)
		now := time.Unix(1_700_000_000, 0)
		s.clock = func() time.Time { return now }
		first := putShown(t, p.Root, shownWrite(t, p.Root, "one.txt", []byte("one")), "One", now)
		dir := shown.Dir(p.Root)
		old := now.Add(-time.Hour)
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
		h := s.Handler()
		if pages := getShownList(t, h); len(pages) != 1 || pages[0].ID != first.ID {
			t.Fatalf("first read = %+v, want only %s", pages, first.ID)
		}
		second := putShown(t, p.Root, shownWrite(t, p.Root, "two.txt", []byte("two")), "Two", now.Add(time.Second))
		pages := getShownList(t, h)
		if len(pages) != 2 || pages[0].ID != second.ID || pages[1].ID != first.ID {
			t.Errorf("after a new show: %+v, want %s then %s", pages, second.ID, first.ID)
		}
	})
}
