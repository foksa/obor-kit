//go:build integration

package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"obor/internal/app/wire"
	"obor/internal/herdr"
	"obor/internal/herdr/herdrtest"
	"obor/internal/project"
	"obor/internal/store"
	"obor/internal/testkit"
)

// obor events, against a real obor serve (fake herdr): the JSON lines of the log from the first record, in
// seq order, a task's carrying its spec's ref; --after N from N+1; a cursor past the end prints nothing, exit 0; the
// text form leads with the seq; --follow prints a record appended after it started and ends on TERM, exit 0; with
// serve down the same records come from the store. (A custom role's admission by its verbs: app's
// TestCustomRoleVerbsAdmission.)
func TestEventsCommand(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Config()
	f := herdrtest.New()
	f.Workspaces = []herdr.Workspace{{ID: "w1", Label: "proj"}}
	srv := herdrtest.Serve(t, f)
	env := []string{"OBOR_STATE_HOME=" + t.TempDir(), "HERDR_SOCKET_PATH=" + srv.Path}
	cmd, serveOut := startServe(t, p.Root, env)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(wire.SocketPath(p.Root)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve never bound its socket:\n%s", serveOut.String())
		}
	}
	spec := func(task, ref string) string {
		return p.Write(".obor/drafts/"+task+".md", "# "+task+" — Ticket work\n\nDifficulty: medium\nRef: "+ref+"\n")
	}
	for task, ref := range map[string]string{"T-01": "TICKET-1", "T-02": "TICKET-2"} {
		if rc, stdout, stderr := run(t, p.Root, env, "spec", "set", task, spec(task, ref)); rc != 0 {
			t.Fatalf("the owner's spec set %s: exit %d, %q, %q", task, rc, stdout, stderr)
		}
	}

	up := eventLines(t, p.Root, env)
	if len(up) < 2 {
		t.Fatalf("precondition: %d records, want the two spec sets at least", len(up))
	}
	refs := map[string]string{}
	for i, r := range up {
		if r.Seq != int64(i+1) {
			t.Fatalf("obor events --json: line %d has seq %d, want %d (in order, from the first)", i, r.Seq, i+1)
		}
		refs[r.Task] = r.Ref
	}
	if refs["T-01"] != "TICKET-1" || refs["T-02"] != "TICKET-2" {
		t.Errorf("refs by task %v; want T-01 TICKET-1, T-02 TICKET-2", refs)
	}
	last := up[len(up)-1].Seq
	if got := eventLines(t, p.Root, env, "--after", "1"); len(got) != len(up)-1 || got[0].Seq != 2 {
		t.Errorf("--after 1: %d lines from %+v; want %d from seq 2", len(got), got, len(up)-1)
	}
	if rc, stdout, stderr := run(t, p.Root, env, "events", "--after", strconv.FormatInt(last+50, 10)); rc != 0 || stdout != "" {
		t.Errorf("a cursor past the end: exit %d, %q, %q; want nothing, exit 0", rc, stdout, stderr)
	}
	if rc, stdout, _ := run(t, p.Root, env, "events", "--after", strconv.FormatInt(last-1, 10)); rc != 0 ||
		!strings.HasPrefix(stdout, strconv.FormatInt(last, 10)+" ") || strings.Count(stdout, "\n") != 1 {
		t.Errorf("the text form after %d: exit %d, %q; want one line leading with seq %d", last-1, rc, stdout, last)
	}
	// a usage error is exit 2 (the argument rows: TestEventsArguments)
	if rc, _, stderr := run(t, p.Root, env, "events", "nope"); rc != 2 || !strings.Contains(stderr, "usage: obor events") {
		t.Errorf("obor events nope: exit %d, %q; want the usage, exit 2", rc, stderr)
	}

	// --follow from the end: the next record, as serve writes it.
	follow := exec.Command(oborBin, "events", "--follow", "--json", "--after", strconv.FormatInt(last, 10))
	follow.Dir, follow.Env = p.Root, append(os.Environ(), env...)
	pipe, err := follow.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := follow.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = follow.Process.Kill() })
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(pipe)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	time.Sleep(300 * time.Millisecond) // connected and waiting
	if rc, stdout, stderr := run(t, p.Root, env, "spec", "set", "T-03", spec("T-03", "TICKET-3")); rc != 0 {
		t.Fatalf("spec set T-03: exit %d, %q, %q", rc, stdout, stderr)
	}
	select {
	case line := <-lines:
		var r wire.FeedRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil || r.Seq != last+1 || r.Task != "T-03" || r.Ref != "TICKET-3" {
			t.Errorf("--follow: %q (%v); want seq %d of T-03, ref TICKET-3", line, err, last+1)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("--follow: no line for the record appended after it started")
	}
	_ = follow.Process.Signal(syscall.SIGTERM)
	if err := follow.Wait(); err != nil {
		t.Errorf("--follow on TERM: %v, want exit 0", err)
	}

	// Serve down: the store, the same records.
	up = eventLines(t, p.Root, env)
	_ = cmd.Process.Signal(syscall.SIGTERM)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("serve on TERM: %v\n%s", err, serveOut.String())
	}
	if _, err := os.Stat(filepath.Join(p.Root, ".obor", "state", "serve.sock")); err == nil {
		t.Fatal("precondition: serve's socket left after TERM")
	}
	down := eventLines(t, p.Root, env)
	if len(down) < len(up) || !slices.EqualFunc(down[:len(up)], up, func(a, b wire.FeedRecord) bool {
		return a.Seq == b.Seq && a.Step == b.Step && a.Task == b.Task && a.Ref == b.Ref && string(a.Data) == string(b.Data)
	}) {
		t.Errorf("serve down: %d records, want serve's %d first (the same records)", len(down), len(up))
	}
}

