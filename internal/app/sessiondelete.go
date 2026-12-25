// sessiondelete.go: serve deletes every session obor started, but the lead's, once it is done with it (owner 12-09:
// sessions fill the CLIs' histories and the disk, and a kept session can be resumed by its CLI's own service).
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/event"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/roles"
	"obor/internal/store"
)

// A session's delete is a rule (rules.go) with an intent and a result: each pass, serve decides from its state
// which recorded sessions nothing of obor resumes any more (sessionDone) and deletes them, each through its kind
// (agents.SessionDeleter: claude's files by id, `codex delete`, `opencode --standalone session delete`,
// `agy conversations clean`, pi's file):
//   - a lane's agent's sessions whose task is merged (its after-merge steps, the worker's stop among them, done) or
//     dropped (its worker's stop and lane.free done), every attempt's: a sendback resumes the session, so an open
//     task keeps it;
//   - a role agent's (integrator, reviewer, deep dive, researcher, designer, advisor, a custom role) current
//     session once it is stopped (its pane at its shell, or gone) with no work open (openWork: a brief not finished,
//     the integrator's open job, the reviewer's open review or verify, which run in the same session);
//   - any agent's session a newer one replaced (a fresh start, a fresh brief, the integrator's per-job session, a
//     new task's start): nothing resumes a session that is not its agent's current one;
//   - never the lead's, a session a pane runs, an agent serve cannot tell (not connected, two panes claim it), an
//     agent the config does not name, or one whose restart runs now (its restart lock held: the stop half of a
//     restart that resumes).
//
// A kind also removes the session's scratch folder (SessionRef.Scratch) when its session record named one; Claude's
// kind renames the folder and starts a detached remover, returning before it is gone (its said says the folder is
// being removed; a crash can leave the renamed folder for a later delete's leftovers). A session shared by two
// records, or a scratch path another live session still names (a resumed or cleared one), passes no scratch path, so
// the folder stays: every delete's intent is folded before its kind runs, so the last record deleted removes a folder
// two deleted sessions share, and a record kept keeps it.
//
// The delete holds the agent's restart lock (project.RestartLock), so a restart waits for it and then finds the
// session deleted: its start is fresh. Its intent (task key store.SessionTask, step store.DeleteStep, data the session
// record) is written before the kind runs and is the decision: every reader skips the session from then on (the
// fold's Delete). The result (store.Deleted) is written once the kind ran; a crash between them leaves the intent
// pending, and the next pass runs that delete again before any other (a session already gone, or a scratch folder
// already renamed, is a delete that succeeded). A kind's failure is the result's warning, said once in serve's log:
// the stop, merge or drop it follows goes on. A kind with no delete call is skipped, said once per serve. Each pass
// deletes for at most deleteBudget, so a long backlog (the sessions recorded before this rule) never holds the merge
// loop.

// ruleSessionDelete is the session delete rule's name: its key in the rule pass.
const ruleSessionDelete = "session.delete"

// deleteBudget is how long one pass's deletes may take before the rest wait for the next pass (one delete always runs).
const deleteBudget = 5 * time.Second

// sessionState is what decides whether obor is done with one recorded session (sessionDone).
type sessionState struct {
	Lead      bool // its agent is the project's lead
	Known     bool // the config names its agent (a role, a lane's)
	Unknown   bool // serve cannot tell whether a pane runs it (not connected to the terminal, two panes claim the agent)
	Live      bool // a pane runs it: its agent identified (its current session), or a pane names the session
	Current   bool // it is its agent's current session (its newest record)
	Lane      bool // its agent is a lane's (a worker, a drive): its sessions end with their task
	TaskEnded bool // its task is merged with its after-merge steps done, or dropped
	OpenWork  bool // its agent, a role agent, has work open (openWork)
}

// sessionDone: nothing of obor resumes the session s describes, and its process is confirmed gone: delete it (under
// its agent's restart lock, so no restart resumes it meanwhile: deleteSession).
func sessionDone(s sessionState) bool {
	switch {
	case s.Lead || !s.Known || s.Unknown || s.Live:
		return false
	case !s.Current: // a newer session replaced it: no start resumes it
		return true
	case s.Lane:
		return s.TaskEnded
	}
	return !s.OpenWork
}

