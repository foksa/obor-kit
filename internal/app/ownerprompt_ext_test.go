package app_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"obor/internal/app"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/store"
	"obor/internal/testkit"
)

// promptRig is the rig with the lead pj-lead (w1:p5) and the reviewer pj-rev (w1:p6, a role agent of the config)
// idle in their panes, its Prompter serve's (the port's Control); pre (nil: none) edits them before serve starts.
func promptRig(t *testing.T, pre func(r *loopRig)) *loopRig {
	t.Helper()
	r := newLoopRig(t, noCheck(), withConfig(testkit.Set("agents.roles.reviewer", "")))
	r.guarded = true
	r.addPane(agentPane("w1:p5", "pj-lead", r.p.Root))
	r.addPane(agentPane("w1:p6", "pj-rev", r.p.Root))
	if pre != nil {
		pre(r)
	}
	r.start()
	return r
}

// ownerPrompt is obor prompt's request by the owner (no agent, no role) from the CLI: text to agent.
func (r *loopRig) ownerPrompt(callID, agent, text string) (string, error) {
	return r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: callID}, To: agent, Text: text,
		Source: wire.PromptCLI})
}

// webPrompt is obor web's owner_prompt request (source web): text to agent.
func (r *loopRig) webPrompt(callID, agent, text string) (string, error) {
	return r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: callID}, To: agent, Text: text,
		Source: wire.PromptWeb})
}

// promptRigWithControl is promptRig with web.control set to control ("" leaves it unset: off).
func promptRigWithControl(t *testing.T, control string) *loopRig {
	t.Helper()
	edits := []func(map[string]any){testkit.Set("agents.roles.reviewer", "")}
	if control != "" {
		edits = append(edits, testkit.Set("web.control", control))
	}
	r := newLoopRig(t, noCheck(), withConfig(edits...))
	r.guarded = true
	r.addPane(agentPane("w1:p5", "pj-lead", r.p.Root))
	r.addPane(agentPane("w1:p6", "pj-rev", r.p.Root))
	r.start()
	return r
}

// typedInto is every prompt the terminal got for pane: its text and whether it cleared the input first.
func (r *loopRig) typedInto(pane string) []testkit.Call {
	var out []testkit.Call
	for _, c := range r.prompted() {
		if c.Pane == pane {
			out = append(out, c)
		}
	}
	return out
}

// refusalCode is err's refusal code (wire.Refusal), "" when it carries none.
func refusalCode(err error) string {
	var r *wire.Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

// ownerPromptRecords is the log's owner.prompt facts, oldest first.
func (r *loopRig) ownerPromptRecords() []event.Record {
	var out []event.Record
	for _, rec := range r.records() {
		if rec.Task == event.PromptTask && rec.Step == event.StepOwnerPrompt && rec.Kind == event.KindFact {
			out = append(out, rec)
		}
	}
	return out
}

// ownerPrompts is the log's owner.prompt facts' data.
func (r *loopRig) ownerPrompts() []event.OwnerPrompt {
	var out []event.OwnerPrompt
	for _, rec := range r.ownerPromptRecords() {
		var d event.OwnerPrompt
		_ = json.Unmarshal(rec.Data, &d)
		out = append(out, d)
	}
	return out
}

// An owner prompt reaches the lead, a role agent and a drive agent: typed once into the agent's pane as the owner
// wrote it (no tag), its input line kept (clear false), recorded as fact owner.prompt (to, pane, len, source, call);
// a repeated call id gets the stored reply and types nothing.
func TestOwnerPromptTypedToEachTarget(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, agent, pane string
		rig               func(t *testing.T) *loopRig
	}{
		{"lead", "pj-lead", "w1:p5", func(t *testing.T) *loopRig { return promptRig(t, nil) }},
		{"role agent", "pj-rev", "w1:p6", func(t *testing.T) *loopRig { return promptRig(t, nil) }},
		{"drive agent", "pj-l-01-drive", "w1:p5", driving},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := c.rig(t)
				const text = "look at the failing test\nthen tell me"
				if n := len(r.typedInto(c.pane)); n != 0 {
					t.Fatalf("precondition: %d prompts typed into %s before the owner's", n, c.pane)
				}
				want := "PROMPTED " + c.agent + " (typed into pane " + c.pane + ")"
				reply, err := r.ownerPrompt("o1", c.agent, text)
				if err != nil || reply != want {
					t.Fatalf("owner prompt: %q, %v; want %q", reply, err, want)
				}
				typed := r.typedInto(c.pane)
				if len(typed) != 1 || typed[0].Text != text || typed[0].Submit {
					t.Errorf("typed into %s: %+v; want the text once, untagged, its input not cleared", c.pane, typed)
				}
				facts := r.ownerPrompts()
				wantFact := event.OwnerPrompt{From: "owner", To: c.agent, Pane: c.pane, Len: len(text), Source: wire.PromptCLI, Call: "o1",
					Reply: want}
				if len(facts) != 1 || facts[0] != wantFact {
					t.Errorf("owner.prompt facts %+v; want one %+v", facts, wantFact)
				}
				if again, err := r.ownerPrompt("o1", c.agent, text); err != nil || again != want {
					t.Errorf("the repeated call: %q, %v; want the stored reply %q", again, err, want)
				}
				if n := len(r.typedInto(c.pane)); n != 1 {
					t.Errorf("the repeated call typed again: %d prompts into %s", n, c.pane)
				}
			})
		})
	}
}

