package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"obor/internal/shown"
	"obor/internal/testkit"
)

// `obor show <file>` keeps a copy and prints one line, the page link at web.DefaultListen; a refusal is one line
// and exit 1, leaving no page.
func TestShowCommand(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	file := filepath.Join(p.Root, "draft.md")
	if err := os.WriteFile(file, []byte("# Title\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, stdout, stderr := run(t, p.Root, nil, "show", "draft.md")
	if rc != 0 || stderr != "" {
		t.Fatalf("obor show: exit %d, stdout %q, stderr %q", rc, stdout, stderr)
	}
	link := regexp.MustCompile(`^http://127\.0\.0\.1:6267/#/x/proj/[0-9a-hjkmnp-tv-z]{4}\n$`)
	if !link.MatchString(stdout) {
		t.Fatalf("obor show printed %q, want the page link alone", stdout)
	}
	list, err := shown.List(p.Root)
	if err != nil || len(list) != 1 {
		t.Fatalf("shown.List = %+v (err %v), want one page", list, err)
	}
	if list[0].Title != "Title" || list[0].Kind != "markdown" || !strings.HasSuffix(stdout, "/"+list[0].ID+"\n") {
		t.Errorf("page %+v, printed %q", list[0], stdout)
	}

	if err := os.WriteFile(filepath.Join(p.Root, ".env"), []byte("SECRET=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, stdout, stderr = run(t, p.Root, nil, "show", ".env")
	if rc != 1 {
		t.Errorf("obor show .env: exit %d, stdout %q, stderr %q; want 1", rc, stdout, stderr)
	}
	refusal := stdout
	if refusal == "" {
		refusal = stderr
	}
	if refusal == "" || strings.Count(refusal, "\n") != 1 || strings.Contains(refusal, "\n\n") {
		t.Errorf("obor show .env: refusal %q, want one line", stdout+stderr)
	}
	if list, _ := shown.List(p.Root); len(list) != 1 {
		t.Errorf("the refusal left %d pages, want 1", len(list))
	}
}
