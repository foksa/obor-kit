package guard

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"obor/internal/settings"
)

// The machine settings file (~/.obor/settings.json under the hook environment's state home) is
// lead-only for every agent: the lead writes it, the role-less owner writes it, every other role is
// denied by the editor tools and by shell writes alike, reads pass, and a final symlink to it
// denies as it does.

// settingsWant is the settings deny's wording every row asserts.
const settingsWant = "machine settings file"

func TestSettingsWriteDeniedExceptLead(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	path, err := settings.Path(f.Env())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("precondition: no settings file yet (first creation): stat err %v", err)
	}
	P, L := f.P, f.L
	check(t, f.Project, []tc{
		edit("worker", L, "Write", path, settingsWant),
		bash("worker", L, "echo x > "+path, settingsWant),
		edit("advisor", P, "Write", path, settingsWant),
		bash("advisor", P, "echo x > "+path, settingsWant),
		edit("reviewer", P, "Write", path, settingsWant),
		edit("lead", P, "Write", path, ""),
		bash("lead", P, "echo x > "+path, ""),
		edit("-", P, "Write", path, ""),
		bash("-", P, "echo x > "+path, ""),
	})
}

// The settings path follows the hook environment's state home: redirected with OBOR_STATE_HOME the
// file there denies (and the old path is just a file), and with that unset it is HOME/.obor.
func TestSettingsWriteRedirectedStateHome(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	def, err := settings.Path(f.Env())
	if err != nil {
		t.Fatal(err)
	}
	alt := filepath.Join(t.TempDir(), "settings.json")
	check(t, f.Project, []tc{
		edit("worker", f.L, "Write", alt, settingsWant),
		bash("worker", f.L, "echo x > "+alt, settingsWant),
		edit("worker", f.L, "Write", def, ""),
	}, "OBOR_STATE_HOME="+filepath.Dir(alt))
	home := filepath.Join(t.TempDir(), ".obor", "settings.json")
	check(t, f.Project, []tc{
		edit("worker", f.L, "Write", home, settingsWant),
		bash("worker", f.L, "echo x > "+home, settingsWant),
		edit("lead", f.P, "Write", home, ""),
	}, "OBOR_STATE_HOME=", "HOME="+filepath.Dir(filepath.Dir(home)))
}

// A final symlink to the settings file denies as the file does, for the editor tools and shell
// writes; the lead still passes.
func TestSettingsWriteThroughLink(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	path, err := settings.Path(f.Env())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.L, "linked-settings.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	check(t, f.Project, []tc{
		edit("worker", f.L, "Write", link, settingsWant),
		bash("worker", f.L, "echo x > "+link, settingsWant),
		edit("lead", f.P, "Write", link, ""),
	})
}

// Reads of the settings file pass for every role, editor reads being no tool and shell reads and
// copies from it no write target.
func TestSettingsReadAllowed(t *testing.T) {
	t.Parallel()
	f := fixture(t)
	path, err := settings.Path(f.Env())
	if err != nil {
		t.Fatal(err)
	}
	check(t, f.Project, []tc{
		bash("worker", f.L, "cat "+path, ""),
		bash("advisor", f.P, "cat "+path, ""),
		bash("worker", f.L, "grep idle "+path, ""),
		bash("worker", f.L, "cp "+path+" notes.txt", ""),
	})
}