// allFeedLine is one `obor events --all --json` line decoded: the record and its project.
type allFeedLine struct {
	wire.FeedRecord
	Project string `json:"project"`
}

// decodeAllLines is stdout's --all JSON lines decoded (fatal on a line that is no record).
func decodeAllLines(t *testing.T, stdout string) []allFeedLine {
	t.Helper()
	var out []allFeedLine
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		if line == "" {
			continue
		}
		var r allFeedLine
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("obor events --all --json: %q is no record: %v", line, err)
		}
		out = append(out, r)
	}
	return out
}

// lockedBuffer is an exec writer both the copying goroutine and the test read under its mutex.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// eventsFollower is a running `obor events --follow …` binary: its stdout lines on a channel, its stderr
// kept whole.
type eventsFollower struct {
	cmd    *exec.Cmd
	lines  chan string
	stderr *lockedBuffer
}

// startEventsFollower starts the binary's events --follow (args after "events") in dir with env.
func startEventsFollower(t *testing.T, dir string, env []string, args ...string) *eventsFollower {
	t.Helper()
	f := &eventsFollower{lines: make(chan string, 64), stderr: &lockedBuffer{}}
	f.cmd = exec.Command(oborBin, append([]string{"events"}, args...)...)
	f.cmd.Dir, f.cmd.Stderr = dir, f.stderr
	f.cmd.Env = append(os.Environ(), env...)
	pipe, err := f.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.cmd.Process.Kill(); _ = f.cmd.Wait() })
	go func() {
		sc := bufio.NewScanner(pipe)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			f.lines <- sc.Text()
		}
		close(f.lines)
	}()
	return f
}

// next is the follower's next stdout line decoded, fatal when none comes within timeout.
func (f *eventsFollower) next(t *testing.T, timeout time.Duration) allFeedLine {
	t.Helper()
	select {
	case line, ok := <-f.lines:
		if !ok {
			t.Fatalf("the follower's stdout ended; stderr: %q", f.stderr.String())
		}
		var r allFeedLine
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("the follower's line %q is no record: %v", line, err)
		}
		return r
	case <-time.After(timeout):
		t.Fatalf("no line within %v; stderr: %q", timeout, f.stderr.String())
		return allFeedLine{}
	}
}

// stop ends the follower on TERM and wants exit 0.
func (f *eventsFollower) stop(t *testing.T) {
	t.Helper()
	_ = f.cmd.Process.Signal(syscall.SIGTERM)
	if err := f.cmd.Wait(); err != nil {
		t.Errorf("the follower on TERM: %v, want exit 0 (stderr: %q)", err, f.stderr.String())
	}
}

// waitExit waits for the follower to end by itself within timeout and returns its exit code.
func (f *eventsFollower) waitExit(t *testing.T, timeout time.Duration) int {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f.cmd.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		if err != nil {
			t.Fatalf("the follower: %v", err)
		}
		return 0
	case <-time.After(timeout):
		_ = f.cmd.Process.Kill()
		<-done
		t.Fatalf("the follower did not end within %v; stderr: %q", timeout, f.stderr.String())
		return -1
	}
}

