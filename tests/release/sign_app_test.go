//go:build release

package release

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"obor/internal/help"
	"obor/internal/web"
)

// scripts/sign app on the obor app (macos/): clang, codesign, xcrun and ditto are stubs on PATH (no keychain, no
// network, no real signing): the clang stub writes the bundle's executable, the codesign stub seals a bundle by
// writing its Contents/_CodeSignature/CodeResources with the identifier its Info.plist names and answers -dv from
// it, the ditto stub writes the bundle's file list as the zip, and the xcrun stub's notarytool answers with a
// status held in its state dir while its stapler writes and validates Contents/CodeResources.

// appSign is one sign-app fixture: a repo root holding macos/main.m and the bundle's Info.plist and
// Resources/obor.icns from the kit tree.
type appSign struct {
	root  string // the fixture repo (sign app's cwd)
	bin   string // the stubs: clang, codesign, xcrun, ditto
	state string // status (the notarytool submit's answer, default Accepted), submits (a counter), zipped
	log   string // one line per stub call
	tmp   string // TMPDIR for the run's temp zip and copy
}

func newAppSign(t *testing.T, sealed bool) *appSign {
	t.Helper()
	base := t.TempDir()
	a := &appSign{
		root:  filepath.Join(base, "repo"),
		bin:   filepath.Join(base, "bin"),
		state: filepath.Join(base, "state"),
		log:   filepath.Join(base, "calls.log"),
		tmp:   filepath.Join(base, "tmp"),
	}
	for _, d := range []string{a.root, a.bin, a.state, a.tmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(a.root, "macos", "main.m"), string(treeFile(t, "macos/main.m")))
	writeFile(t, filepath.Join(a.root, "macos", "obor.app", "Contents", "Info.plist"),
		string(treeFile(t, "macos/obor.app/Contents/Info.plist")))
	writeFile(t, filepath.Join(a.root, "macos", "obor.app", "Contents", "Resources", "obor.icns"),
		string(treeFile(t, "macos/obor.app/Contents/Resources/obor.icns")))
	if sealed {
		writeFile(t, filepath.Join(a.root, "macos", "obor.app", "Contents", "MacOS", "obor-app"), "sealed stub executable\n")
		writeFile(t, filepath.Join(a.root, "macos", "obor.app", "Contents", "_CodeSignature", "CodeResources"),
			"signed:dev.foksa.obor.app\n")
		writeFile(t, filepath.Join(a.root, "macos", "obor.app", "Contents", "CodeResources"), "stapled ticket\n")
	}
	writeExec(t, filepath.Join(a.bin, "clang"), `#!/bin/sh
echo "clang $*" >> "`+a.log+`"
out= prev=
for x in "$@"; do [ "$prev" = -o ] && out=$x; prev=$x; done
[ -n "$out" ] && [ -f "$x" ] || { echo "clang stub: no output or missing source in: $*" >&2; exit 1; }
mkdir -p "$(dirname "$out")" || exit 1
printf 'built by the clang stub from %s\n' "$x" > "$out" || exit 1
chmod +x "$out"
`)
	writeExec(t, filepath.Join(a.bin, "codesign"), `#!/bin/sh
echo "codesign $*" >> "`+a.log+`"
f=
for x in "$@"; do f=$x; done
sid_of() {
  if [ -d "$1" ]; then m="$1/Contents/_CodeSignature/CodeResources"; else m="$1"; fi
  [ -f "$m" ] || return 1
  sed -n 's/^signed://p' "$m" | tail -n 1
}
team_of() {
  if [ -d "$1" ]; then m="$1/Contents/_CodeSignature/CodeResources"; else m="$1"; fi
  [ -f "$m" ] || return 1
  sed -n 's/^team://p' "$m" | tail -n 1
}
case " $* " in
  *" --sign "*)
    if [ -d "$f" ]; then
      id=$(awk '/<key>CFBundleIdentifier<\/key>/{getline; sub(/.*<string>/, ""); sub(/<\/string>.*/, ""); print; exit}' "$f/Contents/Info.plist")
      [ -n "$id" ] || { echo "codesign stub: no CFBundleIdentifier in $f" >&2; exit 1; }
      mkdir -p "$f/Contents/_CodeSignature" || exit 1
      printf 'signed:%s\n' "$id" > "$f/Contents/_CodeSignature/CodeResources" || exit 1
      rm -f "$f/Contents/CodeResources"
    else
      ident= prev=
      for x in "$@"; do [ "$prev" = --identifier ] && ident=$x; prev=$x; done
      printf 'signed:%s\n' "$ident" >> "$f" || exit 1
    fi ;;
  *" --verify "*)
    sid=$(sid_of "$f") || { echo "$f: code object is not signed at all (stub)" >&2; exit 1; }
    [ -n "$sid" ] || { echo "$f: code object is not signed at all (stub)" >&2; exit 1; } ;;
  *" -dv "*)
    sid=$(sid_of "$f") || { echo "$f: code object is not signed at all (stub)" >&2; exit 1; }
    team=$(team_of "$f" || true)
    echo "Executable=$f" >&2
    echo "Identifier=$sid" >&2
    echo "TeamIdentifier=${team:-TESTTEAM}" >&2 ;;
  *" --remove-signature "*)
    if [ -d "$f" ]; then
      rm -f "$f/Contents/_CodeSignature/CodeResources" "$f/Contents/CodeResources"
    else
      sed '/^signed:/d' "$f" > "$f.stubtmp" && mv "$f.stubtmp" "$f"
    fi ;;
  *) echo "codesign stub: unexpected $*" >&2; exit 2 ;;
esac
`)
	writeExec(t, filepath.Join(a.bin, "ditto"), `#!/bin/sh
echo "ditto $*" >> "`+a.log+`"
prev= prev2=
for x in "$@"; do prev2=$prev; prev=$x; done
src=$prev2 dst=$prev
[ -d "$src" ] && [ -n "$dst" ] || { echo "ditto stub: bad args $*" >&2; exit 1; }
mkdir -p "$(dirname "$dst")" || exit 1
(cd "$(dirname "$src")" && find "$(basename "$src")" -type f | sort) > "$dst" || exit 1
`)
	writeExec(t, filepath.Join(a.bin, "xcrun"), `#!/bin/sh
echo "xcrun $*" >> "`+a.log+`"
st="`+a.state+`"
case $1 in
  notarytool)
    case $2 in
      submit)
        [ -f "$3" ] || { echo "xcrun stub: submitted zip $3 is missing" >&2; exit 1; }
        cat "$3" >> "$st/zipped" || exit 1
        k=$(( $(cat "$st/submits" 2> /dev/null || echo 0) + 1 ))
        echo "$k" > "$st/submits"
        s=$(cat "$st/status" 2> /dev/null || echo Accepted)
        printf '{"id":"sub-%s","status":"%s","message":"stub"}\n' "$k" "$s" ;;
      *) echo "xcrun stub: unexpected notarytool $*" >&2; exit 2 ;;
    esac ;;
  stapler)
    case $2 in
      staple)
        [ -f "$3/Contents/_CodeSignature/CodeResources" ] || { echo "xcrun stub: $3 is not signed" >&2; exit 1; }
        printf 'stapled ticket\n' > "$3/Contents/CodeResources" || exit 1 ;;
      validate)
        [ -f "$3/Contents/CodeResources" ] || { echo "$3: no stapled ticket (stub)" >&2; exit 1; } ;;
      *) echo "xcrun stub: unexpected stapler $*" >&2; exit 2 ;;
    esac ;;
  *) echo "xcrun stub: unexpected $*" >&2; exit 2 ;;
esac
`)
	return a
}

