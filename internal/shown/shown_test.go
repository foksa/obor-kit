package shown

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func write(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func sized(t *testing.T, path string, size int64, head []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(head) > 0 {
		if _, err := f.Write(head); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	jpegBytes = append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), make([]byte, 32)...)
)

// Every refusal is one line naming the rule, limit or kind, and leaves no record: each name rule, a symlink to a
// secret, a folder, a FIFO, one byte over each limit, a PNG name with JPEG bytes, a binary file and a missing file.
func TestPutRefusals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, want string
		make       func(t *testing.T, root string) string
	}{
		{".env", "name .env", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, ".env"), []byte("SECRET=1\n"))
		}},
		{".env.local", "name .env.*", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, ".env.local"), []byte("SECRET=1\n"))
		}},
		{".pem", "name *.pem", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "cert.pem"), []byte("pem"))
		}},
		{".key", "name *.key", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "server.key"), []byte("key"))
		}},
		{".netrc", "name .netrc", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, ".netrc"), []byte("machine x\n"))
		}},
		{"id_rsa", "name id_rsa*", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "id_rsa"), []byte("key"))
		}},
		{"id_rsa.pub", "name id_rsa*", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "id_rsa.pub"), []byte("key"))
		}},
		{"id_ed25519", "name id_ed25519*", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "id_ed25519"), []byte("key"))
		}},
		{"auth.json", "name auth.json", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "auth.json"), []byte("{}"))
		}},
		{"credentials", "name credentials*", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "credentials.json"), []byte("{}"))
		}},
		{"symlink to .env", "name .env", func(t *testing.T, root string) string {
			secret := write(t, filepath.Join(root, ".env"), []byte("SECRET=1\n"))
			link := filepath.Join(root, "notes.txt")
			if err := os.Symlink(secret, link); err != nil {
				t.Fatal(err)
			}
			return link
		}},
		{"folder", "not a regular file", func(t *testing.T, root string) string {
			dir := filepath.Join(root, "folder")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			return dir
		}},
		{"fifo", "not a regular file", func(t *testing.T, root string) string {
			path := filepath.Join(root, "pipe")
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			return path
		}},
		{"image over 20 MB", "20 MB", func(t *testing.T, root string) string {
			return sized(t, filepath.Join(root, "big.png"), maxImage+1, []byte("\x89PNG\r\n\x1a\n"))
		}},
		{"text over 2 MB", "2 MB", func(t *testing.T, root string) string {
			return sized(t, filepath.Join(root, "big.txt"), maxText+1, []byte("text"))
		}},
		{"markdown over 2 MB", "2 MB", func(t *testing.T, root string) string {
			return sized(t, filepath.Join(root, "big.md"), maxText+1, []byte("# big\n"))
		}},
		{"PNG name with JPEG bytes", "image/jpeg", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "shot.png"), jpegBytes)
		}},
		{"binary file", "UTF-8", func(t *testing.T, root string) string {
			return write(t, filepath.Join(root, "blob.txt"), []byte{0xff, 0xfe, 0xfd, 0x00})
		}},
		{"missing file", "no such file", func(t *testing.T, root string) string {
			return filepath.Join(root, "missing.txt")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			file := c.make(t, root)
			_, err := Put(root, Show{File: file, Agent: "ag", Task: "T-01"}, time.Unix(1_700_000_000, 0))
			if err == nil {
				t.Fatal("Put accepted a file it must refuse")
			}
			if strings.Contains(err.Error(), "\n") {
				t.Errorf("refusal is not one line: %q", err.Error())
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("refusal %q lacks %q", err.Error(), c.want)
			}
			if list, lerr := List(root); lerr != nil || len(list) != 0 {
				t.Errorf("a refused show left pages %v (err %v)", list, lerr)
			}
		})
	}
}