// keysInto is every key press the terminal got for pane, in order.
func (r *loopRig) keysInto(pane string) []testkit.Call {
	var out []testkit.Call
	for _, c := range r.tt.Calls(testkit.OpKeys) {
		if c.Pane == pane {
			out = append(out, c)
		}
	}
	return out
}

// An owner prompt with clear, on every built-in kind, reads the pane (the guard's rule), then sends the kind's clear
// keys (its Stop.ClearInput), then types the text without a clear of its own; without clear it types the text alone,
// a draft kept.
func TestOwnerPromptClearSendsTheKindsKeysFirst(t *testing.T) {
	t.Parallel()
	const pane = "w1:p6"
	for _, c := range []struct {
		kind string
		keys []string
	}{
		{"claude", []string{port.KeyCtrlU}},
		{"codex", []string{port.KeyCtrlU}},
		{"opencode", []string{port.KeyEsc, port.KeyCtrlU}},
		{"agy", []string{port.KeyCtrlU}},
		{"pi", []string{port.KeyCtrlU}},
	} {
		t.Run(c.kind, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := promptRig(t, func(r *loopRig) {
					r.setPane(pane, func(p *port.Pane) { p.Agent = c.kind })
				})
				const text = "replace what is there"
				const want = "PROMPTED pj-rev (typed into pane w1:p6)"
				reply, err := r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: "o1"}, To: "pj-rev",
					Text: text, Source: wire.PromptCLI, Clear: true})
				if err != nil || reply != want {
					t.Fatalf("owner prompt with clear: %q, %v; want %q", reply, err, want)
				}
				keys := r.keysInto(pane)
				if len(keys) != 1 || strings.Join(keys[0].Keys, ",") != strings.Join(c.keys, ",") {
					t.Errorf("clear keys %+v, want one %v into %s (the kind's)", keys, c.keys, pane)
				}
				typed := r.typedInto(pane)
				if len(typed) != 1 || typed[0].Text != text || typed[0].Submit {
					t.Errorf("typed into %s: %+v; want the text once, after the keys, no clear flag", pane, typed)
				}
				readAt, keyAt, promptAt := -1, -1, -1
				for i, call := range r.tt.Calls("") {
					switch {
					case call.Op == testkit.OpPane && call.Pane == pane && keyAt < 0:
						readAt = i
					case call.Op == testkit.OpKeys && call.Pane == pane:
						keyAt = i
					case call.Op == testkit.OpPrompt && call.Pane == pane:
						promptAt = i
					}
				}
				if readAt < 0 || keyAt < 0 || promptAt < 0 || readAt > keyAt || keyAt > promptAt {
					t.Errorf("calls %v: want the pane read, then the clear keys, then the text", r.tt.Calls(""))
				}
			})
		})
	}
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		const text = "a draft stays before this"
		if reply, err := r.ownerPrompt("o1", "pj-rev", text); err != nil ||
			reply != "PROMPTED pj-rev (typed into pane w1:p6)" {
			t.Fatalf("owner prompt without clear: %q, %v", reply, err)
		}
		if keys := r.keysInto(pane); len(keys) != 0 {
			t.Errorf("an owner prompt without clear sent keys %+v", keys)
		}
		if typed := r.typedInto(pane); len(typed) != 1 || typed[0].Text != text || typed[0].Submit {
			t.Errorf("typed into %s: %+v; want the text once, its input not cleared", pane, typed)
		}
	})
}

