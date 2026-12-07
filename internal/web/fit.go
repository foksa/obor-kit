package web

// fit.go: the terminal view's Fit, per pane, in memory. A viewer's Fit asks the terminal to hold the pane at the size
// the page measured (port.PaneSizer); the pane's size before the first Fit is kept, and the pane goes back to it when
// the Fit ends: the viewer turns it off, its view closes or its connection drops, or obor web shuts down
// (ReleaseFits). A second viewer's Fit takes the hold over (the first is told its Fit ended) and keeps the size from
// before the first. Every viewer of the pane is told the size held now, so a stream drawn at a size of its own
// (TermPane.AttachAt) is opened again at it. An obor web that crashes leaves the pane at the held size.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"obor/internal/app/port"
)

// fitBound bounds one call to the terminal's hold (a Fit, a resize, a release).
const fitBound = 15 * time.Second

// fitTaken is what a viewer whose Fit another viewer took over is told.
const fitTaken = "Fit is on in another view: this view shows the pane at that size"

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

// fitPane is one pane's Fit: the hold (nil: none), the size before the first Fit, the size held now, the viewer whose
// Fit it is, and the pane's viewers. op orders the calls to the hold.
type fitPane struct {
	op         sync.Mutex
	hold       port.PaneFit
	cols, rows int
	held       [2]int
	owner      *viewer
	viewers    map[*viewer]bool
}

// fitBoard is every pane's Fit, by key (fitKey). Its zero value is ready.
type fitBoard struct {
	mu    sync.Mutex
	panes map[string]*fitPane
}

// fitKey is the board's key of pane in the project at root.
func fitKey(root, pane string) string { return root + "\x00" + pane }

// join adds a viewer of key's pane; the size the pane is held at now (0, 0: none).
func (b *fitBoard) join(key string) (*viewer, [2]int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.panes == nil {
		b.panes = map[string]*fitPane{}
	}
	fp := b.panes[key]
	if fp == nil {
		fp = &fitPane{viewers: map[*viewer]bool{}}
		b.panes[key] = fp
	}
	v := &viewer{ev: make(chan fitEvent, 1)}
	fp.viewers[v] = true
	return v, fp.held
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

// fit is v's Fit of key's pane at cols×rows: a new hold through sizer when the pane has none (before: the pane's size
// now, kept for the release), else the hold resized and taken over by v. Every viewer is told.
func (b *fitBoard) fit(key string, v *viewer, sizer port.PaneSizer, pane string, before [2]int, cols, rows int) error {
	fp := b.pane(key)
	if fp == nil {
		return errors.New("this view is not open")
	}
	fp.op.Lock()
	defer fp.op.Unlock()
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

// unfit ends v's Fit of key's pane, when v holds it: the hold released at the size from before the first Fit, every
// viewer told. A release that fails still ends the hold; its error is returned.
func (b *fitBoard) unfit(key string, v *viewer) error {
	fp := b.pane(key)
	if fp == nil {
		return nil
	}
	fp.op.Lock()
	defer fp.op.Unlock()
	b.mu.Lock()
	if fp.owner != v || fp.hold == nil {
		b.mu.Unlock()
		return nil
	}
	hold, cols, rows := fp.hold, fp.cols, fp.rows
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), fitBound)
	defer cancel()
	err := hold.Release(ctx, cols, rows)
	b.mu.Lock()
	defer b.mu.Unlock()
	fp.hold, fp.owner, fp.held = nil, nil, [2]int{}
	for w := range fp.viewers {
		w.tell(fitEvent{})
	}
	if err != nil {
		return fmt.Errorf("the pane's size was not given back (%dx%d): %w", cols, rows, err)
	}
	return nil
}

// release gives every held pane its size back (obor web's shutdown); the errors, joined.
func (b *fitBoard) release() error {
	b.mu.Lock()
	type held struct {
		key string
		v   *viewer
	}
	var all []held
	for k, fp := range b.panes {
		if fp.hold != nil {
			all = append(all, held{k, fp.owner})
		}
	}
	b.mu.Unlock()
	var errs []error
	for _, h := range all {
		if err := b.unfit(h.key, h.v); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ReleaseFits gives every pane a Fit holds its size back: obor web calls it when it stops serving.
func (s *Server) ReleaseFits() error { return s.fits.release() }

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
