package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/store"
)

// scratchDeleteFx is a deleteRig with an isolated Claude home and Claude temp base: every session's transcript is
// under fx.home/.claude and its scratch folder under fx.tmp/claude-<uid>/s/<digits>/scratchpad, never the real
// /private/tmp/claude-<uid>.
type scratchDeleteFx struct {
	h               *harness
	root, home, tmp string
	base            string
	env             map[string]string
	next            int
}

func attachScratchDelete(t *testing.T, h *harness) *scratchDeleteFx {
	t.Helper()
	root := t.TempDir()
	home, tmp := filepath.Join(root, "home"), filepath.Join(root, "tmp")
	env := map[string]string{"HOME": home, "CLAUDE_CODE_TMPDIR": tmp}
	h.a.opt.Env = func(k string) string { return env[k] }
	return &scratchDeleteFx{h: h, root: root, home: home, tmp: tmp, env: env,
		base: filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))}
}

func newScratchDeleteFx(t *testing.T) *scratchDeleteFx {
	t.Helper()
	return attachScratchDelete(t, deleteRig(t))
}

func (fx *scratchDeleteFx) file(path string) {
	fx.h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fx.h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		fx.h.t.Fatal(err)
	}
}

// transcript is id's transcript file under the Claude config dir.
func (fx *scratchDeleteFx) transcript(id string) string {
	return filepath.Join(fx.home, ".claude", "projects", "-scratch-delete-test", id+".jsonl")
}

// scratch is a new scratchpad path with a file in it and its <digits> folder.
func (fx *scratchDeleteFx) scratch() (path, digitsDir string) {
	fx.next++
	d := fmt.Sprintf("%06d", fx.next)
	digitsDir = filepath.Join(fx.base, "s", d)
	path = filepath.Join(digitsDir, "scratchpad")
	fx.file(filepath.Join(path, "file.txt"))
	return path, digitsDir
}

func (fx *scratchDeleteFx) record(agent, kind, id string, tr, scratch string, started int64, extra func(*store.Session)) {
	fx.h.t.Helper()
	s := store.Session{Agent: agent, Kind: kind, ID: id, Transcript: tr, Scratch: scratch, Started: started}
	if extra != nil {
		extra(&s)
	}
	fx.h.recordSession(s)
}

func mustGone(t *testing.T, path, what string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s %s still there: %v", what, path, err)
	}
}

func mustKept(t *testing.T, path, what string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("%s %s removed: %v", what, path, err)
	}
}

// A merged task's worker session, a dropped task's worker session and an integrator session replaced by a newer one
// are deleted with their transcript and the scratch <digits> folder.
func TestSessionDeleteScratchGoesWithTheSession(t *testing.T) {
	t.Parallel()
	lane := func(s *store.Session) { s.Lane, s.Task = "L-01", "T-1" }

	t.Run("task merged", func(t *testing.T) {
		t.Parallel()
		fx := newScratchDeleteFx(t)
		scratch, digitsDir := fx.scratch()
		tr := fx.transcript("m-1")
		fx.file(tr)
		fx.record("pj-l-01", "claude", "m-1", tr, scratch, 10, lane)
		fx.h.fact("T-1", event.StepMerged, event.MergedData{Head: "abc"})
		fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")))
		if got := fx.h.runDelete(); !slices.Equal(got, []string{"pj-l-01 m-1"}) {
			t.Fatalf("deleted %q, want the worker's session", got)
		}
		mustGone(t, tr, "transcript")
		mustGone(t, digitsDir, "the <digits> folder")
	})

	t.Run("task dropped", func(t *testing.T) {
		t.Parallel()
		fx := newScratchDeleteFx(t)
		scratch, digitsDir := fx.scratch()
		tr := fx.transcript("d-1")
		fx.file(tr)
		fx.record("pj-l-01", "claude", "d-1", tr, scratch, 10, lane)
		fx.h.fact("T-1", event.StepDropped, event.FactData{Lane: "L-01", Reason: "no longer needed"})
		fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")))
		if got := fx.h.runDelete(); !slices.Equal(got, []string{"pj-l-01 d-1"}) {
			t.Fatalf("deleted %q, want the worker's session", got)
		}
		mustGone(t, tr, "transcript")
		mustGone(t, digitsDir, "the <digits> folder")
	})

	t.Run("integrator session replaced", func(t *testing.T) {
		t.Parallel()
		fx := newScratchDeleteFx(t)
		oldScratch, oldDigits := fx.scratch()
		oldTr := fx.transcript("int-old")
		fx.file(oldTr)
		fx.record("pj-int", "claude", "int-old", oldTr, oldScratch, 10, nil)
		newScratch, newDigits := fx.scratch()
		newTr := fx.transcript("int-new")
		fx.file(newTr)
		fx.record("pj-int", "claude", "int-new", newTr, newScratch, 20, nil)
		fx.h.panesNow(runningPane("w1:int", "pj-int", fx.h.root))
		if got := fx.h.runDelete(); !slices.Equal(got, []string{"pj-int int-old"}) {
			t.Fatalf("deleted %q, want the replaced session alone", got)
		}
		mustGone(t, oldTr, "old transcript")
		mustGone(t, oldDigits, "old <digits> folder")
		mustKept(t, newTr, "new transcript")
		mustKept(t, newDigits, "new <digits> folder")
	})
}

