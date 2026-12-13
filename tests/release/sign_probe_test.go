//go:build release

package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scripts/sign probe on the scratch notification probe (macos/probe/): clang and codesign are the sign-app
// fixture's stubs (the codesign stub seals a bundle with the CFBundleIdentifier of its Info.plist); no keychain,
// no real signing.
func TestSignProbeBuildsTheBundleAndSignsItOnce(t *testing.T) {
	t.Parallel()
	a := newAppSign(t, false)
	writeFile(t, filepath.Join(a.root, "macos", "probe", "main.m"), string(treeFile(t, "macos/probe/main.m")))
	writeFile(t, filepath.Join(a.root, "macos", "probe", "Info.plist"), string(treeFile(t, "macos/probe/Info.plist")))
	writeExec(t, filepath.Join(a.bin, "clang"), `#!/bin/sh
echo "clang $*" >> "`+a.log+`"
out= prev=
for x in "$@"; do [ "$prev" = -o ] && out=$x; prev=$x; done
[ -n "$out" ] && [ -f "$x" ] || { echo "clang stub: no output or missing source in: $*" >&2; exit 1; }
mkdir -p "$(dirname "$out")" || exit 1
printf 'built by the clang stub from %s\n' "$x" > "$out" || exit 1
chmod +x "$out"
`)
	app := filepath.Join(a.root, "dist", "obor-probe.app")
	if _, err := os.Stat(app); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s exists before sign probe (stat err %v)", app, err)
	}

	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "sign"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script, "probe")
	cmd.Dir = a.root
	cmd.Env = a.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sign probe failed: %v:\n%s\ncalls:\n%s", err, out, strings.Join(a.calls(t, ""), "\n"))
	}

	plist := readFile(t, filepath.Join(app, "Contents", "Info.plist"))
	for _, want := range []string{"<string>dev.foksa.obor.probe</string>", "<string>obor-probe</string>", "<key>LSUIElement</key>\n\t<true/>"} {
		if !strings.Contains(plist, want) {
			t.Errorf("the bundle's Info.plist lacks %q:\n%s", want, plist)
		}
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "Resources", "obor.icns")); err != nil {
		t.Errorf("the bundle lacks Resources/obor.icns: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "obor-probe")); err != nil {
		t.Errorf("the bundle lacks its executable: %v", err)
	}
	builds := a.calls(t, "clang ")
	if len(builds) != 1 || !strings.Contains(builds[0], "-arch arm64 -arch x86_64") ||
		!strings.Contains(builds[0], "-framework UserNotifications") || !strings.HasSuffix(builds[0], "macos/probe/main.m") {
		t.Errorf("clang calls = %v, want one universal build of macos/probe/main.m with UserNotifications", builds)
	}
	signs := a.calls(t, "codesign --force --sign")
	wantSign := "codesign --force --sign Developer ID Application --options runtime --timestamp dist/obor-probe.app"
	if len(signs) != 1 || signs[0] != wantSign {
		t.Errorf("codesign signs = %v, want [%q] (hardened runtime, no entitlements)", signs, wantSign)
	}
	if sealed := readFile(t, filepath.Join(app, "Contents", "_CodeSignature", "CodeResources")); strings.TrimSpace(sealed) != "signed:dev.foksa.obor.probe" {
		t.Errorf("the bundle is sealed as %q, want signed:dev.foksa.obor.probe", sealed)
	}
	if n := len(a.calls(t, "notarytool")); n != 0 {
		t.Errorf("notarytool called %d times, want none (the probe is never downloaded)", n)
	}
}