// The secret rule table: every name rule, the folder rules (as written and through a symlink), the files, the
// allowed .env examples and ordinary files outside the secret folders. TestPutRefusals also checks the refusal of
// the name rules it names.
func TestSecretRules(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	dotfiles := filepath.Join(home, "dotfiles")
	realAws := filepath.Join(dotfiles, "aws")
	if err := os.MkdirAll(realAws, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realAws, filepath.Join(home, ".aws")); err != nil {
		t.Fatal(err)
	}
	realSettings := filepath.Join(dotfiles, "settings.json")
	write(t, realSettings, []byte("{}"))
	if err := os.MkdirAll(filepath.Join(home, ".obor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realSettings, filepath.Join(home, ".obor", "settings.json")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		path   string
		want   string
		secret bool
	}{
		{".env.example", filepath.Join(home, "work", ".env.example"), "", false},
		{".env.sample", filepath.Join(home, "work", ".env.sample"), "", false},
		{".env.template", filepath.Join(home, "work", ".env.template"), "", false},
		{"ssh folder", filepath.Join(home, ".ssh", "config"), "folder ~/.ssh", true},
		{"aws folder", filepath.Join(home, ".aws", "config"), "folder ~/.aws", true},
		{"symlinked secret folder", filepath.Join(realAws, "config"), "folder ~/.aws", true},
		{"gnupg folder", filepath.Join(home, ".gnupg", "pubring.kbx"), "folder ~/.gnupg", true},
		{"config folder", filepath.Join(home, ".config", "app", "settings.json"), "folder ~/.config", true},
		{"codex folder", filepath.Join(home, ".codex", "config.toml"), "folder ~/.codex", true},
		{"claude folder", filepath.Join(home, ".claude", "settings.json"), "folder ~/.claude", true},
		{"plugins folder", filepath.Join(home, ".obor", "plugins", "x.json"), "folder ~/.obor/plugins", true},
		{"obor settings", filepath.Join(home, ".obor", "settings.json"), "file ~/.obor/settings.json", true},
		{"symlinked settings", realSettings, "file ~/.obor/settings.json", true},
		{"obor other", filepath.Join(home, ".obor", "settings.json.bak"), "", false},
		{"ordinary", filepath.Join(home, "work", "notes.txt"), "", false},
		{"prod.env", filepath.Join(home, "work", "prod.env"), "name *.env", true},
		{".envrc", filepath.Join(home, "work", ".envrc"), "name .envrc", true},
		{".dev.vars", filepath.Join(home, "work", ".dev.vars"), "name .dev.vars", true},
		{".npmrc", filepath.Join(home, "work", ".npmrc"), "name .npmrc", true},
		{".pypirc", filepath.Join(home, "work", ".pypirc"), "name .pypirc", true},
		{".git-credentials", filepath.Join(home, "work", ".git-credentials"), "name .git-credentials", true},
		{".pgpass", filepath.Join(home, "work", ".pgpass"), "name .pgpass", true},
		{"id_ecdsa", filepath.Join(home, "work", "id_ecdsa"), "name id_ecdsa*", true},
		{"id_dsa", filepath.Join(home, "work", "id_dsa"), "name id_dsa*", true},
		{"cert.p12", filepath.Join(home, "work", "cert.p12"), "name *.p12", true},
		{"cert.pfx", filepath.Join(home, "work", "cert.pfx"), "name *.pfx", true},
		{"prod.tfstate", filepath.Join(home, "work", "prod.tfstate"), "name *.tfstate", true},
		{"client_secret.json", filepath.Join(home, "work", "client_secret.json"), "name client_secret*", true},
		{"service-account.json", filepath.Join(home, "work", "service-account.json"), "name service-account*", true},
		{"docker folder", filepath.Join(home, ".docker", "config.json"), "folder ~/.docker", true},
		{"kube folder", filepath.Join(home, ".kube", "config"), "folder ~/.kube", true},
		{"gemini folder", filepath.Join(home, ".gemini", "settings.json"), "folder ~/.gemini", true},
		{"claude json file", filepath.Join(home, ".claude.json"), "file ~/.claude.json", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			rule, got := secretRule(c.path, home)
			if got != c.secret || rule != c.want {
				t.Errorf("secretRule(%s, %s) = %q, %v; want %q, %v", c.path, home, rule, got, c.want, c.secret)
			}
		})
	}
}

// The title: --title wins, else markdown's first "#" heading (outside code fences) or HTML's <title>, else the file
// name the agent gave; control characters out and at most 200 characters.
func TestPutTitles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file, content, title, want, kind string
		data                                   []byte
	}{
		{"title flag wins", "draft.md", "# Heading\n", "Given", "Given", "markdown", nil},
		{"markdown heading", "draft.md", "intro\n# First heading\n# Second\n", "", "First heading", "markdown", nil},
		{"markdown fence ignored", "draft.md", "```\n# not a heading\n```\n# real\n", "", "real", "markdown", nil},
		{"markdown no heading", "draft.md", "just text\n", "", "draft.md", "markdown", nil},
		{"html title", "page.html", "<html><head><title> My &amp; Page </title></head></html>", "", "My & Page", "html", nil},
		{"html htm no title", "page.htm", "<p>hi</p>", "", "page.htm", "html", nil},
		{"text file name", "notes.txt", "hello", "", "notes.txt", "text", nil},
		{"image file name", "shot.png", "", "", "shot.png", "image", pngBytes},
		{"control chars out", "notes.txt", "hello", " a\x00b\nc ", "abc", "text", nil},
		{"long title capped", "notes.txt", "hello", strings.Repeat("x", 250), strings.Repeat("x", 200), "text", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			data := c.data
			if data == nil {
				data = []byte(c.content)
			}
			file := write(t, filepath.Join(root, c.file), data)
			sh, err := Put(root, Show{File: file, Title: c.title, Agent: "ag", Task: "T-01"}, time.Unix(1_700_000_000, 0))
			if err != nil {
				t.Fatalf("Put: %v", err)
			}
			if sh.Title != c.want {
				t.Errorf("title %q, want %q", sh.Title, c.want)
			}
			if sh.Kind != c.kind {
				t.Errorf("kind %q, want %q", sh.Kind, c.kind)
			}
			if list, err := List(root); err != nil || len(list) != 1 || list[0].Title != c.want {
				t.Errorf("List = %v (err %v), want one page titled %q", list, err, c.want)
			}
		})
	}
}

