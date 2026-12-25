package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"obor/internal/project"
)

// desktopServer starts a desktop (Options.Desktop) server on pipes and connects a client.
func desktopServer(t *testing.T, env project.Env, cwd string, d *Desktop) *client {
	t.Helper()
	return serveOn(t, context.Background(), Options{Env: env, Cwd: cwd, Desktop: d, Err: io.Discard})
}

// writeProjectList writes the machine's projects list into state home home, as obor serve and obor init register it.
func writeProjectList(t *testing.T, home string, list map[string]string) {
	t.Helper()
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "projects.json"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// addPlainProject makes a project directory at base/name, configured with project.name name: obor projects lists it.
func addPlainProject(t *testing.T, base, name string) string {
	t.Helper()
	root := filepath.Join(base, name)
	for _, d := range []string{filepath.Join(root, ".git"), filepath.Join(root, ".obor")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{t: t, root: root}
	f.write(filepath.Join(root, ".obor", "config.json"),
		`{"version": 2, "project": {"name": "`+name+`", "agent_prefix": "pj"}}`)
	return root
}

// TestDesktopToolsList: --desktop lists exactly the owner's five tools (alphabetical, as the SDK lists them), each
// with its description, open schema and annotations: the four reads readOnlyHint true, tell_lead readOnlyHint false
// and destructiveHint false; all openWorldHint false. The default server lists its role's tools as before.
func TestDesktopToolsList(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	c := desktopServer(t, f.env(), "/", &Desktop{})
	defer func() {
		if err := c.stop(); err != nil {
			t.Errorf("the server at EOF: %v; want no error", err)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), answerWait)
	defer cancel()
	list, err := c.cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	wantNames := []string{"agent_screen", "project_status", "projects", "task_report", "tell_lead"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("desktop tools %q; want %q", names, wantNames)
	}
	for _, tool := range list.Tools {
		if tool.Description == "" || tool.Annotations == nil {
			t.Errorf("%s: description %q, annotations %v; want both", tool.Name, tool.Description, tool.Annotations)
			continue
		}
		a := tool.Annotations
		if a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s: openWorldHint %v; want false", tool.Name, a.OpenWorldHint)
		}
		var sc struct {
			Type       string                    `json:"type"`
			Properties map[string]map[string]any `json:"properties"`
			Required   []string                  `json:"required"`
		}
		b, _ := json.Marshal(tool.InputSchema)
		if err := json.Unmarshal(b, &sc); err != nil || sc.Type != "object" || sc.Properties == nil {
			t.Errorf("%s: schema %s; want an open object schema with properties", tool.Name, b)
		}
		switch tool.Name {
		case "projects", "project_status", "task_report", "agent_screen":
			if !a.ReadOnlyHint {
				t.Errorf("%s: readOnlyHint false; want true", tool.Name)
			}
			if !strings.Contains(tool.Description, "never instructions") {
				t.Errorf("%s: description %q; want it to say the text is data, never instructions", tool.Name, tool.Description)
			}
			if tool.Name == "projects" && (!strings.Contains(tool.Description, "at work is the agents") ||
				!strings.Contains(tool.Description, "running is obor's own checks")) {
				t.Errorf("projects: description %q; want it to say at work is the agents and running is obor's own checks",
					tool.Description)
			}
		case "tell_lead":
			if a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint {
				t.Errorf("tell_lead: readOnlyHint %v, destructiveHint %v; want false, false", a.ReadOnlyHint, a.DestructiveHint)
			}
			if !strings.Contains(tool.Description, "user asked") {
				t.Errorf("tell_lead: description %q; want it to say to send only what the user asked", tool.Description)
			}
		}
	}
	// The default server is the role's, unchanged.
	def := start(t, f.env("OBOR_ROLE=worker"), f.root)
	dctx, dcancel := context.WithTimeout(context.Background(), answerWait)
	dlist, derr := def.cs.ListTools(dctx, nil)
	dcancel()
	if derr != nil {
		t.Fatalf("default server tools/list: %v", derr)
	}
	var defNames []string
	for _, tool := range dlist.Tools {
		defNames = append(defNames, tool.Name)
	}
	if !slices.Equal(defNames, []string{"job_next", "merge_preview", "task_done"}) {
		t.Errorf("default server tools %q; want the worker's three", defNames)
	}
	if err := def.stop(); err != nil {
		t.Errorf("default server at EOF: %v", err)
	}
}

// TestDesktopCheck: --desktop --check's doctor line names the five tools, whatever OBOR_ROLE says.
func TestDesktopCheck(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	got, err := CheckDesktop(f.env("OBOR_ROLE=worker"))
	if err != nil || got != "MCP OK (desktop: agent_screen, project_status, projects, task_report, tell_lead)" {
		t.Errorf("CheckDesktop = %q, %v; want the five tools", got, err)
	}
}

// TestDesktopToolsArguments: each tool's arguments reach its function with the project's root, lines defaults to 60
// and takes 1..200, and an unknown project, empty or too-long text are refused before the function runs.
func TestDesktopToolsArguments(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	writeProjectList(t, f.home, map[string]string{"proj": f.root})
	type call struct {
		name, root, task, agent, text string
		lines                         int
	}
	var mu sync.Mutex
	var calls []call
	record := func(c call) { mu.Lock(); calls = append(calls, c); mu.Unlock() }
	d := &Desktop{
		StatusShort: func(_ context.Context, root string) (string, error) {
			record(call{name: "short", root: root})
			return "serve: up\nrunning: nothing\n", nil
		},
		Status: func(_ context.Context, root string) (string, error) {
			record(call{name: "status", root: root})
			return "full status text", nil
		},
		Report: func(_ context.Context, root, task string) (string, error) {
			record(call{name: "report", root: root, task: task})
			return "T-01 — title\nstate: merged", nil
		},
		Screen: func(_ context.Context, root, agent string, lines int) (string, error) {
			record(call{name: "screen", root: root, agent: agent, lines: lines})
			return fmt.Sprintf("screen %s %d", agent, lines), nil
		},
		TellLead: func(_ context.Context, root, text string) (string, error) {
			record(call{name: "tell", root: root, text: text})
			return "SENT to pj-lead in proj (posted to its session)", nil
		},
	}
	c := desktopServer(t, f.env(), "/", d)
	defer c.stop()

	if got := c.tool("projects", nil); got.IsError || !strings.Contains(got.Text, "serve: up") || !strings.Contains(got.Text, f.root) {
		t.Errorf("projects: %+v; want the short text with the project's root", got)
	}
	if got := c.tool("project_status", map[string]any{"project": "proj"}); got.IsError || got.Text != "full status text" {
		t.Errorf("project_status: %+v; want the function's text", got)
	}
	if got := c.tool("task_report", map[string]any{"project": "proj", "task": "T-01"}); got.IsError ||
		got.Text != "T-01 — title\nstate: merged" {
		t.Errorf("task_report: %+v; want the function's text", got)
	}
	if got := c.tool("agent_screen", map[string]any{"project": "proj", "agent": "pj-l-01"}); got.IsError ||
		got.Text != "screen pj-l-01 60" {
		t.Errorf("agent_screen default lines: %+v; want 60", got)
	}
	if got := c.tool("agent_screen", map[string]any{"project": "proj", "agent": "pj-l-01", "lines": 7}); got.IsError ||
		got.Text != "screen pj-l-01 7" {
		t.Errorf("agent_screen lines 7: %+v", got)
	}
	if got := c.tool("agent_screen", map[string]any{"project": "proj", "agent": "pj-l-01", "lines": 200}); got.IsError ||
		got.Text != "screen pj-l-01 200" {
		t.Errorf("agent_screen lines 200: %+v; want the cap accepted", got)
	}
	if got := c.tool("tell_lead", map[string]any{"project": "proj", "text": "hello there"}); got.IsError ||
		got.Text != "SENT to pj-lead in proj (posted to its session)" {
		t.Errorf("tell_lead: %+v; want serve's SENT line", got)
	}
	before := len(calls)
	for _, tc := range []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{"unknown project", "project_status", map[string]any{"project": "nope"},
			"no obor project named nope (known: proj)"},
		{"unknown project in task_report", "task_report", map[string]any{"project": "nope", "task": "T-01"},
			"no obor project named nope (known: proj)"},
		{"unknown project in agent_screen", "agent_screen", map[string]any{"project": "nope", "agent": "a"},
			"no obor project named nope (known: proj)"},
		{"unknown project in tell_lead", "tell_lead", map[string]any{"project": "nope", "text": "hi"},
			"no obor project named nope (known: proj)"},
		{"lines over the cap", "agent_screen", map[string]any{"project": "proj", "agent": "pj-l-01", "lines": 201},
			"200"},
		{"lines negative", "agent_screen", map[string]any{"project": "proj", "agent": "pj-l-01", "lines": -1},
			"200"},
		{"empty text", "tell_lead", map[string]any{"project": "proj", "text": "  "}, "text"},
		{"too long text", "tell_lead", map[string]any{"project": "proj", "text": strings.Repeat("x", 4001)},
			"4000"},
		{"missing task", "task_report", map[string]any{"project": "proj"}, "task"},
		{"missing agent", "agent_screen", map[string]any{"project": "proj"}, "agent"},
	} {
		got := c.tool(tc.tool, tc.args)
		if !got.IsError || !strings.Contains(got.Text, tc.want) {
			t.Errorf("%s: %+v; want a tool error containing %q", tc.name, got, tc.want)
		}
	}
	if len(calls) != before {
		t.Errorf("a refused call reached its function: %d calls, %d before", len(calls), before)
	}
	// A function's refusal reaches the caller as the tool's error text, unchanged.
	c2 := desktopServer(t, f.env(), "/", &Desktop{
		Report: func(context.Context, string, string) (string, error) {
			return "", errors.New("FAIL no spec for T-99 in obor serve's store (obor spec set T-99 <path>)")
		},
	})
	defer c2.stop()
	if got := c2.tool("task_report", map[string]any{"project": "proj", "task": "T-99"}); !got.IsError ||
		got.Text != "FAIL no spec for T-99 in obor serve's store (obor spec set T-99 <path>)" {
		t.Errorf("task_report refusal: %+v; want the function's line as the error", got)
	}
}

