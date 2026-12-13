//go:build release

package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// scripts/check-linux check (make check-linux): with no guest image it prints the one SKIP line and stays
// green (never a red, as scripts/web-deps does); with one it runs CGO_ENABLED=0 make check in a fresh
// container (the current commit copied in, a non-root user, no network, no mount of the repo), prints the
// run's output and ends in the one check-linux summary line, and removes its container. No real container
// runs here: a stub container logs its argv and answers image inspect by imagePresent and exec with a
// passing inner run's output, on a fixture repo (the tree's Makefile and scripts) whose go.mod pins the
// toolchain the image name carries.

// checkLinuxFixture is a kit repo for `make check-linux`: repo (the tree's Makefile and VERSION, committed)
// plus the tree's scripts/check-linux and Containerfile and a go.mod pinning toolchain go1.27.5, committed
// so the script's git archive HEAD copies the fixture. It returns the repo root and the stub container's log.
func checkLinuxFixture(t *testing.T, imagePresent bool) (string, string) {
	t.Helper()
	p := repo(t)
	root := p.Root
	writeFile(t, filepath.Join(root, "go.mod"), "module obor\n\ngo 1.27\n\ntoolchain go1.27.5\n")
	writeFile(t, filepath.Join(root, "scripts", "check-linux"), string(treeFile(t, "scripts/check-linux")))
	writeFile(t, filepath.Join(root, "scripts", "Containerfile.linux"), string(treeFile(t, "scripts/Containerfile.linux")))
	p.Git(root, "add", "-A")
	p.Git(root, "commit", "-q", "-m", "check-linux fixture")
	log := filepath.Join(root, "container.log")
	inspectRC := 1
	if imagePresent {
		inspectRC = 0
	}
	writeExec(t, filepath.Join(root, "stub", "container"), "#!/bin/sh\n"+
		"printf '%s\\n' \"$*\" >> \""+log+"\"\n"+
		"case \"$1 $2\" in\n"+
		"  \"image inspect\") exit "+strconv.Itoa(inspectRC)+" ;;\n"+
		"  exec*) printf '%s\\n' 'ok example.com/fx 0.01s' 'go test: 1 pass, 0 fail' ;;\n"+
		"esac\n")
	return root, log
}

// checkLinuxMake runs `make -s check-linux` in root with the stub container first on PATH; it returns the
// output and whether make failed.
func checkLinuxMake(t *testing.T, root string) (string, bool) {
	t.Helper()
	makePath, err := exec.LookPath("make")
	if err != nil {
		t.Skipf("no make: %v", err)
	}
	var env []string
	for _, kv := range plainMakeEnv() {
		if !strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+filepath.Join(root, "stub")+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd := exec.Command(makePath, "-s", "-C", root, "check-linux")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

func TestCheckLinuxSkipAndSummary(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		imagePresent bool
	}{
		{"no image: the SKIP line, green, nothing created", false},
		{"an image: the container run's summary line, container removed", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, log := checkLinuxFixture(t, c.imagePresent)
			// Preconditions: the fixture's go.mod pins the toolchain the image name carries, and the stub
			// container is what the fixture's PATH finds first.
			if got := readFile(t, filepath.Join(root, "go.mod")); !strings.Contains(got, "toolchain go1.27.5") {
				t.Fatalf("precondition: the fixture's go.mod %q pins no toolchain go1.27.5", got)
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatalf("precondition: the stub container already ran: %v", err)
			}

			out, failed := checkLinuxMake(t, root)
			calls := readFileOr(log)

			if !c.imagePresent {
				if failed {
					t.Fatalf("check-linux with no image is red:\n%s", out)
				}
				if want := "SKIP check-linux: no image (run make linux-image once, with the network)\n"; out != want {
					t.Errorf("the output %q, want the one skip line %q", out, want)
				}
				if want := "image inspect obor-check-linux:1.27.5\n"; calls != want {
					t.Errorf("the container calls %q, want only %q (nothing created)", calls, want)
				}
				return
			}

			if failed {
				t.Fatalf("check-linux with an image and a passing run is red:\n%s", out)
			}
			if got, want := lastLine(out), "check-linux: go test: 1 pass, 0 fail"; got != want {
				t.Errorf("the last line %q, want the summary %q:\n%s", got, want, out)
			}
			if !strings.Contains(out, "ok example.com/fx 0.01s") {
				t.Errorf("the run's output is not printed:\n%s", out)
			}
			for _, want := range []string{
				"image inspect obor-check-linux:1.27.5",
				"create --network none --name obor-check-linux-",
				"--init",
				"--user obor",
				"obor-check-linux:1.27.5 sleep infinity",
				"start obor-check-linux-",
				"tree.tar obor-check-linux-",
				"exec --user obor",
				"CGO_ENABLED=0 make check",
			} {
				if !strings.Contains(calls, want) {
					t.Errorf("the container calls %q lack %q", calls, want)
				}
			}
			// The one container of the run: created, started, copied into, executed in and removed.
			if got := strings.Count(calls, "obor-check-linux-"); got != 5 {
				t.Errorf("the run's container name appears %d times in %q, want 5 (create, start, cp, exec, delete)", got, calls)
			}
			if !strings.Contains(calls, "delete --force obor-check-linux-") {
				t.Errorf("the container is not removed:\n%s", calls)
			}
			for _, forbidden := range []string{"--volume", "--mount", "--ssh", "--publish", " -v "} {
				if strings.Contains(calls, forbidden) {
					t.Errorf("the container calls %q carry %q: no mount of the repo, no host socket, nothing published", calls, forbidden)
				}
			}
		})
	}
}
