package guard

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// promptEvent is the UserPromptSubmit event as the hook reads it: the origin fields name a turn the CLI started by
// itself ("auto-continuation" or {"kind": "auto-continuation"}); Source is the CLI's own word for where the prompt
// came from (user, schedule_wakeup, …; absent while the field rolls out) and AgentID marks a prompt submitted in a
// subagent's context.
type promptEvent struct {
	Cwd            string `json:"cwd"`
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Prompt         string `json:"prompt"`
	Origin         any    `json:"origin"`
	TurnOrigin     any    `json:"turn_origin"`
	TurnOrigin2    any    `json:"turnOrigin"`
	PromptSource   any    `json:"prompt_source"`
	PromptSrc2     any    `json:"promptSource"`
	Source         any    `json:"source"`
	AgentID        any    `json:"agent_id"`
}

// UserPromptSubmit has two jobs, by role. Lead: the owner's typed prompt reported to serve (typed: a prompt a person
// typed, typedByPerson, on a kind whose hook tells one, agents.Caps.TypedPrompts), which ends an owner-wait, and the
// line that says so when serve answers that it ended one (ownerEndedLine); the handoff reminder (handoffReminder) on
// every prompt while the session's context is above handoff_tokens, and the lines queued for it when no live inbox
// takes them (hookLines, asked through lines), all in one context, the lines first. The context read is computed
// before the ask for the lines, which is the hook's last step: serve hands the lines only while the hook still waits
// for them (the request carries its deadline, wire.LeadLinesReq.UntilMS), so a slow or huge transcript cannot cost
// them. Worker: the wrong-tab guard (design "Wrong-tab guard"): a prompt a person typed (typedByPerson) gets context
// telling the agent to ask "I am worker <agent> on <task>. Did you mean to type here?" first. Anything else → no
// output.
func UserPromptSubmit(input []byte, env project.Env, out io.Writer, lines LeadLines, typed OwnerTyped) {
	var ev promptEvent
	if json.Unmarshal(input, &ev) != nil {
		return
	}
	if ev.Cwd == "" {
		ev.Cwd, _ = os.Getwd()
	}
	repo, cfg, _, err := loadAt(ev.Cwd) // a config that does not load: the default one (cfg), the guard still asks
	if repo == nil || errors.Is(err, config.ErrNoConfig) {
		return
	}
	role := project.DetectRole(repo, cfg, env)
	switch role.Role {
	case "lead":
		agent := project.SelfAgent(cfg, role)
		var ended string
		if typed != nil && agent != "" && typedByPerson(ev) && typedPrompts(cfg, agent, ev.SessionID) {
			// A lost report leaves the wait to its other ends (a plain obor idle). One that ended it says so: the lead
			// can tell what the hook cannot, and puts the wait back when the prompt was not the owner's.
			if reply, err := typed(cfg.Root, agent); err == nil && strings.HasPrefix(reply, wire.OwnerTypedEnded) {
				ended = ownerEndedLine(strings.TrimPrefix(reply, wire.OwnerTypedEnded))
			}
		}
		reminder := handoffReminder(cfg, env, agent, ev.SessionID, ev.TranscriptPath)
		var parts []string
		if l := hookLines(cfg, agent, ev.Cwd, lines); l != "" {
			parts = append(parts, "obor (lead): lines for you that arrived since your last turn (no live inbox of your "+
				"session takes them: they come with your next prompt or at a turn's end), one per row:\n"+l)
		}
		if ended != "" {
			parts = append(parts, ended)
		}
		if reminder != "" {
			parts = append(parts, reminder)
		}
		if len(parts) > 0 {
			promptContext(out, strings.Join(parts, "\n\n"))
		}
		return
	case "worker":
	default:
		return
	}
	if !typedByPerson(ev) {
		return
	}
	st, _, err := store.ReadLaneAt(cfg.Root, role.Lane) // unreadable: the guard still asks, without the task
	// The worker's name is derived from its lane (no row stores it), the task is the row's.
	agent, task, lane := cfg.AgentName("worker", role.Lane), st.Task, role.Lane
	if agent == "" {
		agent = env.Get("OBOR_LANE")
	}
	if agent == "" {
		agent = cmp.Or(role.Lane, "(unknown)")
	}
	task, lane = cmp.Or(task, "(no task)"), cmp.Or(lane, "?")
	ctx := "obor wrong-tab guard: this session is obor worker " + agent + " on " + task + " (lane " + lane + "). " +
		"Prompts sent by obor start with [obor ; the prompt just submitted does not, so a person typed it directly into " +
		"this worker's pane, possibly in the wrong tab. Do not act on it yet and do not run any tool. Reply with exactly " +
		"this one line and then stop:\nI am worker " + agent + " on " + task + ". Did you mean to type here?\n" +
		"Only when the user confirms in their next message, carry out the request. If this prompt itself is the user's " +
		"answer to that question (you asked it in your previous reply), follow the answer instead of asking again."
	if err != nil {
		ctx += " (obor could not read this lane's row: " + err.Error() + ")"
	}
	promptContext(out, ctx)
}