// An owner prompt with clear to an agent whose observed row says working while its pane reads blocked (the stream
// missed the dialog) is refused by the guard's read as blocked, its note named, before any key: no clear key, no text,
// no fact. From the CLI (obor prompt --clear) and the web (POST /api/v1/agent/prompt with clear, web.control on): each
// is this owner_prompt request with its source.
func TestOwnerPromptClearRefusedWhenThePaneReadsBlocked(t *testing.T) {
	t.Parallel()
	const pane = "w1:p6"
	for _, c := range []struct {
		name   string
		source string
		rig    func(t *testing.T) *loopRig
	}{
		{"cli", wire.PromptCLI, func(t *testing.T) *loopRig { return promptRig(t, nil) }},
		{"web", wire.PromptWeb, func(t *testing.T) *loopRig { return promptRigWithControl(t, "on") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := c.rig(t)
				r.setPane(pane, func(p *port.Pane) { p.Agent, p.Status = "opencode", "working" })
				r.tt.Set(pane, func(*port.Pane) {}) // the stream carries the working row
				r.waitFor("the observed row working", func() bool {
					return app.ObservedStatus(r.app, r.p.Root, "pj-rev") == "working"
				})
				r.setPane(pane, func(p *port.Pane) { p.Status, p.Note = "blocked", "question: pick one" }) // no event
				if s := app.ObservedStatus(r.app, r.p.Root, "pj-rev"); s != "working" {
					t.Fatalf("precondition: the observed row says %q, want working", s)
				}
				_, err := r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: "o1"}, To: "pj-rev",
					Text: "replace it", Source: c.source, Clear: true})
				const why = "prompt: w1:p6 is blocked (question: pick one): typing would answer its dialog (obor read pj-rev shows it)"
				if err == nil || refusalCode(err) != wire.PromptBlocked || err.Error() != why {
					t.Fatalf("owner prompt with clear: %v (code %q); want refused %q with %q", err, refusalCode(err),
						wire.PromptBlocked, why)
				}
				if keys := r.keysInto(pane); len(keys) != 0 {
					t.Errorf("a refused clear sent keys %+v", keys)
				}
				if typed := r.typedInto(pane); len(typed) != 0 {
					t.Errorf("a refused clear typed %+v", typed)
				}
				if f := r.ownerPrompts(); len(f) != 0 {
					t.Errorf("a refused clear recorded %+v", f)
				}
			})
		})
	}
}

// An owner prompt with clear whose keys went out and whose text the terminal then refused before a byte says so: the
// input line was cleared, nothing typed; no fact records it as typed.
func TestOwnerPromptClearThenFailedTextIsPartial(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		const pane = "w1:p6"
		r := promptRig(t, nil)
		r.promptBlocked("permission")
		_, err := r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: "o1"}, To: "pj-rev",
			Text: "replace it", Source: wire.PromptCLI, Clear: true})
		const why = "prompt: pj-rev's input line was cleared (ctrl+u), then nothing was typed into its pane: term: agent blocked: permission"
		if err == nil || err.Error() != why {
			t.Fatalf("owner prompt with clear: %v; want %q", err, why)
		}
		if keys := r.keysInto(pane); len(keys) != 1 || strings.Join(keys[0].Keys, ",") != port.KeyCtrlU {
			t.Errorf("clear keys %+v, want the kind's once (the partial action)", keys)
		}
		if f := r.ownerPrompts(); len(f) != 0 {
			t.Errorf("a prompt that typed nothing recorded %+v", f)
		}
	})
}