// lockStore holds root's store exclusively in WAL locking mode until unlock runs: a reader's open or query
// fails with SQLITE_BUSY after the store's 500 ms reader busy timeout. The lock connection waits up to 5 s for
// an open reader handle to close first (an idle open WAL reader makes BEGIN EXCLUSIVE fail busy at once).
// unlock runs on cleanup if not called.
func lockStore(t *testing.T, root string) (unlock func()) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+store.File(root)+"?mode=rw&_pragma=busy_timeout(5000)&_pragma=locking_mode(EXCLUSIVE)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("BEGIN EXCLUSIVE"); err != nil {
		db.Close()
		t.Fatalf("lock store: %v", err)
	}
	var once sync.Once
	unlock = func() {
		once.Do(func() {
			if _, err := db.Exec("ROLLBACK"); err != nil {
				t.Errorf("unlock store: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Errorf("close store lock: %v", err)
			}
		})
	}
	t.Cleanup(unlock)
	return unlock
}

// A --all cursor the usage refuses, from any directory (the argument rows: TestEventsArguments).
func TestEventsUsageErrors(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"events", "--all", "--after", "5"},
		{"events", "--after", "alpha=3"},
		{"events", "--all", "--after", "alpha="},
	} {
		if rc, _, stderr := run(t, t.TempDir(), nil, args...); rc != 2 || !strings.Contains(stderr, "usage: obor events") {
			t.Errorf("obor %q: exit %d, %q; want the usage, exit 2", args, rc, stderr)
		}
	}
}

