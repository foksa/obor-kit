package app

import (
	"errors"
	"testing"

	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/config"
)

// ruleCode is err's refusal code, "-" for an error with none, "" for no error.
func ruleCode(err error) string {
	var r *wire.Refusal
	switch {
	case err == nil:
		return ""
	case errors.As(err, &r):
		return r.Code
	}
	return "-"
}

// webCfg is a config with web.control control ("": unset, off).
func webCfg(t *testing.T, control string) *config.Config {
	t.Helper()
	web := ""
	if control != "" {
		web = `,"web":{"control":"` + control + `"}`
	}
	cfg, err := config.LoadWith(t.TempDir(), []byte(`{"version":2,"project":{"agent_prefix":"pj"}`+web+`}`))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// TestAdmit: the one admission rule, class × verb × source. From the CLI and from the web with web.control on, the role
// table decides (the integrator takes only an answer, a lane's agent no start, a lane worker no prompt); an agent serve
// cannot classify is no_agent from the web and for a start, and goes on to the pane's proof from the CLI. From the web
// with web.control off, or with no config, every write is disabled; a source other than cli or web is an error with
// no code. Each refusal's text is pinned once.
func TestAdmit(t *testing.T) {
	t.Parallel()
	on, off := webCfg(t, "on"), webCfg(t, "")
	verbs := [4]string{verbPrompt, verbInterrupt, verbAnswer, verbStart}
	for _, c := range []struct {
		class string
		cli   [4]string // prompt, interrupt, answer, start: the refusal's code ("" admitted)
		web   [4]string // the same, from the web with web.control on
	}{
		{wire.RoleLead, [4]string{}, [4]string{}},
		{wire.RoleRole, [4]string{}, [4]string{}},
		{wire.RoleDrive, [4]string{"", "", "", wire.StartLane}, [4]string{"", "", "", wire.StartLane}},
		{wire.RoleWorker, [4]string{wire.PromptWorker, "", "", wire.StartLane},
			[4]string{wire.PromptWorker, "", "", wire.StartLane}},
		{wire.RoleIntegrator, [4]string{wire.PromptIntegrator, wire.PromptIntegrator, "", wire.PromptIntegrator},
			[4]string{wire.PromptIntegrator, wire.PromptIntegrator, "", wire.PromptIntegrator}},
		{"", [4]string{"", "", "", wire.PromptNoAgent},
			[4]string{wire.PromptNoAgent, wire.PromptNoAgent, wire.PromptNoAgent, wire.PromptNoAgent}},
	} {
		for i, verb := range verbs {
			call := ownerCall{verb: verb, agent: "pj-x", class: c.class, project: "pj"}
			call.source = wire.PromptCLI
			if got := ruleCode(admit(call, off)); got != c.cli[i] {
				t.Errorf("%s of class %q from the cli: %q, want %q", verb, c.class, got, c.cli[i])
			}
			call.source = wire.PromptWeb
			if got := ruleCode(admit(call, on)); got != c.web[i] {
				t.Errorf("%s of class %q from the web, control on: %q, want %q", verb, c.class, got, c.web[i])
			}
			if got := ruleCode(admit(call, off)); got != wire.Disabled {
				t.Errorf("%s of class %q from the web, control off: %q, want %q", verb, c.class, got, wire.Disabled)
			}
			if got := ruleCode(admit(call, nil)); got != wire.Disabled {
				t.Errorf("%s of class %q from the web, no config: %q, want %q", verb, c.class, got, wire.Disabled)
			}
			call.source = "shell"
			if got := ruleCode(admit(call, on)); got != "-" {
				t.Errorf("%s of class %q from source shell: %q, want an error with no code", verb, c.class, got)
			}
		}
	}
	for _, c := range []struct {
		call ownerCall
		cfg  *config.Config
		want string
	}{
		{ownerCall{verb: verbStart, source: wire.PromptWeb, agent: "pj-rev", class: wire.RoleRole}, off,
			`start: obor web may not start pj-rev while web.control is off (set web.control: "on" in .obor/config.json)`},
		{ownerCall{verb: verbAnswer, source: wire.PromptWeb, agent: "pj-x", project: "pj"}, on,
			"answer: pj-x is no agent of pj"},
		{ownerCall{verb: verbInterrupt, source: wire.PromptCLI, agent: "pj-int", class: wire.RoleIntegrator}, on,
			`interrupt: pj-int is the integrator, serve's job agent: obor resume <T-xx> "<text>" sends your word to the task it works on`},
		{ownerCall{verb: verbStart, source: wire.PromptCLI, agent: "pj-l-01", class: wire.RoleWorker}, on,
			"start: pj-l-01 is a lane's agent: a task's dispatch starts its worker, obor drive its drive agent"},
		{ownerCall{verb: verbPrompt, source: wire.PromptCLI, agent: "pj-l-01", class: wire.RoleWorker}, on,
			`prompt: pj-l-01 is a lane worker, serve's job agent: obor resume <T-xx> "<text>" sends your word to its task`},
		{ownerCall{verb: verbPrompt, source: "shell", agent: "pj-rev", class: wire.RoleRole}, on,
			`prompt: source "shell" is neither cli nor web`},
	} {
		if err := admit(c.call, c.cfg); err == nil || err.Error() != c.want {
			t.Errorf("admit(%+v) = %v, want %q", c.call, err, c.want)
		}
	}
}

// TestWhereRefusal: the one refusal of an agent as serve resolves its pane, verb × where: serve cut off from its
// terminal is serve_down and two panes claiming the agent not_identified on every verb; a start wants no pane running
// the agent (running when one does), every other verb one: no pane proving an agent serve cannot classify is no_agent,
// any other agent no pane runs stopped. Each refusal's text is pinned once.
func TestWhereRefusal(t *testing.T) {
	t.Parallel()
	running := Where{State: Identified, Pane: port.Pane{ID: "w1:p6"}}
	for _, c := range []struct {
		name  string
		class string
		w     Where
		codes [4]string // prompt, interrupt, answer, start ("" goes on)
	}{
		{"not connected", wire.RoleRole, Where{State: Unavailable, Why: notConnected},
			[4]string{wire.PromptServeDown, wire.PromptServeDown, wire.PromptServeDown, wire.PromptServeDown}},
		{"two panes", wire.RoleRole, Where{State: Ambiguous, Panes: []string{"w1:p1", "w1:p3"}},
			[4]string{wire.PromptNotIdentified, wire.PromptNotIdentified, wire.PromptNotIdentified, wire.PromptNotIdentified}},
		{"one pane", wire.RoleRole, running, [4]string{"", "", "", wire.StartRunning}},
		{"one pane, no class", "", running, [4]string{"", "", "", wire.StartRunning}},
		{"no proof", wire.RoleRole, Where{State: Unavailable, Why: noProof},
			[4]string{wire.PromptStopped, wire.PromptStopped, wire.PromptStopped, ""}},
		{"no proof, no class", "", Where{State: Unavailable, Why: noProof},
			[4]string{wire.PromptNoAgent, wire.PromptNoAgent, wire.PromptNoAgent, ""}},
		{"at its shell", wire.RoleRole, Where{State: Unavailable, Why: "at its shell"},
			[4]string{wire.PromptStopped, wire.PromptStopped, wire.PromptStopped, ""}},
	} {
		for i, verb := range [4]string{verbPrompt, verbInterrupt, verbAnswer, verbStart} {
			call := ownerCall{verb: verb, source: wire.PromptCLI, agent: "pj-rev", class: c.class, project: "pj"}
			if got := ruleCode(whereRefusal(call, c.w)); got != c.codes[i] {
				t.Errorf("%s, %s: %q, want %q", c.name, verb, got, c.codes[i])
			}
		}
	}
	for _, c := range []struct {
		verb, class string
		w           Where
		want        string
	}{
		{verbAnswer, wire.RoleRole, Where{State: Unavailable, Why: notConnected},
			"answer: serve is not connected to its terminal: nothing reaches pj-rev"},
		{verbInterrupt, wire.RoleRole, Where{State: Ambiguous, Panes: []string{"w1:p1", "w1:p3"}},
			"interrupt: not identified: panes w1:p1 and w1:p3 run pj-rev (close or relabel one)"},
		{verbStart, wire.RoleRole, running, "start: pj-rev already runs (pane w1:p6)"},
		{verbAnswer, "", Where{State: Unavailable, Why: noProof}, "answer: pj-rev is no agent of pj (no pane proves it)"},
		{verbPrompt, wire.RoleRole, Where{State: Unavailable, Why: noProof}, "prompt: pj-rev is not running (no proof)"},
	} {
		call := ownerCall{verb: c.verb, source: wire.PromptCLI, agent: "pj-rev", class: c.class, project: "pj"}
		if err := whereRefusal(call, c.w); err == nil || err.Error() != c.want {
			t.Errorf("whereRefusal(%+v, %+v) = %v, want %q", call, c.w, err, c.want)
		}
	}
}