// Each refusal carries its code and types nothing: a lane worker and the integrator (obor resume named), a name that
// is no agent, a role agent no pane runs, one at a dialog (its note named), and a text longer than herdr types in one
// prompt (the rig's terminal is the default, herdr). A caller that is an agent is refused too.
func TestOwnerPromptRefusals(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 16385)
	for _, c := range []struct {
		name, agent, text string
		pre               func(r *loopRig)
		code, why         string
	}{
		{"lane worker", "pj-l-01", "hi", nil, wire.PromptWorker,
			`prompt: pj-l-01 is lane L-01's worker on T-1: an owner prompt goes to the lead, a role agent or a drive agent; obor resume T-1 "<text>" sends your word to it`},
		{"integrator", "pj-int", "hi", nil, wire.PromptIntegrator,
			`prompt: pj-int is the integrator, serve's job agent: an owner prompt goes to the lead, a role agent or a drive agent; obor resume <T-xx> "<text>" sends your word to the task it works on`},
		{"no such agent", "pj-nobody", "hi", nil, wire.PromptNoAgent,
			"prompt: pj-nobody is no agent of proj (the lead, a role agent or a drive agent)"},
		{"not running", "pj-rev", "hi", func(r *loopRig) { r.removePane("w1:p6") }, wire.PromptStopped,
			"prompt: pj-rev is not running (no proof): obor restart pj-rev starts it"},
		{"blocked", "pj-rev", "hi", func(r *loopRig) {
			r.setPane("w1:p6", func(p *port.Pane) { p.Status, p.Note = "blocked", "permission: approve Bash: ls" })
		}, wire.PromptBlocked,
			"prompt: pj-rev is blocked (permission: approve Bash: ls): typing would answer its dialog (obor read pj-rev shows it)"},
		{"too long", "pj-rev", long, nil, wire.PromptTooLong,
			"prompt: 16385 bytes; herdr types at most 16384 in one prompt: shorten it, or put the rest in a file and name it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bubble(t, func(t *testing.T) {
				r := promptRig(t, c.pre)
				_, err := r.ownerPrompt("o1", c.agent, c.text)
				if err == nil || refusalCode(err) != c.code || err.Error() != c.why {
					t.Fatalf("owner prompt to %s: %v (code %q); want refused %q with %q", c.agent, err,
						refusalCode(err), c.code, c.why)
				}
				if p := r.prompted(); len(p) != 0 {
					t.Errorf("a refused owner prompt typed %+v", p)
				}
				if f := r.ownerPrompts(); len(f) != 0 {
					t.Errorf("a refused owner prompt recorded %+v", f)
				}
			})
		})
	}
	t.Run("an agent's call", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRig(t, nil)
			_, err := r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: "o1", Agent: "pj-lead",
				Role: "lead"}, To: "pj-rev", Text: "hi", Source: wire.PromptCLI})
			const why = "prompt: an owner prompt is the owner's own (obor prompt, obor web), not pj-lead's (role lead)"
			if err == nil || err.Error() != why || refusalCode(err) != "" {
				t.Fatalf("the lead's owner prompt: %v; want refused %q (no code)", err, why)
			}
			if p := r.prompted(); len(p) != 0 {
				t.Errorf("an agent's owner prompt typed %+v", p)
			}
		})
	})
}

// web.control gates obor web's owner prompt: off refuses it with code disabled, naming the key, before anything is
// typed or recorded; on types it as the owner's own, recorded with source web; the owner's shell (source cli) is never
// gated.
func TestOwnerPromptWebControl(t *testing.T) {
	t.Parallel()
	const off = `prompt: obor web may not prompt while web.control is off (set web.control: "on" in .obor/config.json)`
	t.Run("off", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRig(t, nil) // the fixture names no web.control: off
			_, err := r.webPrompt("o1", "pj-rev", "hi")
			if err == nil || refusalCode(err) != wire.Disabled || err.Error() != off {
				t.Fatalf("web prompt while off: %v (code %q); want %q with %q", err, refusalCode(err), wire.Disabled, off)
			}
			if p := r.prompted(); len(p) != 0 {
				t.Errorf("a refused web prompt typed %+v", p)
			}
			if f := r.ownerPrompts(); len(f) != 0 {
				t.Errorf("a refused web prompt recorded %+v", f)
			}
		})
	})
	t.Run("cli while off", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRig(t, nil)
			if reply, err := r.ownerPrompt("o1", "pj-rev", "hi"); err != nil || reply != "PROMPTED pj-rev (typed into pane w1:p6)" {
				t.Fatalf("cli prompt while off: %q, %v", reply, err)
			}
			if typed := r.typedInto("w1:p6"); len(typed) != 1 || typed[0].Text != "hi" {
				t.Errorf("typed into pj-rev: %+v, want the cli prompt once", typed)
			}
			if f := r.ownerPrompts(); len(f) != 1 || f[0].Source != wire.PromptCLI {
				t.Errorf("owner.prompt facts %+v, want one with source cli", f)
			}
		})
	})
	t.Run("on", func(t *testing.T) {
		t.Parallel()
		bubble(t, func(t *testing.T) {
			r := promptRigWithControl(t, "on")
			if reply, err := r.webPrompt("o1", "pj-rev", "hi"); err != nil || reply != "PROMPTED pj-rev (typed into pane w1:p6)" {
				t.Fatalf("web prompt while on: %q, %v", reply, err)
			}
			if typed := r.typedInto("w1:p6"); len(typed) != 1 || typed[0].Text != "hi" {
				t.Errorf("typed into pj-rev: %+v, want the web prompt once", typed)
			}
			if f := r.ownerPrompts(); len(f) != 1 || f[0].Source != wire.PromptWeb {
				t.Errorf("owner.prompt facts %+v, want one with source web", f)
			}
		})
	})
}