// Put derives the title from the content when it was not given, and keeps the old title only when it was given
// with --title: derived then derived follows the content, given then none is kept, derived then given and given
// then given take the new title; for markdown and HTML.
func TestPutTitleFollowsContent(t *testing.T) {
	t.Parallel()
	md := func(title string) string { return "# " + title + "\nbody\n" }
	page := func(title string) string {
		return "<html><head><title>" + title + "</title></head></html>"
	}
	titleGiven := func(t *testing.T, root, id string) bool {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(Dir(root), id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var rec map[string]any
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		v, ok := rec["title_given"]
		if !ok {
			t.Fatalf("record has no title_given: %s", raw)
		}
		b, ok := v.(bool)
		if !ok {
			t.Fatalf("record title_given = %v, want a bool", v)
		}
		return b
	}
	for _, c := range []struct {
		name                    string
		file                    string
		first, second           string
		firstTitle, secondTitle string
		want                    string
		firstGiven, secondGiven bool
	}{
		{"markdown derived then derived", "draft.md", md("First"), md("Second"), "", "", "Second", false, false},
		{"markdown given then none", "draft.md", md("First"), md("Second"), "Given", "", "Given", true, true},
		{"markdown derived then given", "draft.md", md("First"), md("Second"), "", "Given", "Given", false, true},
		{"markdown given then given", "draft.md", md("First"), md("Second"), "One", "Two", "Two", true, true},
		{"html derived then derived", "page.html", page("First"), page("Second"), "", "", "Second", false, false},
		{"html given then none", "page.html", page("First"), page("Second"), "Given", "", "Given", true, true},
		{"html derived then given", "page.html", page("First"), page("Second"), "", "Given", "Given", false, true},
		{"html given then given", "page.html", page("First"), page("Second"), "One", "Two", "Two", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			file := write(t, filepath.Join(root, c.file), []byte(c.first))
			first, err := Put(root, Show{File: file, Title: c.firstTitle, Agent: "ag", Task: "T-01"}, time.Unix(1_700_000_000, 0))
			if err != nil {
				t.Fatalf("first Put: %v", err)
			}
			wantFirst := c.firstTitle
			if wantFirst == "" {
				wantFirst = "First"
			}
			if first.Rev != 1 || first.Title != wantFirst {
				t.Fatalf("first Put = %+v, want rev 1 titled %q", first, wantFirst)
			}
			if got := titleGiven(t, root, first.ID); got != c.firstGiven {
				t.Errorf("title_given after first Put = %v, want %v", got, c.firstGiven)
			}
			write(t, file, []byte(c.second))
			second, err := Put(root, Show{File: file, Title: c.secondTitle, Agent: "ag", Task: "T-01"}, time.Unix(1_700_000_600, 0))
			if err != nil {
				t.Fatalf("second Put: %v", err)
			}
			if second.ID != first.ID || second.Rev != 2 {
				t.Fatalf("second Put = %+v, want page %s rev 2", second, first.ID)
			}
			if second.Title != c.want {
				t.Errorf("second Put title %q, want %q", second.Title, c.want)
			}
			if got := titleGiven(t, root, first.ID); got != c.secondGiven {
				t.Errorf("title_given after second Put = %v, want %v", got, c.secondGiven)
			}
			if list, err := List(root); err != nil || len(list) != 1 || list[0].Title != c.want {
				t.Errorf("List = %+v (err %v), want one page titled %q", list, err, c.want)
			}
		})
	}
}

// An image keeps the type its given name had, not the resolved path's extension: a symlink to an extensionless file
// and to a file with another image extension, a first show and an update of the same page; the resolved path stays
// the path and the key of the same file; another kind stores no image type.
func TestPutImageType(t *testing.T) {
	t.Parallel()
	t1 := time.Unix(1_700_000_000, 0)
	diskRecord := func(t *testing.T, root, id string) map[string]any {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(Dir(root), id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var rec map[string]any
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		return rec
	}

	root := t.TempDir()
	target := write(t, filepath.Join(root, "source", "image"), pngBytes)
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "diagram.png")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	first, err := Put(root, Show{File: link, Agent: "ag", Task: "T-01"}, t1)
	if err != nil {
		t.Fatalf("Put extensionless target: %v", err)
	}
	if first.Kind != "image" || first.ImageType != "image/png" || first.Path != resolved || first.Rev != 1 {
		t.Errorf("first Put = %+v, want image/png at %s rev 1", first, resolved)
	}
	if rec := diskRecord(t, root, first.ID); rec["image_type"] != "image/png" {
		t.Errorf("record image_type = %v, want image/png", rec["image_type"])
	}
	// The same resolved path shown by another image name updates the page and its type.
	write(t, target, jpegBytes)
	jpg := filepath.Join(root, "photo.jpg")
	if err := os.Symlink(target, jpg); err != nil {
		t.Fatal(err)
	}
	second, err := Put(root, Show{File: jpg, Agent: "ag", Task: "T-01"}, t1.Add(time.Second))
	if err != nil {
		t.Fatalf("Put update: %v", err)
	}
	if second.ID != first.ID || second.Rev != 2 || second.Path != resolved || second.ImageType != "image/jpeg" {
		t.Errorf("update Put = %+v, want page %s rev 2 image/jpeg at %s", second, first.ID, resolved)
	}
	if rec := diskRecord(t, root, second.ID); rec["image_type"] != "image/jpeg" {
		t.Errorf("updated record image_type = %v, want image/jpeg", rec["image_type"])
	}
	list, err := List(root)
	if err != nil || len(list) != 1 || list[0].Rev != 2 || list[0].ImageType != "image/jpeg" {
		t.Errorf("List = %+v (err %v), want one page rev 2 image/jpeg", list, err)
	}
	f, open, err := Open(root, first.ID, 2)
	if err != nil {
		t.Fatalf("Open rev 2: %v", err)
	}
	f.Close()
	if open.ImageType != "image/jpeg" {
		t.Errorf("Open image type %q, want image/jpeg", open.ImageType)
	}

	other := t.TempDir()
	otherTarget := write(t, filepath.Join(other, "source", "shot.jpg"), pngBytes)
	otherResolved, err := filepath.EvalSymlinks(otherTarget)
	if err != nil {
		t.Fatal(err)
	}
	otherLink := filepath.Join(other, "diagram.png")
	if err := os.Symlink(otherTarget, otherLink); err != nil {
		t.Fatal(err)
	}
	sh, err := Put(other, Show{File: otherLink, Agent: "ag", Task: "T-01"}, t1)
	if err != nil {
		t.Fatalf("Put another extension: %v", err)
	}
	if sh.Kind != "image" || sh.ImageType != "image/png" || sh.Path != otherResolved {
		t.Errorf("Put another extension = %+v, want image/png at %s", sh, otherResolved)
	}
	if rec := diskRecord(t, other, sh.ID); rec["image_type"] != "image/png" {
		t.Errorf("record image_type = %v, want image/png", rec["image_type"])
	}
}

