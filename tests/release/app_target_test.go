//go:build release

package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// harness is macos/main.m itself, included with its main renamed, so the app's own targetValid and parseNote are
// what the table runs: one line per case on stdout, "<name> <valid|invalid>".
const appTargetHarness = `#define main obor_app_main
#include "%s"
#undef main

static void row(const char *name, NSString *kind, NSString *project, NSString *tid) {
  printf("%s %s\n", name, targetValid(kind, project, tid) ? "valid" : "invalid");
}

static void note(const char *name, NSString *kind, NSString *project, NSString *tid) {
  NSDictionary *j = @{@"v" : @1, @"expires" : @(NSDate.date.timeIntervalSince1970 + 60), @"key" : @"k",
                      @"group" : @"g", @"title" : @"t", @"body" : @"b",
                      @"target" : @{@"kind" : kind, @"project" : project, @"id" : tid}};
  printf("%s %s\n", name, parseNote(j) != nil ? "posted" : "dropped");
}

int main(void) {
  @autoreleasepool {
    row("none", @"", @"", @"");
    row("none-with-project", @"", @"proj", @"");
    row("none-with-id", @"", @"", @"x");
    row("task", @"t", @"proj", @"T-1");
    row("task-no-id", @"t", @"proj", @"");
    row("task-no-project", @"t", @"", @"T-1");
    row("agent", @"a", @"proj", @"w1");
    row("agent-no-id", @"a", @"proj", @"");
    row("project", @"p", @"proj", @"");
    row("project-with-id", @"p", @"proj", @"x");
    row("project-no-project", @"p", @"", @"");
    row("unknown-kind", @"z", @"proj", @"T-1");
    note("note-project", @"p", @"proj", @"");
    note("note-task", @"t", @"proj", @"T-1");
    note("note-project-with-id", @"p", @"proj", @"x");
    note("note-none", @"", @"", @"");
  }
  return 0;
}
`

// TestAppTargetRule compiles macos/main.m (the app's own source) and runs its target rule over a table: a task or
// an agent needs a project and an id, a project needs a project and no id, no kind needs neither, so a project
// note is posted and a malformed one is dropped.
func TestAppTargetRule(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the obor app is Objective-C for macOS")
	}
	src, err := filepath.Abs(filepath.Join("..", "..", "macos", "main.m"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("macos/main.m: %v", err)
	}
	dir := t.TempDir()
	harness := filepath.Join(dir, "harness.m")
	if err := os.WriteFile(harness, []byte(strings.Replace(appTargetHarness, "%s", src, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "harness")
	build, err := exec.Command("clang", "-fobjc-arc", "-framework", "AppKit", "-framework", "UserNotifications",
		"-o", bin, harness).CombinedOutput()
	if err != nil {
		t.Fatalf("main.m does not compile: %v\n%s", err, build)
	}
	out, err := exec.Command(bin).Output()
	if err != nil {
		t.Fatalf("harness: %v", err)
	}
	want := map[string]string{
		"none": "valid", "none-with-project": "invalid", "none-with-id": "invalid",
		"task": "valid", "task-no-id": "invalid", "task-no-project": "invalid",
		"agent": "valid", "agent-no-id": "invalid",
		"project": "valid", "project-with-id": "invalid", "project-no-project": "invalid",
		"unknown-kind":         "invalid",
		"note-project":         "posted",
		"note-task":            "posted",
		"note-none":            "posted",
		"note-project-with-id": "dropped",
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		name, res, _ := strings.Cut(line, " ")
		got[name] = res
	}
	if len(got) != len(want) {
		t.Fatalf("harness printed %d cases, want %d:\n%s", len(got), len(want), out)
	}
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s = %q, want %q", name, got[name], w)
		}
	}
}