// obor events --all over two projects (alpha's serve up, beta's down), from a directory in no project: every
// record of both after the list cursor, each naming its project, per-project seq order kept, each project's
// joined line at its starting cursor before its records, then its caught_up line at its last printed seq; a
// project the list does not name starts at its end (its joined and caught_up lines at that end are its only
// lines); the text form leads with the project name.
func TestEventsAllCommand(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	neutral := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}

	alpha := testkit.NewPlain(t)
	alpha.Config(testkit.Set("project.name", "alpha"), testkit.Set("project.agent_prefix", "al"))
	f := herdrtest.New()
	f.Workspaces = []herdr.Workspace{{ID: "w1", Label: "alpha"}}
	srv := herdrtest.Serve(t, f)
	envServe := []string{"OBOR_STATE_HOME=" + home, "HERDR_SOCKET_PATH=" + srv.Path}
	_, serveOut := startServe(t, alpha.Root, envServe)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(wire.SocketPath(alpha.Root)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve never bound its socket:\n%s", serveOut.String())
		}
	}
	for _, task := range []string{"T-01", "T-02"} {
		path := alpha.Write(".obor/drafts/"+task+".md",
			"# "+task+" — Ticket work\n\nDifficulty: medium\nRef: REF-"+task+"\n")
		if rc, stdout, stderr := run(t, alpha.Root, envServe, "spec", "set", task, path); rc != 0 {
			t.Fatalf("spec set %s on alpha's serve: exit %d, %q, %q", task, rc, stdout, stderr)
		}
	}

	beta := testkit.NewPlain(t)
	beta.Config(testkit.Set("project.name", "beta"), testkit.Set("project.agent_prefix", "bt"))
	for i, task := range []string{"T-11", "T-12", "T-13"} {
		if seq := appendFeedRecord(t, beta.Root, task); seq != int64(i+1) {
			t.Fatalf("precondition: beta's record %s seq %d, want %d", task, seq, i+1)
		}
	}
	writeProjects(t, alpha.Env("OBOR_STATE_HOME="+home), map[string]string{
		"alpha": project.Physical(alpha.Root),
		"beta":  project.Physical(beta.Root),
	})

	alphaBase := eventLines(t, alpha.Root, envServe)
	if len(alphaBase) < 2 {
		t.Fatalf("precondition: %d alpha records, want the two spec sets at least", len(alphaBase))
	}
	for i, r := range alphaBase {
		if r.Seq != int64(i+1) {
			t.Fatalf("precondition: alpha's line %d has seq %d, want %d", i, r.Seq, i+1)
		}
	}
	betaBase := eventLines(t, beta.Root, envHome)
	if len(betaBase) != 3 || betaBase[0].Seq != 1 || betaBase[2].Seq != 3 {
		t.Fatalf("precondition: beta's store records %v, want seq 1..3", betaBase)
	}

	rc, stdout, stderr := run(t, neutral, envHome, "events", "--all", "--json", "--after", "alpha=0,beta=1")
	if rc != 0 || stderr != "" {
		t.Fatalf("events --all: exit %d, %q, %q", rc, stdout, stderr)
	}
	lines := decodeAllLines(t, stdout)
	var alphaSeqs, betaSeqs []int64
	for _, l := range lines {
		if l.Step == "caught_up" || l.Step == "joined" || l.Step == "left" {
			continue // each project's joined and caught_up lines, checked below
		}
		switch l.Project {
		case "alpha":
			alphaSeqs = append(alphaSeqs, l.Seq)
		case "beta":
			betaSeqs = append(betaSeqs, l.Seq)
			if want := betaBase[l.Seq-1]; l.Task != want.Task {
				t.Errorf("beta's line seq %d task %s, want %s", l.Seq, l.Task, want.Task)
			}
		default:
			t.Errorf("a line names project %q, want alpha or beta: %+v", l.Project, l)
		}
	}
	if len(alphaSeqs) != len(alphaBase) {
		t.Fatalf("alpha in --all: seqs %v, want serve's %d records in order", alphaSeqs, len(alphaBase))
	}
	for i, seq := range alphaSeqs {
		if seq != alphaBase[i].Seq {
			t.Errorf("alpha in --all: position %d seq %d, want %d (per-project order kept)", i, seq, alphaBase[i].Seq)
		}
	}
	if fmt.Sprint(betaSeqs) != "[2 3]" {
		t.Errorf("beta in --all after beta=1: seqs %v, want [2 3]", betaSeqs)
	}
	// One caught_up line per project, after its records: alpha at its last seq, beta at 3.
	lastLineAt := map[string]int{}
	for i, l := range lines {
		lastLineAt[l.Project] = i
	}
	caughtUpAt := map[string][]int64{}
	for i, l := range lines {
		if l.Step == "caught_up" {
			if i != lastLineAt[l.Project] {
				t.Errorf("%s's caught_up line is not after its records: lines %v", l.Project, lines)
			}
			if l.Kind != "feed" {
				t.Errorf("%s's caught_up line kind %q, want feed", l.Project, l.Kind)
			}
			caughtUpAt[l.Project] = append(caughtUpAt[l.Project], l.Seq)
		}
	}
	if got := fmt.Sprint(caughtUpAt["alpha"]); got != fmt.Sprint([]int64{alphaBase[len(alphaBase)-1].Seq}) {
		t.Errorf("alpha's caught_up seqs %s, want [%d] (its last printed)", got, alphaBase[len(alphaBase)-1].Seq)
	}
	if got := fmt.Sprint(caughtUpAt["beta"]); got != "[3]" {
		t.Errorf("beta's caught_up seqs %s, want [3] (its last printed after beta=1)", got)
	}
	// One joined line per project, first of its lines: alpha at its named cursor 0, beta at beta=1, each
	// before its records and its caught_up line.
	joinedAt := map[string][]int64{}
	for _, l := range lines {
		if l.Step == "joined" {
			joinedAt[l.Project] = append(joinedAt[l.Project], l.Seq)
			if l.Kind != "feed" {
				t.Errorf("%s's joined line kind %q, want feed", l.Project, l.Kind)
			}
		}
	}
	firstLineAt := map[string]int{}
	for i, l := range lines {
		if _, ok := firstLineAt[l.Project]; !ok {
			firstLineAt[l.Project] = i
		}
	}
	for i, l := range lines {
		if l.Step == "joined" && i != firstLineAt[l.Project] {
			t.Errorf("%s's joined line is not before its records: lines %v", l.Project, lines)
		}
	}
	if got := fmt.Sprint(joinedAt["alpha"]); got != "[0]" {
		t.Errorf("alpha's joined seqs %s, want [0] (its named cursor)", got)
	}
	if got := fmt.Sprint(joinedAt["beta"]); got != "[1]" {
		t.Errorf("beta's joined seqs %s, want [1] (its named cursor)", got)
	}

	// A name of no known project is ignored.
	rc, stdout, stderr = run(t, neutral, envHome, "events", "--all", "--json", "--after", "alpha=0,beta=1,ghost=9")
	if rc != 0 || stderr != "" {
		t.Fatalf("events --all with an unknown name: exit %d, %q, %q", rc, stdout, stderr)
	}
	if got := decodeAllLines(t, stdout); len(got) != len(lines) {
		t.Errorf("--all with ghost=9: %d lines, want the %d of alpha=0,beta=1 alone", len(got), len(lines))
	}

	// beta is not named: it starts at its end, so only alpha's records print, and beta's only lines are its
	// joined and caught_up at its end.
	rc, stdout, stderr = run(t, neutral, envHome, "events", "--all", "--json", "--after", "alpha=0")
	if rc != 0 || stderr != "" {
		t.Fatalf("events --all alpha=0: exit %d, %q, %q", rc, stdout, stderr)
	}
	var betaCaughtUp, betaJoined []int64
	for _, l := range decodeAllLines(t, stdout) {
		if l.Project == "beta" && l.Step == "caught_up" {
			betaCaughtUp = append(betaCaughtUp, l.Seq)
			continue
		}
		if l.Project == "beta" && l.Step == "joined" {
			betaJoined = append(betaJoined, l.Seq)
			continue
		}
		if l.Project != "alpha" {
			t.Errorf("--all alpha=0: a beta record seq %d printed; want beta at its end, none printed", l.Seq)
		}
	}
	if fmt.Sprint(betaCaughtUp) != "[3]" {
		t.Errorf("--all alpha=0: beta's caught_up seqs %v, want [3] (its end)", betaCaughtUp)
	}
	if fmt.Sprint(betaJoined) != "[3]" {
		t.Errorf("--all alpha=0: beta's joined seqs %v, want [3] (its end)", betaJoined)
	}

	// The text form leads with the project name.
	rc, stdout, stderr = run(t, neutral, envHome, "events", "--all", "--after", "alpha=0,beta=0")
	if rc != 0 || stderr != "" {
		t.Fatalf("events --all (text): exit %d, %q, %q", rc, stdout, stderr)
	}
	var textLines []string
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		if line != "" {
			textLines = append(textLines, line)
		}
	}
	if len(textLines) != len(alphaBase)+3+2+2 {
		t.Fatalf("the text form: %d lines, want alpha's %d, beta's 3 and one joined and one caught_up line per project",
			len(textLines), len(alphaBase))
	}
	for _, want := range []string{
		"alpha joined after 0",
		"beta joined after 0",
		fmt.Sprintf("alpha caught up at %d", alphaBase[len(alphaBase)-1].Seq),
		"beta caught up at 3",
	} {
		if !slices.Contains(textLines, want) {
			t.Errorf("the text form has no line %q: %q", want, textLines)
		}
	}
	for _, lead := range []string{"alpha 1 ", "beta 1 "} {
		if !slices.ContainsFunc(textLines, func(line string) bool { return strings.HasPrefix(line, lead) }) {
			t.Errorf("the text form has no line leading %q: %q", lead, textLines)
		}
	}
	for _, line := range textLines {
		if !strings.HasPrefix(line, "alpha ") && !strings.HasPrefix(line, "beta ") {
			t.Errorf("the text form line %q leads with neither project", line)
		}
	}
}

