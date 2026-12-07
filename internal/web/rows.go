package web

// The agent rows: what /api/v1/agents lists and a stream's status event carries, built from the narrow rows read
// (view.LoadRows: serve's answer, the config and the store's lane rows; no git and no ps).

import (
	"context"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/terminal"
	"obor/internal/view"
)

// AgentRow is one agent of /api/v1/agents: its name (with its project's name when the list spans the machine, its
// identity), the role class a client acts on (lead, role, drive or worker), its lane's task when it has one, its pane's
// status, note and since (epoch seconds; 0: none: no pane, or a stopped agent), why it waits on the owner when serve
// knows, what the API can do with it, and, when it can be prompted, the longest prompt in bytes the project's terminal
// types whole (terminal.Descriptor.PromptMax; 0: none known, or no prompt), what its kind leaves in the input after
// an interrupt (after_interrupt) and what it does with a prompt typed while the agent works (while_working). A client
// reads Can, never the agent's kind or terminal.
type AgentRow struct {
	Project string `json:"project,omitempty"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	Task    string `json:"task,omitempty"`
	Status  string `json:"status,omitempty"`
	Note    string `json:"note,omitempty"`
	Since   int64  `json:"since,omitempty"`
	// Waits is why it waits on the owner when serve's status says so, not at a dialog (waitOwner; "": it does not
	// wait), since when (epoch seconds) and the line the page shows as is.
	Waits      string `json:"waits,omitempty"`
	WaitsSince int64  `json:"waits_since,omitempty"`
	WaitsWhy   string `json:"waits_why,omitempty"`
	Can        Can    `json:"can"`
	PromptMax  int    `json:"prompt_max,omitempty"`
	// AfterInterrupt is what the agent's kind leaves in its input line after an interrupt: empty, restores, or unknown
	// (agents.AfterInterrupt). Set on a row that can be prompted: the page offers "replace the input" only for restores.
	AfterInterrupt string `json:"after_interrupt,omitempty"`
	// WhileWorking is what the agent's kind does with a prompt typed while it works: steers, queued, or unknown
	// (agents.WhileWorking). Set on a row that can be prompted: the page tells the owner what a typed prompt will do.
	WhileWorking string `json:"while_working,omitempty"`
	// Dialog is the dialog the agent waits at, set only while its status is blocked (dialogOf). A list row (the agents
	// route, the feed, attention) reads no terminal: its type is the note's alone, none at herdr's blocked status, and
	// it shows no free-text choice. A stream's status row takes its free-text choice, and its type when the note names
	// none, from that poll's screen read (streamAPI).
	Dialog *RowDialog `json:"dialog,omitempty"`
	// Question is the question the agent's CLI asks in its dialog, as its hook posted it and serve holds it (wire.Question),
	// only on a stream's status row and only while that poll's one screen read shows one of its questions or its last
	// step (questionOf). A list row (no screen read) never carries it.
	Question *RowQuestion `json:"question,omitempty"`
	// Asked is how the agent's last posted question ended (web or terminal), for wire.AskedFor after serve cleared it:
	// serve's status entry's, copied.
	Asked *wire.QuestionEnd `json:"asked,omitempty"`
}

// RowQuestion is a blocked agent's question for the page's Answer panel: the CLI's call id (the panel's key, and the
// match for the row's asked) and its questions in the dialog's order (their texts and the options' descriptions, which
// the dialog's read does not carry).
type RowQuestion struct {
	ID        string            `json:"id"`
	Questions []RowQuestionItem `json:"questions"`
}

// RowQuestionItem is one question of a RowQuestion: its header ("" for agy), its text, its options (label and
// description, "" for agy) and whether several may be chosen (multi).
type RowQuestionItem struct {
	Header   string                `json:"header"`
	Question string                `json:"question"`
	Options  []wire.QuestionOption `json:"options"`
	Multi    bool                  `json:"multi"`
}

// RowDialog is a blocked agent's dialog by serve's answer rule (wire.DialogAnswer): its type as the terminal's note
// names it, else, on a stream's status row, as its kind's rule finds it on the poll's screen read (herdr's blocked
// status names none: permission, question or trust; "" when neither names one); on a stream's status row the digit of
// the free-text choice that screen read shows (free; 0: none, and on a list row, which reads no screen) and whether
// that choice holds text typed in the terminal (typed); and what the owner's answer may send there: a digit alone
// chooses and confirms (digits), text with Enter reaches the free-text choice (text: the kind's fact where the screen
// shows one, never for a lane worker, which takes keys only, and never for a kind with a question reader, whose own
// answer goes as the text action: wire.BareText). With no type both are false: the page shows the keypad.
// Read, on a stream's status row at a question dialog its kind's reader reads, is the keys face's read of it
// (agents.DialogRead: steps, step, choices, multi, the actions it takes now, exits; dialogOf); absent where the kind has no
// reader (Codex) or the dialog is no question. Numbered, on a stream's status row with no Read while the dialog takes a
// digit (Codex's question, a permission or trust dialog), is its numbered choices as the screen draws them
// (agents.NumberedRead: each one's digit, label and second line, the free row the free-text choice while the dialog
// takes text, the cursor's digit) with no actions: a choice is its digit, pressed as a key.
type RowDialog struct {
	Type     string             `json:"type"`
	Free     int                `json:"free,omitempty"`
	Typed    bool               `json:"typed,omitempty"`
	Digits   bool               `json:"digits"`
	Text     bool               `json:"text"`
	Read     *agents.DialogRead `json:"read,omitempty"`
	Numbered *agents.DialogRead `json:"numbered,omitempty"`
}

// waitOwner is AgentRow.Waits' and Waiting.Waits' value: the agent waits on the owner, not at a dialog.
const waitOwner = "owner"

// Can is an AgentRow's verbs: screen, prompt, interrupt, resume, answer, start and messages. Prompt, interrupt and resume are
// the one web rule's (wire.WebControls), by the row's role class and the project's web.control: none while it is off;
// with it on the lead, a role agent and a drive agent may be prompted and interrupted, a lane's worker interrupted and
// resumed (its task's, /api/v1/task/resume) but never typed to, and the integrator neither (the decision: a worker gets
// a resume box, never a typed side prompt); answer (/api/v1/agent/answer) is that rule's own: every class, the
// integrator included (a lane's worker keys only: serve refuses a worker's text, and its row's dialog offers none),
// and none while web.control is off; start (/api/v1/agent/start) is that rule's
// too: the lead and a role agent, while web.control is on (the page offers it while the agent is stopped); messages is
// the transcript's
// (Server.withMessages: the agent's kind reads chat rows, serve's status names its transcript and the file's last page
// is of the kind's format).
type Can struct {
	Screen    bool `json:"screen"`
	Prompt    bool `json:"prompt"`
	Interrupt bool `json:"interrupt"`
	Resume    bool `json:"resume"`
	Answer    bool `json:"answer"`
	Start     bool `json:"start"`
	Messages  bool `json:"messages"`
}

// rowsRead is the agent rows' narrow read: Server.Rows when a caller supplies it, view.LoadRows otherwise.
func (s *Server) rowsRead(ctx context.Context, root string) (view.Rows, error) {
	if s.Rows != nil {
		return s.Rows(ctx, root)
	}
	return view.LoadRows(ctx, root)
}

// agentRows is the read's agents as /api/v1/agents lists them: the lead, then the role agents (the integrator
// "integrator", every other one "role"), then each lane's agent (role "worker", or "drive" when cfg names it the
// lane's drive agent). The order is the read's.
func agentRows(read view.Rows, now int64) []AgentRow {
	v, cfg := read.Project, read.Config
	out := []AgentRow{}
	if v.Lead != nil {
		l := v.Lead
		out = append(out, agentRow(l.Agent, wire.RoleLead, "", l.Status, l.Note, l.Age, now, cfg))
	}
	for _, r := range v.Roles {
		out = append(out, agentRow(r.Agent, wire.RoleClass(r.Role), "", r.Status, r.Note, r.Age, now, cfg))
	}
	for _, l := range v.Lanes {
		if l.Agent == "" {
			continue
		}
		out = append(out, agentRow(l.Agent, laneRole(cfg, l), l.Task, l.AgentStatus, l.AgentNote, laneAge(v, l), now, cfg))
	}
	for i := range out { // serve's wait on the owner, copied: the web decides none
		out[i].Waits, out[i].WaitsSince, out[i].WaitsWhy = agentWait(v, out[i].Name)
		out[i].Asked = agentAsked(v, out[i].Name)
		out[i].Dialog = dialogOf(read, out[i].Name, out[i].Role, out[i].Status, out[i].Note, nil)
	}
	if t, ok := terminal.Of(cfg.TerminalKind()); ok {
		for i := range out {
			if out[i].Can.Prompt {
				out[i].PromptMax = t.PromptMax
			}
		}
	}
	for i := range out {
		if out[i].Can.Prompt {
			out[i].AfterInterrupt, out[i].WhileWorking = kindFactsOf(read, out[i].Name)
		}
	}
	return out
}

// kindFactsOf is the facts a promptable agent's kind states (agents.Caps.AfterInterrupt, agents.Caps.WhileWorking),
// from serve's pane status in read: unknown when serve sees no pane of the agent, or names a kind this config does
// not know.
func kindFactsOf(read view.Rows, agent string) (afterInterrupt, whileWorking string) {
	afterInterrupt, whileWorking = string(agents.AfterInterruptUnknown), string(agents.WhileWorkingUnknown)
	if k, ok := kindOf(read, agent); ok {
		c := k.Caps()
		if c.AfterInterrupt != "" {
			afterInterrupt = string(c.AfterInterrupt)
		}
		if c.WhileWorking != "" {
			whileWorking = string(c.WhileWorking)
		}
	}
	return afterInterrupt, whileWorking
}

// kindOf is the kind serve's pane status in read names for agent: ok false when serve sees no pane of the agent, or
// names a kind the config does not know.
func kindOf(read view.Rows, agent string) (agents.Kind, bool) {
	if read.Config == nil {
		return nil, false
	}
	for _, a := range read.Project.Agents {
		if a.Name == agent && a.Agent != "" {
			return read.Config.Kind(a.Agent)
		}
	}
	return nil, false
}

// agentRowIn is agent's row of read: ok false when the read lists no such agent.
func agentRowIn(read view.Rows, agent string, now int64) (AgentRow, bool) {
	for _, row := range agentRows(read, now) {
		if row.Name == agent {
			return row, true
		}
	}
	return AgentRow{}, false
}

// agentRow is one row: Since is the status's age back from now for a live pane (a stopped agent's stop time is
// unknown, so it has none), and Can is by role class and web.control.
func agentRow(name, role, task, status, note string, age, now int64, cfg *config.Config) AgentRow {
	row := AgentRow{Name: name, Role: role, Task: task, Status: status, Note: note, Can: canOf(role, cfg)}
	if status != "" && status != view.RoleStopped {
		row.Since = now - age
	}
	return row
}

// canOf is the verbs of a role class with cfg's web.control: screen for every agent, prompt, interrupt, resume,
// answer and start from the one web rule (wire.WebControls), and messages is set from the transcript after
// (Server.withMessages).
func canOf(role string, cfg *config.Config) Can {
	web := wire.WebControls(role, cfg)
	return Can{Screen: true, Prompt: web.Prompt, Interrupt: web.Interrupt, Resume: web.Resume, Answer: web.Answer,
		Start: web.Start}
}

// dialogOf is a blocked row's dialog (nil for any other status), by serve's answer rule (wire.DialogAnswer) for the
// row's role class and the kind serve's pane status names for agent: its type from the note, else from the kind's rule
// on the screen screen reads, its free-text choice from that screen (nil: none is read: the note's type alone, no
// free-text choice), and what the owner's answer may send there (a lane worker
// never a text); a kind serve names none of, or the config does not know, takes neither. On a question dialog its
// kind's reader reads on that screen, read is the keys face's read of it (readOf); with no such read, while the dialog
// takes a digit, numbered is its numbered choices on that screen (numberedOf).
func dialogOf(read view.Rows, agent, class, status, note string, screen func() (string, error)) *RowDialog {
	if status != "blocked" {
		return nil
	}
	var k agents.Kind
	if found, ok := kindOf(read, agent); ok {
		k = found
	}
	d, facts := wire.DialogAnswer(class, k, note, screen, true) // the page sends a free row's text alone
	row := &RowDialog{Type: d.Type, Free: d.Free, Typed: d.Typed, Digits: facts.Digits, Text: facts.Text}
	if d.Type == agents.DialogQuestion && screen != nil {
		row.Read = readOf(read, agent, class, k, screen)
	}
	if row.Read == nil && row.Digits && screen != nil {
		row.Numbered = numberedOf(row, screen)
	}
	return row
}

// numberedOf is the numbered choices of row's dialog on the screen screen reads (agents.NumberedRead; nil: the read
// failed, or it shows none): the free-text choice row names is the free row while the dialog takes text.
func numberedOf(row *RowDialog, screen func() (string, error)) *agents.DialogRead {
	text, err := screen()
	if err != nil {
		return nil
	}
	r, ok := agents.NumberedRead(agents.ScreenRows(text))
	if !ok {
		return nil
	}
	for i := range r.Choices {
		r.Choices[i].Free = row.Text && row.Free > 0 && r.Choices[i].Digit == row.Free
	}
	return &r
}

// readOf is the keys face's read of the question dialog on the screen screen reads (agents.QuestionRead; nil: k has
// no question reader, or it reads none there): its steps, the step shown, its choices, the actions it takes now and
// its exits, those of them that end the dialog (closing) and each step's answered state, by k's question facts, with the
// question serve holds for agent when it holds one (its words while the screen shows one of its questions or its last
// step; serve's answer record, wire.AgentStatus.QuestionAnswered, where the screen tells nothing), and an own answer
// as the row's role class and the project's terminal allow one (wire.OwnAnswer; the key rule keeps a text off a
// multi-select before the last question).
func readOf(read view.Rows, agent, class string, k agents.Kind, screen func() (string, error)) *agents.DialogRead {
	text, err := screen()
	if err != nil {
		return nil
	}
	seen, ok := agents.QuestionOnScreen(k, text)
	if !ok {
		return nil
	}
	var asked []agents.AskedQuestion
	for _, a := range read.Project.Agents {
		if a.Name == agent && a.Question != nil {
			asked = a.Question.AskedAs(a.QuestionAnswered)
		}
	}
	facts := k.Caps().Dialog.Question
	r := agents.QuestionRead(facts, seen, asked, wire.OwnAnswer(class, facts, seen.Multi, enterOnlyOf(read)))
	return &r
}

// enterOnlyOf: read's project terminal types text only with Enter (terminal.Descriptor.EnterOnly).
func enterOnlyOf(read view.Rows) bool {
	if read.Config == nil {
		return false
	}
	t, ok := terminal.Of(read.Config.TerminalKind())
	return ok && t.EnterOnly
}

// questionOf is the question a stream's blocked row carries (nil: none): the one serve holds for agent (its status
// entry's, wire.AgentStatus.Question, set only while the pane is blocked and serve's screen read proved it), when the
// kind serve names for agent reads the screen screen reads (read only then, nil: none is read) as one of its
// questions (agents.QuestionShown), or as its last step when that step's
// review lines name its question texts (agents.ReviewNames) or serve proved one of its question steps on the screen
// while the pane is blocked this time (wire.AgentStatus.QuestionShown): a read that shows another dialog, none, or a
// last step nothing ties to it carries no question (a stale record stays off the page).
func questionOf(read view.Rows, agent string, screen func() (string, error)) *RowQuestion {
	var held *wire.Question
	proven := false
	for _, a := range read.Project.Agents {
		if a.Name == agent && a.Status == "blocked" && a.Question != nil {
			held, proven = a.Question, a.QuestionShown
		}
	}
	k, ok := kindOf(read, agent)
	if held == nil || !ok || screen == nil {
		return nil
	}
	text, err := screen()
	if err != nil {
		return nil
	}
	seen, ok := agents.QuestionOnScreen(k, text)
	asked := held.Asked()
	at := agents.QuestionShown(seen, asked)
	if !ok || at < 0 || at == len(asked) && !proven && !agents.ReviewNames(seen, asked) {
		return nil
	}
	row := &RowQuestion{ID: held.ID, Questions: make([]RowQuestionItem, 0, len(held.Questions))}
	for _, q := range held.Questions {
		row.Questions = append(row.Questions, RowQuestionItem{Header: q.Header, Question: q.Question,
			Options: q.Options, Multi: q.Multi})
	}
	return row
}

// laneRole is a lane agent's role class: drive when cfg names it that lane's drive agent, a worker otherwise.
func laneRole(cfg *config.Config, l view.Lane) string {
	if cfg != nil {
		if info, ok := cfg.AgentLookup(l.Agent, ""); ok {
			return wire.RoleClass(info.Role)
		}
	}
	return wire.RoleWorker
}

// laneAge is the lane agent's pane status age as serve saw it (0: no entry in the read).
func laneAge(v view.Project, l view.Lane) int64 {
	for _, a := range v.Agents {
		if a.Name == l.Agent && a.Lane == l.Name {
			return a.Age
		}
	}
	for _, a := range v.Agents {
		if a.Name == l.Agent {
			return a.Age
		}
	}
	return 0
}

// agentWait is agent's wait on the owner as serve shipped it ("" when none): the row's field, and its since and why.
func agentWait(v view.Project, agent string) (string, int64, string) {
	for _, a := range v.Agents {
		if a.Name == agent && a.Waits != nil {
			return waitOwner, a.Waits.Since, a.Waits.Why
		}
	}
	return "", 0, ""
}

// agentAsked is how agent's last posted question ended as serve shipped it (nil: none in wire.AskedFor).
func agentAsked(v view.Project, agent string) *wire.QuestionEnd {
	for _, a := range v.Agents {
		if a.Name == agent && a.Asked != nil {
			return a.Asked
		}
	}
	return nil
}
