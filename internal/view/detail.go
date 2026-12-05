package view

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"obor/internal/app/describe"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/store"
)

// Detail is one project's drill-down reads, for the API of `obor web` and for `obor spec show --report`: the project's
// root (its store, read-only, is opened per read; the sessions' transcripts) and its view (serve's live bits: a task's
// state, a needs-you's answer commands; serve down: none). The store alone answers the rest: a task's spec, report,
// gate, records and jobs; an agent's sessions, briefs, lines and jobs; a job's text, which is a prompts row.
type Detail struct {
	Root    string
	Project Project
}

// TaskDetail is one task's page: the view's Task (where it is: a lane freed since — the task merged — its
// newest dispatch's lane and agent), its spec, the report it was last submitted with, its last gate, its needs-you,
// its records newest first and the prompts of its jobs.
type TaskDetail struct {
	Task
	DispatchedAt int64        `json:"dispatched_at,omitempty"` // the lane row's dispatch (epoch seconds)
	Spec         string       `json:"spec,omitempty"`          // the current rev's text
	GatedRev     int          `json:"gated_rev,omitempty"`     // the rev the last gate checked
	Report       string       `json:"report,omitempty"`        // the last submission's report
	GateLine     string       `json:"gate_line,omitempty"`     // the last gate's result line
	GatePass     bool         `json:"gate_pass,omitempty"`     // the last gate's pass: its outcome is green (the page reads this, never the line's wording)
	NeedsYou     []NeedsYou   `json:"needs_you"`
	Records      []TaskRecord `json:"records"` // newest first
	Jobs         []Prompt     `json:"jobs"`    // the task's job prompts, newest first
}

// Report is a task's latest submission that carries a report: its text and the attempt and time it was given. A done
// file's submission carries none, so such a record never hides the task_done report before it.
type Report struct {
	Task    string
	Attempt int
	At      string // the submission's time (RFC 3339)
	Text    string
}

// ReportAnswer is a task's report answer: the latest submission that carries a report (Report, Has), or, when it has
// none, the end the same records carry. Ended is the terminal step, merged or dropped ("" — not ended); Merged is the
// merge commit's abbreviated sha ("" when not merged, or the merge happened outside obor serve), EndedOn the
// terminal record's date (YYYY-MM-DD) and Pruned whether that end is older than the log's event.Retention (the prune
// could have deleted a report, so the records cannot tell a pruned report from one never submitted).
type ReportAnswer struct {
	Report
	Has     bool
	Ended   string
	Merged  string
	EndedOn string
	Pruned  bool
}