// env is the fixture's environment with the stubs first on PATH, no OBOR_SIGN_IDENTITY (the default partial name)
// and TMPDIR in the fixture, so the run's temp zip and copy stay inside it.
func (a *appSign) env() []string {
	var env []string
	for _, kv := range plainMakeEnv() {
		switch {
		case strings.HasPrefix(kv, "OBOR_SIGN_IDENTITY="), strings.HasPrefix(kv, "TMPDIR="):
			continue
		case strings.HasPrefix(kv, "PATH="):
			kv = "PATH=" + a.bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
		env = append(env, kv)
	}
	return append(env, "TMPDIR="+a.tmp)
}

// calls is the stub log's lines that contain s.
func (a *appSign) calls(t *testing.T, s string) []string {
	t.Helper()
	b, err := os.ReadFile(a.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, s) {
			out = append(out, l)
		}
	}
	return out
}

func (a *appSign) setStatus(t *testing.T, s string) {
	t.Helper()
	writeFile(t, filepath.Join(a.state, "status"), s+"\n")
}

// runApp runs the kit's scripts/sign app (the real script and release-lib.sh) in the fixture repo, with any extra
// arguments after app (args is --force or empty).
func (a *appSign) runApp(t *testing.T, args ...string) (string, bool) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "sign"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{script, "app"}, args...)...)
	cmd.Dir = a.root
	cmd.Env = a.env()
	b, err := cmd.CombinedOutput()
	return string(b), err != nil
}

