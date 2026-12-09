package main

import (
	"context"
	"fmt"
	"time"

	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/sessions"
)

// sessionsCmd is `obor sessions prune [--dry-run] [--yes]`: the machine-wide prune of the sessions obor started and no
// longer needs (internal/sessions). It reads every project obor projects lists and the CLIs' own stores; the default
// is the dry run, which counts them by class, project and kind; --yes deletes them, one line per project and kind,
// with each failure listed and never a failure of the run.
func sessionsCmd(args []string) int {
	if len(args) == 0 || args[0] != "prune" {
		fmt.Fprintln(out, "FAIL "+help.Usage("sessions"))
		return 1
	}
	yes, dry := false, false
	for _, a := range args[1:] {
		switch a {
		case "--yes":
			yes = true
		case "--dry-run":
			dry = true
		default:
			fmt.Fprintln(out, "FAIL "+help.Usage("sessions"))
			return 1
		}
	}
	if yes && dry {
		fmt.Fprintln(out, "FAIL "+help.Usage("sessions"))
		return 1
	}
	err := sessions.Run(project.OSEnv, sessions.Options{Yes: yes, Out: out, Live: pruneLivePanes, Listers: kitListers})
	if err != nil {
		fmt.Fprintf(out, "FAIL %v\n", err)
		return 1
	}
	return 0
}

// pruneLivePanes is the project's terminal panes as the prune reads them: each pane that runs an agent, by the agent's
// session and transcript. A terminal it cannot read is the error, and then the project's sessions are kept.
func pruneLivePanes(cfg *config.Config) ([]sessions.Live, error) {
	t, err := terminal(cfg, project.OSEnv)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	snap, err := t.Panes.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sessions.Live, 0, len(snap.Panes))
	for _, p := range snap.Panes {
		if p.Agent == "" {
			continue // a pane at its shell: no agent runs there
		}
		l := sessions.Live{Agent: p.Label, Session: p.Session, Transcript: p.Transcript}
		if l.Session == "" && l.Transcript == "" {
			l.Cwd = p.Cwd // an agent whose terminal names no session: keep anything run in its cwd
		}
		out = append(out, l)
	}
	return out, nil
}