// The owner's prompt to the lead ends the owner-wait in force and says so in its reply; one to a role agent leaves it.
func TestOwnerPromptEndsTheOwnerWaitForTheLeadOnly(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		r.ownerWait("w1", ownerWhy)
		if r.app.Status().Project.OwnerWait == nil {
			t.Fatal("precondition: no owner-wait in force")
		}
		if reply, err := r.ownerPrompt("o1", "pj-rev", "hi"); err != nil || reply != "PROMPTED pj-rev (typed into pane w1:p6)" {
			t.Fatalf("owner prompt to the role agent: %q, %v", reply, err)
		}
		if r.app.Status().Project.OwnerWait == nil {
			t.Error("the owner prompt to a role agent ended the owner-wait")
		}
		want := fmt.Sprintf("PROMPTED pj-lead (typed into pane w1:p5); %s%s", wire.OwnerTypedEnded, ownerWhy)
		if reply, err := r.ownerPrompt("o2", "pj-lead", "hi"); err != nil || reply != want {
			t.Fatalf("owner prompt to the lead: %q, %v; want %q", reply, err, want)
		}
		if w := r.app.Status().Project.OwnerWait; w != nil {
			t.Errorf("the owner prompt to the lead left the owner-wait %+v", w)
		}
		r.replayedIdle()
	})
}

// An owner prompt from the CLI leaves the text out of its fact and in the prompts table: the fact keeps the target, its
// pane, the text's length, the source, the call and the reply; the prompts row (kind owner) carries the fact's seq.
func TestOwnerPromptCLITextIsAPromptsRow(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		const text = "look at the failing test\nthen tell me"
		const want = "PROMPTED pj-rev (typed into pane w1:p6)"
		if reply, err := r.ownerPrompt("o1", "pj-rev", text); err != nil || reply != want {
			t.Fatalf("owner prompt: %q, %v; want %q", reply, err, want)
		}
		facts := r.ownerPromptRecords()
		if len(facts) != 1 {
			t.Fatalf("owner.prompt facts: %d, want one", len(facts))
		}
		var raw map[string]any
		if err := json.Unmarshal(facts[0].Data, &raw); err != nil {
			t.Fatalf("the fact's data: %v", err)
		}
		if _, ok := raw["text"]; ok {
			t.Errorf("the fact carries the text: %s", facts[0].Data)
		}
		var d event.OwnerPrompt
		_ = json.Unmarshal(facts[0].Data, &d)
		wantFact := event.OwnerPrompt{From: "owner", To: "pj-rev", Pane: "w1:p6", Len: len(text), Source: wire.PromptCLI, Call: "o1",
			Reply: want}
		if d != wantFact {
			t.Errorf("owner.prompt fact %+v; want %+v", d, wantFact)
		}
		rows := r.promptRows(t, store.PromptQuery{Agent: "pj-rev"})
		if len(rows) != 1 || rows[0].Kind != store.PromptOwner || rows[0].Text != text ||
			rows[0].Seq != facts[0].Seq || rows[0].Agent != "pj-rev" || rows[0].Task != "" || rows[0].Job != "" ||
			rows[0].Rev != 0 || rows[0].TS == "" {
			t.Errorf("the owner prompt's rows: %+v; want the text under kind owner at fact %d", rows, facts[0].Seq)
		}
	})
}