// typedByPerson: ev's prompt is one a person typed. Turns the CLI starts by itself are not (an origin field naming an
// auto-continuation, a source other than user, a subagent's context), nor what personTyped drops (obor's lines, slash
// commands, the CLI's machine envelopes).
func typedByPerson(ev promptEvent) bool {
	if ev.Source != nil && ev.Source != "user" || ev.AgentID != nil {
		return false
	}
	origin := ev.Origin
	if o, ok := origin.(map[string]any); ok {
		origin = o["kind"]
	}
	for _, o := range []any{origin, ev.TurnOrigin, ev.TurnOrigin2, ev.PromptSource, ev.PromptSrc2} {
		switch o {
		case "auto-continuation", "auto_continuation", "system":
			return false
		}
	}
	return personTyped(ev.Prompt)
}

// typedPrompts: the kind of the lead's session sid (leadKind) tells a typed prompt from obor's lines in its hook
// (agents.Caps.TypedPrompts: Claude, OpenCode and pi; agy's line turns carry the last typed prompt, and
// Codex's kind claims no such telling).
func typedPrompts(cfg *config.Config, agent, sid string) bool {
	k, ok := cfg.Kind(leadKind(cfg, agent, sid))
	return ok && k.Caps().TypedPrompts
}

// LeadLines asks the serve of the project at root for the lines queued for its lead agent, which serve records as
// delivered (cmd/obor: the lead_lines request): their text, one line per row ("": none). nil: nothing is asked.
type LeadLines func(root, agent string) (string, error)

// OwnerTyped tells the serve of the project at root that the owner typed its lead agent's prompt (cmd/obor: the
// owner_typed request), which ends an owner-wait in force; the reply says whether it ended one (wire.OwnerTypedEnded
// and the why), else NO WAIT. nil: nothing is told.
type OwnerTyped func(root, agent string) (string, error)

// ownerEndedLine is the lead's context when its prompt ended the wait on owner (why: what the lead waits on): it says
// so, and how to put the wait back when the prompt was not the owner's (the hook's guess can be wrong, the lead reads
// the prompt itself).
func ownerEndedLine(why string) string {
	return "obor (lead): this prompt ended your wait on the owner (" + why + "): obor took it for the owner's typed " +
		"prompt. If the owner did not type it (a scheduled wake, a channel or page event, a start prompt, a tool's " +
		"notice), put the wait back: obor idle --owner " + project.ShellQuote(why)
}

// hookLines is the text of the lines the lead's hook hands over ("": none): asked through lines only when its lines
// go through its hooks (leadLines: the kind agent runs as is known, its transport acts on the hooks' answers, and it
// has no inbox or its inbox record is not live, project.InboxLive; a live inbox gets the lines posted, and without the
// answers an answer would be lost, so nothing is asked and the lines wait); a failed ask hands nothing (the lines
// wait, obor status lists them).
func hookLines(cfg *config.Config, agent, cwd string, lines LeadLines) string {
	if lines == nil || agent == "" || leadLines(cfg, agent, cwd) != LinesHooks {
		return ""
	}
	text, err := lines(cfg.Root, agent)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(text)
}

// promptContext writes ctx as the UserPromptSubmit hook's additionalContext.
func promptContext(out io.Writer, ctx string) {
	b := config.Compact(map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "UserPromptSubmit",
		"additionalContext": ctx}})
	fmt.Fprintln(out, b)
}