// TaskRecord is one record of a task's timeline: its seq, time, step and kind, the worded line when the view words
// it (an intent or a result the event list does not show has none), a gate's outcome (green, red …; the
// page reads it, never the line's wording), and a gate's pass (the outcome as the page's yes or no).
type TaskRecord struct {
	Seq     int64  `json:"seq"`
	TS      string `json:"ts"`
	Step    string `json:"step"`
	Kind    string `json:"kind"`
	Line    string `json:"line,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Pass    bool   `json:"pass,omitempty"`
}

// Prompt is one row of the prompts table as a page shows it: what serve sent an agent, the job id (jobs only),
// the task (a job's), the kind (job, brief or start), when, and its text.
type Prompt struct {
	Seq   int64  `json:"seq"`
	Kind  string `json:"kind"`
	Job   string `json:"job,omitempty"`
	Task  string `json:"task,omitempty"`
	Agent string `json:"agent"`
	TS    string `json:"ts"`
	Text  string `json:"text"`
}

// AgentDetail is one agent's page: what serve sees it on now (status, lane, task), the sessions obor recorded for it (a transcript path and its last write, never the
// contents), the briefs and lines it was sent, the jobs it was given, with their text, and the owner's sends to it.
type AgentDetail struct {
	Agent    string         `json:"agent"`
	Status   string         `json:"status,omitempty"` // its pane's status as serve sees it, or its role row's "stopped" ("" : no pane)
	Lane     string         `json:"lane,omitempty"`   // the lane serve sees it in
	Task     string         `json:"task,omitempty"`   // the task serve sees it on now
	Sessions []AgentSession `json:"sessions"`         // newest first
	Briefs   []Prompt       `json:"briefs"`           // newest first
	Lines    []AgentLine    `json:"lines"`            // newest first
	Jobs     []Prompt       `json:"jobs"`             // newest first
	Sent     []Sent         `json:"sent"`             // the owner's sends, newest first
	// Background is its long-running background processes (Project.AgentBackground).
	Background []Background `json:"background,omitempty"`
}

// The verbs of Sent: the owner's prompt typed into an agent's pane, the interrupt of its turn, the resume of its
// task delivered to it, the answer at the dialog it waits at, and the start of it stopped.
const (
	SentPrompt    = "prompt"
	SentInterrupt = "interrupt"
	SentResume    = "resume"
	SentAnswer    = "answer"
	SentStart     = "start"
)

// Sent is one of the owner's sends to an agent, as its page lists them: the fact's time, the verb (prompt, interrupt,
// resume, answer or start), the text's length (0: no text), an answer's keys in order, whether a start was fresh,
// where it was sent from (cli or web), the call id, serve's reply and the text while its prompts row lives (an owner
// prompt's only: the table keeps rows 3 days, the fact 30; an answer's text is never kept).
type Sent struct {
	TS     string   `json:"ts"`
	Verb   string   `json:"verb"`
	Len    int      `json:"len,omitempty"`
	Keys   []string `json:"keys,omitempty"`
	Fresh  bool     `json:"fresh,omitempty"`
	Source string   `json:"source,omitempty"`
	Call   string   `json:"call,omitempty"`
	Reply  string   `json:"reply,omitempty"`
	Text   string   `json:"text,omitempty"`
}

// AgentSession is one recorded session of an agent (store.Session, the one session shape) and when its transcript was
// last written (LastWrite, epoch seconds; 0: no transcript, or it cannot be read).
type AgentSession struct {
	store.Session
	LastWrite int64 `json:"last_write,omitempty"`
}

// AgentLine is one line posted to an agent (a message fact): its seq, time, who sent it and the line.
type AgentLine struct {
	Seq  int64  `json:"seq"`
	TS   string `json:"ts"`
	From string `json:"from,omitempty"`
	Line string `json:"line"`
}

// The detail pages read at most these many rows each (a page, not a dump).
const (
	detailRecords = 200
	detailLines   = 100
	detailPrompts = 50
	detailSends   = 50
)

// Task is task's page: ok false when the project knows no such task (no record, spec, lane row, needs-you or prompt).
func (d Detail) Task(task string) (TaskDetail, bool) {
	if task == "" {
		return TaskDetail{}, false
	}
	vt, found := d.Project.Tasks[task]
	vt.Task = task
	t := TaskDetail{Task: vt, NeedsYou: []NeedsYou{}, Records: []TaskRecord{}, Jobs: []Prompt{}}
	for _, n := range d.Project.NeedsYou {
		if n.Task == task {
			t.NeedsYou, found = append(t.NeedsYou, n), true
		}
	}
	db, close := storeAt(d.Root)
	defer close()
	if db == nil {
		return t, found
	}
	if row, ok, err := store.ReadSpec(db, task); err == nil && ok {
		t.Spec, found = row.Text, true
	}
	if rows, err := store.ReadLanes(db); err == nil {
		for _, r := range rows {
			if r.Task != task {
				continue
			}
			found = true
			t.DispatchedAt = r.DispatchedAt
			if t.Lane == "" {
				t.Lane = r.Lane
			}
		}
	}
	recs, err := event.RecordsOf(db, task, detailRecords)
	if err != nil {
		return t, found
	}
	if a := reportAnswer(recs, time.Now()); a.Has {
		t.Report = a.Text
	}
	reached := -1
	for _, r := range recs { // newest first: the last submission and gate win
		d := describe.Describe(r)
		t.Records, found = append(t.Records, TaskRecord{Seq: r.Seq, TS: r.TS, Step: r.Step, Kind: r.Kind, Line: d.Line,
			Outcome: d.Outcome, Pass: d.Kind == describe.KindGate && d.Outcome == port.OutcomeGreen}), true
		reached = max(reached, recordStep(r, d))
		base, _ := event.StepN(r.Step)
		switch {
		case r.Kind == event.KindResult && base == event.StepGate && t.GateLine == "":
			t.GateLine, t.GatedRev, t.GatePass = d.Text, d.SpecRev, d.Outcome == port.OutcomeGreen
		case r.Kind == event.KindFact && r.Step == event.StepDispatched && t.Lane == "" && t.Agent == "":
			// The lane was freed (the task merged, its row cleared): where its newest dispatch put it.
			t.Lane, t.Agent = d.Lane, d.Agent
		}
	}
	if t.Step == nil && reached >= 0 { // needs-you, held or ended: its phase places it on none, its records do
		t.Step = &reached
	}
	if rows, err := store.ReadPrompts(db, store.PromptQuery{Task: task}, detailPrompts); err == nil {
		for _, r := range rows {
			if r.Kind != store.PromptJob {
				continue
			}
			t.Jobs, found = append(t.Jobs, promptOf(r)), true
		}
	}
	return t, found
}

// Agent is agent's page: ok false when nothing records the agent (no role row, session, prompt, send or line).
func (d Detail) Agent(agent string) (AgentDetail, bool) {
	a := AgentDetail{Agent: agent, Sessions: []AgentSession{}, Briefs: []Prompt{}, Lines: []AgentLine{},
		Jobs: []Prompt{}, Sent: []Sent{}}
	if agent == "" {
		return AgentDetail{}, false
	}
	found := false
	a.Background = d.Project.AgentBackground(agent)
	for _, s := range d.Project.Agents {
		if s.Name == agent {
			a.Status, a.Lane, a.Task, found = s.Status, s.Lane, s.Task, true
		}
	}
	// A role agent on no lane is in the roles, not the agents: its page is still a page (stopped when serve stopped it,
	// no pane when nothing runs it), and an active agent's status, lane and task keep precedence.
	for _, r := range d.Project.Roles {
		if r.Agent != agent {
			continue
		}
		found = true
		if a.Status == "" {
			a.Status = r.Status
		}
	}
	if d.Root != "" {
		if ss, err := store.ReadSessionsAt(d.Root); err == nil {
			for i := len(ss) - 1; i >= 0; i-- { // newest first
				s := ss[i]
				if s.Agent != agent {
					continue
				}
				found = true
				a.Sessions = append(a.Sessions, sessionOf(s))
			}
		}
	}
	db, close := storeAt(d.Root)
	defer close()
	if db == nil {
		return a, found
	}
	sentText := map[int64]string{}
	if rows, err := store.ReadPrompts(db, store.PromptQuery{Agent: agent}, detailPrompts); err == nil {
		for _, r := range rows {
			found = true
			switch r.Kind {
			case store.PromptJob:
				a.Jobs = append(a.Jobs, promptOf(r))
			case store.PromptBrief:
				a.Briefs = append(a.Briefs, promptOf(r))
			}
		}
	}
	if recs, err := event.SendsTo(db, agent, detailSends); err == nil {
		var seqs []int64
		for _, r := range recs {
			if r.Step == event.StepOwnerPrompt {
				seqs = append(seqs, r.Seq)
			}
		}
		// The sends' prompt rows are read by the send facts' seqs: newer jobs and briefs do not push an owner prompt
		// still inside its keep out of the text read. A failed read keeps the sends, with their lengths and no text.
		sentText, _ = store.PromptTexts(db, store.PromptOwner, seqs)
		for _, r := range recs {
			if s, ok := sentOf(r, sentText[r.Seq]); ok {
				a.Sent, found = append(a.Sent, s), true
			}
		}
	}
	if lines, err := agentLines(db, agent, detailLines); err == nil && len(lines) > 0 {
		a.Lines, found = lines, true
	}
	return a, found
}

// Job is the prompt a job was sent (a prompts row with that id): ok false when there is none.
func (d Detail) Job(job string) (Prompt, bool) {
	if job == "" {
		return Prompt{}, false
	}
	db, close := storeAt(d.Root)
	defer close()
	if db == nil {
		return Prompt{}, false
	}
	rows, err := store.ReadPrompts(db, store.PromptQuery{Job: job}, 1)
	if err != nil || len(rows) == 0 {
		return Prompt{}, false
	}
	return promptOf(rows[0]), true
}

// LatestReport is task's report answer read at now, read-only from the same records the task page reads: its latest
// submission that carries a report, or, when none is left, the task's end (merged or dropped), marked pruned when the
// end is older than event.Retention. An error is a store or its records that could not be read (never "no report",
// which is an answer with nothing in it).
func (d Detail) LatestReport(task string, now time.Time) (ReportAnswer, error) {
	if task == "" {
		return ReportAnswer{}, nil
	}
	db, err := store.OpenAt(d.Root)
	switch {
	case err != nil:
		return ReportAnswer{}, err
	case db == nil:
		return ReportAnswer{}, fmt.Errorf("no store for %s at %s", task, d.Root)
	}
	defer db.Close()
	recs, err := event.RecordsOf(db, task, detailRecords)
	if err != nil {
		return ReportAnswer{}, err
	}
	return reportAnswer(recs, now), nil
}

// reportAnswer is recs' (newest first) report answer at now: the newest submission that carries a report; else the
// task's end, the newest dispatch opening it again. A drop of a task the log never dispatched is revived by a spec.set
// of a later rev (foldSpecSet), so it answers as open too. An end before now less event.Retention is pruned: the prune
// could have deleted the report, and nothing left says whether there ever was one.
func reportAnswer(recs []event.Record, now time.Time) ReportAnswer {
	if r, ok := latestReport(recs); ok {
		return ReportAnswer{Report: r, Has: true}
	}
	var a ReportAnswer
	specRev := 0
	for _, r := range recs {
		if r.Kind != event.KindFact {
			continue
		}
		switch r.Step {
		case event.StepSpecSet:
			if s, ok := event.SpecSetOf(r); ok {
				specRev = max(specRev, event.SpecSetRev(s.Reply))
			}
		case event.StepDispatched:
			return a
		case event.StepMerged, event.StepDropped:
			if r.Step == event.StepDropped && r.Fact().Rev > 0 && specRev > r.Fact().Rev {
				return a
			}
			end := event.RecordTime(r)
			a.Ended, a.EndedOn = r.Step, end.Format("2006-01-02")
			a.Pruned = end.Before(now.Add(-event.Retention))
			if m, ok := event.MergeOf(r); ok {
				a.Merged = m.SHA[:min(7, len(m.SHA))]
			}
			return a
		}
	}
	return a
}

// latestReport is the newest submission in recs (newest first) whose report is not empty: its report with that
// record's attempt and time.
func latestReport(recs []event.Record) (Report, bool) {
	for _, r := range recs {
		if r.Kind != event.KindFact || r.Step != event.StepSubmitted {
			continue
		}
		if text := describe.Describe(r).Report; text != "" {
			return Report{Task: r.Task, Attempt: r.Attempt, At: r.TS, Text: text}, true
		}
	}
	return Report{}, false
}

// recordStep is the step record r (described as d) shows its task reached (wire.TaskStep*; -1: none): the dispatch,
// the job fetched or a sendback (working), the submission, a gate (the gate: its lane test or its review next), a
// lane test (red: the gate; green: the review), the review job, an accept or a publish (merging). The merged fact is the page's own "every step done".
func recordStep(r event.Record, d describe.Described) int {
	base, _ := event.StepN(r.Step)
	method, _, _ := strings.Cut(r.Step, ".")
	switch {
	case r.Kind == event.KindFact && r.Step == event.StepDispatched:
		return wire.TaskStepDispatched
	case r.Kind == event.KindFact && (r.Step == event.StepDelivered || r.Step == event.StepSendback):
		return wire.TaskStepWorking
	case r.Kind == event.KindFact && r.Step == event.StepSubmitted:
		return wire.TaskStepSubmitted
	case r.Kind != event.KindResult:
		return -1
	case method == wire.MethodAccept || method == event.StepPublish:
		return wire.TaskStepMerging
	case base == event.StepTest && d.Outcome == "green":
		return wire.TaskStepReview
	case base == event.StepGate, base == event.StepTest:
		return wire.TaskStepGate
	case method == event.StepReview:
		return wire.TaskStepReview
	}
	return -1
}

// agentLines is the newest n lines posted to agent, newest first.
func agentLines(db *sql.DB, agent string, n int) ([]AgentLine, error) {
	recs, err := event.MessagesTo(db, agent, n)
	if err != nil {
		return nil, err
	}
	out := []AgentLine{}
	for _, r := range recs {
		d := describe.Describe(r)
		out = append(out, AgentLine{Seq: r.Seq, TS: r.TS, From: d.From, Line: d.Text})
	}
	return out, nil
}

// sessionOf is s as the agent page shows it, with its transcript's last write.
func sessionOf(s store.Session) AgentSession {
	a := AgentSession{Session: s}
	if s.Transcript != "" {
		if fi, err := os.Stat(s.Transcript); err == nil {
			a.LastWrite = fi.ModTime().Unix()
		}
	}
	return a
}

// sentOf is r as an agent's page lists it (ok false: r is no send of this list's kinds): the owner's prompt, the
// interrupt of its turn, the resume served to it, the answer at its dialog (keys and the text's length) or its start,
// with text, its prompts row's text while that row lives.
func sentOf(r event.Record, text string) (Sent, bool) {
	if r.Kind != event.KindFact {
		return Sent{}, false
	}
	s := Sent{TS: r.TS, Text: text}
	switch r.Step {
	case event.StepOwnerPrompt:
		var d event.OwnerPrompt
		if json.Unmarshal(r.Data, &d) != nil {
			return Sent{}, false
		}
		s.Verb, s.Len, s.Source, s.Call, s.Reply = SentPrompt, d.Len, d.Source, d.Call, d.Reply
	case event.StepInterrupted:
		var d event.Interrupted
		if json.Unmarshal(r.Data, &d) != nil {
			return Sent{}, false
		}
		s.Verb, s.Source, s.Call, s.Reply = SentInterrupt, d.Source, d.Call, d.Reply
	case event.StepAnswered:
		var d event.Message
		if json.Unmarshal(r.Data, &d) != nil {
			return Sent{}, false
		}
		s.Verb, s.Len, s.Source, s.Call, s.Reply = SentResume, len(d.Line), d.Source, d.Call, d.Reply
	case event.StepOwnerAnswer:
		var d event.OwnerAnswer
		if json.Unmarshal(r.Data, &d) != nil {
			return Sent{}, false
		}
		s.Verb, s.Len, s.Keys, s.Source, s.Call, s.Reply = SentAnswer, d.Len, d.Keys, d.Source, d.Call, d.Reply
	case event.StepOwnerStart:
		var d event.OwnerStart
		if json.Unmarshal(r.Data, &d) != nil {
			return Sent{}, false
		}
		s.Verb, s.Fresh, s.Source, s.Call, s.Reply = SentStart, d.Fresh, d.Source, d.Call, d.Reply
	default:
		return Sent{}, false
	}
	return s, true
}

// promptOf is r as a page shows it.
func promptOf(r store.PromptRow) Prompt {
	return Prompt{Seq: r.Seq, Kind: r.Kind, Job: r.Job, Task: r.Task, Agent: r.Agent, TS: r.TS, Text: r.Text}
}
