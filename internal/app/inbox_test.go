package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// liveRecord is Options.Inboxed as cmd/obor wires it: the project's record for the agent's slot, live.
func liveRecord(t *testing.T, root string) func(string) (string, bool) {
	t.Helper()
	return func(agent string) (string, bool) {
		cfg, err := config.Load(root)
		if err != nil {
			return "", false
		}
		return project.InboxLive(cfg, agent)
	}
}

// socketFile makes a path that exists and names a socket (project.Inbox.Live stats it): a session whose socket is there.
func socketFile(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A lead whose session has no inbox record heals at its next hook call: the record is written for the session serve
// holds (the same fact a SessionStart writes), leadLines says inbox, and the held line is posted. A hook with the same
// record writes nothing new (the file stays the one it was), and a role agent's hook records its lane's slot likewise.
func TestHookCallRecordsALostInbox(t *testing.T) {
	t.Parallel()
	now := time.Now()
	root := lineRoot(t)
	// One lane: a worker's hook records its lane's slot (project.InboxSlot) as a lane agent's does.
	if err := os.WriteFile(filepath.Join(root, ".obor", "config.json"), []byte(
		`{"version":2,"project":{"name":"proj","agent_prefix":"pj"},"lanes":{"count":1},`+
			`"agents":{"roles":{"integrator":"","reviewer":""}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	a, p := lineApp(t, root, &now)
	a.opt.Inboxed = liveRecord(t, p.root)
	if _, err := a.sessionCall(*wire.SessionRequest(p.root, store.Session{Agent: "pj-lead", Kind: "claude", ID: "s1",
		Pane: "w:lead", Source: "SessionStart hook"})); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(p.root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := project.ReadInbox(cfg, "lead"); err == nil {
		t.Fatal("precondition: pj-lead has an inbox record")
	}
	if mode, _ := a.leadLines(p); mode != agents.LinesHooks {
		t.Fatalf("precondition: leadLines = %q; want its hooks", mode)
	}
	if _, err := a.sendCall(wire.SendReq{Envelope: wire.Envelope{Root: p.root, CallID: "s1", Role: "lead"}, From: "other",
		Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	if q := p.out.Queued(); len(q) != 1 {
		t.Fatalf("precondition: %d lines queued, want the lead's one", len(q))
	}

	sock := socketFile(t, t.TempDir(), "lead.sock")
	ms := ServeMem(t, a)
	// The lead's next prompt hook names its session's inbox: serve records it before the call, whose ask is then
	// refused (its inbox takes the lines).
	_, _ = ms.Call(t, &wire.LeadLinesReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-lead", Role: "lead",
		CallID: "h1", Inbox: &project.Inbox{Socket: sock}}})
	in, err := project.ReadInbox(cfg, "lead")
	if err != nil {
		t.Fatalf("the hook call recorded no inbox: %v", err)
	}
	if in.Socket != sock || in.Session != "s1" {
		t.Errorf("record %+v; want the socket and the session serve holds (s1)", in)
	}
	if mode, _ := a.leadLines(p); mode != agents.LinesInbox {
		t.Errorf("leadLines after the hook call = %q; want its inbox", mode)
	}
	posts := &inboxSpy{}
	a.deliver(context.Background(), p, withAppCfg(a, &Loop{Prompter: &FakeAgents{}, Inbox: posts}))
	if len(posts.calls) != 1 || len(p.out.Queued()) != 0 {
		t.Errorf("posted %q, %d queued; want the held line posted once", posts.calls, len(p.out.Queued()))
	}

	// The Stop hook with the same record: nothing new is written (a hook that names the record it already has).
	before, err := os.Stat(project.InboxFile(p.root, "lead"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = ms.Call(t, &wire.LeadLinesReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-lead", Role: "lead",
		CallID: "h2", Inbox: &project.Inbox{Socket: sock}}})
	after, err := os.Stat(project.InboxFile(p.root, "lead"))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("a hook with the same record rewrote it")
	}

	// A role agent's hook records its lane's slot: the same fact, for its own session.
	workerSock := socketFile(t, t.TempDir(), "worker.sock")
	_, _ = ms.Call(t, &wire.TurnReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-l-01", Role: "worker",
		CallID: "t1", Inbox: &project.Inbox{Socket: workerSock, Session: "w1"}}, Lane: "L-01"})
	in, err = project.ReadInbox(cfg, "L-01")
	if err != nil {
		t.Fatalf("the worker's hook call recorded no inbox: %v", err)
	}
	if in.Socket != workerSock || in.Session != "w1" {
		t.Errorf("worker record %+v; want its socket and the hook's session (serve holds none)", in)
	}

	// The hook's own session wins over a stale current one: a session serve has not recorded yet (a fresh OpenCode
	// start's SessionStart reports it and its inbox in one call) is the record's session.
	nextSock := socketFile(t, t.TempDir(), "next.sock")
	_, _ = ms.Call(t, &wire.SessionReq{Envelope: wire.Envelope{Root: p.root, Agent: "pj-lead", CallID: "s2",
		Inbox: &project.Inbox{Socket: nextSock, Session: "s2"}}, Session: &store.Session{Agent: "pj-lead", Kind: "claude",
		ID: "s2", Pane: "w:lead", Source: "SessionStart hook"}})
	in, err = project.ReadInbox(cfg, "lead")
	if err != nil {
		t.Fatalf("the session report recorded no inbox: %v", err)
	}
	if in.Socket != nextSock || in.Session != "s2" {
		t.Errorf("record %+v; want the session the report names (s2), not the stale current one", in)
	}
}
