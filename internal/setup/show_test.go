package setup

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"obor/internal/app/event"
	"obor/internal/store"
	"obor/internal/testkit"
)

// obor setup show prints the setup table from the config: per difficulty level its model refs in order,
// each with its kind, model id and the ref's effort; the lanes; then the roles' refs and the owner's answer. It is
// read-only. merge.check is named while it is unset only.
func TestSetupShowPrintsTheTable(t *testing.T) {
	t.Parallel()
	x := newFx(t,
		testkit.Set("lanes.count", 2),
		testkit.Set("agents.roles", `{"lead": "opus:high", "integrator": "opus",
			"reviewer": "terra:xhigh", "deep_dive": "opus:max"}`),
		testkit.Set("agents.confirmed", false))
	before := x.Read(".obor/config.json")
	out := x.ok(t, "show")
	want := strings.Join([]string{
		"models and effort per difficulty (config difficulty; a spec's Difficulty: line picks the level, dispatch its first free model):",
		"  hard   → opus:high (claude opus, effort high)",
		"  medium → sonnet (claude sonnet) | deepseek (opencode opencode-go/deepseek-v4.1-flash)",
		"  simple → deepseek (opencode opencode-go/deepseek-v4.1-flash) | sonnet (claude sonnet) | haiku (claude haiku)",
		"models (config agents.models: name → kind, model id):",
		"  deepseek → opencode, opencode-go/deepseek-v4.1-flash",
		"  fable → claude, fable",
		"  haiku → claude, haiku",
		"  luna → codex, gpt-6-luna",
		"  opus → claude, opus",
		"  sol → codex, gpt-6.1-sol",
		"  sonnet → claude, sonnet",
		"  terra → codex, gpt-6.1-terra",
		"lanes: 2 (L-01, L-02; each runs the model its dispatch picks)",
		"roles: lead opus:high (claude opus, effort high), integrator opus (claude opus), reviewer terra:xhigh (codex gpt-6.1-terra, effort xhigh), deep_dive opus:max (claude opus, effort max)",
		"merge.check: not set (the first task sets the stack up: merge.check, lanes.setup, lanes.ready; until then every gate stops on \"missing command\")",
		"confirmed: no",
		"starting point: the lead goes through it with you at its first session",
		"",
	}, "\n")
	if out != want {
		t.Errorf("obor setup show:\n%s\nwant:\n%s", out, want)
	}
	if x.Read(".obor/config.json") != before {
		t.Error("obor setup show changed the config (it is read-only)")
	}
	// merge.check set: the table says nothing of it.
	if out := newFx(t, testkit.Set("merge.check", "make check")).ok(t, "show"); strings.Contains(out, "merge.check") {
		t.Errorf("merge.check set: the table mentions it:\n%s", out)
	}
}

// a level's own list in its order; a model from agents.models (its own id, or none: its kind alone, the models table
// saying "kind's choice"); a ref naming no model marked; no lanes is "0"; a role not set says so; a confirmed setup
// prints no starting point.
func TestSetupShowLevelLines(t *testing.T) {
	t.Parallel()
	x := newFx(t,
		testkit.AddModels(`{"kimi": {"kind": "opencode", "id": "opencode-go/kimi"}, "muse": {"kind": "opencode", "id": ""}}`),
		testkit.Set("agents.difficulty", `{"hard": ["kimi:high", "opus"], "medium": ["muse"], "simple": ["ghost"]}`),
		testkit.Set("agents.confirmed", true))
	out := x.ok(t, "show")
	for _, want := range []string{
		"  hard   → kimi:high (opencode opencode-go/kimi, effort high) | opus (claude opus)\n",
		"  medium → muse (opencode)\n",
		"  muse → opencode, kind's choice\n",
		"  simple → ghost (no such model)\n",
		"lanes: 0\n",
		"roles: lead - (roles.lead not set),",
		"confirmed: yes\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("obor setup show lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "starting point") {
		t.Errorf("a confirmed setup prints the starting point line:\n%s", out)
	}
}

