//go:build release

package release

import (
	"archive/tar"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scripts/check-linux check (make check-linux): with no guest image for the current fingerprint it prints
// the one SKIP line and stays green (never a red, as scripts/web-deps does); with one it runs
// CGO_ENABLED=0 make check in a fresh container (the working tree copied in, a non-root user, no network,
// no mount of the repo), prints the run's output and ends in the one check-linux summary line, and removes
// its container. No real container runs here: a stub container logs its argv, records the image
// `make linux-image` builds (its -t tag) and answers image inspect only for that image (a missing tag
// gets the real CLI's "image not found" error, and the container-down marker file makes inspect and
// list answer "container system is not running"), saves the tree tar it is handed by cp (so a test can
// read the guest copy), and answers exec with a passing inner run's output,
// on a fixture repo (the tree's Makefile and scripts) whose go.mod pins the toolchain the image name
// carries and whose go.sum the fingerprint covers.

// checkLinuxFixture is a kit repo for `make check-linux`: repo (the tree's Makefile and VERSION, committed)
// plus the tree's scripts/check-linux and Containerfile, a go.mod pinning toolchain go1.27.5 and a go.sum,
// committed so the fixture has the tracked files its working-tree copy carries as-is. It returns the repo
// root, the stub container's log and its recorded built image.
func checkLinuxFixture(t *testing.T) (string, string, string) {
	t.Helper()
	p := repo(t)
	root := p.Root
	writeFile(t, filepath.Join(root, "go.mod"), "module obor\n\ngo 1.27\n\ntoolchain go1.27.5\n")
	writeFile(t, filepath.Join(root, "go.sum"), "example.com/fx v1.0.0 h1:fixture=\n")
	writeFile(t, filepath.Join(root, "scripts", "check-linux"), string(treeFile(t, "scripts/check-linux")))
	writeFile(t, filepath.Join(root, "scripts", "Containerfile.linux"), string(treeFile(t, "scripts/Containerfile.linux")))
	writeFile(t, filepath.Join(root, "scripts", "Containerfile.linux-machine"), string(treeFile(t, "scripts/Containerfile.linux-machine")))
	p.Git(root, "add", "-A")
	p.Git(root, "commit", "-q", "-m", "check-linux fixture")
	log := filepath.Join(root, "container.log")
	state := filepath.Join(root, "image.name")
	down := filepath.Join(root, "container-down")
	captured := filepath.Join(root, "guest-tree.tar")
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
		"    if [ -f \""+down+"\" ]; then printf '%s\\n' 'Error: container system is not running' >&2; exit 1; fi\n"+
		"    if [ \"$3\" = \"$(cat \""+state+"\" 2>/dev/null)\" ]; then exit 0; fi\n"+
		"    printf 'Error: image not found: %s\\n' \"$3\" >&2; exit 1 ;;\n"+
		"  \"image list\")\n"+
		"    if [ -f \""+down+"\" ]; then printf '%s\\n' 'Error: container system is not running' >&2; exit 1; fi\n"+
		"    img=$(cat \""+state+"\" 2>/dev/null)\n"+
		"    if [ -n \"$img\" ]; then printf 'NAME TAG DIGEST\\n%s %s d1\\n%s 1.27.5-oldtag d2\\n' \"${img%%:*}\" \"${img##*:}\" \"${img%%:*}\"; fi ;;\n"+
		"  \"cp \"*) cp \"$2\" \""+captured+"\" ;;\n"+
		"  exec*) printf '%s\\n' 'ok example.com/fx 0.01s' 'go test: 1 pass, 0 fail' ;;\n"+
		"esac\n")
	// A stub curl that only logs: the terminal mode's fetch must not run on its validation or SKIP paths.
	writeExec(t, filepath.Join(root, "stub", "curl"), "#!/bin/sh\n"+
		"printf '%s\\n' \"$*\" >> \""+filepath.Join(root, "curl.log")+"\"\n"+
		"exit 1\n")
	return root, log, state
}

// checkLinuxMake runs `make -s <target>` in root with the stub container first on PATH; it returns the
// output and whether make failed.
func checkLinuxMake(t *testing.T, root, target string) (string, bool) {
	t.Helper()
	return checkLinuxMakeArgs(t, root, target)
}