// lib sources the kit's release-lib.sh (its path as $0) and runs source in the fixture repo with the stubs on PATH.
func (a *appSign) lib(t *testing.T, source string) string {
	t.Helper()
	lib, err := filepath.Abs(filepath.Join("..", "..", "scripts", "release-lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", source, lib)
	cmd.Dir = a.root
	cmd.Env = a.env()
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("release-lib helper %q failed: %v:\n%s", source, err, b)
	}
	return strings.TrimSpace(string(b))
}

// unsigned → built, signed, submitted, stapled, the copy verified: one clang of the program for both architectures, one
// codesign of the bundle (no --identifier: it takes CFBundleIdentifier), one submit --wait of the ditto zip (the
// icon in Resources included), one staple, and a verify of a copy in a temp dir; the bundle then holds its five
// files and ends "commit … (5 files)".
func TestSignAppBuildsSignsNotarizesStaplesAndVerifiesACopy(t *testing.T) {
	t.Parallel()
	a := newAppSign(t, false)
	exe := filepath.Join(a.root, "macos", "obor.app", "Contents", "MacOS", "obor-app")
	if _, err := os.Stat(exe); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s exists before sign app (stat err %v)", exe, err)
	}

	out, failed := a.runApp(t)
	if failed {
		t.Fatalf("sign app on the unsigned app failed:\n%s\ncalls:\n%s", out, strings.Join(a.calls(t, ""), "\n"))
	}
	if got := a.calls(t, "clang -fobjc-arc -arch arm64 -arch x86_64 -mmacosx-version-min=13.0 -framework AppKit -framework UserNotifications -o macos/obor.app/Contents/MacOS/obor-app macos/main.m"); len(got) != 1 {
		t.Errorf("clang calls = %v, want one build of the program for both architectures", got)
	}
	signs := a.calls(t, "codesign --force --sign")
	wantSign := "codesign --force --sign Developer ID Application --options runtime --timestamp macos/obor.app"
	if len(signs) != 1 || signs[0] != wantSign {
		t.Errorf("codesign signs = %v, want [%q]", signs, wantSign)
	}
	submits := a.calls(t, "notarytool submit")
	if len(submits) != 1 || !strings.Contains(submits[0], "--wait") || !strings.Contains(submits[0], "--timeout 2h") {
		t.Errorf("notarytool submits = %v, want one submit --wait with the 2h bound", submits)
	}
	if got := a.calls(t, "ditto -c -k --keepParent macos/obor.app "); len(got) != 1 {
		t.Errorf("ditto calls = %v, want one zip of the built bundle", got)
	}
	zipped := readFile(t, filepath.Join(a.state, "zipped"))
	if !strings.Contains(zipped, "obor.app/Contents/MacOS/obor-app") || !strings.Contains(zipped, "obor.app/Contents/Info.plist") ||
		!strings.Contains(zipped, "obor.app/Contents/Resources/obor.icns") {
		t.Errorf("the submitted zip holds %q, want the built executable, the Info.plist and Resources/obor.icns", zipped)
	}
	if got := a.calls(t, "xcrun stapler staple macos/obor.app"); len(got) != 1 {
		t.Errorf("staple calls = %v, want one staple of the bundle", got)
	}
	copyVerified, copyStapled := false, false
	for _, l := range a.calls(t, "codesign --verify --strict ") {
		if strings.Contains(l, "/copy/obor.app") {
			copyVerified = true
		}
	}
	for _, l := range a.calls(t, "xcrun stapler validate ") {
		if strings.Contains(l, "/copy/obor.app") {
			copyStapled = true
		}
	}
	if !copyVerified || !copyStapled {
		t.Errorf("the copy was not verified (verify %v, validate %v):\n%s", copyVerified, copyStapled, strings.Join(a.calls(t, ""), "\n"))
	}
	if !strings.Contains(out, "sign: notarization sub-1: Accepted") {
		t.Errorf("sign app does not report the notarization Accepted:\n%s", out)
	}
	if !strings.Contains(out, "sign: the copy verifies: git keeps macos/obor.app") {
		t.Errorf("sign app does not say the copy verifies:\n%s", out)
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); lines[len(lines)-1] != "sign: commit macos/obor.app (5 files)" {
		t.Errorf("sign app does not end with the commit line:\n%s", out)
	}
	var files []string
	appDir := filepath.Join(a.root, "macos", "obor.app")
	if err := filepath.Walk(appDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			rel, rerr := filepath.Rel(appDir, path)
			if rerr != nil {
				return rerr
			}
			files = append(files, rel)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	wantFiles := "Contents/CodeResources Contents/Info.plist Contents/MacOS/obor-app Contents/Resources/obor.icns Contents/_CodeSignature/CodeResources"
	if got := strings.Join(files, " "); got != wantFiles {
		t.Errorf("the bundle's files = %v, want the five: %s", files, wantFiles)
	}
	if got := a.lib(t, `. "$0"; team_id macos/obor.app`); got != "TESTTEAM" {
		t.Errorf("team_id of the signed app = %q, want TESTTEAM (the codesign stub's)", got)
	}
}