// A session obor keeps keeps its scratch folder: an open task or one sent back, the lead's, a live pane's.
func TestSessionDeleteScratchKeptWithTheSession(t *testing.T) {
	t.Parallel()
	keptCase := func(t *testing.T, setup func(fx *scratchDeleteFx, tr, scratch string)) {
		t.Helper()
		fx := newScratchDeleteFx(t)
		scratch, digitsDir := fx.scratch()
		tr := fx.transcript("k-1")
		fx.file(tr)
		setup(fx, tr, scratch)
		if got := fx.h.runDelete(); len(got) != 0 {
			t.Fatalf("deleted %q, want nothing", got)
		}
		mustKept(t, tr, "transcript")
		mustKept(t, filepath.Join(digitsDir, "scratchpad", "file.txt"), "scratchpad file")
	}
	record := func(fx *scratchDeleteFx, tr, scratch string, extra func(*store.Session)) {
		fx.record("pj-l-01", "claude", "k-1", tr, scratch, 10, func(s *store.Session) {
			s.Lane, s.Task = "L-01", "T-1"
			if extra != nil {
				extra(s)
			}
		})
	}

	t.Run("task open", func(t *testing.T) {
		t.Parallel()
		keptCase(t, func(fx *scratchDeleteFx, tr, scratch string) {
			record(fx, tr, scratch, nil)
			fx.h.fact("T-1", event.StepDispatched, event.Dispatch{})
			fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")))
		})
	})
	t.Run("task sent back", func(t *testing.T) {
		t.Parallel()
		keptCase(t, func(fx *scratchDeleteFx, tr, scratch string) {
			record(fx, tr, scratch, nil)
			fx.h.fact("T-1", event.StepSubmitted, event.Submit{Lane: "L-01", Agent: "pj-l-01", Report: "Summary: x"})
			fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")))
		})
	})
	t.Run("the lead", func(t *testing.T) {
		t.Parallel()
		keptCase(t, func(fx *scratchDeleteFx, tr, scratch string) {
			fx.record("pj-lead", "claude", "k-1", tr, scratch, 10, nil)
			fx.h.snap.Panes = []port.Pane{shellPane("w1:lead", "pj-lead", fx.h.root)}
			fx.h.connect()
		})
	})
	t.Run("a live pane", func(t *testing.T) {
		t.Parallel()
		keptCase(t, func(fx *scratchDeleteFx, tr, scratch string) {
			fx.record("pj-int", "claude", "k-1", tr, scratch, 10, nil)
			fx.h.panesNow(runningPane("w1:int", "pj-int", fx.h.root))
		})
	})
}

