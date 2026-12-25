package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// An agent's sessions: serve records fact session{…} on task key SessionTask for each session an agent
// starts, one per (agent, id); internal/app writes them (sessions.go there), launch, the hooks and the transcript
// readers read them here. History stays: an agent's current session is its newest (Current). A session obor
// deleted (internal/app's sessiondelete.go) has an intent on the key DeleteStep(agent, id), its data the Session
// record deleted, and once the kind's delete ran, its result (data: Deleted): from its intent on, every reader skips
// it (Current, Transcript, Live and the *At readers), and an agent whose current session it was has none.
const (
	SessionTask = "session" // the task key of the session facts
	StepSession = "session" // fact: an agent session began (data: Session)
	StepDelete  = "delete"  // intent and result: obor deletes a session (key DeleteStep; intent data Session, result Deleted)
)

// DeleteStep is the key step of agent's session id's delete: StepDelete:<agent>:<id>.
func DeleteStep(agent, id string) string { return StepDelete + ":" + agent + ":" + id }

// Deleted is a session delete's result: what the kind said it removed ("": nothing to say), or the kind's failure
// (Warning: the session's files may still be there; obor is done with it either way).
type Deleted struct {
	Said    string `json:"said,omitempty"`
	Warning string `json:"warning,omitempty"`
}

// Session is one agent session as obor recorded it: the agent, its kind, the session id and its transcript file
// ("": not known), its scratch folder ("" none recorded or the kind names none), the pane, lane and task it started
// in, when it started (Unix seconds) and who reported it (the SessionStart hook, launch's Codex rollout, OpenCode's
// plugin). Task is the task it started on.
type Session struct {
	Agent      string `json:"agent"`
	Kind       string `json:"kind,omitempty"`
	ID         string `json:"id"`
	Transcript string `json:"transcript,omitempty"`
	Scratch    string `json:"scratch,omitempty"`
	Pane       string `json:"pane,omitempty"`
	Lane       string `json:"lane,omitempty"`
	Task       string `json:"task,omitempty"`
	Started    int64  `json:"started"`
	Source     string `json:"source,omitempty"`
}

// SessionFold is one fold over a log's session facts: the records the ownership rule admitted in log order,
// their (agent, id) by their place in it, each agent's current session and each session id's owners. It is the rule's
// only implementation: a record joins when its (agent, id) is unknown and no other agent's current session is its id,
// and a known one (agent, id) takes its record's place only when it is the session's confirmation record, or moves its
// recorded transcript or scratch folder when it names another non-empty one (the same holder rule applies to both). Its zero
// value is an empty log, so a fold built record by record keeps its index (serve's replay calls Add, so the index is
// not rebuilt for every fact).
type SessionFold struct {
	all     []Session                  // the admitted records, in log order
	known   map[sessionKey]int         // (agent, id) → its index in all
	cur     map[string]int             // agent → the index in all of its current session
	owners  map[string]map[string]bool // session id → the agents whose current session it is
	deleted map[sessionKey]bool        // the sessions obor deleted (their delete's intent is in the log)
}

// sessionKey is a record's identity: one (agent, id) is one record.
type sessionKey struct{ agent, id string }

// FoldSessions is ss folded: one pass of the ownership rule.
func FoldSessions(ss []Session) SessionFold {
	var f SessionFold
	for _, s := range ss {
		f.Add(s)
	}
	return f
}

// init makes the fold's maps (its zero value is an empty log).
func (f *SessionFold) init() {
	if f.known == nil {
		f.known, f.cur, f.owners = map[sessionKey]int{}, map[string]int{}, map[string]map[string]bool{}
		f.deleted = map[sessionKey]bool{}
	}
}

// All is the records the rule admitted, in log order, the deleted ones included (the ownership rule's history).
func (f SessionFold) All() []Session { return f.all }

// Live is the records the rule admitted that obor has not deleted, in log order: what a reader lists.
func (f SessionFold) Live() []Session {
	var out []Session
	for _, s := range f.all {
		if !f.deleted[sessionKey{s.Agent, s.ID}] {
			out = append(out, s)
		}
	}
	return out
}

// Delete marks agent's session id deleted (its delete's intent): every reader skips it from now on, whatever is
// recorded of it later. The ownership rule is not changed by it: the id stays the agent's.
func (f *SessionFold) Delete(agent, id string) {
	if agent == "" || id == "" {
		return
	}
	f.init()
	f.deleted[sessionKey{agent, id}] = true
}

// Deleted reports whether obor deleted agent's session id.
func (f SessionFold) Deleted(agent, id string) bool { return f.deleted[sessionKey{agent, id}] }

