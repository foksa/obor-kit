//go:build release

package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scripts/check-linux check (make check-linux): with no guest image for the current fingerprint it prints
// the one SKIP line and stays green (never a red, as scripts/web-deps does); with one it runs
// CGO_ENABLED=0 make check in a fresh container (the current commit copied in, a non-root user, no network,
// no mount of the repo), prints the run's output and ends in the one check-linux summary line, and removes
// its container. No real container runs here: a stub container logs its argv, records the image
// `make linux-image` builds (its -t tag) and answers image inspect only for that image, and answers exec
// with a passing inner run's output, on a fixture repo (the tree's Makefile and scripts) whose go.mod pins
// the toolchain the image name carries and whose go.sum the fingerprint covers.

// checkLinuxFixture is a kit repo for `make check-linux`: repo (the tree's Makefile and VERSION, committed)
// plus the tree's scripts/check-linux and Containerfile, a go.mod pinning toolchain go1.27.5 and a go.sum,
// committed so the script's git archive HEAD copies the fixture. It returns the repo root, the stub
// container's log and its recorded built image.
func checkLinuxFixture(t *testing.T) (string, string, string) {
	t.Helper()
	p := repo(t)
	root := p.Root
	writeFile(t, filepath.Join(root, "go.mod"), "module obor\n\ngo 1.27\n\ntoolchain go1.27.5\n")
	writeFile(t, filepath.Join(root, "go.sum"), "example.com/fx v1.0.0 h1:fixture=\n")
	writeFile(t, filepath.Join(root, "scripts", "check-linux"), string(treeFile(t, "scripts/check-linux")))
	writeFile(t, filepath.Join(root, "scripts", "Containerfile.linux"), string(treeFile(t, "scripts/Containerfile.linux")))
	p.Git(root, "add", "-A")
	p.Git(root, "commit", "-q", "-m", "check-linux fixture")
	log := filepath.Join(root, "container.log")
	state := filepath.Join(root, "image.name")
	writeExec(t, filepath.Join(root, "stub", "container"), "#!/bin/sh\n"+
		"printf '%s\\n' \"$*\" >> \""+log+"\"\n"+
		"case \"$1 $2\" in\n"+
		"  \"build --progress\")\n"+
		"    prev=\n"+
		"    for a in \"$@\"; do\n"+
		"      if [ \"$prev\" = \"-t\" ]; then printf '%s\\n' \"$a\" > \""+state+"\"; fi\n"+
		"      prev=$a\n"+
		"    done ;;\n"+
		"  \"image inspect\")\n"+
		"    if [ \"$3\" = \"$(cat \""+state+"\" 2>/dev/null)\" ]; then exit 0; fi\n"+
		"    exit 1 ;;\n"+
		"  exec*) printf '%s\\n' 'ok example.com/fx 0.01s' 'go test: 1 pass, 0 fail' ;;\n"+
		"esac\n")
	return root, log, state
}

// checkLinuxMake runs `make -s <target>` in root with the stub container first on PATH; it returns the
// output and whether make failed.
func checkLinuxMake(t *testing.T, root, target string) (string, bool) {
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
	cmd := exec.Command(makePath, "-s", "-C", root, target)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err != nil
}

func TestCheckLinuxSkipAndSummary(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		built   bool // make linux-image first: the stub records the image it built
		stale   bool // after building, change go.sum, so the current fingerprint names another image
		wantRun bool
	}{
		{"no image: the SKIP line, green, nothing created", false, false, false},
		{"an image for the current fingerprint: the container run's summary line, container removed", true, false, true},
		{"a changed go.sum: no image for the new fingerprint, the SKIP line, nothing created", true, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, log, state := checkLinuxFixture(t)
			// Preconditions: the fixture's go.mod pins the toolchain the image name carries, its go.sum
			// is the one the fingerprint covers, no image is built yet, and the stub container is what
			// the fixture's PATH finds first.
			if got := readFile(t, filepath.Join(root, "go.mod")); !strings.Contains(got, "toolchain go1.27.5") {
				t.Fatalf("precondition: the fixture's go.mod %q pins no toolchain go1.27.5", got)
			}
			if got := readFile(t, filepath.Join(root, "go.sum")); !strings.Contains(got, "example.com/fx v1.0.0") {
				t.Fatalf("precondition: the fixture's go.sum %q has no example.com/fx v1.0.0", got)
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatalf("precondition: the stub container already ran: %v", err)
			}
			if _, err := os.Stat(state); !os.IsNotExist(err) {
				t.Fatalf("precondition: an image is already built: %v", err)
			}

			built := ""
			if c.built {
				outImg, failedImg := checkLinuxMake(t, root, "linux-image")
				if failedImg {
					t.Fatalf("linux-image is red:\n%s", outImg)
				}
				built = strings.TrimSpace(readFile(t, state))
				if !strings.HasPrefix(built, "obor-check-linux:1.27.5-") {
					t.Fatalf("precondition: the built image %q names no toolchain and fingerprint", built)
				}
				if !strings.Contains(outImg, "linux-image: built "+built) {
					t.Fatalf("precondition: linux-image did not report building %q:\n%s", built, outImg)
				}
			}
			if c.stale {
				writeFile(t, filepath.Join(root, "go.sum"), "example.com/fx v1.1.0 h1:changed=\n")
				if got := readFile(t, filepath.Join(root, "go.sum")); !strings.Contains(got, "example.com/fx v1.1.0") {
					t.Fatalf("precondition: the changed go.sum %q is not in place", got)
				}
			}

			out, failed := checkLinuxMake(t, root, "check-linux")
			calls := readFileOr(log)
			inspected := ""
			for _, line := range strings.Split(calls, "\n") {
				if strings.HasPrefix(line, "image inspect ") {
					inspected = strings.TrimSpace(strings.TrimPrefix(line, "image inspect "))
				}
			}
			if inspected == "" {
				t.Fatalf("the container calls %q never inspected an image", calls)
			}
			if !strings.HasPrefix(inspected, "obor-check-linux:1.27.5-") {
				t.Fatalf("precondition: the inspected image %q names no toolchain and fingerprint", inspected)
			}

			if !c.wantRun {
				if failed {
					t.Fatalf("check-linux with no image for its fingerprint is red:\n%s", out)
				}
				if want := "SKIP check-linux: no image (run make linux-image once, with the network)\n"; out != want {
					t.Errorf("the output %q, want the one skip line %q", out, want)
				}
				if strings.Contains(calls, "create --network") {
					t.Errorf("the container calls %q created a container though no image matches", calls)
				}
				if c.stale && inspected == built {
					t.Errorf("a changed go.sum still inspects the built image %q", built)
				}
				if !c.built && calls != "image inspect "+inspected+"\n" {
					t.Errorf("the container calls %q, want only the inspect of %q (nothing created)", calls, inspected)
				}
				return
			}

			if inspected != built {
				t.Fatalf("precondition: with no go.sum change, check inspects %q, want the built image %q", inspected, built)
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
				"image inspect " + built,
				"create --network none --name obor-check-linux-",
				"--init",
				"--user obor",
				built + " sleep infinity",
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