// a sealed app → nothing signed or submitted: the done evidence (verify, identifier, stapler validate) is consulted
// and sign app stops there.
func TestSignAppSealedAppSignsNothing(t *testing.T) {
	t.Parallel()
	a := newAppSign(t, true)

	out, failed := a.runApp(t)
	if failed {
		t.Fatalf("sign app on the sealed app failed:\n%s\ncalls:\n%s", out, strings.Join(a.calls(t, ""), "\n"))
	}
	want := "sign: macos/obor.app verifies with the identifier dev.foksa.obor.app and stapled: signing skipped; re-run sh scripts/sign app --force to sign again"
	if !strings.Contains(out, want) {
		t.Errorf("sign app does not print %q:\n%s", want, out)
	}
	if got := a.calls(t, "codesign --verify --strict macos/obor.app"); len(got) != 1 {
		t.Errorf("verify calls = %v, want the done evidence's one verify", got)
	}
	if got := a.calls(t, "xcrun stapler validate macos/obor.app"); len(got) != 1 {
		t.Errorf("validate calls = %v, want the done evidence's one validate", got)
	}
	for _, bad := range []string{"clang -fobjc-arc -arch", "codesign --force --sign", "notarytool submit", "stapler staple"} {
		if got := a.calls(t, bad); len(got) != 0 {
			t.Errorf("a sealed app went to %q: %v", bad, got)
		}
	}
}

// --force: an app that verifies and is stapled, signed by another Team ID, is built, signed, submitted and stapled
// again (the plain run's skip is pinned in TestSignAppSealedAppSignsNothing).
func TestSignAppForceResignsAStapledApp(t *testing.T) {
	t.Parallel()
	a := newAppSign(t, true)
	seal := filepath.Join(a.root, "macos", "obor.app", "Contents", "_CodeSignature", "CodeResources")
	writeFile(t, seal, "signed:dev.foksa.obor.app\nteam:OTHERTEAM\n")
	ticket := filepath.Join(a.root, "macos", "obor.app", "Contents", "CodeResources")
	if _, err := os.Stat(ticket); err != nil {
		t.Fatalf("precondition: the stapled fixture has no ticket %s: %v", ticket, err)
	}
	if got := a.lib(t, `. "$0"; signed_app macos/obor.app && echo signed || echo unsigned`); got != "signed" {
		t.Fatalf("precondition: signed_app says %q for the stapled fixture, want signed", got)
	}
	if got := a.lib(t, `. "$0"; team_id macos/obor.app`); got != "OTHERTEAM" {
		t.Fatalf("precondition: team_id of the stapled app = %q, want OTHERTEAM (another identity's)", got)
	}

	out, failed := a.runApp(t, "--force")
	if failed {
		t.Fatalf("sign app --force on the stapled app failed:\n%s\ncalls:\n%s", out, strings.Join(a.calls(t, ""), "\n"))
	}
	if got := a.calls(t, "clang -fobjc-arc -arch arm64 -arch x86_64 -mmacosx-version-min=13.0 -framework AppKit -framework UserNotifications -o macos/obor.app/Contents/MacOS/obor-app macos/main.m"); len(got) != 1 {
		t.Errorf("clang calls = %v, want one rebuild of the program", got)
	}
	signs := a.calls(t, "codesign --force --sign")
	wantSign := "codesign --force --sign Developer ID Application --options runtime --timestamp macos/obor.app"
	if len(signs) != 1 || signs[0] != wantSign {
		t.Errorf("codesign signs = %v, want [%q]", signs, wantSign)
	}
	if got := a.calls(t, "notarytool submit"); len(got) != 1 {
		t.Errorf("notarytool submits = %v, want one submission", got)
	}
	if got := a.calls(t, "xcrun stapler staple macos/obor.app"); len(got) != 1 {
		t.Errorf("staple calls = %v, want one staple", got)
	}
	if got := a.lib(t, `. "$0"; team_id macos/obor.app`); got != "TESTTEAM" {
		t.Errorf("team_id after --force = %q, want TESTTEAM (signed again with the current identity)", got)
	}
}