// checkLinuxMakeArgs is checkLinuxMake with make variables (TERMINAL=<v>) on its command line.
func checkLinuxMakeArgs(t *testing.T, root, target string, vars ...string) (string, bool) {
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
	cmd := exec.Command(makePath, append([]string{"-s", "-C", root, target}, vars...)...)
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
				// The build deletes the older tag the stub list names (never the one just built), prunes,
				// and says so in one line.
				if want := "linux-image: deleted obor-check-linux:1.27.5-oldtag; pruned"; !strings.Contains(outImg, want) {
					t.Fatalf("linux-image did not report its cleanup (%q):\n%s", want, outImg)
				}
				buildCalls := readFileOr(log)
				if !strings.Contains(buildCalls, "image delete obor-check-linux:1.27.5-oldtag") {
					t.Fatalf("the container calls %q never deleted the older tag", buildCalls)
				}
				if strings.Contains(buildCalls, "image delete "+built) {
					t.Fatalf("the container calls %q deleted the image just built", buildCalls)
				}
				if !strings.Contains(buildCalls, "image prune") {
					t.Fatalf("the container calls %q never pruned", buildCalls)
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

// scripts/check-linux terminal (make check-linux-terminal TERMINAL=hc|rex): a TERMINAL naming neither (or
// none) fails before any container call or fetch, naming the supported ones; with TERMINAL=hc or rex and
// no image for the current fingerprint it prints the one SKIP line and stays green, fetching nothing and
// creating nothing. The fetch, install and tier runs need a real machine image and the pinned tarball, so
// they are proven by a real run on a Mac, not against the stub container here.
func TestCheckLinuxTerminalWiring(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		term string
		fail bool
	}{
		{"no TERMINAL: the FAIL line, red, nothing fetched or created", "", true},
		{"TERMINAL=bogus: neither supported terminal, red, nothing fetched or created", "bogus", true},
		{"TERMINAL=hc with no image: the SKIP line, green, nothing fetched or created", "hc", false},
		{"TERMINAL=rex with no image: the SKIP line, green, nothing fetched or created", "rex", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, log, _ := checkLinuxFixture(t)
			// Preconditions: the fixture's Makefile has the target passing TERMINAL through, its script
			// has the terminal mode, and neither stub has run yet.
			if got := readFile(t, filepath.Join(root, "Makefile")); !strings.Contains(got, "check-linux-terminal:") ||
				!strings.Contains(got, `TERMINAL="$(TERMINAL)" sh scripts/check-linux terminal`) {
				t.Fatalf("precondition: the fixture's Makefile lacks the TERMINAL pass-through:\n%s", got)
			}
			if got := readFile(t, filepath.Join(root, "scripts", "check-linux")); !strings.Contains(got, "terminal) prog=check-linux-terminal") {
				t.Fatalf("precondition: the fixture's script lacks the terminal mode")
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatalf("precondition: the stub container already ran: %v", err)
			}
			curlLog := filepath.Join(root, "curl.log")
			if _, err := os.Stat(curlLog); !os.IsNotExist(err) {
				t.Fatalf("precondition: the stub curl already ran: %v", err)
			}

			out, failed := checkLinuxMakeArgs(t, root, "check-linux-terminal", "TERMINAL="+c.term)
			calls, curlCalls := readFileOr(log), readFileOr(curlLog)
			if curlCalls != "" {
				t.Errorf("the stub curl ran (%q): these paths fetch nothing", curlCalls)
			}
			if c.fail {
				if !failed {
					t.Fatalf("check-linux-terminal TERMINAL=%q is green:\n%s", c.term, out)
				}
				if want := "FAIL check-linux-terminal: TERMINAL must be hc or rex (make check-linux-terminal TERMINAL=hc|rex)\n"; !strings.HasPrefix(out, want) {
					t.Errorf("the output %q, want the FAIL line %q first (make's error trailer follows)", out, want)
				}
				if calls != "" {
					t.Errorf("the container calls %q, want none (validation comes first)", calls)
				}
				return
			}
			if failed {
				t.Fatalf("check-linux-terminal with no image for its fingerprint is red:\n%s", out)
			}
			if want := "SKIP check-linux-terminal: no image (run make linux-machine-image once, with the network)\n"; out != want {
				t.Errorf("the output %q, want the one skip line %q", out, want)
			}
			if !strings.HasPrefix(calls, "image inspect obor-check-linux-machine:1.27.5-") || strings.Count(calls, "\n") != 1 {
				t.Errorf("the container calls %q, want only the one image inspect (nothing created)", calls)
			}
		})
	}
}