// --after end: without --follow a single project prints nothing and --all prints only its joined line at
// its end and its caught_up line there, in text and in JSON; with --follow only a record written after the
// start prints, its line the first the follower hands on.
func TestEventsAfterEndCommand(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}
	p := testkit.NewPlain(t)
	p.Config()
	for _, task := range []string{"T-11", "T-12"} {
		appendFeedRecord(t, p.Root, task)
	}
	writeProjects(t, p.Env("OBOR_STATE_HOME="+home), map[string]string{"proj": project.Physical(p.Root)})

	if rc, stdout, stderr := run(t, p.Root, envHome, "events", "--after", "end"); rc != 0 || stdout != "" {
		t.Errorf("events --after end: exit %d, %q, %q; want nothing, exit 0", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, p.Root, envHome, "events", "--json", "--after", "end"); rc != 0 || stdout != "" {
		t.Errorf("events --json --after end: exit %d, %q, %q; want nothing, exit 0", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, t.TempDir(), envHome, "events", "--all", "--after", "end"); rc != 0 ||
		stdout != "proj joined after 2\nproj caught up at 2\n" {
		t.Errorf("events --all --after end: exit %d, %q, %q; want only its joined and caught_up lines at its end (2), exit 0",
			rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, t.TempDir(), envHome, "events", "--all", "--json", "--after", "end"); rc != 0 ||
		stdout != "{\"project\":\"proj\",\"kind\":\"feed\",\"step\":\"joined\",\"seq\":2}\n"+
			"{\"project\":\"proj\",\"kind\":\"feed\",\"step\":\"caught_up\",\"seq\":2}\n" {
		t.Errorf("events --all --json --after end: exit %d, %q, %q; want only its joined and caught_up JSON lines at 2, exit 0",
			rc, stdout, stderr)
	}

	f := startEventsFollower(t, p.Root, envHome, "--follow", "--json", "--after", "end")
	time.Sleep(2 * time.Second) // the feed has read the project's end by now
	if seq := appendFeedRecord(t, p.Root, "T-13"); seq != 3 {
		t.Fatalf("precondition: the new record seq %d, want 3", seq)
	}
	line := f.next(t, 15*time.Second)
	if line.Seq != 3 || line.Task != "T-13" || line.Project != "" {
		t.Errorf("--follow --after end: %+v; want seq 3 of T-13 and no project (the first line handed on)", line)
	}
	f.stop(t)
}

// A follower started at the project's end while another process holds its store locked past the reader's
// busy timeout retries from the same cursor once the lock goes, prints nothing while it waits, and hands on the
// next records once, in order.
func TestEventsFollowAfterEndSurvivesLockedStore(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}
	p := testkit.NewPlain(t)
	p.Config()
	for i, task := range []string{"T-11", "T-12"} {
		if seq := appendFeedRecord(t, p.Root, task); seq != int64(i+1) {
			t.Fatalf("precondition: %s seq %d, want %d", task, seq, i+1)
		}
	}
	unlock := lockStore(t, p.Root)
	f := startEventsFollower(t, p.Root, envHome, "--follow", "--json", "--after", "end")
	time.Sleep(2 * time.Second) // the follower's first read of the store hits the lock past its busy timeout
	unlock()
	time.Sleep(2 * time.Second) // the follower's retry (feedRetry plus the busy read) reads the end
	for i, task := range []string{"T-13", "T-14"} {
		want := int64(3 + i)
		if seq := appendFeedRecord(t, p.Root, task); seq != want {
			t.Fatalf("precondition: %s seq %d, want %d", task, seq, want)
		}
		line := f.next(t, 15*time.Second)
		if line.Seq != want || line.Task != task || line.Project != "" {
			t.Errorf("--follow --after end across a locked store: %+v; want seq %d of %s and no project", line, want, task)
		}
	}
	if stderr := f.stderr.String(); stderr != "" {
		t.Errorf("the single-project follower printed %q on stderr, want nothing", stderr)
	}
	f.stop(t)
}

// A follower that has drained a serve-down store keeps on across one held locked past the reader's busy
// timeout: it retries from the last printed seq and hands on the records written after the lock once, in order.
func TestEventsFollowServeDownSurvivesLockedStore(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}
	p := testkit.NewPlain(t)
	p.Config()
	if seq := appendFeedRecord(t, p.Root, "T-11"); seq != 1 {
		t.Fatalf("precondition: T-11 seq %d, want 1", seq)
	}
	f := startEventsFollower(t, p.Root, envHome, "--follow", "--json")
	line := f.next(t, 15*time.Second)
	if line.Seq != 1 || line.Task != "T-11" || line.Project != "" {
		t.Fatalf("the follower's first record: %+v; want seq 1 of T-11", line)
	}
	unlock := lockStore(t, p.Root)
	time.Sleep(2 * time.Second) // longer than feedRetry plus the reader's busy timeout: a read fails busy
	unlock()
	for i, task := range []string{"T-12", "T-13"} {
		want := int64(2 + i)
		if seq := appendFeedRecord(t, p.Root, task); seq != want {
			t.Fatalf("precondition: %s seq %d, want %d", task, seq, want)
		}
	}
	for i, task := range []string{"T-12", "T-13"} {
		want := int64(2 + i)
		line := f.next(t, 15*time.Second)
		if line.Seq != want || line.Task != task || line.Project != "" {
			t.Errorf("--follow across a locked store: %+v; want seq %d of %s once, in order", line, want, task)
		}
	}
	if seq := appendFeedRecord(t, p.Root, "T-14"); seq != 4 {
		t.Fatalf("precondition: T-14 seq %d, want 4", seq)
	}
	if line := f.next(t, 15*time.Second); line.Seq != 4 || line.Task != "T-14" {
		t.Errorf("the record after the retried ones: %+v; want seq 4 of T-14 (no retried record repeated)", line)
	}
	if stderr := f.stderr.String(); stderr != "" {
		t.Errorf("the single-project follower printed %q on stderr, want nothing", stderr)
	}
	f.stop(t)
}