// An owner prompt from the web (web.control on) takes the same path: its fact carries no text and the prompts table
// keeps it.
func TestOwnerPromptWebTextIsAPromptsRow(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRigWithControl(t, "on")
		const text = "please look at the failing test"
		const want = "PROMPTED pj-rev (typed into pane w1:p6)"
		reply, err := r.ask(&wire.OwnerPromptReq{Envelope: wire.Envelope{Root: r.p.Root, CallID: "w1"}, To: "pj-rev",
			Text: text, Source: wire.PromptWeb})
		if err != nil || reply != want {
			t.Fatalf("the web's owner prompt: %q, %v; want %q", reply, err, want)
		}
		facts := r.ownerPromptRecords()
		if len(facts) != 1 {
			t.Fatalf("owner.prompt facts: %d, want one", len(facts))
		}
		var raw map[string]any
		if err := json.Unmarshal(facts[0].Data, &raw); err != nil {
			t.Fatalf("the fact's data: %v", err)
		}
		if _, ok := raw["text"]; ok {
			t.Errorf("the fact carries the text: %s", facts[0].Data)
		}
		var d event.OwnerPrompt
		_ = json.Unmarshal(facts[0].Data, &d)
		if d.To != "pj-rev" || d.Pane != "w1:p6" || d.Len != len(text) || d.Source != wire.PromptWeb || d.Call != "w1" ||
			d.Reply != want {
			t.Errorf("owner.prompt fact %+v; want the web's prompt without its text", d)
		}
		rows := r.promptRows(t, store.PromptQuery{Agent: "pj-rev"})
		if len(rows) != 1 || rows[0].Kind != store.PromptOwner || rows[0].Text != text ||
			rows[0].Seq != facts[0].Seq {
			t.Errorf("the owner prompt's rows: %+v; want the text under kind owner", rows)
		}
	})
}

// A repeated call id answers the first reply and writes nothing more: one fact, one text row, one prompt typed.
func TestOwnerPromptRetryKeepsTheFirstReplyAndOneTextRow(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		const text = "look at the failing test"
		const want = "PROMPTED pj-rev (typed into pane w1:p6)"
		if reply, err := r.ownerPrompt("o1", "pj-rev", text); err != nil || reply != want {
			t.Fatalf("owner prompt: %q, %v; want %q", reply, err, want)
		}
		again, err := r.ownerPrompt("o1", "pj-rev", "a different text")
		if err != nil || again != want {
			t.Fatalf("the repeated call: %q, %v; want the stored reply %q", again, err, want)
		}
		if n := len(r.typedInto("w1:p6")); n != 1 {
			t.Errorf("the repeated call typed again: %d prompts into w1:p6", n)
		}
		if facts := r.ownerPromptRecords(); len(facts) != 1 {
			t.Errorf("the repeated call wrote %d facts, want one", len(facts))
		}
		rows := r.promptRows(t, store.PromptQuery{Agent: "pj-rev"})
		if len(rows) != 1 || rows[0].Text != text {
			t.Errorf("the owner prompt's rows: %+v; want the first text once", rows)
		}
	})
}

// The prompts prune drops the owner prompt's text once it is three days old; the fact that records it stays.
func TestOwnerPromptTextIsPrunedAndTheFactStays(t *testing.T) {
	t.Parallel()
	bubble(t, func(t *testing.T) {
		r := promptRig(t, nil)
		const text = "look at the failing test"
		at := r.clock.Now()
		if reply, err := r.ownerPrompt("o1", "pj-rev", text); err != nil ||
			reply != "PROMPTED pj-rev (typed into pane w1:p6)" {
			t.Fatalf("owner prompt: %q, %v", reply, err)
		}
		if rows := r.promptRows(t, store.PromptQuery{Agent: "pj-rev"}); len(rows) != 1 || rows[0].Text != text {
			t.Fatalf("precondition: the owner prompt's rows %+v, want its text", rows)
		}
		var n int64
		if err := r.withStore(func(db *sql.DB) error {
			var err error
			n, err = store.PrunePrompts(db, at.Add(3*24*time.Hour+time.Second))
			return err
		}); err != nil {
			t.Fatalf("prune prompts: %v", err)
		}
		if n != 1 {
			t.Errorf("pruned %d prompts, want the owner prompt's one", n)
		}
		if rows := r.promptRows(t, store.PromptQuery{Agent: "pj-rev"}); len(rows) != 0 {
			t.Errorf("the text after the prune: %+v, want none", rows)
		}
		facts := r.ownerPromptRecords()
		if len(facts) != 1 {
			t.Fatalf("the fact after the prune: %d, want its receipt", len(facts))
		}
		var d event.OwnerPrompt
		_ = json.Unmarshal(facts[0].Data, &d)
		if d.Len != len(text) || d.To != "pj-rev" || d.Reply != "PROMPTED pj-rev (typed into pane w1:p6)" {
			t.Errorf("the fact after the prune: %+v; want its receipt", d)
		}
	})
}