// scripts/check-linux's image lookup (check, machine, terminal hc and rex): a container system that
// does not answer inspect and list ("container system is not running") is the FAIL line, red, in every
// branch, creating and fetching nothing; with the system up and no image for the current fingerprint it
// stays the one SKIP line, green.
func TestCheckLinuxImageLookup(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		target string
		vars   []string
		prog   string
		down   bool
	}{
		{"check with the container system down: the FAIL line, red, nothing created", "check-linux", nil, "check-linux", true},
		{"machine with the container system down: the FAIL line, red, nothing created", "check-linux-machine", nil, "check-linux-machine", true},
		{"terminal hc with the container system down: the FAIL line, red, nothing fetched or created", "check-linux-terminal", []string{"TERMINAL=hc"}, "check-linux-terminal", true},
		{"terminal rex with the container system down: the FAIL line, red, nothing fetched or created", "check-linux-terminal", []string{"TERMINAL=rex"}, "check-linux-terminal", true},
		{"machine with no image and the system up: the SKIP line, green, nothing created", "check-linux-machine", nil, "check-linux-machine", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, log, _ := checkLinuxFixture(t)
			// Preconditions: the fixture's Makefile has the target, the stub container has not run
			// yet, and the down marker is in place exactly in the down rows.
			if got := readFile(t, filepath.Join(root, "Makefile")); !strings.Contains(got, c.target+":") {
				t.Fatalf("precondition: the fixture's Makefile lacks the %s target:\n%s", c.target, got)
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatalf("precondition: the stub container already ran: %v", err)
			}
			down := filepath.Join(root, "container-down")
			if c.down {
				writeFile(t, down, "down\n")
				if _, err := os.Stat(down); err != nil {
					t.Fatalf("precondition: the container-down marker is not in place: %v", err)
				}
			} else if _, err := os.Stat(down); !os.IsNotExist(err) {
				t.Fatalf("precondition: the container-down marker is present though the system is up: %v", err)
			}

			out, failed := checkLinuxMakeArgs(t, root, c.target, c.vars...)
			calls, curlCalls := readFileOr(log), readFileOr(filepath.Join(root, "curl.log"))
			inspected := ""
			for _, line := range strings.Split(calls, "\n") {
				if strings.HasPrefix(line, "image inspect ") {
					inspected = strings.TrimSpace(strings.TrimPrefix(line, "image inspect "))
				}
			}
			if inspected == "" {
				t.Fatalf("the container calls %q never inspected an image", calls)
			}
			if !strings.HasPrefix(inspected, "obor-check-linux") || !strings.Contains(inspected, ":1.27.5-") {
				t.Fatalf("precondition: the inspected image %q names no toolchain and fingerprint", inspected)
			}
			if curlCalls != "" {
				t.Errorf("the stub curl ran (%q): the image lookup fetches nothing", curlCalls)
			}
			if strings.Contains(calls, "create") {
				t.Errorf("the container calls %q created something though the run never started", calls)
			}

			if !c.down {
				if failed {
					t.Fatalf("%s with no image for its fingerprint is red:\n%s", c.target, out)
				}
				if want := "SKIP check-linux-machine: no image (run make linux-machine-image once, with the network)\n"; out != want {
					t.Errorf("the output %q, want the one skip line %q", out, want)
				}
				if strings.Count(calls, "\n") != 1 {
					t.Errorf("the container calls %q, want only the one image inspect (nothing created)", calls)
				}
				return
			}
			if !failed {
				t.Fatalf("%s with the container system down is green:\n%s", c.target, out)
			}
			if want := "FAIL " + c.prog + ": container system unavailable: Error: container system is not running\n"; !strings.HasPrefix(out, want) {
				t.Errorf("the output %q, want the FAIL line %q first (make's error trailer follows)", out, want)
			}
			if strings.Contains(out, "SKIP") {
				t.Errorf("the output %q carries a SKIP though the container system is down", out)
			}
			if !strings.Contains(calls, "image list\n") || strings.Count(calls, "\n") != 2 {
				t.Errorf("the container calls %q, want the inspect and the list that confirms the system is down", calls)
			}
		})
	}
}

