package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"obor/internal/config"
	"obor/internal/testkit"
)

// config validation through the binary: OK exit 0 with the reload line; WARN lines then it; FAIL lines
// exit 1; a removed key past its two versions is an unknown key, a FAIL line (cache.warn_tokens).
func TestConfigValidateBinary(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "")
	for _, c := range []struct {
		edits []func(map[string]any)
		rc    int
		out   string
	}{
		{nil, 0, config.ReloadLine() + "\n"},
		// no merge.compile: no line (obor init warns where the choice is made), just the OK line
		{[]func(map[string]any){testkit.Set("merge.compile", nil)}, 0, config.ReloadLine() + "\n"},
		{[]func(map[string]any){testkit.Set("cache.warn_tokens", 50000)}, 1,
			"FAIL .cache: unknown to this obor (retired, or newer than this binary): delete it (.obor/config.json)\n"},
		// merge.receipt_max_age has no meaning for the test receipts; past its two minors it is an unknown key,
		// a FAIL line naming it.
		{[]func(map[string]any){testkit.Set("merge.receipt_max_age", 60)}, 1,
			"FAIL .merge.receipt_max_age: unknown to this obor (retired, or newer than this binary): delete it (.obor/config.json)\n"},
		// serve dispatches and merges nothing without roles.integrator, so validate FAILs.
		{[]func(map[string]any){func(c map[string]any) { delete(c["agents"].(map[string]any), "roles") }}, 1,
			"FAIL .agents.roles.integrator: required: serve dispatches and merges nothing without an integrator\n"},
	} {
		// The fixture carries the integrator serve needs; these cases are about the other lines.
		p.Config(append([]func(map[string]any){testkit.Set("agents.roles.integrator", "")}, c.edits...)...)
		if rc, stdout, stderr := run(t, p.Root, nil, "config", "validate"); rc != c.rc || stdout != c.out {
			t.Errorf("validate: exit %d, %q (%s); want %d, %q", rc, stdout, stderr, c.rc, c.out)
		}
	}
}

// The OK line says when serve reads a changed config (its next pass, no restart), and names every key serve reads at
// its start: a change to one needs obor serve restarted.
func TestConfigValidateReloadLine(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.PlainLane("L-01", "")
	p.Config(testkit.Set("agents.roles.integrator", ""), testkit.Set("merge.compile", nil))
	rc, stdout, stderr := run(t, p.Root, nil, "config", "validate")
	if rc != 0 || stdout != config.ReloadLine()+"\n" {
		t.Fatalf("validate: exit %d, %q (%s); want 0, %q", rc, stdout, stderr, config.ReloadLine()+"\n")
	}
	if !strings.Contains(stdout, config.ReloadRule) || !strings.Contains(stdout, "restart obor serve") {
		t.Errorf("the OK line does not say when the config counts: %q", stdout)
	}
	for _, k := range config.StartKeys {
		if !strings.Contains(stdout, k) {
			t.Errorf("the OK line does not name %s, a key serve reads at its start: %q", k, stdout)
		}
	}
}