// handoffReminder (reminder): the lead's session context (sid, else the transcript file's name;
// the transcript at path, else project.TranscriptOf; read by the session's kind alone, leadKind) above handoff_tokens
// → a reminder to hand off at the next logical break: the Handoff section of BACKLOG.md, then the handoff restart `obor restart <you> --handoff` of agent ("<you>"
// when unknown), which obor restart schedules from the agent's own pane until it is idle. Only the lead is reminded:
// a role agent restarts with a plain --fresh. Nothing forces the handoff: the agent picks the break. "" = no reminder.
func handoffReminder(cfg *config.Config, env project.Env, agent, sid, path string) string {
	limit := cfg.HandoffTokens()
	if sid == "" && path != "" {
		sid = strings.TrimSuffix(filepath.Base(path), ".jsonl")
	}
	if limit <= 0 || sid == "" {
		return ""
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		path = project.TranscriptOf(cfg.Root, sid, env, cfg.Kinds())
	}
	c, ok := project.ContextOf(cfg.Kinds(), leadKind(cfg, agent, sid), path)
	if !ok || int64(c.Tokens) <= limit {
		return ""
	}
	restart := "`obor restart " + cmp.Or(agent, "<you>") + " --handoff` (scheduled: it waits until you are idle)"
	when := "when the current task or discussion has reached its conclusion (nothing half-done, no question to the " +
		"person open), write the Handoff section at the top of BACKLOG.md (state, in-flight tasks, open decisions, next " +
		"steps), commit it, then run " + restart
	return fmt.Sprintf("obor (lead): context is %dk (> %dk). Hand off at the next logical break, not in the middle of work: %s. "+
		"If the person is talking with you, ask them first.", (c.Tokens+500)/1000, limit/1000, when)
}

// leadKind is the kind of the lead's session sid: the kind its record in the project's store names, else the kind
// agent runs as in the main checkout (sessionKind: what the SessionStart hook records for it).
func leadKind(cfg *config.Config, agent, sid string) string {
	if s, ok := store.SessionAt(cfg.Root, sid); ok && s.Kind != "" {
		return s.Kind
	}
	return sessionKind(cfg, agent, cfg.Root)
}

var (
	pastedOpen  = regexp.MustCompile(`^<pasted_content id="[A-Za-z0-9_]+">[\t\n\v\f\r ]*`)
	pastedClose = regexp.MustCompile(`</pasted_content id="[A-Za-z0-9_]+">[\t\n\v\f\r ]*$`)
)

const autoContinue = "Your claude.ai usage limit has reset. Continue the task you were working on when the limit was reached; do not repeat work that is already complete."

// personTyped: the prompt, trimmed and unwrapped from one leading <pasted_content> envelope, is neither obor's
// (`[obor ` for a job or another agent's line, `[obor] ` for serve's own line to the lead; its first line decides, so
// a multi-line post that starts with one counts), a slash command, the auto-continuation sentence, nor one of Claude
// Code's machine envelopes (exact tag at the start and its closing tag at the very end). Claude Code 2.1.312 hands the
// hook no origin field for a subagent's hand-back or another session's message, only the prompt:
// `<agent-message from=…>` resp. `<cross-session-message from=…>` (testdata/prompt-*.json). A raw post to the inbox
// socket (obor's own) comes bare: it passes by its `[obor ` tag.
func personTyped(prompt string) bool {
	const blanks = " \t\n\v\f\r"
	t := strings.TrimLeft(prompt, blanks)
	if m := pastedOpen.FindString(t); m != "" {
		t = t[len(m):]
		if loc := pastedClose.FindStringIndex(t); loc != nil {
			t = t[:loc[0]]
		}
	}
	t = strings.TrimRight(t, blanks)
	has, ends := strings.HasPrefix, strings.HasSuffix
	switch {
	case has(t, "[obor "), has(t, "[obor] "), has(t, "/"), has(t, autoContinue):
		return false
	case has(t, "<task-notification>"):
		return !ends(t, "</task-notification>")
	case has(t, "<system-reminder>"):
		return !ends(t, "</system-reminder>")
	case has(t, "<command-name>"), has(t, "<command-message>"):
		return !ends(t, "</command-message>") && !ends(t, "</command-args>")
	case has(t, "<local-command-caveat>"):
		return !ends(t, "</local-command-caveat>")
	case has(t, "<local-command-stdout>"):
		return !ends(t, "</local-command-stdout>")
	case opens(t, "agent-message"): // a subagent's hand-back
		return !ends(t, "</agent-message>")
	case opens(t, "cross-session-message"): // another Claude session's SendMessage
		return !ends(t, "</cross-session-message>")
	}
	return true
}

// opens: t starts with the opening tag <name>, with or without attributes.
func opens(t, name string) bool {
	return strings.HasPrefix(t, "<"+name+">") || strings.HasPrefix(t, "<"+name+" ")
}