// guestTreeFiles reads the tar the stub container saved from `container cp`: the regular files'
// contents by entry name, and every entry name in order.
func guestTreeFiles(t *testing.T, path string) (map[string]string, []string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("opening the guest tree tar the stub container saved: %v", err)
	}
	defer f.Close()
	r := tar.NewReader(f)
	files := map[string]string{}
	var names []string
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("reading the guest tree tar %s: %v", path, err)
		}
		names = append(names, h.Name)
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			continue
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatalf("reading %q in the guest tree tar %s: %v", h.Name, path, err)
		}
		files[h.Name] = string(b)
	}
	return files, names
}

// scripts/check-linux's guest copy (make check-linux, the stub container saves the tar `container cp`
// is handed): the guest runs the working tree, so an uncommitted change to a tracked file and an
// untracked file reach it as they are on disk, a tracked file deleted on disk is absent and breaks
// nothing, and no entry is under .git. Builds the guest image first (the stub records it), mutates
// the fixture worktree without committing, then runs check-linux.
func TestCheckLinuxCopiesWorkingTree(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		mutate      func(t *testing.T, root string)
		wantPath    string
		wantContent string
		absentPath  string
	}{
		{"an uncommitted change to a tracked file reaches the guest copy", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "VERSION"), "9.9.9\n")
		}, "VERSION", "9.9.9\n", ""},
		{"an untracked file reaches the guest copy", func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "untracked.txt"), "untracked\n")
		}, "untracked.txt", "untracked\n", ""},
		{"a deleted tracked file is absent from the guest copy and breaks nothing", func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "VERSION")); err != nil {
				t.Fatalf("deleting the tracked VERSION: %v", err)
			}
		}, "", "", "VERSION"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, _, _ := checkLinuxFixture(t)
			captured := filepath.Join(root, "guest-tree.tar")
			// Preconditions: VERSION is the committed fixture file, the untracked name is free, and
			// no guest tar has been captured yet.
			if got := readFile(t, filepath.Join(root, "VERSION")); got != "1.2.3\n" {
				t.Fatalf("precondition: the committed VERSION %q, want %q", got, "1.2.3\n")
			}
			if _, err := os.Stat(filepath.Join(root, "untracked.txt")); !os.IsNotExist(err) {
				t.Fatalf("precondition: untracked.txt already exists: %v", err)
			}
			if _, err := os.Stat(captured); !os.IsNotExist(err) {
				t.Fatalf("precondition: a guest tree tar is already captured: %v", err)
			}
			if outImg, failedImg := checkLinuxMake(t, root, "linux-image"); failedImg {
				t.Fatalf("precondition: linux-image is red:\n%s", outImg)
			}

			c.mutate(t, root)
			// Precondition: the mutation is on disk (uncommitted, untracked or deleted), so the
			// guest copy assertions below cannot pass on an untouched tree.
			if c.wantPath != "" {
				if got := readFile(t, filepath.Join(root, c.wantPath)); got != c.wantContent {
					t.Fatalf("precondition: %s on disk %q, want the mutated %q", c.wantPath, got, c.wantContent)
				}
			}
			if c.absentPath != "" {
				if _, err := os.Stat(filepath.Join(root, c.absentPath)); !os.IsNotExist(err) {
					t.Fatalf("precondition: the deleted %s is still on disk: %v", c.absentPath, err)
				}
			}

			out, failed := checkLinuxMake(t, root, "check-linux")
			if failed {
				t.Fatalf("check-linux on the working tree is red:\n%s", out)
			}
			files, names := guestTreeFiles(t, captured)
			for _, name := range names {
				for _, part := range strings.Split(name, "/") {
					if part == ".git" {
						t.Errorf("the guest copy carries %q, under .git", name)
					}
				}
			}
			if c.wantPath != "" {
				got, ok := files[c.wantPath]
				if !ok {
					t.Errorf("the guest copy has no %q (entries: %v)", c.wantPath, names)
				} else if got != c.wantContent {
					t.Errorf("the guest copy's %q is %q, want the working tree's %q", c.wantPath, got, c.wantContent)
				}
			}
			if c.absentPath != "" {
				if _, ok := files[c.absentPath]; ok {
					t.Errorf("the guest copy carries the deleted %q", c.absentPath)
				}
			}
		})
	}
}