// sessionDeleteRule is the rule: the sessions to delete now (a pending delete first, then each recorded session
// sessionDone admits, oldest first), keyed by their count; its action deletes them (deleteSessions). No Env (the
// owner's environment: the kinds' store paths): no rule.
func sessionDeleteRule(_ context.Context, a *App, p *proj, fx *Loop, _ time.Time) (int64, action, bool) {
	if a.opt.Env == nil || fx == nil {
		return 0, action{}, false
	}
	a.mu.Lock()
	todo := a.sessionsToDelete(p, fx.Cfg)
	a.mu.Unlock()
	if len(todo) == 0 {
		return 0, action{}, false
	}
	return int64(len(todo)), action{call: func(ctx context.Context) error {
		return a.deleteSessions(ctx, p, fx.Cfg, todo)
	}}, true
}

// toDelete is one session the rule deletes: its record, and whether its intent is in the log already (a delete a crash
// cut: it runs whatever the state says now, the decision is made).
type toDelete struct {
	s       store.Session
	pending bool
}

// sessionsToDelete is the sessions to delete now (under mu): every pending delete's, then each live record
// sessionDone admits.
func (a *App) sessionsToDelete(p *proj, cfg *config.Config) []toDelete {
	var out []toDelete
	for _, r := range p.log.OpenIntents() {
		if _, runs := p.exec[r.Key()]; runs || r.Task != store.SessionTask || !strings.HasPrefix(r.Step, store.StepDelete+":") {
			continue
		}
		var s store.Session
		if json.Unmarshal(r.Data, &s) == nil && s.Agent != "" && s.ID != "" {
			out = append(out, toDelete{s: s, pending: true})
		}
	}
	for _, s := range p.folded.sessions.Live() {
		if sessionDone(a.sessionState(p, cfg, s)) {
			out = append(out, toDelete{s: s})
		}
	}
	return out
}

// sessionsLeft is the rule's to-delete count now (under mu; serve's status carries it, so obor stop waits on it
// before it takes serve down): the sessions it would delete (sessionsToDelete) and the deletes whose effect runs now.
// 0 where the rule does not run (no Env, a project that does not merge).
func (a *App) sessionsLeft(p *proj, cfg *config.Config) int {
	if a.opt.Env == nil || !p.merging {
		return 0
	}
	n := len(a.sessionsToDelete(p, cfg))
	for k := range p.exec {
		if k.Task == store.SessionTask && strings.HasPrefix(k.Step, store.StepDelete+":") {
			n++
		}
	}
	return n
}

// sessionState is what serve knows of s now (under mu).
func (a *App) sessionState(p *proj, cfg *config.Config, s store.Session) sessionState {
	st := sessionState{Lead: s.Agent == p.out.Lead()}
	if cfg != nil {
		if info, ok := cfg.AgentLookup(s.Agent, ""); ok {
			st.Known, st.Lead = true, st.Lead || info.Role == "lead"
			st.Lane = info.Lane != "" || roles.LaneBound(info.Role)
			st.OpenWork = !st.Lane && p.openWork(s.Agent, info.Role)
		}
	}
	cur, ok := p.folded.sessions.Current(s.Agent)
	st.Current = ok && cur.ID == s.ID
	st.TaskEnded = s.Task != "" && p.taskEnded(s.Task)
	if !a.connected {
		st.Unknown = true
		return st
	}
	w := a.whereIs(p, s.Agent)
	switch {
	case w.State == Ambiguous:
		st.Unknown = true
	case w.State == Identified && st.Current:
		st.Live = true
	}
	for _, o := range a.obs {
		if o.pane.Agent == "" || a.projectOf(o.pane) != p {
			continue
		}
		if sameSession(o.pane.Session, s.ID) || s.Transcript != "" && o.pane.Transcript == s.Transcript ||
			st.Current && o.pane.Label == s.Agent {
			st.Live = true
		}
	}
	return st
}