// A scratch folder another session not being deleted names stays, across records of different sessions or of one
// session id; two deleted sessions sharing one folder remove it on the last of them.
func TestSessionDeleteScratchShared(t *testing.T) {
	t.Parallel()
	lane := func(s *store.Session) { s.Lane, s.Task = "L-01", "T-1" }

	t.Run("another kept session names the same path", func(t *testing.T) {
		t.Parallel()
		fx := newScratchDeleteFx(t)
		scratch, digitsDir := fx.scratch()
		tr := fx.transcript("sh-w")
		fx.file(tr)
		fx.record("pj-l-01", "claude", "sh-w", tr, scratch, 10, lane)
		fx.record("pj-lead", "claude", "sh-lead", "", scratch, 20, nil)
		fx.h.fact("T-1", event.StepMerged, event.MergedData{Head: "abc"})
		fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")), shellPane("w1:lead", "pj-lead", fx.h.root))
		if got := fx.h.runDelete(); !slices.Equal(got, []string{"pj-l-01 sh-w"}) {
			t.Fatalf("deleted %q, want the worker's session alone", got)
		}
		mustGone(t, tr, "worker transcript")
		mustKept(t, filepath.Join(digitsDir, "scratchpad", "file.txt"), "shared scratchpad file")
	})

	t.Run("both deleted sessions share the path", func(t *testing.T) {
		t.Parallel()
		fx := newScratchDeleteFx(t)
		scratch, digitsDir := fx.scratch()
		trA, trB := fx.transcript("sh-a"), fx.transcript("sh-b")
		fx.file(trA)
		fx.file(trB)
		fx.record("pj-l-01", "claude", "sh-a", trA, scratch, 10, lane)
		fx.record("pj-l-01", "claude", "sh-b", trB, scratch, 20, lane)
		fx.h.fact("T-1", event.StepMerged, event.MergedData{Head: "abc"})
		fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")))
		if got := fx.h.runDelete(); !slices.Equal(got, []string{"pj-l-01 sh-a", "pj-l-01 sh-b"}) {
			t.Fatalf("deleted %q, want both worker sessions", got)
		}
		mustGone(t, trA, "first transcript")
		mustGone(t, trB, "second transcript")
		mustGone(t, digitsDir, "the shared <digits> folder")
	})

	t.Run("a session id shared by two records", func(t *testing.T) {
		t.Parallel()
		fx := newScratchDeleteFx(t)
		scratch, digitsDir := fx.scratch()
		tr := fx.transcript("sh-id")
		fx.file(tr)
		fx.record("pj-rev", "claude", "sh-id", tr, scratch, 10, nil)
		fx.record("pj-rev", "claude", "rev-new", "", "", 20, nil)
		fx.record("pj-int", "claude", "sh-id", "/t/other.jsonl", scratch, 30, nil)
		fx.h.panesNow(shellPane("w1:rev", "pj-rev", fx.h.root), runningPane("w1:int", "pj-int", fx.h.root))
		got := fx.h.runDelete()
		if !slices.Contains(got, "pj-rev sh-id") {
			t.Fatalf("deleted %q, want pj-rev's sh-id", got)
		}
		mustGone(t, tr, "deleted record's transcript")
		mustKept(t, filepath.Join(digitsDir, "scratchpad", "file.txt"), "shared session's scratchpad file")
	})
}

// A session recorded before this change (no scratch path) deletes as today: its transcript goes and there is no
// failure; the kind's reply names the absent scratch path.
func TestSessionDeleteOldRecordWithoutScratch(t *testing.T) {
	t.Parallel()
	fx := newScratchDeleteFx(t)
	tr := fx.transcript("old-1")
	fx.file(tr)
	fx.record("pj-l-01", "claude", "old-1", tr, "", 10, func(s *store.Session) {
		s.Lane, s.Task = "L-01", "T-1"
	})
	fx.h.fact("T-1", event.StepMerged, event.MergedData{Head: "abc"})
	fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")))
	if got := fx.h.runDelete(); !slices.Equal(got, []string{"pj-l-01 old-1"}) {
		t.Fatalf("deleted %q, want the old record's session", got)
	}
	mustGone(t, tr, "transcript")
	for _, r := range fx.h.records() {
		if r.Task == store.SessionTask && r.Step == store.DeleteStep("pj-l-01", "old-1") && r.Kind == event.KindResult {
			var d store.Deleted
			_ = json.Unmarshal(r.Data, &d)
			if d.Warning != "" || !strings.Contains(d.Said, "no scratch path") {
				t.Errorf("result %+v, want no warning and said naming the absent scratch path", d)
			}
		}
	}
}

