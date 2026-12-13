package rex

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"obor/internal/app/port"
)

// Lua names exactly the methods the owner script calls, each with the params the script puts in its call.
func TestLuaCoversScript(t *testing.T) {
	calls := regexp.MustCompile(`rex\.call\("([^"]+)", \{(.*)\}\)`).FindAllStringSubmatch(ownerLua, -1)
	var got []string
	for _, c := range calls {
		got = append(got, c[1])
		params := regexp.MustCompile(`(?:^|, )([a-z_]+) = `).FindAllStringSubmatch(c[2], -1)
		var top []string
		for _, p := range params {
			top = append(top, p[1])
		}
		if c[1] == Terminal+".resize" { // its own args sit under args
			top = slices.DeleteFunc(top, func(s string) bool { return slices.Contains(Args[c[1]], s) })
		}
		sort.Strings(top)
		want := slices.Clone(Lua[c[1]])
		sort.Strings(want)
		if !slices.Equal(top, want) {
			t.Errorf("the script's %s params %q, want Lua's %q", c[1], top, want)
		}
	}
	sort.Strings(got)
	var want []string
	for m := range Lua {
		want = append(want, m)
	}
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("the script calls %q, want Lua's %q", got, want)
	}
}

// fitStub is a rex CLI for Fit: target.resolve finds every block in session s1; an owner script (`do`) logs its args,
// sets the block's size to its cols and rows (the size method answers the last one), logs its end at SIGTERM, and
// stays until then; each api call's method goes to the log too. The size is published by renaming a written temp
// file over it, so the size method answers the previous or the new size, never an empty file mid-write.
func fitStub(t *testing.T) (*Client, func() []string) {
	t.Helper()
	dir := t.TempDir()
	log, size := filepath.Join(dir, "calls"), filepath.Join(dir, "size")
	script := `#!/bin/sh
case "$1" in
do)
	n=$(printf '%s' "$9" | sed 's/.*"cols":\([0-9]*\).*"rows":\([0-9]*\).*/\1x\2/')
	printf 'do %s %s %s\n' "$3" "$5" "$n" >> ` + shq(log) + `
	trap 'printf "end %s\n" "$n" >> ` + shq(log) + `; exit 0' TERM
	printf '%s' "$9" | sed 's/.*"cols":\([0-9]*\).*"rows":\([0-9]*\).*/{"columns":\1,"rows":\2}/' > ` + shq(size+".tmp") + `
	mv ` + shq(size+".tmp") + ` ` + shq(size) + `
	while :; do sleep 1 & wait $!; done ;;
api)
	case "$3" in
	target.resolve) printf '%s\n' '{"results":[{"status":"resolved","target":{"session_id":"s1","window_id":"w1"}}]}' ;;
	com.superlogical.terminal.size) cat ` + shq(size) + ` ;;
	*) printf 'unexpected method %s\n' "$3" >&2; exit 1 ;;
	esac ;;
esac
`
	if err := os.WriteFile(size, []byte(`{"columns":120,"rows":40}`), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	calls := func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return &Client{Bin: bin, Env: []string{"PATH=/usr/bin:/bin"}}, calls
}

// Fit holds the block with an owner script of the size in the block's session, returning once the block is that
// size; Resize starts an owner of the new size and ends the old one; Release starts one of the size given and ends it
// too. A block id that is none is not found, with no owner.
func TestFitOwnerScriptResizesAndReleases(t *testing.T) {
	t.Parallel()
	cl, calls := fitStub(t)
	ctx := context.Background()
	if _, err := cl.Fit(ctx, "w1", 44, 20); !port.NotFound(err) {
		t.Fatalf("Fit of no block id: %v, want not found", err)
	}
	f, err := cl.Fit(ctx, "block:b", 44, 20)
	if err != nil {
		t.Fatal(err)
	}
	owners := func() []string {
		var out []string
		for _, c := range calls() {
			if strings.HasPrefix(c, "do ") || strings.HasPrefix(c, "end ") {
				out = append(out, c)
			}
		}
		return out
	}
	// An owner ends on its own goroutine when its context is cancelled, so the ends come in any order relative to
	// each other: wait compares the do lines in order, an end in each end's place, and the same set of ends.
	wait := func(want []string) {
		t.Helper()
		shape := func(in []string) []string {
			out := slices.Clone(in)
			for i, c := range out {
				if strings.HasPrefix(c, "end ") {
					out[i] = "end"
				}
			}
			return out
		}
		ends := func(in []string) []string {
			var out []string
			for _, c := range in {
				if strings.HasPrefix(c, "end ") {
					out = append(out, c)
				}
			}
			sort.Strings(out)
			return out
		}
		matches := func() bool {
			got := owners()
			return slices.Equal(shape(got), shape(want)) && slices.Equal(ends(got), ends(want))
		}
		deadline := time.Now().Add(10 * time.Second)
		for !matches() && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if got := owners(); !matches() {
			t.Fatalf("owners %q, want %q", got, want)
		}
	}
	wait([]string{"do s1 " + OwnerFor + " 44x20"})
	if err := f.Resize(ctx, 50, 22); err != nil {
		t.Fatal(err)
	}
	wait([]string{"do s1 " + OwnerFor + " 44x20", "do s1 " + OwnerFor + " 50x22", "end 44x20"})
	if err := f.Release(ctx, 120, 40); err != nil {
		t.Fatal(err)
	}
	wait([]string{"do s1 " + OwnerFor + " 44x20", "do s1 " + OwnerFor + " 50x22", "end 44x20",
		"do s1 " + OwnerFor + " 120x40", "end 50x22", "end 120x40"})
}