// Without --follow a locked store still fails the command with exit 1, whether the cursor is a given seq (the
// store read) or end (the end read).
func TestEventsLockedStoreWithoutFollowFails(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}
	p := testkit.NewPlain(t)
	p.Config()
	if seq := appendFeedRecord(t, p.Root, "T-11"); seq != 1 {
		t.Fatalf("precondition: T-11 seq %d, want 1", seq)
	}
	lockStore(t, p.Root)
	for _, args := range [][]string{
		{"events", "--json"},
		{"events", "--json", "--after", "end"},
	} {
		rc, stdout, stderr := run(t, p.Root, envHome, args...)
		if rc != 1 || !strings.HasPrefix(stdout, "FAIL events:") || stderr != "" {
			t.Errorf("obor %v on a locked store: exit %d, %q, %q; want FAIL events, exit 1, nothing on stderr",
				args, rc, stdout, stderr)
		}
	}
}

// A --follow on a store that is no database ends on its first read with exit 1 (only a locked store is
// retried).
func TestEventsFollowEndsOnNonDatabaseStore(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}
	p := testkit.NewPlain(t)
	p.Config()
	if err := os.MkdirAll(filepath.Join(p.Root, ".obor", "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.File(p.Root), []byte("not a database\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := startEventsFollower(t, p.Root, envHome, "--follow", "--json", "--after", "end")
	if rc := f.waitExit(t, 10*time.Second); rc != 1 {
		t.Errorf("the follower on a store that is no database: exit %d, want 1 (stderr %q)", rc, f.stderr.String())
	}
	select {
	case line, ok := <-f.lines:
		if !ok || !strings.HasPrefix(line, "FAIL events:") {
			t.Errorf("the follower on a store that is no database printed %q (open %v), want FAIL events", line, ok)
		}
	case <-time.After(5 * time.Second):
		t.Error("no stdout line from the follower on a store that is no database")
	}
	if stderr := f.stderr.String(); stderr != "" {
		t.Errorf("the follower printed %q on stderr, want nothing", stderr)
	}
}

// --all --after end --follow over a project with no records: its joined line comes at once at its end (0),
// then its caught_up line there, before any record.
func TestEventsAllAfterEndFollowEmptyCaughtUp(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}
	p := testkit.NewPlain(t)
	p.Config()
	writeProjects(t, p.Env("OBOR_STATE_HOME="+home), map[string]string{"proj": project.Physical(p.Root)})

	f := startEventsFollower(t, t.TempDir(), envHome, "--all", "--follow", "--json", "--after", "end")
	line := f.next(t, 15*time.Second)
	if line.Project != "proj" || line.Kind != "feed" || line.Step != "joined" || line.Seq != 0 {
		t.Errorf("--all --after end --follow on an empty project: %+v; want its joined line at its end (0) first",
			line)
	}
	line = f.next(t, 15*time.Second)
	if line.Project != "proj" || line.Kind != "feed" || line.Step != "caught_up" || line.Seq != 0 {
		t.Errorf("--all --after end --follow on an empty project: %+v; want its caught_up line at its end (0) second",
			line)
	}
	f.stop(t)
}

