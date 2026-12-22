package app

import (
	"context"
	"encoding/json"
	"maps"
	"obor/internal/app/event"
	"slices"
	"time"
)

// The versions of the tools obor drives: the agent CLIs and the terminal update themselves, and a start or
// a stop that worked yesterday may not today (a Codex self-upgrade broke unattended starts, docs/observations.md).
// Every versionsEvery the pass reads each tool's version and records a change as fact version{what, version, was};
// it sends no lead line, gates and refuses nothing. obor status lists the agent kinds whose version differs from
// their last green live conformance record. A tool that was not read (not installed, no answer) has no version:
// nothing is recorded and nothing is compared.

// versionsEvery is how often the tools' versions are read on a pass.
const versionsEvery = 10 * time.Minute

// versionAt is a tool's newest version fact as folded: its data and the record's seq.
type versionAt struct {
	data event.Version
	seq  int64
}

// versionTick reads the tools' versions once versionsEvery has passed since the last read (and on the first pass
// after the project loads) and records one fact per tool whose version differs from the one the log holds, in
// tool-name order. The agent CLIs' come from fx.Versions, called outside mu (it runs each CLI); the terminal's is the
// last snapshot's while serve is connected. A refused append is not retried here: the next read sees the same
// difference.
func (a *App) versionTick(ctx context.Context, p *proj, fx *Loop) {
	if fx.Versions == nil {
		return
	}
	now := a.opt.Now()
	a.mu.Lock()
	due := p.versionsAt.IsZero() || now.Sub(p.versionsAt) >= versionsEvery
	if due {
		p.versionsAt = now
	}
	a.mu.Unlock()
	if !due {
		return
	}
	read := maps.Clone(fx.Versions(ctx))
	if read == nil {
		read = map[string]string{}
	}
	a.mu.Lock()
	if a.connected && a.termVer != "" {
		read[p.terminal] = a.termVer
	}
	var changed []event.Version
	for _, what := range slices.Sorted(maps.Keys(read)) {
		was := p.folded.versions[what].data.Version
		if v := read[what]; v != "" && v != was {
			changed = append(changed, event.Version{What: what, Version: v, Was: was})
		}
	}
	a.mu.Unlock()
	for _, d := range changed {
		a.record(p, event.Record{Task: event.VersionTask, Step: event.StepVersion, Kind: event.KindFact}, d)
	}
}

// foldVersion folds r, a tool's version fact: the newest per tool.
func (p *proj) foldVersion(r event.Record) {
	if r.Task != event.VersionTask || r.Kind != event.KindFact || r.Step != event.StepVersion {
		return
	}
	var d event.Version
	if json.Unmarshal(r.Data, &d) != nil || d.What == "" || d.Version == "" {
		return
	}
	p.folded.versions[d.What] = versionAt{d, r.Seq}
}
