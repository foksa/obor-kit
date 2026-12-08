package web

// fit.go: the terminal view's Fit, per pane, in memory. A viewer's Fit asks the terminal to hold the pane at the size
// the page measured (port.PaneSizer); the pane's size before the first Fit is kept, and the pane goes back to it when
// the Fit ends: the viewer turns it off, its view closes or its connection drops, another view's Restore or `obor fit
// off` releases it (the viewer is told fitReleased), or obor web shuts down (ReleaseFits). A second viewer's Fit takes
// the hold over (the first is told its Fit ended) and keeps the size from before the first. Every viewer of the pane is
// told the size held now, so a stream drawn at a size of its own (TermPane.AttachAt) is opened again at it. An obor web
// that crashes leaves the pane at the held size.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"obor/internal/app/port"
)

// fitBound bounds one call to the terminal's hold (a Fit, a resize, a release).
const fitBound = 15 * time.Second

// fitTaken is what a viewer whose Fit another viewer took over is told.
const fitTaken = "Fit is on in another view: this view shows the pane at that size"

// fitReleased is what a viewer whose Fit another view's Restore or `obor fit off` released is told.
const fitReleased = "Fit released from another screen"

// fitNotOpen is a Fit's refusal of a view the board has dropped: a leave took the view, or the pane, while the Fit
// waited for the pane.
const fitNotOpen = "this view is not open"

// fitEvent is what a viewer is told when the pane's Fit changes: whether its own Fit is on, the size the pane is held
// at (0, 0: none) and why its Fit ended ("": it did not, or it was turned off here).
type fitEvent struct {
	On         bool
	Cols, Rows int
	Why        string
}

// viewer is one terminal view's connection to a pane: its events, the latest kept (tell).
type viewer struct {
	ev chan fitEvent
}

// tell gives v e in place of an event it has not read yet, keeping that one's Why when e has none.
func (v *viewer) tell(e fitEvent) {
	select {
	case old := <-v.ev:
		if e.Why == "" {
			e.Why = old.Why
		}
	default:
	}
	v.ev <- e
}

// fitPane is one pane's Fit: the project's root, the pane and the agent its views opened, the hold (nil: none), the
// size before the first Fit, the size held now, the viewer whose Fit it is, and the pane's viewers. op orders the calls
// to the hold.
type fitPane struct {
	op                sync.Mutex
	root, pane, agent string
	hold              port.PaneFit
	cols, rows        int
	held              [2]int
	owner             *viewer
	viewers           map[*viewer]bool
}

// Fitted is a pane a Fit holds: the agent whose pane it is, the pane, the size it is held at and its own size, the one
// a release gives back. Error is why a release did not give that size back (the hold ended all the same).
type Fitted struct {
	Agent   string `json:"agent"`
	Pane    string `json:"pane"`
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	OwnCols int    `json:"own_cols"`
	OwnRows int    `json:"own_rows"`
	Error   string `json:"error,omitempty"`
}

// fitted is fp's Fit as a Fitted (fitBoard.mu held).
func (fp *fitPane) fitted() Fitted {
	return Fitted{Agent: fp.agent, Pane: fp.pane, Cols: fp.held[0], Rows: fp.held[1], OwnCols: fp.cols, OwnRows: fp.rows}
}

// fitBoard is every pane's Fit, by key (fitKey). Its zero value is ready.
type fitBoard struct {
	mu    sync.Mutex
	panes map[string]*fitPane
}

// fitKey is the board's key of pane in the project at root.
func fitKey(root, pane string) string { return root + "\x00" + pane }

// join adds a viewer of agent's pane in the project at root. Its first event is the pane's Fit at the join (the size
// a Fit holds the pane at, 0, 0: none; never its own), queued as every later event is: a change after the join
// replaces it (viewer.tell), so the view never shows an older Fit over a newer one.
func (b *fitBoard) join(root, pane, agent string) *viewer {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.panes == nil {
		b.panes = map[string]*fitPane{}
	}
	key := fitKey(root, pane)
	fp := b.panes[key]
	if fp == nil {
		fp = &fitPane{root: root, pane: pane, viewers: map[*viewer]bool{}}
		b.panes[key] = fp
	}
	fp.agent = agent
	v := &viewer{ev: make(chan fitEvent, 1)}
	fp.viewers[v] = true
	v.tell(fitEvent{Cols: fp.held[0], Rows: fp.held[1]})
	return v
}

// leave ends v's view of key's pane: its Fit, when it holds one, is released first.
func (b *fitBoard) leave(key string, v *viewer) {
	_ = b.unfit(key, v)
	b.mu.Lock()
	defer b.mu.Unlock()
	fp := b.panes[key]
	if fp == nil {
		return
	}
	delete(fp.viewers, v)
	if len(fp.viewers) == 0 && fp.hold == nil {
		delete(b.panes, key)
	}
}

// pane is key's fitPane (nil: no viewer joined).
func (b *fitBoard) pane(key string) *fitPane {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.panes[key]
}

// holds is whether the board still holds fp under key with v one of its viewers: a leave can take the pane or v from
// it between the board's look and the op lock.
func (b *fitBoard) holds(key string, fp *fitPane, v *viewer) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.panes[key] == fp && fp.viewers[v]
}