// --all --follow with one project's store unreadable: it warns once on stderr, that project never ends the
// other's records or its caught_up line, and prints no caught_up line of its own until its store reads
// again, then its records and its caught_up line (its joined line, at its given cursor, came at its start).
func TestEventsAllFollowWarnsAndKeepsGoing(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	envHome := []string{"OBOR_STATE_HOME=" + home}
	alpha := testkit.NewPlain(t)
	alpha.Config(testkit.Set("project.name", "alpha"), testkit.Set("project.agent_prefix", "al"))
	if seq := appendFeedRecord(t, alpha.Root, "T-A1"); seq != 1 {
		t.Fatalf("precondition: alpha's record seq %d, want 1", seq)
	}
	beta := testkit.NewPlain(t)
	beta.Config(testkit.Set("project.name", "beta"), testkit.Set("project.agent_prefix", "bt"))
	stateDir := filepath.Join(beta.Root, ".obor", "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "obor.db"), []byte("not a database\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeProjects(t, alpha.Env("OBOR_STATE_HOME="+home), map[string]string{
		"alpha": project.Physical(alpha.Root),
		"beta":  project.Physical(beta.Root),
	})

	f := startEventsFollower(t, t.TempDir(), envHome, "--all", "--follow", "--json")
	// Read until alpha's caught_up: alpha's own lines are its joined line at 0, its record 1 and its
	// caught_up at 1, in that order; beta's lines read by then are at most its joined line at 0 (its cursor
	// is given, so its join is handed on before its unreadable store is ever read) and no caught_up.
	var first []allFeedLine
	for {
		line := f.next(t, 15*time.Second)
		first = append(first, line)
		if line.Project == "alpha" && line.Step == "caught_up" {
			break
		}
	}
	var alphaFirst, betaFirst []allFeedLine
	for _, l := range first {
		if l.Project == "alpha" {
			alphaFirst = append(alphaFirst, l)
		} else if l.Project == "beta" {
			betaFirst = append(betaFirst, l)
		}
	}
	if len(alphaFirst) != 3 || alphaFirst[0].Kind != "feed" || alphaFirst[0].Step != "joined" || alphaFirst[0].Seq != 0 ||
		alphaFirst[1].Seq != 1 || alphaFirst[1].Task != "T-A1" || alphaFirst[1].Step == "caught_up" ||
		alphaFirst[1].Step == "joined" ||
		alphaFirst[2].Kind != "feed" || alphaFirst[2].Step != "caught_up" || alphaFirst[2].Seq != 1 {
		t.Fatalf("alpha's first lines %v; want its joined at 0, record 1 (T-A1) and caught_up at 1", alphaFirst)
	}
	for _, l := range betaFirst {
		if l.Kind != "feed" || l.Step != "joined" || l.Seq != 0 {
			t.Fatalf("beta printed %+v while its store is unreadable; want at most its joined line at 0", l)
		}
	}
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if strings.Contains(f.stderr.String(), "WARN events beta:") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no WARN for beta's unreadable store; stderr: %q", f.stderr.String())
		}
	}
	if seq := appendFeedRecord(t, alpha.Root, "T-A2"); seq != 2 {
		t.Fatalf("precondition: alpha's new record seq %d, want 2", seq)
	}
	// Beta's joined line may still be queued unread ahead of alpha's new record; read past joined lines.
	for {
		line := f.next(t, 15*time.Second)
		if line.Step == "joined" {
			continue
		}
		if line.Project != "alpha" || line.Seq != 2 || line.Step == "caught_up" {
			t.Errorf("alpha after beta's warning: %+v; want alpha/2 (beta never ends it)", line)
		}
		break
	}
	// No beta record or caught_up line has come by here: beta prints no caught_up line while its store is
	// unreadable. Make it readable again (a valid store renamed over the corrupt file, so the follower
	// never sees a missing one) and its two records and its caught_up line come.
	scratch := testkit.NewDir(t)
	for i, task := range []string{"T-B1", "T-B2"} {
		if seq := appendFeedRecord(t, scratch.Root, task); seq != int64(i+1) {
			t.Fatalf("precondition: beta's replacement record %s seq %d, want %d", task, seq, i+1)
		}
	}
	if err := os.Rename(filepath.Join(scratch.Root, ".obor", "state", "obor.db"),
		filepath.Join(stateDir, "obor.db")); err != nil {
		t.Fatalf("repairing beta's store: %v", err)
	}
	for _, want := range []struct {
		seq      int64
		task     string
		caughtUp bool
	}{
		{1, "T-B1", false},
		{2, "T-B2", false},
		{2, "", true},
	} {
		var line allFeedLine
		for { // beta's joined line was handed on at its start, before its store ever read: read past it
			line = f.next(t, 15*time.Second)
			if line.Step != "joined" {
				break
			}
		}
		if line.Project != "beta" || line.Seq != want.seq ||
			line.Step == "caught_up" != want.caughtUp ||
			!want.caughtUp && line.Task != want.task {
			t.Errorf("beta after its store reads again: %+v; want beta/%d %s", line, want.seq, want.task)
		}
	}
	f.stop(t)
	if n := strings.Count(f.stderr.String(), "WARN events beta:"); n != 1 {
		t.Errorf("beta's unreadable store warned %d times, want one line: %q", n, f.stderr.String())
	}
	if strings.Contains(f.stderr.String(), "WARN events alpha:") {
		t.Errorf("alpha warned though its store is readable: %q", f.stderr.String())
	}
}

// eventLines is obor events --json [args…] in root, each line decoded (fatal on an exit but 0 or a line that is no
// record).
func eventLines(t *testing.T, root string, env []string, args ...string) []wire.FeedRecord {
	t.Helper()
	rc, stdout, stderr := run(t, root, env, append([]string{"events", "--json"}, args...)...)
	if rc != 0 {
		t.Fatalf("obor events --json %q: exit %d, %q, %q", args, rc, stdout, stderr)
	}
	var out []wire.FeedRecord
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		if line == "" {
			continue
		}
		var r wire.FeedRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("obor events --json: %q is no record: %v", line, err)
		}
		out = append(out, r)
	}
	return out
}