// Add folds s: whether the rule admits it. A new (agent, id) is appended; a confirmation replaces its record in place,
// so its position (and with it every tie-break) stays; a later report of a confirmed session with another transcript
// or scratch (a resumed session that runs in a new file or scratch folder: the latest session-start is authoritative
// for its paths) moves that record's paths only, its place, start and ownership as they were. An empty transcript or
// scratch never replaces one.
func (f *SessionFold) Add(s Session) bool {
	if s.Agent == "" || s.ID == "" {
		return false
	}
	f.init()
	k := sessionKey{s.Agent, s.ID}
	i, known := f.known[k]
	if known {
		r := f.all[i]
		movedTranscript := s.Transcript != "" && s.Transcript != r.Transcript
		movedScratch := s.Scratch != "" && s.Scratch != r.Scratch
		if !movedTranscript && !movedScratch {
			return false
		}
	}
	if f.Holder(s.Agent, s.ID) != "" {
		return false
	}
	switch {
	case !known:
		f.all = append(f.all, s)
		i = len(f.all) - 1
		f.known[k] = i
		if cur, ok := f.cur[s.Agent]; !ok || f.better(i, cur) {
			f.setCurrent(i)
		}
	case f.all[i].Transcript == "" && s.Transcript != "":
		if s.Scratch == "" {
			s.Scratch = f.all[i].Scratch
		}
		f.confirm(i, s)
	default:
		if s.Transcript != "" {
			f.all[i].Transcript = s.Transcript
		}
		if s.Scratch != "" {
			f.all[i].Scratch = s.Scratch
		}
	}
	return true
}

// better reports whether record i outranks j as a current session: the later start, and of two at one second the one
// later in the log (Current's rule).
func (f SessionFold) better(i, j int) bool {
	return f.all[i].Started > f.all[j].Started ||
		(f.all[i].Started == f.all[j].Started && i > j)
}

// Current is agent's current session in f (ok false: none): the newest by Started, of two at the same second the
// later in the log. A newest session obor deleted is none: the agent's next start is fresh, never an older one's.
func (f SessionFold) Current(agent string) (Session, bool) {
	if s, ok := f.Newest(agent); ok && !f.Deleted(s.Agent, s.ID) {
		return s, true
	}
	return Session{}, false
}

// Newest is agent's newest session record in f, deleted or not (ok false: none recorded): Current's selection
// before it skips a deleted one (launch says a deleted session's fresh start).
func (f SessionFold) Newest(agent string) (Session, bool) {
	if i, ok := f.cur[agent]; ok {
		return f.all[i], true
	}
	return Session{}, false
}

// Transcript is the recorded transcript of agent's session id ("": none recorded, or obor deleted it).
func (f SessionFold) Transcript(agent, id string) string {
	if i, ok := f.known[sessionKey{agent, id}]; ok && !f.Deleted(agent, id) {
		return f.all[i].Transcript
	}
	return ""
}

// SessionOf is agent's record of session id in f (ok false: not recorded, or obor deleted it).
func (f SessionFold) SessionOf(agent, id string) (Session, bool) {
	if i, ok := f.known[sessionKey{agent, id}]; ok && !f.Deleted(agent, id) {
		return f.all[i], true
	}
	return Session{}, false
}

// Holder is the agent other than agent whose current session is id ("": none). The rule only asks whether
// there is one; of several (a confirmation can leave two agents on one id, as the rule it replaces does) the earliest record
// names it.
func (f SessionFold) Holder(agent, id string) string {
	best := ""
	for a := range f.owners[id] {
		if a == agent {
			continue
		}
		if best == "" || f.cur[a] < f.cur[best] {
			best = a
		}
	}
	return best
}

// setCurrent makes record i its agent's current session, with the id's ownership following it: the id the record it
// replaces held stops being that agent's, and i's id becomes its (the rule let the record in).
func (f *SessionFold) setCurrent(i int) {
	agent, id := f.all[i].Agent, f.all[i].ID
	if old, ok := f.cur[agent]; ok && old != i {
		f.unown(f.all[old].ID, agent)
	}
	f.cur[agent] = i
	if f.owners[id] == nil {
		f.owners[id] = map[string]bool{}
	}
	f.owners[id][agent] = true
}

// unown drops agent from id's owners.
func (f *SessionFold) unown(id, agent string) {
	delete(f.owners[id], agent)
	if len(f.owners[id]) == 0 {
		delete(f.owners, id)
	}
}

// confirm replaces record i with s, a confirmation of it: the same (agent, id), its transcript and scratch now known.
// The record keeps its place, so it stays its agent's current session unless the confirmation starts earlier than
// what it replaces, which hands the choice to the agent's newest record (the same selection Current makes).
func (f *SessionFold) confirm(i int, s Session) {
	was := f.all[i].Started
	f.all[i] = s
	cur, ok := f.cur[s.Agent]
	switch {
	case !ok || f.better(i, cur):
		f.setCurrent(i)
	case cur == i && s.Started < was:
		f.choose(s.Agent)
	}
}