// The same resolved path and task update one page: rev + 1, shown kept, updated now, the title given before kept
// without --title (a new --title replaces it); the same path in another task is another page; a symlink to the same
// file is the same page; the old content goes; Open returns only the current revision.
func TestPutSameFileAndTask(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := write(t, filepath.Join(root, "draft.md"), []byte("# Heading\nbody\n"))
	resolved, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Unix(1_700_000_000, 0)
	a, err := Put(root, Show{File: file, Title: "Given", Agent: "ag1", Task: "T-01"}, t1)
	if err != nil {
		t.Fatal(err)
	}
	if a.Rev != 1 || a.Title != "Given" || a.Path != resolved || a.Kind != "markdown" || a.Bytes != int64(len("# Heading\nbody\n")) {
		t.Fatalf("first Put = %+v", a)
	}
	if a.Shown != t1.Unix() || a.Updated != t1.Unix() || a.SeenRev != 0 {
		t.Errorf("first Put times/seen = %d/%d/%d, want %d", a.Shown, a.Updated, a.SeenRev, t1.Unix())
	}
	if !validID(a.ID) {
		t.Errorf("id %q is not 4 characters of the alphabet", a.ID)
	}
	if err := Seen(root, a.ID, 1); err != nil {
		t.Fatal(err)
	}
	// The record on disk holds no seen_rev (the .seen file does) and names the content's size.
	raw, err := os.ReadFile(filepath.Join(Dir(root), a.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if _, ok := disk["seen_rev"]; ok {
		t.Errorf("record on disk names seen_rev: %s", raw)
	}
	for _, key := range []string{"id", "kind", "title", "title_given", "path", "agent", "task", "shown", "updated", "rev", "bytes"} {
		if _, ok := disk[key]; !ok {
			t.Errorf("record on disk lacks %q: %s", key, raw)
		}
	}
	if _, ok := disk["image_type"]; ok {
		t.Errorf("non-image record on disk names image_type: %s", raw)
	}

	b, err := Put(root, Show{File: file, Agent: "ag2", Task: "T-01"}, t1.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != a.ID || b.Rev != 2 || b.Title != "Given" || b.Shown != a.Shown ||
		b.Updated != t1.Add(10*time.Second).Unix() || b.Agent != "ag2" {
		t.Errorf("second Put = %+v, want the same page rev 2 with the title kept", b)
	}
	dir := Dir(root)
	if _, err := os.Stat(filepath.Join(dir, a.ID+".1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old content %s.1 still exists (err %v)", a.ID, err)
	}
	f, sh, err := Open(root, a.ID, 2)
	if err != nil {
		t.Fatalf("Open rev 2: %v", err)
	}
	got := make([]byte, 64)
	n, _ := f.Read(got)
	f.Close()
	if string(got[:n]) != "# Heading\nbody\n" || sh.Rev != 2 || sh.Title != "Given" || sh.SeenRev != 1 {
		t.Errorf("Open rev 2 = %+v content %q", sh, got[:n])
	}
	if _, _, err := Open(root, a.ID, 1); !errors.Is(err, ErrNone) {
		t.Errorf("Open rev 1: err %v, want ErrNone", err)
	}

	c, err := Put(root, Show{File: file, Title: "New title", Agent: "ag1", Task: "T-01"}, t1.Add(20*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != a.ID || c.Rev != 3 || c.Title != "New title" {
		t.Errorf("third Put = %+v, want same page rev 3 with the new title", c)
	}

	// Another task is another page for the same path, with its own derived title.
	d, err := Put(root, Show{File: file, Agent: "ag1", Task: "T-02"}, t1.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if d.ID == a.ID || d.Rev != 1 || d.Title != "Heading" || d.Task != "T-02" {
		t.Errorf("another task Put = %+v, want a new page rev 1 titled Heading", d)
	}

	// A symlink to the same file resolves to the same page.
	alias := filepath.Join(root, "alias.md")
	if err := os.Symlink(file, alias); err != nil {
		t.Fatal(err)
	}
	e, err := Put(root, Show{File: alias, Agent: "ag1", Task: "T-01"}, t1.Add(40*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != a.ID || e.Rev != 4 || e.Path != resolved {
		t.Errorf("symlink Put = %+v, want page %s rev 4 at the resolved path", e, a.ID)
	}

	list, err := List(root)
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %v (err %v), want 2 pages", list, err)
	}
	if list[0].ID != a.ID || list[0].Updated != t1.Add(40*time.Second).Unix() || list[1].ID != d.ID {
		t.Errorf("List = %+v, want the last shown first", list)
	}
}

// Two Put at once serialize on the folder's lock: the same file gets rev 1 and rev 2 of one page, two files get two
// pages and two ids.
func TestPutConcurrent(t *testing.T) {
	t.Parallel()
	t.Run("same file", func(t *testing.T) {
		root := t.TempDir()
		file := write(t, filepath.Join(root, "a.txt"), []byte("hello"))
		var wg sync.WaitGroup
		start := make(chan struct{})
		res := make([]Shown, 2)
		errs := make([]error, 2)
		for i := range res {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				res[i], errs[i] = Put(root, Show{File: file, Agent: "ag", Task: "T-01"}, time.Unix(1_700_000_000, 0))
			}(i)
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("Put %d: %v", i, err)
			}
		}
		if res[0].ID != res[1].ID {
			t.Fatalf("two ids for one file: %q and %q", res[0].ID, res[1].ID)
		}
		revs := []int{res[0].Rev, res[1].Rev}
		slices.Sort(revs)
		if !slices.Equal(revs, []int{1, 2}) {
			t.Errorf("revs %v, want 1 and 2", revs)
		}
		list, err := List(root)
		if err != nil || len(list) != 1 || list[0].Rev != 2 {
			t.Errorf("List = %v (err %v), want one page rev 2", list, err)
		}
		f, _, err := Open(root, res[0].ID, 2)
		if err != nil {
			t.Fatalf("Open rev 2: %v", err)
		}
		f.Close()
	})
	t.Run("different files", func(t *testing.T) {
		root := t.TempDir()
		files := []string{
			write(t, filepath.Join(root, "a.txt"), []byte("a")),
			write(t, filepath.Join(root, "b.txt"), []byte("b")),
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		res := make([]Shown, 2)
		errs := make([]error, 2)
		for i := range res {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				res[i], errs[i] = Put(root, Show{File: files[i], Agent: "ag", Task: "T-01"}, time.Unix(1_700_000_000, 0))
			}(i)
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("Put %d: %v", i, err)
			}
		}
		if res[0].ID == res[1].ID {
			t.Errorf("two files share id %q", res[0].ID)
		}
		if list, err := List(root); err != nil || len(list) != 2 {
			t.Errorf("List = %v (err %v), want 2 pages", list, err)
		}
	})
}

// What each crash point leaves: before the content rename (a temp file only), after it (content no record names),
// after the record rename (the old content still there) and after a record that does not parse or names nothing;
// List and Open still answer right at each point.
func TestCrashPointsAndReadersTrustNoRecord(t *testing.T) {
	t.Parallel()
	dirOf := func(t *testing.T) (root, dir string) {
		root = t.TempDir()
		dir = Dir(root)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return root, dir
	}
	writeRecord := func(t *testing.T, dir, id string, rec record, content []byte) {
		t.Helper()
		b, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, id+".json"), b)
		if content != nil {
			write(t, filepath.Join(dir, id+"."+strconv.Itoa(rec.Rev)), content)
		}
	}
	rec := func(id, title string, rev int, bytes int64) record {
		return record{ID: id, Kind: "text", Title: title, Path: "/tmp/x.txt", Agent: "ag", Task: "T-01",
			Shown: 100, Updated: 100 + int64(rev), Rev: rev, Bytes: bytes}
	}
	openData := func(t *testing.T, root, id string, rev int) string {
		t.Helper()
		f, _, err := Open(root, id, rev)
		if err != nil {
			t.Fatalf("Open(%s, %d): %v", id, rev, err)
		}
		defer f.Close()
		b := make([]byte, 64)
		n, _ := f.Read(b)
		return string(b[:n])
	}

	t.Run("temp file only", func(t *testing.T) {
		root, dir := dirOf(t)
		write(t, filepath.Join(dir, ".obor-tmp-abc"), []byte("new content"))
		if list, err := List(root); err != nil || len(list) != 0 {
			t.Errorf("List = %v (err %v), want none", list, err)
		}
		if _, _, err := Open(root, "abcd", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open: err %v, want ErrNone", err)
		}
	})

	t.Run("content renamed, no record", func(t *testing.T) {
		root, dir := dirOf(t)
		write(t, filepath.Join(dir, "abcd.1"), []byte("content"))
		if list, err := List(root); err != nil || len(list) != 0 {
			t.Errorf("List = %v (err %v), want none", list, err)
		}
		if _, _, err := Open(root, "abcd", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open: err %v, want ErrNone", err)
		}
	})

	t.Run("new content before the record commit", func(t *testing.T) {
		root, dir := dirOf(t)
		writeRecord(t, dir, "abcd", rec("abcd", "Old", 1, 3), []byte("old"))
		write(t, filepath.Join(dir, "abcd.2"), []byte("new"))
		list, err := List(root)
		if err != nil || len(list) != 1 || list[0].Rev != 1 || list[0].Title != "Old" || list[0].Bytes != 3 {
			t.Fatalf("List = %+v (err %v), want the old rev 1", list, err)
		}
		if got := openData(t, root, "abcd", 1); got != "old" {
			t.Errorf("Open rev 1 = %q, want old", got)
		}
		if _, _, err := Open(root, "abcd", 2); !errors.Is(err, ErrNone) {
			t.Errorf("Open rev 2: err %v, want ErrNone (the record names rev 1)", err)
		}
	})

	t.Run("record committed, old content not removed", func(t *testing.T) {
		root, dir := dirOf(t)
		writeRecord(t, dir, "abcd", rec("abcd", "New", 2, 3), []byte("new"))
		write(t, filepath.Join(dir, "abcd.1"), []byte("old"))
		list, err := List(root)
		if err != nil || len(list) != 1 || list[0].Rev != 2 || list[0].Title != "New" || list[0].Bytes != 3 {
			t.Fatalf("List = %+v (err %v), want the new rev 2", list, err)
		}
		if got := openData(t, root, "abcd", 2); got != "new" {
			t.Errorf("Open rev 2 = %q, want new", got)
		}
		if _, _, err := Open(root, "abcd", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open rev 1: err %v, want ErrNone (the record names rev 2 only)", err)
		}
	})

	t.Run("record that does not parse", func(t *testing.T) {
		root, dir := dirOf(t)
		write(t, filepath.Join(dir, "abcd.1"), []byte("content"))
		write(t, filepath.Join(dir, "abcd.json"), []byte("{not json"))
		if list, err := List(root); err != nil || len(list) != 0 {
			t.Errorf("List = %v (err %v), want none", list, err)
		}
		if _, _, err := Open(root, "abcd", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open: err %v, want ErrNone", err)
		}
	})

	t.Run("record with another kind", func(t *testing.T) {
		root, dir := dirOf(t)
		r := rec("abcd", "Bad", 1, 3)
		r.Kind = "pdf"
		writeRecord(t, dir, "abcd", r, []byte("content"))
		if list, err := List(root); err != nil || len(list) != 0 {
			t.Errorf("List = %v (err %v), want none", list, err)
		}
		if _, _, err := Open(root, "abcd", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open: err %v, want ErrNone", err)
		}
	})

	t.Run("image record with no type", func(t *testing.T) {
		root, dir := dirOf(t)
		r := rec("abcd", "Image", 1, int64(len(pngBytes)))
		r.Kind = "image"
		writeRecord(t, dir, "abcd", r, pngBytes)
		if list, err := List(root); err != nil || len(list) != 0 {
			t.Errorf("List = %v (err %v), want none", list, err)
		}
		if _, _, err := Open(root, "abcd", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open: err %v, want ErrNone", err)
		}
	})

	t.Run("image record with another type", func(t *testing.T) {
		root, dir := dirOf(t)
		r := rec("abcd", "Image", 1, int64(len(pngBytes)))
		r.Kind = "image"
		r.ImageType = "image/tiff"
		writeRecord(t, dir, "abcd", r, pngBytes)
		if list, err := List(root); err != nil || len(list) != 0 {
			t.Errorf("List = %v (err %v), want none", list, err)
		}
		if _, _, err := Open(root, "abcd", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open: err %v, want ErrNone", err)
		}
	})

	t.Run("record naming missing content", func(t *testing.T) {
		root, dir := dirOf(t)
		writeRecord(t, dir, "abcd", rec("abcd", "Gone", 3, 3), nil)
		if list, err := List(root); err != nil || len(list) != 0 {
			t.Errorf("List = %v (err %v), want none", list, err)
		}
		if _, _, err := Open(root, "abcd", 3); !errors.Is(err, ErrNone) {
			t.Errorf("Open: err %v, want ErrNone", err)
		}
	})

	t.Run("records of several images", func(t *testing.T) {
		svg := Image{Type: "image/svg+xml", Path: "/tmp/a.svg"}
		tiff := Image{Type: "image/tiff", Path: "/tmp/a.tiff"}
		for _, c := range []struct {
			name     string
			images   []Image
			contents int // the content files there
			want     int // the pages listed
		}{
			{"whole", []Image{svg, svg}, 2, 1},
			{"the last content missing", []Image{svg, svg}, 1, 0},
			{"one of another type", []Image{svg, tiff}, 2, 0},
			{"one image alone", []Image{svg}, 1, 0},
			{"more than a page takes", slices.Repeat([]Image{svg}, maxImages+1), maxImages + 1, 0},
		} {
			root, dir := dirOf(t)
			r := rec("abcd", "Several", 1, 99999)
			r.Kind, r.Images = "images", c.images
			writeRecord(t, dir, "abcd", r, nil)
			for n := 1; n <= c.contents; n++ {
				write(t, filepath.Join(dir, "abcd.1."+strconv.Itoa(n)), []byte("hello"))
			}
			list, err := List(root)
			if err != nil || len(list) != c.want {
				t.Errorf("%s: List = %+v (err %v), want %d pages", c.name, list, err, c.want)
			}
			if c.want == 1 && len(list) == 1 && (list[0].Bytes != 10 || list[0].Images[1].Bytes != 5) {
				t.Errorf("%s: sizes %d and %d, want the contents' 10 and 5", c.name, list[0].Bytes, list[0].Images[1].Bytes)
			}
			if f, _, err := OpenImage(root, "abcd", 1, 1); (err == nil) != (c.want == 1) {
				t.Errorf("%s: OpenImage: err %v, want a page's image only", c.name, err)
			} else if err == nil {
				f.Close()
			}
		}
	})

	t.Run("size is the content's", func(t *testing.T) {
		root, dir := dirOf(t)
		writeRecord(t, dir, "abcd", rec("abcd", "Sized", 4, 99999), []byte("hello"))
		list, err := List(root)
		if err != nil || len(list) != 1 || list[0].Bytes != 5 {
			t.Fatalf("List = %+v (err %v), want bytes 5 from the content", list, err)
		}
		f, sh, err := Open(root, "abcd", 4)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		if sh.Bytes != 5 {
			t.Errorf("Open bytes %d, want 5", sh.Bytes)
		}
	})

	t.Run("id is the file name", func(t *testing.T) {
		root, dir := dirOf(t)
		r := rec("zzzz", "Misnamed", 1, 5)
		writeRecord(t, dir, "wxyz", r, []byte("hello"))
		write(t, filepath.Join(dir, "ABCD.1"), []byte("hello"))
		write(t, filepath.Join(dir, "ABCD.json"), []byte(`{"kind":"text","rev":1}`))
		list, err := List(root)
		if err != nil || len(list) != 1 || list[0].ID != "wxyz" {
			t.Fatalf("List = %+v (err %v), want only the id wxyz", list, err)
		}
		if got := openData(t, root, "wxyz", 1); got != "hello" {
			t.Errorf("Open(wxyz, 1) = %q, want hello", got)
		}
		if _, _, err := Open(root, "zzzz", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open(zzzz, 1): err %v, want ErrNone", err)
		}
		if _, _, err := Open(root, "ABCD", 1); !errors.Is(err, ErrNone) {
			t.Errorf("Open(ABCD, 1): err %v, want ErrNone (not its alphabet)", err)
		}
	})
}

// files are the names in root's shown folder but the lock's.
func files(t *testing.T, root string) []string {
	t.Helper()
	ents, err := os.ReadDir(Dir(root))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		if e.Name() != "lock" {
			names = append(names, e.Name())
		}
	}
	return names
}

// Several images are one page: listed with its images in the order given, each opened by its number, named after the
// first and how many more, deleted with no file left. The same call again is another page, and one of the files shown
// alone is its own page, updated alone.
func TestPutImages(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	at := time.Unix(1_700_000_000, 0)
	b := write(t, filepath.Join(root, "b.png"), pngBytes)
	a := write(t, filepath.Join(root, "a.jpg"), jpegBytes)
	c := write(t, filepath.Join(root, "c.svg"), []byte("<svg/>"))
	contents := [][]byte{pngBytes, jpegBytes, []byte("<svg/>")}
	several := Show{File: b, More: []string{a, c}, Agent: "ag", Task: "T-01"}
	put := func(s Show) Shown {
		t.Helper()
		sh, err := Put(root, s, at)
		if err != nil {
			t.Fatalf("Put %+v: %v", s, err)
		}
		return sh
	}

	first := put(several)
	total := int64(len(pngBytes) + len(jpegBytes) + len("<svg/>"))
	if first.Kind != "images" || first.Title != "b.png and 2 more" || first.Path != "" || first.Rev != 1 || first.Bytes != total ||
		first.Agent != "ag" || first.Task != "T-01" {
		t.Errorf("Put = %+v, want an images page, b.png and 2 more, rev 1, %d bytes", first, total)
	}
	var types, names []string
	for i, im := range first.Images {
		types, names = append(types, im.Type), append(names, filepath.Base(im.Path))
		f, opened, err := OpenImage(root, first.ID, 1, i+1)
		if err != nil {
			t.Fatalf("OpenImage %d: %v", i+1, err)
		}
		got, err := io.ReadAll(f)
		f.Close()
		if err != nil || !slices.Equal(got, contents[i]) || opened != im || im.Bytes != int64(len(contents[i])) {
			t.Errorf("image %d = %d bytes of %+v (err %v), want the %d of %+v", i+1, len(got), opened, err, len(contents[i]), im)
		}
	}
	if !slices.Equal(types, []string{"image/png", "image/jpeg", "image/svg+xml"}) || !slices.Equal(names, []string{"b.png", "a.jpg", "c.svg"}) {
		t.Errorf("images %v %v, want them in the order given", names, types)
	}
	if list, err := List(root); err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], first) {
		t.Errorf("List = %+v (err %v), want Put's page %+v", list, err, first)
	}
	for _, c := range []struct{ rev, n int }{{1, 0}, {1, -1}, {1, 4}, {2, 1}} {
		if _, _, err := OpenImage(root, first.ID, c.rev, c.n); !errors.Is(err, ErrNone) {
			t.Errorf("OpenImage rev %d image %d: err %v, want ErrNone", c.rev, c.n, err)
		}
	}
	if _, _, err := Open(root, first.ID, 1); !errors.Is(err, ErrNone) {
		t.Errorf("Open of several: err %v, want ErrNone", err)
	}

	titled := several
	titled.Title = "Title screens"
	second := put(titled)
	alone := put(Show{File: b, Agent: "ag", Task: "T-01"})
	again := put(Show{File: b, Agent: "ag", Task: "T-01"})
	if second.ID == first.ID || second.Rev != 1 || second.Title != "Title screens" {
		t.Errorf("the same call again = %+v, want another page than %s, rev 1", second, first.ID)
	}
	if alone.ID == first.ID || alone.ID == second.ID || alone.Kind != "image" || again.ID != alone.ID || again.Rev != 2 {
		t.Errorf("one file alone = %+v, then %+v; want a page of its own at rev 1, then 2", alone, again)
	}
	if _, _, err := OpenImage(root, again.ID, 2, 1); !errors.Is(err, ErrNone) {
		t.Errorf("OpenImage of a page of one: err %v, want ErrNone", err)
	}

	if err := Seen(root, first.ID, 1); err != nil {
		t.Fatal(err)
	}
	left := func() (n int) {
		for _, name := range files(t, root) {
			if strings.HasPrefix(name, first.ID+".") {
				n++
			}
		}
		return n
	}
	if n := left(); n != 5 {
		t.Fatalf("precondition: %d files of the page, want its record, three contents and seen", n)
	}
	if err := Delete(root, []string{first.ID}); err != nil {
		t.Fatal(err)
	}
	if n := left(); n != 0 {
		t.Errorf("Delete left %d files of the page: %v", n, files(t, root))
	}
	if list, err := List(root); err != nil || len(list) != 2 {
		t.Errorf("List after Delete = %+v (err %v), want the other two", list, err)
	}
}

