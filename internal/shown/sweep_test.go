package shown

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func sweepThere(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("want %s to stay: %v", path, err)
	}
}

func sweepGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Errorf("%s still exists", path)
	}
}

// putSweepPage writes name under root and shows it at at.
func putSweepPage(t *testing.T, root, name, body string, at time.Time) Shown {
	t.Helper()
	file := write(t, filepath.Join(root, name), []byte(body))
	sh, err := Put(root, Show{File: file, Agent: "ag", Task: "T-01"}, at)
	if err != nil {
		t.Fatalf("Put %s: %v", name, err)
	}
	return sh
}

// Sweep is the shown folder's nightly step: pages last shown over 30 days ago, content and seen files no record
// names, and temp files over a day old go; everything else stays, and each sweep reports the count it removed.
func TestSweep(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 3, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		run  func(t *testing.T, root string, now time.Time)
	}{
		{"29 and 30 days old stay", func(t *testing.T, root string, now time.Time) {
			var pages []Shown
			for _, c := range []struct {
				name string
				age  time.Duration
			}{
				{"29.txt", 29 * 24 * time.Hour},
				{"30.txt", 30 * 24 * time.Hour},
			} {
				pages = append(pages, putSweepPage(t, root, c.name, "hello\n", now.Add(-c.age)))
			}
			if lines := Sweep(root, now); len(lines) != 0 {
				t.Fatalf("Sweep = %q, want no lines", lines)
			}
			for _, sh := range pages {
				sweepThere(t, filepath.Join(Dir(root), sh.ID+".json"))
				sweepThere(t, filepath.Join(Dir(root), fmt.Sprintf("%s.%d", sh.ID, sh.Rev)))
			}
			if list, err := List(root); err != nil || len(list) != 2 {
				t.Errorf("List = %d pages (err %v), want 2", len(list), err)
			}
		}},
		{"31 days old goes, seen or not: original, record, content and seen", func(t *testing.T, root string, now time.Time) {
			seen := putSweepPage(t, root, "seen.txt", "seen\n", now.Add(-31*24*time.Hour))
			unseen := putSweepPage(t, root, "unseen.txt", "unseen\n", now.Add(-31*24*time.Hour))
			if err := Seen(root, seen.ID, 1); err != nil {
				t.Fatalf("Seen: %v", err)
			}
			lines := Sweep(root, now)
			if want := []string{"sweep shown: 7 removed"}; !slices.Equal(lines, want) {
				t.Fatalf("Sweep = %q, want %q", lines, want)
			}
			for _, sh := range []Shown{seen, unseen} {
				sweepGone(t, sh.Path)
				sweepGone(t, filepath.Join(Dir(root), sh.ID+".json"))
				sweepGone(t, filepath.Join(Dir(root), fmt.Sprintf("%s.%d", sh.ID, sh.Rev)))
			}
			sweepGone(t, filepath.Join(Dir(root), seen.ID+".seen"))
			if list, err := List(root); err != nil || len(list) != 0 {
				t.Errorf("List = %+v (err %v), want none", list, err)
			}
		}},
		{"a page shown again stays though it was first shown over 30 days ago", func(t *testing.T, root string, now time.Time) {
			file := write(t, filepath.Join(root, "again.txt"), []byte("v1\n"))
			first, err := Put(root, Show{File: file, Agent: "ag", Task: "T-01"}, now.Add(-40*24*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			second, err := Put(root, Show{File: file, Agent: "ag", Task: "T-01"}, now.Add(-2*24*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			if second.ID != first.ID || second.Rev != 2 || second.Updated != now.Add(-2*24*time.Hour).Unix() {
				t.Fatalf("second Put = %+v, want the page at rev 2 updated 2 days ago", second)
			}
			// The file times are not the rule: the record's updated time is.
			old := now.Add(-40 * 24 * time.Hour)
			for _, name := range []string{second.ID + ".json", second.ID + ".2"} {
				if err := os.Chtimes(filepath.Join(Dir(root), name), old, old); err != nil {
					t.Fatal(err)
				}
			}
			if lines := Sweep(root, now); len(lines) != 0 {
				t.Fatalf("Sweep = %q, want no lines", lines)
			}
			sweepThere(t, filepath.Join(Dir(root), second.ID+".json"))
			sweepThere(t, filepath.Join(Dir(root), second.ID+".2"))
			sweepGone(t, filepath.Join(Dir(root), second.ID+".1"))
			if list, err := List(root); err != nil || len(list) != 1 || list[0].Rev != 2 {
				t.Errorf("List = %+v (err %v), want the page at rev 2", list, err)
			}
		}},
		{"content and seen files no record names go, and so does an old revision of a live page", func(t *testing.T, root string, now time.Time) {
			live := putSweepPage(t, root, "live.txt", "live\n", now.Add(-24*time.Hour))
			if err := Seen(root, live.ID, live.Rev); err != nil {
				t.Fatal(err)
			}
			dir := Dir(root)
			oldRev := write(t, filepath.Join(dir, fmt.Sprintf("%s.%d", live.ID, live.Rev+1)), []byte("old rev\n"))
			orphanID := "0000"
			if live.ID == orphanID {
				orphanID = "1111"
			}
			orphanContent := write(t, filepath.Join(dir, orphanID+".1"), []byte("orphan\n"))
			orphanSeen := write(t, filepath.Join(dir, orphanID+".seen"), []byte("1\n"))
			lines := Sweep(root, now)
			if want := []string{"sweep shown: 3 removed"}; !slices.Equal(lines, want) {
				t.Fatalf("Sweep = %q, want %q", lines, want)
			}
			sweepThere(t, filepath.Join(dir, live.ID+".json"))
			sweepThere(t, filepath.Join(dir, fmt.Sprintf("%s.%d", live.ID, live.Rev)))
			sweepThere(t, filepath.Join(dir, live.ID+".seen"))
			for _, p := range []string{oldRev, orphanContent, orphanSeen} {
				sweepGone(t, p)
			}
		}},
		{"a page of several images goes with all of them; a live one keeps its own and loses a content past its last", func(t *testing.T, root string, now time.Time) {
			var files []string
			for _, name := range []string{"a.svg", "b.svg", "c.svg"} {
				files = append(files, write(t, filepath.Join(root, name), []byte("<svg/>")))
			}
			put := func(at time.Time) Shown {
				sh, err := Put(root, Show{File: files[0], More: files[1:], Agent: "ag"}, at)
				if err != nil {
					t.Fatal(err)
				}
				return sh
			}
			old, live := put(now.Add(-31*24*time.Hour)), put(now.Add(-24*time.Hour))
			dir := Dir(root)
			past := write(t, filepath.Join(dir, live.ID+".1.4"), []byte("<svg/>"))
			lines := Sweep(root, now)
			if want := []string{"sweep shown: 8 removed"}; !slices.Equal(lines, want) { // 3 originals, 4 of the page, past
				t.Fatalf("Sweep = %q, want %q", lines, want)
			}
			sweepGone(t, past)
			for _, suffix := range []string{".json", ".1.1", ".1.2", ".1.3"} {
				sweepGone(t, filepath.Join(dir, old.ID+suffix))
				sweepThere(t, filepath.Join(dir, live.ID+suffix))
			}
		}},
		{"a temp file over a day old goes; a fresh one and one a day old stay", func(t *testing.T, root string, now time.Time) {
			dir := Dir(root)
			old := write(t, filepath.Join(dir, tempPrefix+"old"), []byte("x"))
			day := write(t, filepath.Join(dir, tempPrefix+"day"), []byte("x"))
			fresh := write(t, filepath.Join(dir, tempPrefix+"fresh"), []byte("x"))
			for p, at := range map[string]time.Time{
				old:   now.Add(-25 * time.Hour),
				day:   now.Add(-24 * time.Hour),
				fresh: now.Add(-time.Hour),
			} {
				if err := os.Chtimes(p, at, at); err != nil {
					t.Fatal(err)
				}
			}
			lines := Sweep(root, now)
			if want := []string{"sweep shown: 1 removed"}; !slices.Equal(lines, want) {
				t.Fatalf("Sweep = %q, want %q", lines, want)
			}
			sweepGone(t, old)
			sweepThere(t, day)
			sweepThere(t, fresh)
		}},
		{"files of other names stay", func(t *testing.T, root string, now time.Time) {
			dir := Dir(root)
			var paths []string
			for _, name := range []string{"notes.txt", "abcd.txt", "abcd.0", "abcd.1.0", "abcd.1.x", "abcd.1.2.3", "abcd.seen.bak", ".DS_Store", "README"} {
				paths = append(paths, write(t, filepath.Join(dir, name), []byte("x")))
			}
			sub := filepath.Join(dir, "sub")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			if lines := Sweep(root, now); len(lines) != 0 {
				t.Fatalf("Sweep = %q, want no lines", lines)
			}
			for _, p := range append(paths, sub) {
				sweepThere(t, p)
			}
		}},
		{"no folder at all: no lines and no folder made", func(t *testing.T, root string, now time.Time) {
			if lines := Sweep(root, now); len(lines) != 0 {
				t.Fatalf("Sweep = %q, want no lines", lines)
			}
			if _, err := os.Stat(Dir(root)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("Dir after Sweep: err %v, want not to exist", err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, t.TempDir(), now)
		})
	}
}