// fit is v's Fit of key's pane at cols×rows: a new hold through sizer when the pane has none (before: the pane's size
// now, kept for the release), else the hold resized and taken over by v. Every viewer is told. A leave that took the
// pane, or v, from the board while this Fit waited for its op ends the call: the hold would be one nobody releases.
func (b *fitBoard) fit(key string, v *viewer, sizer port.PaneSizer, pane string, before [2]int, cols, rows int) error {
	fp := b.pane(key)
	if fp == nil {
		return errors.New(fitNotOpen)
	}
	fp.op.Lock()
	defer fp.op.Unlock()
	if !b.holds(key, fp, v) {
		return errors.New(fitNotOpen)
	}
	ctx, cancel := context.WithTimeout(context.Background(), fitBound)
	defer cancel()
	b.mu.Lock()
	hold := fp.hold
	b.mu.Unlock()
	if hold == nil {
		if before[0] <= 0 || before[1] <= 0 {
			return errors.New("the pane's size is not known yet: Fit again once the terminal shows")
		}
		h, err := sizer.Fit(ctx, pane, cols, rows)
		if err != nil {
			return err
		}
		b.mu.Lock()
		fp.hold, fp.cols, fp.rows = h, before[0], before[1]
	} else {
		if err := hold.Resize(ctx, cols, rows); err != nil {
			return err
		}
		b.mu.Lock()
	}
	defer b.mu.Unlock()
	prev := fp.owner
	fp.owner, fp.held = v, [2]int{cols, rows}
	for w := range fp.viewers {
		e := fitEvent{On: w == v, Cols: cols, Rows: rows}
		if w == prev && prev != v {
			e.Why = fitTaken
		}
		w.tell(e)
	}
	return nil
}

// unfit ends v's Fit of key's pane, when v holds it (end).
func (b *fitBoard) unfit(key string, v *viewer) error {
	_, _, err := b.end(key, v, "")
	return err
}

// end ends the Fit of key's pane, when one holds it and only (non-nil) holds it: the hold released at the size from
// before the first Fit, every viewer told, the viewer whose Fit it was told why ("": nothing). The pane as it was held,
// and whether a hold ended; a release that fails still ends the hold, and its error is returned.
func (b *fitBoard) end(key string, only *viewer, why string) (Fitted, bool, error) {
	fp := b.pane(key)
	if fp == nil {
		return Fitted{}, false, nil
	}
	fp.op.Lock()
	defer fp.op.Unlock()
	b.mu.Lock()
	if fp.hold == nil || only != nil && fp.owner != only {
		b.mu.Unlock()
		return Fitted{}, false, nil
	}
	hold, was, owner := fp.hold, fp.fitted(), fp.owner
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), fitBound)
	defer cancel()
	err := hold.Release(ctx, was.OwnCols, was.OwnRows)
	b.mu.Lock()
	defer b.mu.Unlock()
	fp.hold, fp.owner, fp.held = nil, nil, [2]int{}
	for w := range fp.viewers {
		e := fitEvent{}
		if w == owner {
			e.Why = why
		}
		w.tell(e)
	}
	if err != nil {
		return was, true, fmt.Errorf("the pane's size was not given back (%dx%d): %w", was.OwnCols, was.OwnRows, err)
	}
	return was, true, nil
}

// heldKeys are the keys of the panes a Fit holds in the project at root ("": every project), agent's alone when agent
// is not "", in agent and pane order.
func (b *fitBoard) heldKeys(root, agent string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var held []*fitPane
	for _, fp := range b.panes {
		if fp.hold != nil && (root == "" || fp.root == root) && (agent == "" || fp.agent == agent) {
			held = append(held, fp)
		}
	}
	slices.SortFunc(held, func(a, c *fitPane) int {
		return cmp.Or(cmp.Compare(a.agent, c.agent), cmp.Compare(a.pane, c.pane))
	})
	keys := make([]string, len(held))
	for i, fp := range held {
		keys[i] = fitKey(fp.root, fp.pane)
	}
	return keys
}

// fitted is the panes a Fit holds in the project at root, in agent and pane order.
func (b *fitBoard) fitted(root string) []Fitted {
	keys := b.heldKeys(root, "")
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []Fitted{}
	for _, k := range keys {
		if fp := b.panes[k]; fp != nil && fp.hold != nil {
			out = append(out, fp.fitted())
		}
	}
	return out
}

// releaseAll ends every Fit in the project at root ("": every project), agent's alone when agent is not "", whoever
// holds it; each viewer whose Fit it was is told why. The panes released, each with the error of a release that did
// not give its size back.
func (b *fitBoard) releaseAll(root, agent, why string) []Fitted {
	out := []Fitted{}
	for _, k := range b.heldKeys(root, agent) {
		f, ok, err := b.end(k, nil, why)
		if !ok {
			continue
		}
		if err != nil {
			f.Error = err.Error()
		}
		out = append(out, f)
	}
	return out
}

// ReleaseFits gives every pane a Fit holds its size back: obor web calls it when it stops serving. The errors, joined.
func (s *Server) ReleaseFits() error {
	var errs []error
	for _, f := range s.fits.releaseAll("", "", "") {
		if f.Error != "" {
			errs = append(errs, fmt.Errorf("%s (pane %s): %s", f.Agent, f.Pane, f.Error))
		}
	}
	return errors.Join(errs...)
}

// state is v's view of key's pane's Fit now: whether its own Fit is on, the size held.
func (b *fitBoard) state(key string, v *viewer) fitEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	fp := b.panes[key]
	if fp == nil {
		return fitEvent{}
	}
	return fitEvent{On: fp.owner == v && fp.hold != nil, Cols: fp.held[0], Rows: fp.held[1]}
}