// the roles line lists a custom role's verbs after its model ("": none named); a role without verbs shows none.
func TestSetupShowListsVerbs(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles", `{"lead": "opus", "tracker": {"model": "sonnet", "verbs": ["spec_set", "dispatch"]},
		"scout": {"verbs": ["watch"]}}`))
	out := x.ok(t, "show")
	for _, want := range []string{"lead opus (claude opus), ", "tracker sonnet (claude sonnet) [verbs spec_set dispatch]",
		"scout - (no model named) [verbs watch]"} {
		if !strings.Contains(out, want) {
			t.Errorf("obor setup show lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "lead opus (claude opus) [verbs") {
		t.Errorf("the lead shows verbs:\n%s", out)
	}
}

// the roles line names a role's subagents only when the config sets the key ("[subagents: on]" or
// "[subagents: off]" after its model, beside any verbs); a role with no key shows none (the default rule).
func TestSetupShowListsSubagents(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles", `{"lead": "opus", "integrator": {"model": "opus", "subagents": false},
		"reviewer": {"model": "opus", "subagents": true},
		"tracker": {"model": "sonnet", "verbs": ["spec_set"], "subagents": false}}`))
	out := x.ok(t, "show")
	for _, want := range []string{
		"integrator opus (claude opus) [subagents: off]",
		"reviewer opus (claude opus) [subagents: on]",
		"tracker sonnet (claude sonnet) [verbs spec_set] [subagents: off]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("obor setup show lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "lead opus (claude opus) [subagents") {
		t.Errorf("a role with no subagents key shows one:\n%s", out)
	}
}

// the roles line names the worker's and the driver's subagents when the config sets the key, beside the name
// with no model ("worker [subagents: on]"); unset, neither is mentioned.
func TestSetupShowListsWorkerAndDriverSubagents(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.roles", `{"lead": "opus", "reviewer": {"model": "opus", "subagents": true},
		"worker": {"subagents": true}, "driver": {"subagents": true}}`))
	out := x.ok(t, "show")
	for _, want := range []string{
		"reviewer opus (claude opus) [subagents: on]",
		"worker [subagents: on]",
		"driver [subagents: on]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("obor setup show lacks %q:\n%s", want, out)
		}
	}

	x = newFx(t, testkit.Set("agents.roles", `{"lead": "opus", "worker": {"subagents": false}}`))
	out = x.ok(t, "show")
	if !strings.Contains(out, "worker [subagents: off]") {
		t.Errorf("obor setup show lacks %q:\n%s", "worker [subagents: off]", out)
	}
	if strings.Contains(out, "driver") {
		t.Errorf("obor setup show mentions the driver with no subagents key:\n%s", out)
	}

	x = newFx(t, testkit.Set("agents.roles", `{"lead": "opus"}`))
	out = x.ok(t, "show")
	for _, name := range []string{"worker", "driver"} {
		if strings.Contains(out, name) {
			t.Errorf("obor setup show mentions %s with no subagents key:\n%s", name, out)
		}
	}
}

// obor setup show names reviews.hard_tasks only when it is false and reviews.due_after only when it differs from the
// default 3: neither with no keys or the explicit defaults, each alone when it differs, both when both differ.
func TestSetupShowReviewsSettings(t *testing.T) {
	t.Parallel()
	hardFalse := testkit.Set("reviews.hard_tasks", false)
	cases := []struct {
		name  string
		edits []func(map[string]any)
		want  []string
	}{
		{"no keys", nil, nil},
		{"explicit defaults", []func(map[string]any){
			testkit.Set("reviews.hard_tasks", true), testkit.Set("reviews.due_after", 3)}, nil},
		{"hard_tasks false", []func(map[string]any){hardFalse}, []string{"reviews.hard_tasks: false\n"}},
		{"due_after 0", []func(map[string]any){testkit.Set("reviews.due_after", 0)},
			[]string{"reviews.due_after: 0\n"}},
		{"both differ", []func(map[string]any){hardFalse, testkit.Set("reviews.due_after", 1)},
			[]string{"reviews.hard_tasks: false\n", "reviews.due_after: 1\n"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := newFx(t, c.edits...).ok(t, "show")
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("obor setup show lacks %q:\n%s", w, out)
				}
			}
			for _, key := range []string{"reviews.hard_tasks", "reviews.due_after"} {
				named := false
				for _, w := range c.want {
					if strings.Contains(w, key) {
						named = true
					}
				}
				if got := strings.Contains(out, key); got != named {
					t.Errorf("obor setup show names %s = %v, want %v:\n%s", key, got, named, out)
				}
			}
		})
	}
}

// obor setup show marks a paused model in each level's list with its end ("cleared" for none), and stops
// marking it once serve records the clear.
func TestSetupShowMarksPausedModels(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.confirmed", true))
	pauseFact(t, x.Project, "sonnet", "quota", 0)
	until := time.Now().Add(2 * time.Hour).Unix()
	pauseFact(t, x.Project, "deepseek", "down", until)
	out := x.ok(t, "show")
	for _, want := range []string{
		"sonnet (claude sonnet) (paused until cleared)",
		"deepseek (opencode opencode-go/deepseek-v4.1-flash) (paused until " + time.Unix(until, 0).Format("15:04") + ")",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("obor setup show lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "haiku (claude haiku) (paused") {
		t.Errorf("obor setup show marks a model no pause holds:\n%s", out)
	}

	unpauseFact(t, x.Project, "sonnet")
	out = x.ok(t, "show")
	if strings.Contains(out, "sonnet (claude sonnet) (paused") {
		t.Errorf("obor setup show still marks sonnet after its clear:\n%s", out)
	}
	if !strings.Contains(out, "deepseek (opencode opencode-go/deepseek-v4.1-flash) (paused until ") {
		t.Errorf("obor setup show lost deepseek's pause after sonnet's clear:\n%s", out)
	}
}

// pauseFact records a model's pause in p's log, as obor pause --model name [--for until] "why" does (until 0: until
// cleared).
func pauseFact(t *testing.T, p *testkit.Project, model, why string, until int64) {
	t.Helper()
	pauseStep(t, p, event.StepPaused, event.Pause{Model: model, Why: why, Until: until, Caller: "pj-lead"})
}

// unpauseFact records the clear of model's pause, as obor pause --model name --clear does.
func unpauseFact(t *testing.T, p *testkit.Project, model string) {
	t.Helper()
	pauseStep(t, p, event.StepUnpaused, event.Pause{Model: model, Caller: "pj-lead"})
}

// pauseStep appends d as a fact of step on the project's pause task.
func pauseStep(t *testing.T, p *testkit.Project, step string, d event.Pause) {
	t.Helper()
	db, err := store.OpenRW(store.File(p.Root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l, _, err := event.OpenLog(db)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append(event.Record{Task: event.PauseTask, Step: step, Kind: event.KindFact, Data: data},
		time.Now()); err != nil {
		t.Fatal(err)
	}
}

// obor setup show prints the terminal's note on an API version obor does not know, after the table; a terminal with no
// note (nil, "", or a read that failed) adds no line.
func TestSetupShowPrintsTheTerminalNote(t *testing.T) {
	t.Parallel()
	x := newFx(t, testkit.Set("agents.confirmed", true))
	const note = "the terminal speaks a version obor knows less than"
	s, out := x.newSetup(t)
	s.Dir = x.Root
	s.Note = func(context.Context) (string, error) { return note, nil }
	if rc := s.Run(context.Background(), []string{"show"}); rc != 0 {
		t.Fatalf("obor setup show: exit %d\n%s", rc, out)
	}
	if want := "terminal: " + note + "\n"; !strings.Contains(out.String(), want) {
		t.Errorf("obor setup show lacks %q:\n%s", want, out)
	}
	for name, fn := range map[string]func(context.Context) (string, error){
		"nil":   nil,
		"empty": func(context.Context) (string, error) { return "", nil },
		"error": func(context.Context) (string, error) { return "", errors.New("no answer") },
	} {
		s, out := x.newSetup(t)
		s.Dir = x.Root
		s.Note = fn
		rc := s.Run(context.Background(), []string{"show"})
		if rc != 0 || strings.Contains(out.String(), "terminal:") {
			t.Errorf("%s note: exit %d, output\n%s", name, rc, out)
		}
	}
}