// choose makes agent's newest record its current session: confirmed to start earlier than its record, its old current
// may lose to another. Only that confirmation scans (and only this agent's records); every other step is a lookup.
func (f *SessionFold) choose(agent string) {
	best := -1
	for i, s := range f.all {
		if s.Agent == agent && (best < 0 || f.better(i, best)) {
			best = i
		}
	}
	if best >= 0 {
		f.setCurrent(best)
	}
}

// sessionLog is the project at root's session facts in log order and the sessions obor deleted (each delete's
// intent), as the store recorded them (read-only: launch, hooks and serve's readers use it while serve may be down).
// No database yet: none.
func sessionLog(root string) ([]Session, []Session, error) {
	db, err := openROAt(root)
	if err != nil || db == nil {
		return nil, nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT kind, data FROM events WHERE task = ? AND
		((kind = 'fact' AND step = ?) OR (kind = 'intent' AND step LIKE ?)) ORDER BY seq`,
		SessionTask, StepSession, StepDelete+":%")
	if err != nil {
		return nil, nil, fmt.Errorf("sessions: %w", err)
	}
	defer rows.Close()
	var out, gone []Session
	for rows.Next() {
		var kind string
		var data []byte
		if err := rows.Scan(&kind, &data); err != nil {
			return nil, nil, fmt.Errorf("sessions: %w", err)
		}
		var s Session
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		if kind == "intent" {
			gone = append(gone, s)
		} else {
			out = append(out, s)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("sessions: %w", err)
	}
	return out, gone, nil
}

// foldAt is the project at root's session log folded, its deletes marked (an error: the store cannot be read).
func foldAt(root string) (SessionFold, error) {
	ss, gone, err := sessionLog(root)
	if err != nil {
		return SessionFold{}, err
	}
	f := FoldSessions(ss)
	for _, s := range gone {
		f.Delete(s.Agent, s.ID)
	}
	return f, nil
}

// FoldSessionsAt is the project at root's session log folded, its deletes marked (an error: the store cannot be
// read; no database yet: an empty fold). All is every admitted record, deleted included, Live those not yet
// deleted: the sessions prune reads both (a recorded session is serve's to delete, deleted or not).
func FoldSessionsAt(root string) (SessionFold, error) {
	return foldAt(root)
}

// ReadSessionsAt is every session of the project at root in log order, as recorded (the fold's admitted records: a
// refused duplicate is not one), but those obor deleted (Live), read-only (launch, hooks: serve may be down). No database yet: none.
func ReadSessionsAt(root string) ([]Session, error) {
	f, err := foldAt(root)
	if err != nil {
		return nil, err
	}
	return f.Live(), nil
}

// CurrentAt is agent's current session in the project at root (the fold's selection, Current's rule: a deleted one
// is none); ok false: none, or the store cannot be read.
func CurrentAt(root, agent string) (Session, bool) {
	f, err := foldAt(root)
	if err != nil {
		return Session{}, false
	}
	return f.Current(agent)
}

// DeletedAt is agent's newest session in the project at root when obor deleted it (ok false: none recorded, the
// newest is not deleted, or the store cannot be read): launch's "deleted: new session".
func DeletedAt(root, agent string) (Session, bool) {
	f, err := foldAt(root)
	if err != nil {
		return Session{}, false
	}
	s, ok := f.Newest(agent)
	if !ok || !f.Deleted(s.Agent, s.ID) {
		return Session{}, false
	}
	return s, true
}

// SessionDeletedAt reports whether obor deleted session id in the project at root (any agent's record of it).
func SessionDeletedAt(root, id string) bool {
	f, err := foldAt(root)
	if err != nil {
		return false
	}
	for _, s := range f.All() {
		if s.ID == id && f.Deleted(s.Agent, s.ID) {
			return true
		}
	}
	return false
}

// SessionAt is the newest record of session id in the project at root (the fold's admitted records, a deleted
// one skipped); ok false: none recorded, or the store cannot be read.
func SessionAt(root, id string) (Session, bool) {
	f, _ := foldAt(root)
	live := f.Live()
	for i := len(live) - 1; i >= 0; i-- {
		if live[i].ID == id {
			return live[i], true
		}
	}
	return Session{}, false
}

// TranscriptAt is the recorded transcript of session id in the project at root ("": none recorded, or deleted).
func TranscriptAt(root, id string) string {
	f, _ := foldAt(root)
	live := f.Live()
	for i := len(live) - 1; i >= 0; i-- {
		if live[i].ID == id && live[i].Transcript != "" {
			return live[i].Transcript
		}
	}
	return ""
}

// PruneSessions deletes, in one transaction, the session facts of every session id that no agent's current session is
// and whose records were all written before cutoff and below horizon (serve's nightly prune, 30 days on;
// horizon is the log's last seq when the prune began, so the table's newest row stays). An id goes with all its
// records or none: a current session keeps its start and its confirmation record. The fold of what stays must admit
// every kept record as the whole log did (the ownership rule asks other agents' current sessions); when it would not,
// nothing is deleted and that is the error. A deleted session's delete records (its intent and result, below horizon)
// go with its facts; a delete with no result yet stays (the next pass runs it). The count of rows deleted.
func PruneSessions(db *sql.DB, cutoff time.Time, horizon int64) (int64, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, fmt.Errorf("sessions: prune: %w", err)
	}
	defer tx.Rollback()
	type fact struct {
		seq int64
		old bool // written before cutoff and below horizon
		s   Session
		ok  bool // its data reads as a session
	}
	rows, err := tx.Query("SELECT seq, ts, data FROM events WHERE task = ? AND kind = 'fact' AND step = ? ORDER BY seq",
		SessionTask, StepSession)
	if err != nil {
		return 0, fmt.Errorf("sessions: prune: %w", err)
	}
	var facts []fact
	for rows.Next() {
		var f fact
		var ts string
		var data []byte
		if err := rows.Scan(&f.seq, &ts, &data); err != nil {
			rows.Close()
			return 0, fmt.Errorf("sessions: prune: %w", err)
		}
		at, err := time.Parse(time.RFC3339, ts)
		f.old = err == nil && at.Before(cutoff) && f.seq < horizon
		f.ok = json.Unmarshal(data, &f.s) == nil
		facts = append(facts, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("sessions: prune: %w", err)
	}
	var ss []Session
	for _, f := range facts {
		if f.ok {
			ss = append(ss, f.s)
		}
	}
	whole := FoldSessions(ss)
	kept := map[string]bool{} // the session ids that stay
	for _, i := range whole.cur {
		kept[whole.all[i].ID] = true
	}
	for _, f := range facts {
		if f.ok && !f.old {
			kept[f.s.ID] = true
		}
	}
	var gone []int64
	var rest []Session
	for _, f := range facts {
		switch {
		case !f.ok: // not a session's record: not this rule's to delete
		case kept[f.s.ID]:
			rest = append(rest, f.s)
		default:
			gone = append(gone, f.seq)
		}
	}
	if len(gone) == 0 {
		return 0, nil
	}
	want := slices.DeleteFunc(slices.Clone(whole.All()), func(s Session) bool { return !kept[s.ID] })
	if !slices.Equal(FoldSessions(rest).All(), want) {
		return 0, fmt.Errorf("sessions: prune: the sessions left would fold differently; %d records kept", len(gone))
	}
	gonePairs := map[sessionKey]bool{}
	for _, f := range facts {
		if f.ok && !kept[f.s.ID] {
			gonePairs[sessionKey{f.s.Agent, f.s.ID}] = true
		}
	}
	deletes, err := deleteRecords(tx, gonePairs, horizon)
	if err != nil {
		return 0, err
	}
	gone = append(gone, deletes...)
	for _, seq := range gone {
		if _, err := tx.Exec("DELETE FROM events WHERE seq = ?", seq); err != nil {
			return 0, fmt.Errorf("sessions: prune: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("sessions: prune: %w", err)
	}
	return int64(len(gone)), nil
}

// deleteRecords is the seqs of the delete records (intent and result) of the sessions in pairs whose delete has its
// result, every record of it below horizon: a pending delete keeps its intent.
func deleteRecords(tx *sql.Tx, pairs map[sessionKey]bool, horizon int64) ([]int64, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	rows, err := tx.Query("SELECT seq, step, kind FROM events WHERE task = ? AND step LIKE ? ORDER BY seq",
		SessionTask, StepDelete+":%")
	if err != nil {
		return nil, fmt.Errorf("sessions: prune: %w", err)
	}
	defer rows.Close()
	steps := map[string]bool{}
	for k := range pairs {
		steps[DeleteStep(k.agent, k.id)] = true
	}
	seqs, done, high := map[string][]int64{}, map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var seq int64
		var step, kind string
		if err := rows.Scan(&seq, &step, &kind); err != nil {
			return nil, fmt.Errorf("sessions: prune: %w", err)
		}
		if !steps[step] {
			continue
		}
		high[step] = high[step] || seq >= horizon
		seqs[step] = append(seqs[step], seq)
		done[step] = done[step] || kind == "result"
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sessions: prune: %w", err)
	}
	var out []int64
	for step, ss := range seqs {
		if done[step] && !high[step] {
			out = append(out, ss...)
		}
	}
	slices.Sort(out)
	return out, nil
}
