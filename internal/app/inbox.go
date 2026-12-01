// inbox.go: an agent session's inbox registration (its hooks' inbox request), recorded for the agent's current
// session (lines to the lead, the SessionStart hook's record).
package app

import (
	"errors"
	"fmt"

	"obor/internal/app/wire"
	"obor/internal/project"
)

// inboxCall is an agent session's inbox registration (wire.InboxReq; its SessionStart, UserPromptSubmit and Stop
// hooks send it before anything else they ask): its record, recorded under the slot the config gives the agent now,
// its Session the request's (the session that runs the hook), else the session serve holds as the agent's current,
// else the stored record's. Written only when the stored record is missing or differs: an identical record keeps its
// refused mark (a refused dial stays refused, so the lead's hooks still take its lines), unless Began (a fresh
// session's SessionStart). A registration that is not a SessionStart's never takes a live record from another
// session (a late hook of an older session of the same agent keeps its lines): a SessionStart's does, and a dead or
// refused record is replaced as any other. It is the same fact a SessionStart hook writes (project.Inbox, no event
// fact), so a replay and Options.Inboxed need no change. Reply: RECORDED <slot>, UNCHANGED <slot>, or
// KEPT <slot>: live session <session>. Refused: no agent, no served project at Root, an agent the config gives no
// slot, a record with neither a socket nor the kind's own send.
func (a *App) inboxCall(c wire.InboxReq) (string, error) {
	if c.Agent == "" {
		return "", errors.New(wire.MethodInbox + ": no agent")
	}
	in := c.Record
	if in.Socket == "" && !in.Sends {
		return "", fmt.Errorf("%s: %s's record names no socket", wire.MethodInbox, c.Agent)
	}
	a.mu.Lock()
	p := a.projAt(c.Root)
	session := c.Session
	if p != nil && session == "" {
		if s, ok := p.session(c.Agent); ok {
			session = s.ID
		}
	}
	a.mu.Unlock()
	if p == nil {
		return "", fmt.Errorf("%s: no served project at %s", wire.MethodInbox, c.Root)
	}
	cfg, err := p.cfgNow() // the call's one read of the config
	if err != nil {
		return "", fmt.Errorf("%s: %v", wire.MethodInbox, err)
	}
	slot := project.AgentSlot(cfg, c.Agent)
	if slot == "" {
		return "", fmt.Errorf("%s: %s holds no slot of %s's config", wire.MethodInbox, c.Agent, p.name)
	}
	in.Session, in.Refused = session, ""
	if old, err := project.ReadInbox(cfg, slot); err == nil {
		if in.Session == "" {
			in.Session = old.Session
		}
		if old.Same(in) && (old.Refused == "" || !c.Began) {
			return "UNCHANGED " + slot, nil
		}
		// A hook that is not a SessionStart's does not take a live record from another session: the session holding
		// it keeps the agent's lines, however late the other session's hook runs.
		if !c.Began && old.Live() && old.Session != "" && old.Session != in.Session {
			return "KEPT " + slot + ": live session " + old.Session, nil
		}
	}
	if err := project.WriteInbox(cfg, slot, in); err != nil {
		return "", fmt.Errorf("%s: %s's record not written: %v", wire.MethodInbox, slot, err)
	}
	return "RECORDED " + slot, nil
}
