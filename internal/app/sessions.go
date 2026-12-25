package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/app/port"
	"obor/internal/app/wire"
	"obor/internal/version"

	"obor/internal/store"
)

// An agent's sessions: obor records each session an agent starts itself, as fact session{agent, kind, id,
// transcript, scratch, pane, lane, task, started} on task key store.SessionTask, one per (agent, id); the history stays (the
// UI's list), the agent's current session is its newest (the fold's Current). The sources, per kind:
//   - Claude: launch records the id it chose before the start (--session-id), and the SessionStart hook
//     confirms it with its transcript_path and scratchpad_dir (a different id is the session's, recorded with one log line; serve
//     down: the session is not recorded, said on the hook's log line);
//   - Codex: launch, after a fresh start, reads the rollout the started agent's process holds open (its first
//     line's session_meta) and reports it (in serve after the start returned: its own goroutine);
//   - OpenCode: none yet; the session request is kind-neutral, and its plugin is to send it;
//   - every kind: launch, after a resumed start, the session it resumed or adopted (herdr's live one), with the start's
//     kind and pane: an adopted one becomes the agent's current session (agy fires no SessionStart on a resume).
//
// herdr's agent_session is a cross-check only: the identity (registry.go, package identity) and launch's resume read the recorded
// session first, and a herdr value that differs from a record of the start's kind is logged, not adopted; launch
// adopts herdr's only with no record of the start's kind, and a kind whose sessions obor names itself never adopts it,
// not even with no record.

// refusedMark is in the error of a session request serve refused because another agent holds the session.
const refusedMark = "session already held by "

// sessionCall answers the socket's session request: fact session, once per (agent, id) — a repeat (a resume, a second
// report of one session) records nothing and gets the same reply, except the confirmation of a session obor chose
// before its start, which fills in its transcript and scratch folder, and a report of a confirmed session with another
// transcript or scratch path (a resumed session in a new file or scratch folder: the latest report's path is the
// session's), which moves it. One session id belongs to one agent: an id that is another agent's current session is
// refused, nothing recorded, the two agents logged.
func (a *App) sessionCall(c wire.SessionReq) (string, error) {
	if c.Session == nil || c.Session.Agent == "" || c.Session.ID == "" {
		return "", errors.New(wire.MethodSession + ": the agent and the session id are required")
	}
	s := *c.Session
	reply := "SESSION " + s.Agent + " " + s.ID
	a.mu.Lock() // the check and its record are one section: two reports of one session record one fact
	defer a.mu.Unlock()
	p := a.projAt(c.Root)
	if p == nil {
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodSession, c.Root)
	}
	// A confirmed session's later report: a repeat (no path, the same ones, or an id another agent holds now) records
	// nothing; a new transcript or scratch path (a resumed session in a new file or folder) is recorded, the latest
	// report's path.
	if was, ok := p.folded.sessions.SessionOf(s.Agent, s.ID); ok && (was.Transcript != "" || was.Scratch != "") {
		movedTranscript := s.Transcript != "" && s.Transcript != was.Transcript
		movedScratch := s.Scratch != "" && s.Scratch != was.Scratch
		if (!movedTranscript && !movedScratch) || p.holder(s.Agent, s.ID) != "" {
			return reply, nil
		}
		if s.Started == 0 {
			s.Started = a.opt.Now().Unix()
		}
		if !a.recordLocked(p, event.Record{Task: store.SessionTask, Step: store.StepSession, Kind: event.KindFact}, s) {
			return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodSession, p.name)
		}
		if movedTranscript {
			a.logf("%s: %s's session %s runs in %s now, not %s: its transcript is moved", p.name, s.Agent, s.ID,
				s.Transcript, was.Transcript)
		}
		if movedScratch {
			a.logf("%s: %s's session %s has scratch %s now, not %s: its scratch path is moved", p.name, s.Agent, s.ID,
				s.Scratch, was.Scratch)
		}
		return reply, nil
	}
	if holder := p.holder(s.Agent, s.ID); holder != "" {
		a.logf("%s: %s's session %s refused: it is %s's current session", p.name, s.Agent, s.ID, holder)
		return "", fmt.Errorf("%s: %s%s (%s's report refused)", wire.MethodSession, refusedMark, holder, s.Agent)
	}
	// The session obor chose for the agent before its start (no transcript yet) is not what the session runs as: the
	// reporting session's id wins, said once (a start Claude ran with another id than obor gave it).
	cur, _ := p.session(s.Agent)
	replaced := cur.Agent != "" && cur.ID != s.ID && cur.Transcript == ""
	if s.Started == 0 {
		s.Started = a.opt.Now().Unix()
	}
	if !a.recordLocked(p, event.Record{Task: store.SessionTask, Step: store.StepSession, Kind: event.KindFact}, s) {
		return "", fmt.Errorf("%s: the event log of %s refused it", wire.MethodSession, p.name)
	}
	if replaced {
		a.logf("%s: %s runs session %s, not %s (the id obor chose): the reported session is recorded", p.name, s.Agent,
			s.ID, cur.ID)
	}
	return reply, nil
}

