//go:build release

package release

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
// read the guest copy), answers exec with a passing inner run's output, and answers machine runs by
// printing the guest-go.out/guest-tier.out scenario files a run test writes (with their .rc exit
// statuses) for its go test and conformance commands; the stub curl likewise serves the pinned
// manifests and tarball from the fixture-pin file a run test writes (no such file: it exits 1),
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
	pinFile := filepath.Join(root, "fixture-pin")
	guestGoOut := filepath.Join(root, "guest-go.out")
	guestGoRC := filepath.Join(root, "guest-go.rc")
	guestTierOut := filepath.Join(root, "guest-tier.out")
	guestTierRC := filepath.Join(root, "guest-tier.rc")
	writeExec(t, filepath.Join(root, "stub", "container"), "#!/bin/sh\n"+
		"printf '%s\\n' \"$*\" >> \""+log+"\"\n"+
		"case \"$1 $2\" in\n"+
		"  \"build --progress\")\n"+
		"    prev=\n"+
		"    for a in \"$@\"; do\n"+
		"      if [ \"$prev\" = \"-t\" ]; then printf '%s\\n' \"$a\" > \""+state+"\"; fi\n"+
		"      prev=$a\n"+
		"    done ;;\n"+
		"  \"system status\")\n"+
		"    if [ -f \""+down+"\" ]; then printf '%s\\n' 'Error: container system is not running' >&2; exit 1; fi\n"+
		"    printf '%s\\n' 'status running' ;;\n"+
		"  \"system start\")\n"+
		"    if [ -f \""+filepath.Join(root, "container-start-fails")+"\" ]; then printf '%s\\n' 'Error: launching container-apiserver failed' >&2; exit 1; fi\n"+
		"    rm -f \""+down+"\"\n"+
		"    printf '%s\\n' 'Launching container-apiserver...' ;;\n"+
		"  \"image inspect\")\n"+
		"    if [ -f \""+down+"\" ]; then printf '%s\\n' 'Error: container system is not running' >&2; exit 1; fi\n"+
		"    if [ \"$3\" = \"$(cat \""+state+"\" 2>/dev/null)\" ]; then exit 0; fi\n"+
		"    printf 'Error: image not found: %s\\n' \"$3\" >&2; exit 1 ;;\n"+
		"  \"image list\")\n"+
		"    if [ -f \""+down+"\" ]; then printf '%s\\n' 'Error: container system is not running' >&2; exit 1; fi\n"+
		"    img=$(cat \""+state+"\" 2>/dev/null)\n"+
		"    if [ -n \"$img\" ]; then printf 'NAME TAG DIGEST\\n%s %s d1\\n%s 1.27.5-oldtag d2\\n' \"${img%%:*}\" \"${img##*:}\" \"${img%%:*}\"; fi ;;\n"+
		"  \"machine create\") ;;\n"+
		"  \"machine delete\") ;;\n"+
		"  \"machine run\")\n"+
		"    case \"$*\" in\n"+
		"      *\"loginctl enable-linger\"*) ;;\n"+
		"      *\"systemctl --user is-system-running\"*) ;;\n"+
		"      *\"tar -xf -\"*) ;;\n"+
		"      *\"mkdir -p\"*) ;;\n"+
		"      *\"tar -xzf -\"*) ;;\n"+
		"      *\"install -m 0755\"*) ;;\n"+
		"      *\"ln -sf\"*) ;;\n"+
		"      *\"rex version\"*) printf '%s\\n' 'rex 1.0.1 (fd6318a2a8b1aeb29f554dc25d55aaaa8febbdb0)' ;;\n"+
		"      *\"hc --version\"*) printf '%s\\n' 'hc 0.1.23' ;;\n"+
		"      *\"go test\"*) cat \""+guestGoOut+"\"; exit \"$(cat \""+guestGoRC+"\" 2>/dev/null || printf 1)\" ;;\n"+
		"      *\"conformance\"*) cat \""+guestTierOut+"\"; exit \"$(cat \""+guestTierRC+"\" 2>/dev/null || printf 1)\" ;;\n"+
		"      *) printf 'stub container: unhandled machine run: %s\\n' \"$*\" >&2; exit 1 ;;\n"+
		"    esac ;;\n"+
		"  \"cp \"*) cp \"$2\" \""+captured+"\" ;;\n"+
		"  exec*) printf '%s\\n' 'ok example.com/fx 0.01s' 'go test: 1 pass, 0 fail' ;;\n"+
		"esac\n")
	// A stub curl that logs, and (only when a run test wrote the pin file) serves a manifest naming
	// that pin and a tarball whose sha256 is the pin: a run test patches the fixture script's real
	// pins to the pin file's digest, which no fake tarball could otherwise match. The terminal mode's
	// fetch must not run on its validation or SKIP paths, where no pin file exists and this exits 1.
	writeExec(t, filepath.Join(root, "stub", "curl"), "#!/bin/sh\n"+
		"printf '%s\\n' \"$*\" >> \""+filepath.Join(root, "curl.log")+"\"\n"+
		"pin=$(cat \""+pinFile+"\" 2>/dev/null) || exit 1\n"+
		"out_file=\n"+
		"url=\n"+
		"prev=\n"+
		"for a in \"$@\"; do\n"+
		"  if [ \"$prev\" = \"-o\" ]; then out_file=$a; fi\n"+
		"  case \"$a\" in http*) url=$a ;; esac\n"+
		"  prev=$a\n"+
		"done\n"+
		"if [ -z \"$out_file\" ] || [ -z \"$url\" ]; then exit 1; fi\n"+
		"case \"$url\" in\n"+
		"  *manifest.json)\n"+
		"    printf '%s\\n' '{' '  \"linux-aarch64\": {' '    \"sha256\": \"'\"$pin\"'\"' '  },' '  \"linux-x86_64\": {' '    \"sha256\": \"'\"$pin\"'\"' '  }' '}' > \"$out_file\" ;;\n"+
		"  *herdr-core-linux-*)\n"+
		"    printf 'fixture terminal tarball\\n' > \"$out_file\" ;;\n"+
		"  *api/releases/rex/stable)\n"+
		"    printf '%s\\n' '{\"version\":\"1.0.1\",\"commit\":\"fd6318a2a8b1aeb29f554dc25d55aaaa8febbdb0\"}' '{\"filename\":\"rex-linux-arm64.tar.gz\",\"sha256\":\"'\"$pin\"'\"}' '{\"filename\":\"rex-linux-amd64.tar.gz\",\"sha256\":\"'\"$pin\"'\"}' > \"$out_file\" ;;\n"+
		"  *rex-linux-*)\n"+
		"    printf 'fixture terminal tarball\\n' > \"$out_file\" ;;\n"+
		"  *) exit 1 ;;\n"+
		"esac\n")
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
			if strings.Contains(calls, "system start") || strings.Contains(calls, "system status") {
				t.Errorf("the container calls %q started or checked the container service: a running service is left alone", calls)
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

// checkLinuxGuestRun prepares a fixture for a machine or terminal run against the stub container: it
// writes the guest-go and guest-tier scenario answers (output and exit status) the stub machine run
// prints, and the fixture pin (the sha256 of the stub curl's tarball bytes) the stub curl serves its
// manifests and tarball for, patching the fixture script copy's four real terminal pins to that digest
// (all four, whichever arch this Mac is: the copy is the fixture's, never the tree's). A pin missing
// from the script fails the precondition, so rotating a pin updates this list with it.
func checkLinuxGuestRun(t *testing.T, root, goOut string, goRC int, tierOut string, tierRC int) {
	t.Helper()
	pin := fmt.Sprintf("%x", sha256.Sum256([]byte("fixture terminal tarball\n")))
	writeFile(t, filepath.Join(root, "fixture-pin"), pin+"\n")
	writeFile(t, filepath.Join(root, "guest-go.out"), goOut)
	writeFile(t, filepath.Join(root, "guest-go.rc"), strconv.Itoa(goRC)+"\n")
	writeFile(t, filepath.Join(root, "guest-tier.out"), tierOut)
	writeFile(t, filepath.Join(root, "guest-tier.rc"), strconv.Itoa(tierRC)+"\n")
	scriptPath := filepath.Join(root, "scripts", "check-linux")
	body := readFile(t, scriptPath)
	for _, orig := range []string{
		"7ea2d4a3ed1d5b8b93331f72666aabf6e219dc73c1791a84ab4ff4a6ef93483d", // hc aarch64
		"c2779a183d8dae5183e08a3492b7fcb24e95d5da26386428365a884a9c02066d", // hc x86_64
		"8668f9a895c444e18c6df83094e290cdb920c5ae7cbc92eb4d3e12fc10d05cea", // rex arm64
		"5edbd023e837b88cc376b547ac0c8408091930ba61cb941e5b429da1e22a19ac", // rex amd64
	} {
		if !strings.Contains(body, orig) {
			t.Fatalf("precondition: the fixture script names no pin %s to patch to the fixture pin", orig)
		}
		body = strings.ReplaceAll(body, orig, pin)
	}
	if got := strings.Count(body, pin); got != 4 {
		t.Fatalf("precondition: the patched fixture script names the fixture pin %d times, want 4", got)
	}
	writeFile(t, scriptPath, body)
}

// scripts/check-linux terminal (make check-linux-terminal TERMINAL=hc|rex): a TERMINAL naming neither (or
// none) fails before any container call or fetch, naming the supported ones; with TERMINAL=hc or rex and
// no image for the current fingerprint it prints the one SKIP line and stays green, fetching nothing and
// creating nothing. The run rows build the stub machine image and answer the guest runs from scenario
// files (checkLinuxGuestRun): a clean run of each of machine, hc and rex ends in its summary line, and
// the shared go test verdict fails a run with a skipped test (naming it), with no ok summary, or with a
// non-zero exit. The fetch, install and tier runs against a real machine image and the pinned tarballs
// are proven by a real run on a Mac, not against the stub container here.
func TestCheckLinuxTerminalWiring(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		term     string
		target   string // "" means check-linux-terminal
		fail     bool   // an invalid TERMINAL: red before any container call or fetch
		run      bool   // a stub machine run: the machine image built, guest answers from scenario files
		goOut    string
		goRC     int
		tierOut  string
		tierRC   int
		wantLine string
		wantFail bool
	}{
		{name: "no TERMINAL: the FAIL line, red, nothing fetched or created", term: "", fail: true},
		{name: "TERMINAL=bogus: neither supported terminal, red, nothing fetched or created", term: "bogus", fail: true},
		{name: "TERMINAL=hc with no image: the SKIP line, green, nothing fetched or created", term: "hc"},
		{name: "TERMINAL=rex with no image: the SKIP line, green, nothing fetched or created", term: "rex"},
		{name: "machine clean run: the summary line, green, machine deleted", target: "check-linux-machine", run: true,
			goOut: "ok example.com/a 0.01s\nok example.com/b 0.01s\n", wantLine: "check-linux-machine: go test: 2 pass, 0 fail"},
		{name: "machine run with a skipped test: FAIL naming it, machine deleted", target: "check-linux-machine", run: true,
			goOut:    "--- SKIP: TestNeedsUserManager (0.00s)\nok example.com/a 0.01s\n",
			wantLine: "FAIL check-linux-machine: go test: 1 pass, 0 fail; skipped: TestNeedsUserManager", wantFail: true},
		{name: "machine run with no go test summary: FAIL, machine deleted", target: "check-linux-machine", run: true,
			goOut: "no package answered\n", wantLine: "FAIL check-linux-machine: go test exited 0 with no go test summary", wantFail: true},
		{name: "machine run exiting non-zero: FAIL with its summary, machine deleted", target: "check-linux-machine", run: true,
			goOut: "FAIL example.com/a 0.01s\n", goRC: 1, wantLine: "FAIL check-linux-machine: go test: 0 pass, 1 fail", wantFail: true},
		{name: "hc clean run: the summary line, green, machine deleted", term: "hc", run: true,
			goOut: "ok example.com/hc 0.01s\n", tierOut: "PASS hc probes\nPASS keys probe\n",
			wantLine: "check-linux-terminal: hc 4 pass, 0 fail, 0 skip, 0 warn"},
		{name: "hc integration run with a skipped test and an ok line: FAIL naming the test, machine deleted", term: "hc", run: true,
			goOut: "--- SKIP: TestNeedsCore (0.00s)\nok example.com/hc 0.01s\n", tierOut: "PASS hc probes\nPASS keys probe\n",
			wantLine: "FAIL check-linux-terminal: hc 4 pass, 0 fail, 0 skip, 0 warn; integration skipped: TestNeedsCore", wantFail: true},
		{name: "hc integration run with no summary: FAIL, machine deleted", term: "hc", run: true,
			goOut: "no ok line here\n", tierOut: "PASS hc probes\nPASS keys probe\n",
			wantLine: "FAIL check-linux-terminal: hc 4 pass, 0 fail, 0 skip, 0 warn", wantFail: true},
		{name: "hc integration run exiting non-zero: FAIL, machine deleted", term: "hc", run: true,
			goOut: "ok example.com/hc 0.01s\n", goRC: 1, tierOut: "PASS hc probes\nPASS keys probe\n",
			wantLine: "FAIL check-linux-terminal: hc 4 pass, 0 fail, 0 skip, 0 warn", wantFail: true},
		{name: "rex clean run: the summary line, green, machine deleted", term: "rex", run: true,
			tierOut: "PASS rex probes\nPASS keys probe\n", wantLine: "check-linux-terminal: rex 4 pass, 0 fail, 0 skip, 0 warn"},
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

			if c.run {
				checkLinuxGuestRun(t, root, c.goOut, c.goRC, c.tierOut, c.tierRC)
				if outImg, failedImg := checkLinuxMake(t, root, "linux-machine-image"); failedImg {
					t.Fatalf("precondition: linux-machine-image is red:\n%s", outImg)
				}
				if built := strings.TrimSpace(readFile(t, filepath.Join(root, "image.name"))); !strings.HasPrefix(built, "obor-check-linux-machine:1.27.5-") {
					t.Fatalf("precondition: the built machine image %q names no toolchain and fingerprint", built)
				}
				target := c.target
				if target == "" {
					target = "check-linux-terminal"
				}
				var vars []string
				if target == "check-linux-terminal" {
					vars = []string{"TERMINAL=" + c.term}
				}
				out, failed := checkLinuxMakeArgs(t, root, target, vars...)
				calls, curlCalls := readFileOr(log), readFileOr(curlLog)
				if c.wantFail {
					if !failed {
						t.Fatalf("%s run is green, want the FAIL line %q:\n%s", target, c.wantLine, out)
					}
				} else if failed {
					t.Fatalf("%s clean run is red:\n%s", target, out)
				}
				if !strings.Contains(out, c.wantLine) {
					t.Errorf("the output %q lacks the line %q", out, c.wantLine)
				}
				if !c.wantFail && lastLine(out) != c.wantLine {
					t.Errorf("the last line %q, want the summary %q:\n%s", lastLine(out), c.wantLine, out)
				}
				// The runs' own output is printed before the summary line.
				for _, src := range []string{c.goOut, c.tierOut} {
					printed := src
					if i := strings.IndexByte(printed, '\n'); i >= 0 {
						printed = printed[:i]
					}
					if printed != "" && !strings.Contains(out, printed) {
						t.Errorf("the run's output %q is not printed:\n%s", printed, out)
					}
				}
				wantCalls := []string{"machine create --home-mount none", "machine delete"}
				switch {
				case target == "check-linux-machine":
					wantCalls = append(wantCalls, "go test -tags integration -count=1 -v ./internal/service ./internal/osnotify ./internal/sysproc")
					if curlCalls != "" {
						t.Errorf("the machine run fetched %q: it fetches nothing", curlCalls)
					}
				case c.term == "hc":
					wantCalls = append(wantCalls, "KIND=hc", "KIND=keys TERMINAL=hc",
						"go test -tags integration -count=1 -v ./internal/hc",
						"releases.herdr.dev/core/0.1.23/manifest.json", "herdr-core-linux-")
				case c.term == "rex":
					wantCalls = append(wantCalls, "KIND=rex", "KIND=keys TERMINAL=rex",
						"blob.superlogical.com/api/releases/rex/stable", "rex-linux-")
				}
				for _, want := range wantCalls {
					if !strings.Contains(calls, want) && !strings.Contains(curlCalls, want) {
						t.Errorf("the container and curl calls lack %q:\ncontainer:\n%s\ncurl:\n%s", want, calls, curlCalls)
					}
				}
				return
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

// scripts/check-linux's image lookup (check, machine, terminal hc and rex): a container service that is
// not running ("container system is not running") is started once (with its bounded timeout, stdin closed,
// never stopped), waited on until it answers, and the lookup goes on: with no image for the current
// fingerprint that is the one SKIP line, green, creating and fetching nothing, in every branch; with the
// service up and no image it stays the one SKIP line without a start. A start that fails is the FAIL line
// red, naming the start's error, creating and fetching nothing.
func TestCheckLinuxImageLookup(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		target     string
		vars       []string
		prog       string
		skip       string
		down       bool
		startFails bool
	}{
		{"check with the container service down: started, then the SKIP line, green, nothing created", "check-linux", nil,
			"check-linux", "SKIP check-linux: no image (run make linux-image once, with the network)\n", true, false},
		{"machine with the container service down: started, then the SKIP line, green, nothing created", "check-linux-machine", nil,
			"check-linux-machine", "SKIP check-linux-machine: no image (run make linux-machine-image once, with the network)\n", true, false},
		{"terminal hc with the container service down: started, then the SKIP line, green, nothing fetched or created", "check-linux-terminal",
			[]string{"TERMINAL=hc"}, "check-linux-terminal",
			"SKIP check-linux-terminal: no image (run make linux-machine-image once, with the network)\n", true, false},
		{"terminal rex with the container service down: started, then the SKIP line, green, nothing fetched or created", "check-linux-terminal",
			[]string{"TERMINAL=rex"}, "check-linux-terminal",
			"SKIP check-linux-terminal: no image (run make linux-machine-image once, with the network)\n", true, false},
		{"check with a failed start: the FAIL line with its error, red, nothing created", "check-linux", nil,
			"check-linux", "", true, true},
		{"machine with a failed start: the FAIL line with its error, red, nothing created", "check-linux-machine", nil,
			"check-linux-machine", "", true, true},
		{"machine with no image and the service up: the SKIP line, green, no start, nothing created", "check-linux-machine", nil,
			"check-linux-machine", "SKIP check-linux-machine: no image (run make linux-machine-image once, with the network)\n", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, log, _ := checkLinuxFixture(t)
			// Preconditions: the fixture's Makefile has the target, the stub container has not run
			// yet, and the down and failed-start markers are in place exactly in their rows.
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
				t.Fatalf("precondition: the container-down marker is present though the service is up: %v", err)
			}
			startFails := filepath.Join(root, "container-start-fails")
			if c.startFails {
				if _, err := os.Stat(down); err != nil {
					t.Fatalf("precondition: a failed start needs the service down first: %v", err)
				}
				writeFile(t, startFails, "fail\n")
				if _, err := os.Stat(startFails); err != nil {
					t.Fatalf("precondition: the container-start-fails marker is not in place: %v", err)
				}
			} else if _, err := os.Stat(startFails); !os.IsNotExist(err) {
				t.Fatalf("precondition: the container-start-fails marker is present though the start should not fail: %v", err)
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
			if strings.Contains(calls, "system stop") {
				t.Errorf("the container calls %q stopped the container service: the scripts never stop it", calls)
			}

			if c.startFails {
				if !failed {
					t.Fatalf("%s with a failed container start is green:\n%s", c.target, out)
				}
				if want := "FAIL " + c.prog + ": container system unavailable: Error: launching container-apiserver failed\n"; !strings.HasPrefix(out, want) {
					t.Errorf("the output %q, want the FAIL line %q first (make's error trailer follows)", out, want)
				}
				if strings.Contains(out, "SKIP") {
					t.Errorf("the output %q carries a SKIP though the container start failed", out)
				}
				if !strings.Contains(calls, "system start --timeout 60\n") || strings.Count(calls, "system start") != 1 {
					t.Errorf("the container calls %q, want the one bounded system start", calls)
				}
				return
			}
			if failed {
				t.Fatalf("%s with the container service and no image for its fingerprint is red:\n%s", c.target, out)
			}
			if out != c.skip {
				t.Errorf("the output %q, want the one skip line %q", out, c.skip)
			}
			if c.down {
				if !strings.Contains(calls, "system start --timeout 60\n") || strings.Count(calls, "system start") != 1 {
					t.Errorf("the container calls %q, want the one bounded system start", calls)
				}
				if !strings.Contains(calls, "system status\n") {
					t.Errorf("the container calls %q never waited on the service status", calls)
				}
				if got := strings.Count(calls, "image inspect "); got != 2 {
					t.Errorf("the container calls %q inspected the image %d times, want 2 (the lookup retried after the start)", calls, got)
				}
				return
			}
			if strings.Contains(calls, "system start") {
				t.Errorf("the container calls %q started the service that was already running", calls)
			}
			if strings.Count(calls, "\n") != 1 {
				t.Errorf("the container calls %q, want only the one image inspect (nothing created)", calls)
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

// scripts/check-linux's guest copy (make check-linux, the stub container saves the tar `container cp`
// is handed): a tracked file carrying an extended attribute reaches the guest with no AppleDouble
// ._ entry beside it — stage_tree runs its tar with COPYFILE_DISABLE=1, so macOS bsdtar writes no
// ._ entry for the attribute (GNU tar ignores the variable). Builds the guest image first (the stub
// records it), sets the attribute on the fixture's tracked VERSION without committing, then runs
// check-linux. Skipped where xattr is missing.
func TestCheckLinuxStageTreeNoAppleDouble(t *testing.T) {
	t.Parallel()
	xattrBin, err := exec.LookPath("xattr")
	if err != nil {
		t.Skipf("no xattr on PATH: %v", err)
	}
	root, _, _ := checkLinuxFixture(t)
	captured := filepath.Join(root, "guest-tree.tar")
	// Preconditions: VERSION is the committed fixture file and no guest tar has been captured yet.
	if got := readFile(t, filepath.Join(root, "VERSION")); got != "1.2.3\n" {
		t.Fatalf("precondition: the committed VERSION %q, want %q", got, "1.2.3\n")
	}
	if _, err := os.Stat(captured); !os.IsNotExist(err) {
		t.Fatalf("precondition: a guest tree tar is already captured: %v", err)
	}
	if outImg, failedImg := checkLinuxMake(t, root, "linux-image"); failedImg {
		t.Fatalf("precondition: linux-image is red:\n%s", outImg)
	}

	versionPath := filepath.Join(root, "VERSION")
	if out, err := exec.Command(xattrBin, "-w", "user.obor-test", "probe", versionPath).CombinedOutput(); err != nil {
		t.Fatalf("precondition: setting the xattr on VERSION failed: %v\n%s", err, out)
	}
	// Precondition: the attribute is on the tracked file, so a tar honouring it could write the
	// AppleDouble entry this test refuses.
	attrs, err := exec.Command(xattrBin, "-l", versionPath).CombinedOutput()
	if err != nil {
		t.Fatalf("precondition: listing VERSION's xattrs failed: %v\n%s", err, attrs)
	}
	if !strings.Contains(string(attrs), "user.obor-test") {
		t.Fatalf("precondition: VERSION carries xattrs %q, want user.obor-test among them", attrs)
	}

	out, failed := checkLinuxMake(t, root, "check-linux")
	if failed {
		t.Fatalf("check-linux on the working tree is red:\n%s", out)
	}
	files, names := guestTreeFiles(t, captured)
	if got, ok := files["VERSION"]; !ok {
		t.Errorf("the guest copy has no VERSION (entries: %v)", names)
	} else if got != "1.2.3\n" {
		t.Errorf("the guest copy's VERSION is %q, want %q", got, "1.2.3\n")
	}
	for _, name := range names {
		for _, part := range strings.Split(name, "/") {
			if strings.HasPrefix(part, "._") {
				t.Errorf("the guest copy carries the AppleDouble entry %q beside its file", name)
			}
		}
	}
}
