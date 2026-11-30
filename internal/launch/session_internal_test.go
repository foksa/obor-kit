package launch

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"obor/internal/project"
)

// transcriptElsewhere matches the file part as a pattern under every project dir: pi names a session's file
// <timestamp>_<sid>.jsonl, Claude <sid>.jsonl. A file absent everywhere is not found; a project dir that cannot be
// read, or a pattern that cannot be matched, is an error, never "not found" (which starts a fresh session).
func TestTranscriptElsewhere(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("pi's timestamped file: found", func(t *testing.T) {
		t.Parallel()
		projects := t.TempDir()
		write(t, filepath.Join(projects, "pi-project", "2026-11-30T10-00-00_sid-pi.jsonl"))
		found, err := transcriptElsewhere(filepath.Join(projects, "*", "*_sid-pi.jsonl"))
		if err != nil || !found {
			t.Errorf("found=%v err=%v, want found", found, err)
		}
	})
	t.Run("Claude's literal file: found", func(t *testing.T) {
		t.Parallel()
		projects := t.TempDir()
		write(t, filepath.Join(projects, "claude-project", "sid-claude.jsonl"))
		found, err := transcriptElsewhere(filepath.Join(projects, "*", "sid-claude.jsonl"))
		if err != nil || !found {
			t.Errorf("found=%v err=%v, want found", found, err)
		}
	})
	t.Run("no file: missing", func(t *testing.T) {
		t.Parallel()
		projects := t.TempDir()
		write(t, filepath.Join(projects, "claude-project", "sid-other.jsonl"))
		found, err := transcriptElsewhere(filepath.Join(projects, "*", "sid-absent.jsonl"))
		if err != nil || found {
			t.Errorf("found=%v err=%v, want missing with no error", found, err)
		}
	})
	t.Run("a pattern error: an error, not missing", func(t *testing.T) {
		t.Parallel()
		projects := t.TempDir()
		write(t, filepath.Join(projects, "claude-project", "sid-claude.jsonl"))
		found, err := transcriptElsewhere(filepath.Join(projects, "*", "["))
		if !errors.Is(err, filepath.ErrBadPattern) || found {
			t.Errorf("found=%v err=%v, want the pattern's error", found, err)
		}
	})
	t.Run("an unreadable project dir: an error, not missing", func(t *testing.T) {
		t.Parallel()
		projects := t.TempDir()
		locked := filepath.Join(projects, "locked")
		if err := os.Mkdir(locked, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(locked, 0o755) })
		if _, err := os.ReadDir(locked); err == nil {
			t.Skip("the project dir is readable despite mode 0 (root)")
		}
		found, err := transcriptElsewhere(filepath.Join(projects, "*", "sid-locked.jsonl"))
		if err == nil || found {
			t.Errorf("found=%v err=%v, want the read's error", found, err)
		}
	})
}

// the default Open (lsof, or /proc/<pid>/fd) names a file this process holds open, by its physical path, and
// that path matches the transcript glob spelled through a symlinked directory (macOS: /var is /private/var).
func TestOpenFilesOfARealProcess(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(base, link); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "sessions", "2026", "10", "30")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-10-30T10-00-00-cx-real.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	open := (&Launcher{}).openFiles([]int{os.Getpid()})
	phys := project.Physical(path)
	if !slices.Contains(open, phys) {
		t.Fatalf("%s not among this process's open files: %q", phys, open)
	}
	glob := filepath.Join(link, "sessions", "*", "*", "*", "rollout-*-*.jsonl")
	if ok, _ := filepath.Match(glob, phys); ok {
		t.Fatalf("precondition: the glob %s spells another path than %s", glob, phys)
	}
	if !transcriptPath(glob, phys) {
		t.Errorf("%s does not match %s through its symlink", phys, glob)
	}
	if transcriptPath(glob, filepath.Join(filepath.Dir(phys), "notes.txt")) {
		t.Error("a file that is no rollout matched")
	}
}