// Sessions is agent's current session in the served project at root (ok false: none recorded, or no such project):
// the fold serve holds, for the launchers serve itself runs (Launcher.Sessions).
func (a *App) Sessions(root, agent string) (store.Session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.projAt(root)
	if p == nil {
		return store.Session{}, false
	}
	return p.session(agent)
}

// Report records s in the served project at root as the session request does, for the launchers serve itself runs
// (Launcher.Report): a session began, so the agent's skew entry ends as a request's would end it.
func (a *App) Report(root string, s store.Session) error {
	req := wire.SessionRequest(root, s)
	req.Env().Version = version.Version
	a.noteSkew(wire.MethodSession, req.Envelope)
	_, err := a.sessionCall(*req)
	return err
}

// foldSession folds r, a session fact, when the ownership rule admits it (one session id belongs to one agent; a
// log that holds a duplicate has one owner on replay, the earlier — except the confirmation of the id obor chose,
// which takes its record's place with the transcript and scratch it reports, and a later transcript or scratch of a
// confirmed session, which moves its record's). The fold keeps its index, so a replay
// is one pass over the log, not one rebuild per fact.
func (p *proj) foldSession(r event.Record) {
	if r.Task != store.SessionTask || r.Kind != event.KindFact || r.Step != store.StepSession {
		return
	}
	var s store.Session
	if json.Unmarshal(r.Data, &s) == nil {
		p.folded.sessions.Add(s)
	}
}

// holder is the agent other than agent whose current session is id ("": none; under mu).
func (p *proj) holder(agent, id string) string { return p.folded.sessions.Holder(agent, id) }

// session is agent's current session in p (under mu; ok false: none recorded).
func (p *proj) session(agent string) (store.Session, bool) {
	return p.folded.sessions.Current(agent)
}

// transcript is the recorded transcript of pane's agent (under mu): its current session's ("": none recorded; the
// reader then takes the one herdr's session names).
func (a *App) transcript(p *proj, pane port.Pane) string {
	agent, ok := p.reg.WhoIs(pane)
	if !ok {
		return ""
	}
	s, _ := p.session(agent)
	return s.Transcript
}

// lastTurn is the last turn the transcript of w's agent records, w its pane as whereIs resolved it and its kind one
// whose turns are read (zero: not identified, another kind, or the transcript cannot be read). The transcript is read
// outside mu.
func (a *App) lastTurn(p *proj, w Where) agents.Turn {
	a.mu.Lock()
	read, transcript := w.State == Identified && p.turnsRead(w.Pane.Agent), ""
	if read {
		transcript = a.transcript(p, w.Pane)
	}
	a.mu.Unlock()
	if !read {
		return agents.Turn{}
	}
	t, ok := a.activity.Turn(p.kind(w.Pane.Agent), w.Pane, transcript)
	if !ok {
		return agents.Turn{}
	}
	return t
}