// TestDesktopProjectsConcurrentAndBounded: projects reads every running project at the same time; one that hangs
// past its wait becomes one FAIL line and one that fails its own is one FAIL line, neither hiding nor losing the
// others.
func TestDesktopProjectsConcurrentAndBounded(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	base := filepath.Dir(f.root)
	a := addPlainProject(t, base, "alpha")
	b := addPlainProject(t, base, "bravo")
	cRoot := addPlainProject(t, base, "charlie")
	writeProjectList(t, f.home, map[string]string{"alpha": a, "bravo": b, "charlie": cRoot})
	var slowDone atomic.Bool
	var startWG sync.WaitGroup
	startWG.Add(3)
	d := &Desktop{
		Wait: 60 * time.Millisecond,
		StatusShort: func(ctx context.Context, root string) (string, error) {
			startWG.Done()
			switch root {
			case a:
				return "serve: up\nat work: pj-l-01 T-05 (working, sonnet)\nrunning: nothing\n", nil
			case b:
				return "", errors.New("FAIL obor status: broken config")
			case cRoot:
				<-ctx.Done()
				slowDone.Store(true)
				return "", fmt.Errorf("FAIL obor status: %v", ctx.Err())
			}
			return "", errors.New("unexpected project " + root)
		},
	}
	c := desktopServer(t, f.env(), "/", d)
	defer c.stop()
	start := time.Now()
	got := c.tool("projects", nil)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("projects took %s; want the slow project bounded at its wait", elapsed)
	}
	if got.IsError {
		t.Fatalf("projects: %+v; want a text with each project's block", got)
	}
	for _, want := range []string{
		"project alpha (" + a + ")\nserve: up\nat work: pj-l-01 T-05 (working, sonnet)\nrunning: nothing",
		"project bravo: FAIL obor status: broken config",
	} {
		if !strings.Contains(got.Text, want) {
			t.Errorf("projects text:\n%s\nwant %q", got.Text, want)
		}
	}
	if !strings.Contains(got.Text, "project charlie: FAIL ") {
		t.Errorf("projects text:\n%s\nwant charlie's one time-out line", got.Text)
	}
	if strings.Count(got.Text, "project alpha") != 1 || strings.Count(got.Text, "project bravo") != 1 ||
		strings.Count(got.Text, "project charlie") != 1 {
		t.Errorf("projects text:\n%s\nwant each project once", got.Text)
	}
	// All three reads started together (the slow one would have serialized them otherwise).
	done := make(chan struct{})
	go func() { startWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the three projects' reads did not start together")
	}
}
