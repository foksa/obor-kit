package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"obor/internal/app/port"
	"obor/internal/app/wire"
)

// TestWebRefusalFollowsTheControls: serve's web refusals decide through wire.WebControls, the same rule the web's rows
// read. For each role class and web.control off/on: a prompt is refused with the class's code exactly when the rule
// allows no prompt (the disabled code while off; worker and integrator when on), and an interrupt exactly when it
// allows none (integrator when on); a resume is allowed exactly for a worker's task. A class the rule allows may still
// be refused by the agent's state (stopped, blocked, a drive with no open drive), never by the class rule.
func TestWebRefusalFollowsTheControls(t *testing.T) {
	for _, control := range []string{"off", "on"} {
		t.Run(control, func(t *testing.T) {
			h, fa := webControlHarness(t, control)
			cfg := loadCfg(t, h.root)
			for _, a := range []struct{ name, class string }{
				{"pj-lead", wire.RoleLead},
				{"pj-advisor", wire.RoleRole},
				{"pj-int", wire.RoleIntegrator},
				{"pj-l-01-drive", wire.RoleDrive},
				{"pj-l-01", wire.RoleWorker},
			} {
				web := wire.WebControls(a.class, cfg)
				_, err := h.a.ownerPromptCall(context.Background(), wire.OwnerPromptReq{
					Envelope: wire.Envelope{Root: h.root, CallID: "prompt-" + a.name}, To: a.name, Text: "hi",
					Source: wire.PromptWeb})
				if !web.Prompt {
					if got, want := webRefusalCode(err), classPromptCode(control, a.class); got != want {
						t.Errorf("%s prompt (class %s, web.control %s): code %q (%v), want %q", a.name, a.class, control,
							got, err, want)
					}
				} else if code := webRefusalCode(err); code == wire.Disabled || code == wire.PromptWorker ||
					code == wire.PromptIntegrator {
					t.Errorf("%s prompt (class %s, web.control %s): the rule allows it, but serve refused %q: %v", a.name,
						a.class, control, code, err)
				}
				_, err = h.a.interruptCall(context.Background(), wire.InterruptReq{
					Envelope: wire.Envelope{Root: h.root, CallID: "interrupt-" + a.name, Agent: a.name},
					Source:   wire.PromptWeb})
				if !web.Interrupt {
					if got, want := webRefusalCode(err), classInterruptCode(control, a.class); got != want {
						t.Errorf("%s interrupt (class %s, web.control %s): code %q (%v), want %q", a.name, a.class, control,
							got, err, want)
					}
				} else if err != nil {
					t.Errorf("%s interrupt (class %s, web.control %s): %v, want it sent", a.name, a.class, control, err)
				}
			}
			if n := len(fa.Prompts()); n != 0 && control == "off" {
				t.Errorf("%d prompts sent while web.control is off, want none", n)
			}
			// The resume route's web gate is the rule's resume for the lane worker whose task it resumes.
			err := h.a.resumeSource(wire.ResumeReq{Envelope: wire.Envelope{Root: h.root, CallID: "resume"},
				Task: "T-1", Source: wire.PromptWeb})
			if want := wire.WebControls(wire.RoleWorker, cfg).Resume; (err == nil) != want {
				t.Errorf("web resume: %v; the rule allows it: %v", err, want)
			}
		})
	}
}

// webControlHarness is the interrupt harness with web.control control, a lead, an advisor, an integrator and a drive
// agent identified beside the worker, and a fake that types prompts and sends interrupts.
func webControlHarness(t *testing.T, control string) (*harness, *FakeAgents) {
	t.Helper()
	h := newHarness(t)
	web := ""
	if control == "on" {
		web = `,"web":{"control":"on"}`
	}
	h.write(filepath.Join(h.root, ".obor", "config.json"),
		`{"version":2,"project":{"name":"pj","agent_prefix":"pj"},"lanes":{"count":1},`+
			`"agents":{"roles":{"integrator":"","lead":"","advisor":""}}`+web+`}`)
	h.snap.Panes = append(h.snap.Panes,
		port.Pane{ID: "w1:p5", Group: "pj", Cwd: h.root, Agent: "codex", Label: "pj-lead", Status: "idle"},
		port.Pane{ID: "w1:p6", Group: "pj", Cwd: h.root, Agent: "opencode", Label: "pj-advisor", Status: "idle"},
		port.Pane{ID: "w1:p7", Group: "pj", Cwd: h.lane("L-01"), Agent: "pi", Label: "pj-l-01-drive", Status: "idle"},
		port.Pane{ID: "w1:p8", Group: "pj", Cwd: h.root, Agent: "claude", Label: "pj-int", Status: "idle"})
	fa := &FakeAgents{}
	h.a.opt.Loop = func(root string) (*Loop, error) { return withCfg(root, &Loop{Agents: fa, Prompter: fa}), nil }
	h.connect()
	return h, fa
}

// classPromptCode is the code a web prompt's class rule refuses class with, "" when the rule allows it.
func classPromptCode(control, class string) string {
	if control == "off" {
		return wire.Disabled
	}
	switch class {
	case wire.RoleWorker:
		return wire.PromptWorker
	case wire.RoleIntegrator:
		return wire.PromptIntegrator
	}
	return ""
}

// classInterruptCode is the code a web interrupt's class rule refuses class with, "" when the rule allows it.
func classInterruptCode(control, class string) string {
	if control == "off" {
		return wire.Disabled
	}
	if class == wire.RoleIntegrator {
		return "integrator"
	}
	return ""
}

// webRefusalCode is err's refusal code: a prompt's wire.Refusal or an interrupt's coded refusal; "" when it carries
// none.
func webRefusalCode(err error) string {
	var r *wire.Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return refusalCode(err)
}