// A page of several images refuses with one line and stores nothing: one bad file of three, a file that is no image, more
// than 12, over 40 MB together. 12 images and 40 MB are within the limits.
func TestPutImagesRefusals(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	good := write(t, filepath.Join(root, "good.png"), pngBytes)
	wrong := write(t, filepath.Join(root, "wrong.png"), jpegBytes)
	notes := write(t, filepath.Join(root, "notes.md"), []byte("# Notes\n"))
	secret := filepath.Join(root, "secret.png")
	if err := os.Symlink(write(t, filepath.Join(root, ".env"), []byte("SECRET=1\n")), secret); err != nil {
		t.Fatal(err)
	}
	big := sized(t, filepath.Join(root, "big.png"), maxImage, pngBytes)
	over := sized(t, filepath.Join(root, "over.png"), maxImage+1, pngBytes)
	for _, c := range []struct {
		name, want string
		files      []string
	}{
		{"wrong bytes in the middle", "wrong.png holds image/jpeg", []string{good, wrong, good}},
		{"a secret last", "name .env", []string{good, good, secret}},
		{"a missing file", "no such file", []string{good, filepath.Join(root, "missing.png")}},
		{"markdown", "must all be images: " + notes, []string{good, notes}},
		{"one over 20 MB", "20 MB", []string{good, over}},
		{"13 images", "13 images, over the limit of 12", slices.Repeat([]string{good}, 13)},
		{"over 40 MB together", "40 MB limit of one page together, at " + good, []string{big, big, good}},
	} {
		_, err := Put(root, Show{File: c.files[0], More: c.files[1:], Agent: "ag"}, time.Unix(1_700_000_000, 0))
		if err == nil {
			t.Errorf("%s: Put accepted it", c.name)
			continue
		}
		if msg := err.Error(); !strings.HasPrefix(msg, "refused: ") || !strings.Contains(msg, c.want) || strings.Contains(msg, "\n") {
			t.Errorf("%s: %q, want one line with %q", c.name, msg, c.want)
		}
		if left := files(t, root); len(left) != 0 {
			t.Errorf("%s left %v", c.name, left)
		}
	}
	for name, within := range map[string][]string{"12 images": slices.Repeat([]string{good}, 12), "40 MB": {big, big}} {
		if _, images, _, err := admitImages(within); err != nil || len(images) != len(within) {
			t.Errorf("%s: %d images (err %v), want them admitted", name, len(images), err)
		}
	}
}