// deleteSessions deletes todo in order within deleteBudget (one always runs): a session whose agent's restart lock is
// held waits for a later pass, and a new one is decided again under that lock (the snapshot may have moved since the
// rule's read). Only a log that refuses a record is the action's error.
func (a *App) deleteSessions(ctx context.Context, p *proj, cfg *config.Config, todo []toDelete) error {
	start := a.opt.Now()
	for i, d := range todo {
		if ctx.Err() != nil {
			return nil
		}
		if i > 0 && a.opt.Now().Sub(start) >= deleteBudget {
			return nil
		}
		if err := a.deleteSession(ctx, p, cfg, d); err != nil {
			return err
		}
	}
	return nil
}

// deleteSession deletes d's session under its agent's restart lock (held: no delete now, nothing said).
func (a *App) deleteSession(ctx context.Context, p *proj, cfg *config.Config, d toDelete) error {
	s := d.s
	kind, ok := p.kinds().Lookup(s.Kind)
	if !ok && !d.pending {
		return nil // a kind the config no longer has: nothing can delete it
	}
	del, can := agents.SessionDeleter(nil), false
	if ok {
		del, can = agents.SessionDeleterOf(kind)
	}
	if !can && !d.pending {
		a.mu.Lock()
		said := p.noDelete[s.Kind]
		if p.noDelete == nil {
			p.noDelete = map[string]bool{}
		}
		p.noDelete[s.Kind] = true
		a.mu.Unlock()
		if !said {
			a.logf("%s: kind %s has no session delete: its sessions stay (%s %s first)", p.name, s.Kind, s.Agent, s.ID)
		}
		return nil
	}
	lock := project.RestartLock(p.root, s.Lane, s.Agent)
	got, err := lock.Try()
	if err != nil || !got {
		return nil // a restart runs now (or the lock cannot be taken): a later pass decides again
	}
	defer lock.Unlock()
	if !d.pending {
		a.mu.Lock()
		done := sessionDone(a.sessionState(p, cfg, s)) && !p.folded.sessions.Deleted(s.Agent, s.ID)
		a.mu.Unlock()
		if !done {
			return nil
		}
	}
	in := event.Intent{Key: event.Key{Task: store.SessionTask, Step: store.DeleteStep(s.Agent, s.ID)},
		Class: event.ClassDelete, Data: s}
	_, err = a.do(ctx, p, in, func(ctx context.Context) (any, error) {
		if !can {
			return store.Deleted{Warning: "kind " + s.Kind + " has no session delete"}, nil
		}
		scratch := s.Scratch
		if scratch != "" {
			a.mu.Lock()
			for _, o := range p.folded.sessions.Live() {
				if o.Scratch == scratch || o.ID == s.ID {
					scratch = ""
					break
				}
			}
			a.mu.Unlock()
		}
		said, err := del.DeleteSession(a.opt.Env, agents.SessionRef{ID: s.ID, Transcript: s.Transcript, Scratch: scratch})
		if ctx.Err() != nil {
			return nil, ctx.Err() // serve stops: the intent stays pending, the next serve runs it again
		}
		if err != nil {
			a.logf("%s: session delete of %s (%s %s) failed: %v (obor is done with it: its files may stay)", p.name,
				s.Agent, s.Kind, s.ID, err)
			return store.Deleted{Warning: err.Error()}, nil
		}
		a.logf("%s: deleted session %s of %s (%s): %s", p.name, s.ID, s.Agent, s.Kind, said)
		return store.Deleted{Said: said}, nil
	})
	if err != nil && ctx.Err() == nil {
		return fmt.Errorf("session delete of %s (%s): %w", s.Agent, s.ID, err)
	}
	return nil
}

// foldSessionDelete folds a session delete's intent: from it on the session is deleted for every reader (the result
// adds nothing a reader reads).
func (p *proj) foldSessionDelete(r event.Record) {
	if r.Task != store.SessionTask || r.Kind != event.KindIntent || !strings.HasPrefix(r.Step, store.StepDelete+":") {
		return
	}
	var s store.Session
	if json.Unmarshal(r.Data, &s) == nil {
		p.folded.sessions.Delete(s.Agent, s.ID)
	}
}