// A scratch removal that fails is the delete's warning while the transcript was already removed; the session is
// still obor's deleted one.
func TestSessionDeleteScratchFailureIsAWarning(t *testing.T) {
	t.Parallel()
	fx := newScratchDeleteFx(t)
	scratch, digitsDir := fx.scratch()
	tr := fx.transcript("fail-scr")
	fx.file(tr)
	fx.record("pj-l-01", "claude", "fail-scr", tr, scratch, 10, func(s *store.Session) {
		s.Lane, s.Task = "L-01", "T-1"
	})
	fx.h.fact("T-1", event.StepMerged, event.MergedData{Head: "abc"})
	fx.h.panesNow(shellPane("w1:p1", "pj-l-01", fx.h.lane("L-01")))
	sDir := filepath.Join(fx.base, "s")
	if err := os.Chmod(sDir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(sDir, 0o755) }()
	got := fx.h.runDelete()
	if !slices.Equal(got, []string{"pj-l-01 fail-scr"}) {
		t.Fatalf("deleted %q, want the session even with the failed scratch removal", got)
	}
	mustGone(t, tr, "transcript")
	if _, err := os.Lstat(digitsDir); err != nil {
		t.Errorf("the <digits> folder is gone after the failed removal: %v", err)
	}
	found := false
	for _, r := range fx.h.records() {
		if r.Task == store.SessionTask && r.Step == store.DeleteStep("pj-l-01", "fail-scr") && r.Kind == event.KindResult {
			found = true
			var d store.Deleted
			if err := json.Unmarshal(r.Data, &d); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(d.Warning, "permission denied") || d.Said != "" {
				t.Errorf("result %+v, want the scratch removal's permission failure as the warning", d)
			}
		}
	}
	if !found {
		t.Error("no delete result recorded")
	}
}

// A crash after the delete's intent and before its result: the replay runs the delete again and removes both the
// transcript and the scratch folder, and a later pass does nothing more.
func TestSessionDeleteScratchReplayFinishes(t *testing.T) {
	t.Parallel()
	fx := newScratchDeleteFx(t)
	h := fx.h
	scratch, digitsDir := fx.scratch()
	tr := fx.transcript("cr-scr")
	fx.file(tr)
	s := store.Session{Agent: "pj-int", Kind: "claude", ID: "cr-scr", Transcript: tr, Scratch: scratch, Started: 10}
	h.recordSession(s)
	p := h.proj()
	h.a.mu.Lock()
	r, _, _, err := p.log.Begin(event.Intent{Key: event.Key{Task: store.SessionTask, Step: store.DeleteStep("pj-int", "cr-scr")},
		Class: event.ClassDelete, Data: s}, h.clock.now())
	h.a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// the crash: serve's process ends with the intent written, the kind run, no result
	p.log.Close()
	h.a.closeLog()
	env := fx.env
	h.a = newTestApp(Options{Root: h.root, Now: h.a.opt.Now, Env: func(k string) string { return env[k] },
		Loop: func(root string) (*Loop, error) { return withCfg(root, &Loop{}), nil }}, h.panes, h.lanes)
	h.a.opt.Out = &strings.Builder{}
	h.panesNow(runningPane("w1:int", "pj-int", h.root)) // a new integrator runs: the state would keep a live session
	p = h.proj()
	h.a.mu.Lock()
	_, cur := p.session("pj-int")
	open := p.log.Open(r.Key())
	h.a.mu.Unlock()
	if cur || !open {
		t.Fatalf("precondition after the replay: current session %v (want none), intent pending %v (want true)", cur, open)
	}
	h.runDelete()
	mustGone(t, tr, "transcript")
	mustGone(t, digitsDir, "the <digits> folder")
	h.a.mu.Lock()
	done := p.log.Done(r.Key())
	h.a.mu.Unlock()
	if !done {
		t.Error("no result after the replay's pass")
	}
	results := 0
	for _, rec := range h.records() {
		if rec.Key() == r.Key() && rec.Kind == event.KindResult {
			results++
			var d store.Deleted
			if err := json.Unmarshal(rec.Data, &d); err != nil {
				t.Fatal(err)
			}
			if d.Warning != "" {
				t.Errorf("replayed delete's result %+v, want no failure", d)
			}
		}
	}
	if results != 1 {
		t.Errorf("%d results of the delete, want one", results)
	}
	h.runDelete()
	results = 0
	for _, rec := range h.records() {
		if rec.Key() == r.Key() && rec.Kind == event.KindResult {
			results++
		}
	}
	if results != 1 {
		t.Errorf("a later pass rendered the delete's result again (%d results)", results)
	}
}
