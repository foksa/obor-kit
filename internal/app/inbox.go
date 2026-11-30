// inbox.go: a hook call's inbox record, recorded for the agent's current session (lines to the lead, the SessionStart
// hook's record).
package app

import (
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
)

// hookInbox records a hook call's inbox record (its envelope's Inbox) in the served project: for the agent's current
// session, when the stored record is missing, not live, or differs. It runs before the call's own handler, so a lead's
// lead_lines call sees the healed record and hands no line its inbox can take (the delivery pass posts them).
func (a *App) hookInbox(env wire.Envelope) {
	if env.Inbox == nil || env.Agent == "" {
		return
	}
	a.mu.Lock()
	p := a.projAt(env.Root)
	if p == nil {
		a.mu.Unlock()
		return
	}
	session := ""
	if s, ok := p.session(env.Agent); ok {
		session = s.ID
	}
	a.mu.Unlock()
	cfg, err := p.cfgNow() // the call's one read of the config
	if err != nil {
		return
	}
	a.recordInbox(cfg, env.Agent, session, *env.Inbox)
}

// recordInbox records in as agent's inbox in cfg's project: under the slot the config gives the agent now, its Session
// the hook's own (the session that runs it), else the session serve holds as the agent's current, and only when the
// stored record is missing, not live, or differs (a newer record clears a refused mark). It is the same fact a
// SessionStart hook writes (project.Inbox, no event fact), so a replay and Options.Inboxed need no change. A slot the
// config does not give: nothing.
func (a *App) recordInbox(cfg *config.Config, agent, session string, in project.Inbox) {
	if cfg == nil || (in.Socket == "" && !in.Sends) {
		return
	}
	slot := project.AgentSlot(cfg, agent)
	if slot == "" {
		return
	}
	if in.Session == "" {
		in.Session = session
	}
	in.Refused = ""
	if old, err := project.ReadInbox(cfg, slot); err == nil {
		if in.Session == "" {
			in.Session = old.Session
		}
		if old.Live() && old.Same(in) {
			return
		}
	}
	_ = project.WriteInbox(cfg, slot, in)
}