// obor config validate reads the config of the checkout it runs in (the merge guard runs it in the candidate's
// worktree), not the main checkout's: a worktree's unknown key fails there while main's valid config passes, and a
// valid worktree passes beside main's unknown key.
func TestConfigValidateChecksItsCheckout(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	lane := p.PlainLane("L-01", "")
	p.Config(testkit.Set("agents.roles.integrator", ""))
	valid := p.Read(".obor/config.json")
	var doc map[string]any
	if err := json.Unmarshal([]byte(valid), &doc); err != nil {
		t.Fatalf("precondition: the fixture config is a JSON object: %v", err)
	}
	doc["bogus_key"] = 1
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	bogus := string(b)

	// The worktree's config has the unknown key, main's is valid: validate fails in the worktree, passes in main.
	p.Write(filepath.Join(lane, ".obor", "config.json"), bogus)
	rc, stdout, stderr := run(t, lane, nil, "config", "validate")
	if rc != 1 || !strings.Contains(stdout, "FAIL .bogus_key: unknown to this obor") {
		t.Errorf("worktree with the unknown key: exit %d, %q (%s); want 1 and the FAIL line naming bogus_key", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, p.Root, nil, "config", "validate"); rc != 0 || stdout != config.ReloadLine()+"\n" {
		t.Errorf("main with the valid config: exit %d, %q (%s); want 0 and the OK line", rc, stdout, stderr)
	}

	// Main's config has the unknown key, the worktree's is valid: validate passes in the worktree.
	p.Write(filepath.Join(lane, ".obor", "config.json"), valid)
	p.Write(".obor/config.json", bogus)
	if rc, stdout, stderr := run(t, p.Root, nil, "config", "validate"); rc != 1 || !strings.Contains(stdout, "FAIL .bogus_key:") {
		t.Fatalf("precondition: main's config with the unknown key fails: exit %d, %q (%s)", rc, stdout, stderr)
	}
	if rc, stdout, stderr := run(t, lane, nil, "config", "validate"); rc != 0 || stdout != config.ReloadLine()+"\n" {
		t.Errorf("worktree with the valid config: exit %d, %q (%s); want 0 and the OK line despite main's unknown key", rc, stdout, stderr)
	}
}

func TestWhoami(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	lane := p.PlainLane("L-01", "task/T-02")
	p.Config()

	// whoami unarmed
	text, j := whoamiIn(t, lane)
	if text != "role: worker\nagent: pj-l-01\nlane: L-01\nsource: cwd\nlane row: none\n"+
		"terminal: herdr (its manual: herdr --skill)\n" {
		t.Errorf("unarmed lane: %q", text)
	}
	if want := map[string]any{"role": "worker", "agent": "pj-l-01", "lane": "L-01", "source": "cwd"}; !reflect.DeepEqual(j, want) {
		t.Errorf("unarmed --json: %v", j)
	}
	// The lead: no lane line, its agent derived (a stale OBOR_AGENT is never read), and how its lines reach it last (a
	// Claude lead with no inbox recorded: its hooks take its lines).
	text, j = whoamiIn(t, p.Root, "OBOR_ROLE=lead", "OBOR_AGENT=lead-mp")
	if text != "role: lead\nagent: pj-lead\nsource: env\nlane row: none\nterminal: herdr (its manual: herdr --skill)\n"+
		"lines: hooks\n" {
		t.Errorf("OBOR_ROLE=lead: %q", text)
	}
	if want := map[string]any{"role": "lead", "agent": "pj-lead", "lane": "", "source": "env", "lines": "hooks"}; !reflect.DeepEqual(j, want) {
		t.Errorf("lead --json: %v", j)
	}
	if text, j := whoamiIn(t, p.Root); !strings.Contains(text, "role: none\n") || strings.Contains(text, "agent:") || j["agent"] != nil {
		t.Errorf("main checkout: %q, no agent line", text)
	}
	if rc, _, _ := run(t, p.Root, nil, "whoami", "--bogus"); rc != 2 {
		t.Errorf("whoami --bogus: exit %d, want 2", rc)
	}

	// whoami armed: no allowed globs, only the protected files the stored spec
	// unlocks; a spec file in the tree counts for nothing.
	p.Write("docs/tasks/T-02.md", "# T-02\n\n## Protected files this task may edit\n`git/only.md`\n")
	p.Spec("T-02", "# T-02\n\n## Files you may touch\n`lib/obor.sh`\n\n## Protected files this task may edit\n"+
		"`docs/design.md`, `docs/*.md` (a glob unlocks nothing)\n\n## Tests\n`not/this.sh`\n")
	p.State("L-01", `{"lane":"L-01","task":"T-02","branch":"task/T-02","agent":"pj-l1","base":"main",
		"dispatched_at":1,"allowed":["stale/copy.sh"],"blocks":0}`)
	text, _ = whoamiIn(t, lane, "OBOR_ROLE=worker", "OBOR_LANE=L-01")
	if want := "role: worker\nagent: pj-l-01\nlane: L-01\nsource: env+cwd\ntask: T-02\nbranch: task/T-02\nbase: main\nspec: rev 1\n" +
		"protected file unlocked: docs/design.md\nterminal: herdr (its manual: herdr --skill)\n"; text != want {
		t.Errorf("armed: %q, want %q", text, want)
	}
	_, j = whoamiIn(t, lane)
	if want := map[string]any{"role": "worker", "agent": "pj-l-01", "lane": "L-01", "source": "cwd", "task": "T-02",
		"branch": "task/T-02", "base": "main", "protected": []any{"docs/design.md"}, "rev": 1.0}; !reflect.DeepEqual(j, want) {
		t.Errorf("armed --json: %v", j)
	}
	p.Spec("T-02", "# T-02\n\nno protected files\n")
	if _, j := whoamiIn(t, lane); j["protected"] != nil || j["rev"] != 2.0 {
		t.Errorf("new rev not shown: %v rev %v", j["protected"], j["rev"])
	}
	p.State("L-01", `{"lane":"L-01","task":"T-09","branch":"task/T-09","base":"main","blocks":0}`)
	if text, j := whoamiIn(t, lane); !strings.Contains(text, "spec: none in obor serve's store\n") || j["rev"] != nil {
		t.Errorf("no spec: %q %v", text, j)
	}
	p.Write(".obor/state/obor.db", "not a database\n")
	if rc, _, stderr := run(t, lane, nil, "whoami"); rc != 1 || !strings.Contains(stderr, "obor.db") {
		t.Errorf("unreadable lanes table: exit %d, %q", rc, stderr)
	}
}

// whoami in a custom role's env says its role and derived name (a default row's too); once its row is removed the
// role derives no name (no agent line).
func TestWhoamiCustomRole(t *testing.T) {
	t.Parallel()
	p := testkit.NewPlain(t)
	p.Write("docs/agents/ux_buddy.md", "# Role: ux_buddy\n")
	p.Config(testkit.Set("agents.roles.integrator", "opus"), testkit.Set("agents.roles.ux_buddy", `{"model": "opus", "write": ["docs/ux/"]}`),
		testkit.Set("agents.roles.researcher", "sonnet"))
	text, j := whoamiIn(t, p.Root, "OBOR_ROLE=ux_buddy")
	if text != "role: ux_buddy\nagent: pj-ux-buddy\nsource: env\nlane row: none\n"+
		"terminal: herdr (its manual: herdr --skill)\n" || j["agent"] != "pj-ux-buddy" || j["role"] != "ux_buddy" {
		t.Errorf("custom role: %q %v", text, j)
	}
	if text, _ := whoamiIn(t, p.Root, "OBOR_ROLE=researcher"); !strings.Contains(text, "role: researcher\nagent: pj-researcher\n") {
		t.Errorf("default row: %q", text)
	}
	if rc, out, _ := run(t, p.Root, nil, "config", "validate"); rc != 0 || !strings.Contains(out, "OK") {
		t.Errorf("config validate: exit %d, %q", rc, out)
	}
	// No push for a custom role, even with an allow_push naming it (validate fails that; the pre-push hook asks this).
	p.Config(testkit.Set("agents.roles.integrator", "opus"), testkit.Set("agents.roles.ux_buddy", `{"model": "opus", "write": ["docs/ux/"]}`),
		testkit.Set("agents.roles.researcher", "sonnet"), testkit.Set("rules.may_push", `["lead", "ux_buddy"]`))
	if rc, _, _ := run(t, p.Root, []string{"OBOR_ROLE=lead"}, "whoami", "--can-push"); rc != 0 {
		t.Errorf("precondition: the listed lead may push: exit %d", rc)
	}
	if rc, _, _ := run(t, p.Root, []string{"OBOR_ROLE=ux_buddy"}, "whoami", "--can-push"); rc != 1 {
		t.Errorf("a custom role listed in allow_push: whoami --can-push exit %d, want 1", rc)
	}
	p.Config(testkit.Set("agents.roles.integrator", "opus"), testkit.Set("agents.roles.researcher", "sonnet"))
	if text, _ := whoamiIn(t, p.Root, "OBOR_ROLE=ux_buddy"); strings.Contains(text, "agent:") {
		t.Errorf("row removed: %q, want no agent line", text)
	}
	if rc, out, _ := run(t, p.Root, nil, "config", "validate"); rc != 0 ||
		!strings.Contains(out, "WARN .agents.roles.ux_buddy: docs/agents/ux_buddy.md is a role doc but agents.roles.ux_buddy is not set") {
		t.Errorf("row removed: config validate exit %d, %q; want OK with the doc's WARN", rc, out)
	}
}
