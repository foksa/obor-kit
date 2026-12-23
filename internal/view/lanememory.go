package view

import (
	"context"
	"errors"
	"sync"
	"time"

	"obor/internal/app/port"
	"obor/internal/checks"
)

// LaneMemory is each lane's last good row, per project, in memory: obor web shows it while the lane's git read fails.
// It is for showing only: dispatch, the merge loop and obor status read git themselves, and a remembered free is never
// an authority (internal/app/lanescan.go). The zero value is ready; a nil one keeps nothing.
type LaneMemory struct {
	mu   sync.Mutex
	rows map[laneKey]goodRow
}

type laneKey struct{ root, lane string }

// goodRow is a row git answered for, the task the store's row named then and when the read began.
type goodRow struct {
	lane port.Lane
	task string
	at   time.Time
}

// laneReading is the state of a lane whose git read ran out of time before any good one: the page shows "reading…".
const laneReading = "reading"

// recall is p's lanes as the page shows them (shownLane) and each one's read age (nil: read now), in p's order. It
// remembers the good rows among them; a read that began before the remembered one does not replace it.
func (m *LaneMemory) recall(p *checks.LaneTable, now time.Time) ([]port.Lane, []*int64) {
	states := p.States()
	ages := make([]*int64, len(states))
	if m == nil {
		return states, ages
	}
	rows, rowsErr := p.Rows()
	out := make([]port.Lane, len(states))
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range states {
		key, task := laneKey{p.Root, s.Name}, rows[s.Name].Task
		last, known := m.rows[key]
		if s.GitErr == nil && s.State != port.LaneUnknown && !now.Before(last.at) {
			if m.rows == nil {
				m.rows = map[laneKey]goodRow{}
			}
			m.rows[key] = goodRow{lane: s, task: task, at: now}
		}
		if !known || rowsErr != nil || last.task != task { // an unreadable store cannot say the task is the same
			out[i], ages[i] = shownLane(s, nil, now)
			continue
		}
		if out[i], ages[i] = shownLane(s, &last, now); ages[i] != nil {
			out[i] = p.Stored(out[i]) // the store's part is current
		}
	}
	return out, ages
}

// shownLane is the row the page shows for read, a lane's row as just read, and the age in seconds of git's part of it
// (nil: read's own). last is the lane's last good row on the store's task (nil: none). git answered: read. It failed:
// last's git facts with the error as the reason; with no last, laneReading when the time ran out, else read (unknown,
// with its reason).
func shownLane(read port.Lane, last *goodRow, now time.Time) (port.Lane, *int64) {
	if read.GitErr == nil {
		return read, nil
	}
	s := read
	s.Reason = read.GitErr.Error()
	if last != nil {
		s.State, s.Branch, s.Task, s.Paths = last.lane.State, last.lane.Branch, last.lane.Task, last.lane.Paths
		age := max(int64(now.Sub(last.at)/time.Second), 0)
		return s, &age
	}
	if errors.Is(read.GitErr, context.DeadlineExceeded) {
		s.State = laneReading
	}
	return s, nil
}