// Seen records the last revision opened (never backwards, ErrNone for an unknown page); Delete removes the temporary
// original, the record, its content and its seen file, and leaves no page.
func TestSeenAndDelete(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := write(t, filepath.Join(root, "a.txt"), []byte("hello"))
	sh, err := Put(root, Show{File: file, Agent: "ag", Task: "T-01"}, time.Unix(1_700_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := Seen(root, sh.ID, 1); err != nil {
		t.Fatalf("Seen 1: %v", err)
	}
	if list, err := List(root); err != nil || len(list) != 1 || list[0].SeenRev != 1 {
		t.Errorf("List after Seen 1 = %+v (err %v), want seen_rev 1", list, err)
	}
	if err := Seen(root, sh.ID, 1); err != nil {
		t.Fatalf("Seen 1 again: %v", err)
	}
	if err := Seen(root, sh.ID, 999); !errors.Is(err, ErrNone) {
		t.Errorf("Seen rev 999 on a rev 1 page: err %v, want ErrNone", err)
	}
	if list, err := List(root); err != nil || len(list) != 1 || list[0].SeenRev != 1 {
		t.Errorf("List after Seen 999 = %+v (err %v), want seen_rev still 1", list, err)
	}
	if err := Seen(root, "wxyz", 1); !errors.Is(err, ErrNone) {
		t.Errorf("Seen unknown: err %v, want ErrNone", err)
	}
	if err := Seen(root, sh.ID, 0); !errors.Is(err, ErrNone) {
		t.Errorf("Seen rev 0: err %v, want ErrNone", err)
	}
	if err := Delete(root, []string{sh.ID}); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	sweepGone(t, file)
	if list, err := List(root); err != nil || len(list) != 0 {
		t.Errorf("List after Delete = %v (err %v), want none", list, err)
	}
	if _, _, err := Open(root, sh.ID, 1); !errors.Is(err, ErrNone) {
		t.Errorf("Open after Delete: err %v, want ErrNone", err)
	}
	ents, err := os.ReadDir(Dir(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), sh.ID+".") {
			t.Errorf("Delete left %s", e.Name())
		}
	}
	if err := Delete(root, []string{sh.ID}); err != nil {
		t.Errorf("Delete again: %v", err)
	}
	if err := Delete(root, []string{"bad!"}); !errors.Is(err, ErrNone) {
		t.Errorf("Delete bad id: err %v, want ErrNone", err)
	}
}

// Delete of several pages: files of every kind go (several images' too, a seen one's), and the others' stay.
func TestDeleteSeveral(t *testing.T) {
	t.Parallel()
	// pages shows an image, several images (seen), a text and a page that stays; ids are the first three's.
	pages := func(t *testing.T) (root string, ids []string, stays string) {
		t.Helper()
		root = t.TempDir()
		png := write(t, filepath.Join(root, "a.png"), pngBytes)
		jpg := write(t, filepath.Join(root, "b.jpg"), jpegBytes)
		for _, s := range []Show{{File: png}, {File: png, More: []string{jpg}}, {File: write(t, filepath.Join(root, "c.txt"), []byte("c"))},
			{File: write(t, filepath.Join(root, "d.md"), []byte("# d"))}} {
			sh, err := Put(root, s, time.Unix(1_700_000_000, 0))
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, sh.ID)
		}
		for _, id := range ids[1:] {
			if err := Seen(root, id, 1); err != nil {
				t.Fatal(err)
			}
		}
		if n := len(files(t, root)); n != 12 {
			t.Fatalf("precondition: %d files, want 4 records, 5 contents and 3 seen", n)
		}
		return root, ids[:3], ids[3]
	}
	// block puts a folder that os.Remove refuses at name.
	block := func(t *testing.T, root, name string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(Dir(root), name)); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(Dir(root), name, "in"), nil)
	}

	t.Run("their files go, a missing id is no error, and the others' and a longer id's stay", func(t *testing.T) {
		t.Parallel()
		root, ids, stays := pages(t)
		neighbour := ids[0] + "x.1"
		write(t, filepath.Join(Dir(root), neighbour), nil)
		missing := "0000"
		if slices.Contains(ids, missing) || stays == missing {
			missing = "1111"
		}
		if err := Delete(root, append([]string{missing, ids[0]}, ids...)); err != nil {
			t.Fatal(err)
		}
		want := []string{stays + ".1", stays + ".json", stays + ".seen", neighbour}
		slices.Sort(want)
		if got := files(t, root); !slices.Equal(got, want) {
			t.Errorf("left %v, want %v", got, want)
		}
	})
	t.Run("one invalid id deletes nothing", func(t *testing.T) {
		t.Parallel()
		root, ids, _ := pages(t)
		before := files(t, root)
		if err := Delete(root, append(ids, "../a")); !errors.Is(err, ErrNone) {
			t.Errorf("err %v, want ErrNone", err)
		}
		if got := files(t, root); !slices.Equal(got, before) {
			t.Errorf("left %v, want all of %v", got, before)
		}
	})
	t.Run("files that cannot be removed are all reported and do not stop the rest; a record that stays keeps its content", func(t *testing.T) {
		t.Parallel()
		root, ids, stays := pages(t)
		record, content := ids[0]+".json", ids[1]+".1.1"
		block(t, root, record)
		block(t, root, content)
		err := Delete(root, ids)
		if err == nil || !strings.Contains(err.Error(), record) || !strings.Contains(err.Error(), content) {
			t.Errorf("err %v, want it to name %s and %s", err, record, content)
		}
		want := []string{record, ids[0] + ".1", content, stays + ".1", stays + ".json", stays + ".seen"}
		slices.Sort(want)
		if got := files(t, root); !slices.Equal(got, want) {
			t.Errorf("left %v, want %v", got, want)
		}
	})
}

// Dir is the project's shown folder.
func TestDir(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if got, want := Dir(root), filepath.Join(root, ".obor", "state", "shown"); got != want {
		t.Errorf("Dir = %q, want %q", got, want)
	}
}