// Invalid stops and names the notarytool log command: no staple, no commit line, no ticket.
func TestSignAppInvalidNotarizationStopsNamingTheLog(t *testing.T) {
	t.Parallel()
	a := newAppSign(t, false)
	a.setStatus(t, "Invalid")
	exe := filepath.Join(a.root, "macos", "obor.app", "Contents", "MacOS", "obor-app")
	if _, err := os.Stat(exe); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s exists before sign app (stat err %v)", exe, err)
	}

	out, failed := a.runApp(t)
	if !failed {
		t.Fatalf("an Invalid notarization must stop sign app:\n%s", out)
	}
	want := "notarization sub-1 is Invalid: see xcrun notarytool log sub-1 --keychain-profile obor-notary"
	if !strings.Contains(out, want) {
		t.Errorf("the refusal does not name the log command %q:\n%s", want, out)
	}
	if strings.Contains(out, "commit macos/obor.app") {
		t.Errorf("an Invalid notarization still printed the commit line:\n%s", out)
	}
	if got := a.calls(t, "clang -fobjc-arc -arch"); len(got) != 1 {
		t.Fatalf("precondition: sign app built the program once: %v", got)
	}
	if got := a.calls(t, "codesign --force --sign"); len(got) != 1 {
		t.Fatalf("precondition: sign app signed once: %v", got)
	}
	if got := a.calls(t, "notarytool submit"); len(got) != 1 {
		t.Fatalf("precondition: sign app submitted once: %v", got)
	}
	if got := a.calls(t, "stapler staple"); len(got) != 0 {
		t.Errorf("an Invalid bundle was stapled: %v", got)
	}
	ticket := filepath.Join(a.root, "macos", "obor.app", "Contents", "CodeResources")
	if _, err := os.Stat(ticket); !os.IsNotExist(err) {
		t.Errorf("the Invalid bundle holds a stapled ticket %s (stat err %v)", ticket, err)
	}
}

// Info.plist's identifier equals app_id (release-lib.sh's), with the real names: every name obor, the executable
// obor-app, LSUIElement true.
func TestAppInfoPlistIdentifierEqualsAppID(t *testing.T) {
	t.Parallel()
	text := string(treeFile(t, "macos/obor.app/Contents/Info.plist"))
	plistValue := func(key string) string {
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			if strings.Contains(l, "<key>"+key+"</key>") && i+1 < len(lines) {
				v := strings.TrimSpace(lines[i+1])
				v = strings.TrimPrefix(v, "<string>")
				return strings.TrimSuffix(v, "</string>")
			}
		}
		return ""
	}
	id := plistValue("CFBundleIdentifier")
	if id == "" {
		t.Fatalf("precondition: no CFBundleIdentifier in macos/obor.app/Contents/Info.plist:\n%s", text)
	}
	lib, err := filepath.Abs(filepath.Join("..", "..", "scripts", "release-lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", `. "$0"; printf %s "$app_id"`, lib)
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sourcing scripts/release-lib.sh for $app_id failed: %v:\n%s", err, b)
	}
	if appID := strings.TrimSpace(string(b)); id != appID {
		t.Errorf("Info.plist's identifier %q != app_id %q (scripts/release-lib.sh)", id, appID)
	}
	if id != "dev.foksa.obor.app" {
		t.Errorf("Info.plist's identifier = %q, want dev.foksa.obor.app", id)
	}
	for key, want := range map[string]string{
		"CFBundleName":        "obor",
		"CFBundleDisplayName": "obor",
		"CFBundleExecutable":  "obor-app",
		"CFBundleIconFile":    "obor",
	} {
		if got := plistValue(key); got != want {
			t.Errorf("Info.plist's %s = %q, want %q", key, got, want)
		}
	}
	icon := plistValue("CFBundleIconFile")
	if icon == "" {
		t.Fatalf("precondition: no CFBundleIconFile in macos/obor.app/Contents/Info.plist:\n%s", text)
	}
	iconPath := filepath.Join("..", "..", "macos", "obor.app", "Contents", "Resources", icon)
	found := false
	for _, cand := range []string{iconPath, iconPath + ".icns"} {
		if _, err := os.Stat(cand); err == nil {
			found = true
		}
	}
	if !found {
		t.Errorf("Info.plist's CFBundleIconFile %q names no file in Resources (no %s or %s.icns)", icon, iconPath, iconPath)
	}
	ki := strings.Index(text, "<key>LSUIElement</key>")
	if ki < 0 || !strings.Contains(text[ki:], "<true/>") {
		t.Errorf("Info.plist's LSUIElement is not true:\n%s", text)
	}
}

// macos/main.m runs a verb the binary has, with the flag its usage names, and holds no address or port of obor web: the
// signed app and obor cannot drift apart.
func TestAppMainRunsOborWebOpen(t *testing.T) {
	t.Parallel()
	src := string(treeFile(t, "macos/main.m"))
	if want := `@"from", kit, @"web", @"open", @"--alert"`; !strings.Contains(src, want) {
		t.Errorf("macos/main.m does not run obor with %s:\n%s", want, src)
	}
	if usage := help.Usage("web open"); !strings.Contains(usage, "obor web open [--alert]") {
		t.Errorf("obor web open's usage %q does not take --alert", usage)
	}
	cmd := exec.Command("go", "run", "./cmd/obor", "has", "web", "open")
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("obor has web open: %v\n%s", err, out)
	}
	_, port, err := net.SplitHostPort(web.DefaultListen)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{port, "127.0.0.1", "localhost"} {
		if strings.Contains(src, bad) {
			t.Errorf("macos/main.m names obor web's address (%s):\n%s", bad, src)
		}
	}
}

// The app answers the notification hand-off: the plist declares the obor URL scheme, OborNotify = 1 and OborWithdraw
// = 1 (integers; the sender uses the app for a note or withdraw only when the matching capability and scheme are
// there) and keeps LSUIElement; the source reads only the contract's spool, with O_NOFOLLOW, and withdraws by key.
func TestAppInfoPlistDeclaresNotifyAndURLScheme(t *testing.T) {
	t.Parallel()
	text := string(treeFile(t, "macos/obor.app/Contents/Info.plist"))
	for _, want := range []string{
		"<key>OborNotify</key>\n\t<integer>1</integer>",
		"<key>OborWithdraw</key>\n\t<integer>1</integer>",
		"<key>CFBundleURLSchemes</key>\n\t\t\t<array>\n\t\t\t\t<string>obor</string>",
		"<key>LSUIElement</key>\n\t<true/>",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Info.plist lacks %q:\n%s", want, text)
		}
	}
	src := string(treeFile(t, "macos/main.m"))
	for _, want := range []string{"O_NOFOLLOW", "obor://notify?v=1&id=", "obor://withdraw?v=1&id=", ".obor/notify",
		"status.json", "requestAuthorizationWithOptions", "parseWithdraw", `urlID(url, @"withdraw")`,
		"removeDeliveredNotificationsWithIdentifiers:", "removePendingNotificationRequestsWithIdentifiers:"} {
		if !strings.Contains(src, want) {
			t.Errorf("macos/main.m lacks %q", want)
		}
	}
}

// macos/main.m compiles with clang against AppKit and UserNotifications (no signing; macOS only: the frameworks are
// not elsewhere).
func TestAppMainCompiles(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skipf("AppKit is a macOS framework (GOOS %s)", runtime.GOOS)
	}
	src, err := filepath.Abs(filepath.Join("..", "..", "macos", "main.m"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("precondition: %v", err)
	}
	out := filepath.Join(t.TempDir(), "obor-app")
	b, err := exec.Command("clang", "-fobjc-arc", "-fsyntax-only", "-Werror=implicit-function-declaration", "-mmacosx-version-min=13.0",
		"-framework", "AppKit", "-framework", "UserNotifications", "-o", out, src).CombinedOutput()
	if err != nil {
		t.Errorf("clang could not compile macos/main.m: %v\n%s", err, b)
	}
}
