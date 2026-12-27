package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"obor/internal/app/describe"
	"obor/internal/app/wire"
	"obor/internal/help"
	"obor/internal/project"
	"obor/internal/store"
)

// eventsCmd is `obor events [--follow] [--all] [--after <seq>|end|<name>=<seq>,…] [--json]`: one project's
// event log after its cursor (0: from the first record; end: from its last seq as the feed first reads it), or
// with --all every project `obor projects` lists side by side. One line per record in seq order within a
// project, each carrying its seq so an integration keeps its own cursor. --json prints each as a JSON line
// (wire.FeedRecord: the record and its task's spec Ref:); with --all it also carries "project". Else the text
// line is "<seq> <ts> <task> <kind> <step>[ ref <ref>][ — <line>]", with --all "<project> " before the seq.
// With --all each project's feed also prints a joined line when it joins, one caught_up line once its records
// after its cursor are all printed, and (with --follow) a left line when it leaves the project list
// (docs/agents/integrations.md "The event feed"); a single project's prints none of them. Serve up: its feed
// (wire.Feed); serve down: the store, the same records (design rule 7). --follow keeps on: serve's stream,
// and across serve's restart (or while it is down) the store's records then serve again, from the last seq
// printed; a following feed's read of a store another process holds locked for a moment is asked again from
// the same cursor; with --all it also rereads the project list every 5 s (a new project joins at its end, a
// departed one stops, a returning one resumes after its left line's seq at the same root). It ends on INT or
// TERM (exit 0). FAIL: serve's refusal or a store failure other than a following feed's busy read (exit 1); a
// usage error exit 2. With --all no project in the cwd is needed.
func eventsCmd(args []string) int {
	opts, ok := eventsArgs(args)
	if !ok {
		errf("%s", help.Usage("events"))
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if opts.all {
		return eventsAll(ctx, opts, func() []project.Project { return project.Projects(project.OSEnv) },
			eventsAllReread, func(name string, r wire.FeedRecord) error {
				return printAndFlush(r, opts.asJSON, true, name)
			}, func(name string, seq int64) error {
				return printFeedStepAndFlush(name, "joined", seq, opts.asJSON)
			}, func(name string, seq int64) error {
				return printFeedStepAndFlush(name, "caught_up", seq, opts.asJSON)
			}, func(name string, seq int64) error {
				return printFeedStepAndFlush(name, "left", seq, opts.asJSON)
			})
	}
	cfg, _, rc := loadReader()
	if rc != 0 {
		return rc
	}
	each := func(r wire.FeedRecord) error { return printAndFlush(r, opts.asJSON, false, "") }
	feed := feedOpts{follow: opts.follow, atEnd: opts.afterEnd, after: opts.after}
	if err := runFeed(ctx, cfg.Root, "", feed, each); err != nil {
		fmt.Fprintf(out, "FAIL %v\n", err)
		return 1
	}
	return 0
}

// eventsAllReread is how often `obor events --all --follow` rereads the machine's project list.
const eventsAllReread = 5 * time.Second

// feedRetry is how long a following feed waits before it asks a serve that is not there again (a test
// shortens it).
var feedRetry = time.Second

// eventsOptions is obor events' parsed arguments.
type eventsOptions struct {
	follow   bool
	all      bool
	asJSON   bool
	afterEnd bool             // --after end
	hasAfter bool             // --after was given
	after    int64            // the single-project cursor (0: from the first record)
	cursors  map[string]int64 // --all's --after <name>=<seq>,… (nil: no list form was given)
}

// eventsArgs is obor events' arguments: --follow, --all, --json and --after <cursor>, each at most once, in
// any order. The cursor is a non-negative integer (one project), end (from now), or with --all a comma list
// <name>=<seq> (one project's seq each): a plain seq with --all and a list without it are usage errors, as a
// list with an empty name or seq, a negative or unparsable seq, or a name twice.
func eventsArgs(args []string) (eventsOptions, bool) {
	var opts eventsOptions
	seen := map[string]bool{}
	afterVal := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if seen[a] {
			return eventsOptions{}, false
		}
		seen[a] = true
		switch a {
		case "--follow":
			opts.follow = true
		case "--all":
			opts.all = true
		case "--json":
			opts.asJSON = true
		case "--after":
			if i+1 == len(args) {
				return eventsOptions{}, false
			}
			i++
			afterVal = args[i]
			opts.hasAfter = true
		default:
			return eventsOptions{}, false
		}
	}
	if !opts.hasAfter {
		return opts, true
	}
	switch {
	case afterVal == "end":
		opts.afterEnd = true
	case strings.Contains(afterVal, "="):
		if !opts.all {
			return eventsOptions{}, false
		}
		cursors, ok := parseProjectCursors(afterVal)
		if !ok {
			return eventsOptions{}, false
		}
		opts.cursors = cursors
	default:
		if opts.all {
			return eventsOptions{}, false
		}
		n, err := strconv.ParseInt(afterVal, 10, 64)
		if err != nil || n < 0 {
			return eventsOptions{}, false
		}
		opts.after = n
	}
	return opts, true
}

// parseProjectCursors is --all's --after list <name>=<seq>,… read: a comma-separated part that does not
// end in "=<digits>" belongs to the next part's name (rejoined with its ","), so a name with a comma
// reads; a part that ends in "=<digits>" cuts at its last "=", so a name may also hold spaces or "=".
// Text left over with no "=<digits>" at the end, an empty name, a duplicate name, a negative seq and an
// empty part are usage errors. A name holding "=<digits>," reads as two cursors.
func parseProjectCursors(s string) (map[string]int64, bool) {
	out := map[string]int64{}
	pending := ""
	for _, part := range strings.Split(s, ",") {
		if part == "" {
			return nil, false
		}
		if pending != "" {
			part = pending + "," + part
		}
		if !endsInSeq(part) {
			pending = part
			continue
		}
		pending = ""
		i := strings.LastIndex(part, "=")
		name, seq := part[:i], part[i+1:]
		if name == "" {
			return nil, false
		}
		if _, dup := out[name]; dup {
			return nil, false
		}
		n, err := strconv.ParseInt(seq, 10, 64)
		if err != nil || n < 0 {
			return nil, false
		}
		out[name] = n
	}
	if pending != "" || len(out) == 0 {
		return nil, false
	}
	return out, true
}

// endsInSeq reports whether part ends in "=<digits>".
func endsInSeq(part string) bool {
	i := strings.LastIndex(part, "=")
	if i < 0 || i+1 == len(part) {
		return false
	}
	for _, c := range part[i+1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// feedOpts is one project's feed: follow it, in --all company (failures warn and retry instead of failing the
// command), and its starting cursor: after, or atEnd (resolved from the store when the feed first reads it).
// joined and caughtUp, when set (--all), are handed the seq of the project's joined line (the cursor it
// starts after, once an atEnd cursor is resolved) before any of its records, and of its caught_up line once
// its records after the cursor are all printed; nil (a single project's feed) prints neither.
type feedOpts struct {
	follow   bool
	all      bool
	atEnd    bool
	after    int64
	joined   func(seq int64) error
	caughtUp func(seq int64) error
}

// runFeed is one project's feed loop, the one path the single-project and --all commands share: serve's feed,
// the store while serve is down or restarting, then serve again, from the last seq handed on. Without follow
// it returns once the log from the cursor is drained; with follow it streams on until ctx ends it. A failure
// outside --all is returned (a store failure wrapped "events: …": caller prints FAIL), except a following
// feed's store read that finds the store busy (SQLITE_BUSY or SQLITE_LOCKED, store.Busy): that waits feedRetry
// and asks again from the same cursor, silently. In --all company a store or serve failure warns once per
// episode ("WARN events <name>: …" on stderr) and, with follow, is retried after feedRetry instead of
// returning; without follow it is returned after the warning. A failed write of a record returns its
// *writeFailure.
//
// With opts.joined set, runFeed hands it the starting cursor once (an atEnd cursor once resolved) before
// this join's records and its caught_up line; a failure before an atEnd cursor resolves hands none, and a
// retry that resolves it hands it then. With opts.caughtUp set, runFeed hands it one seq once this join's
// backlog is printed and then never again:
// the backlog is the records after the starting cursor up to the end read at join (started, for an at-end
// join, whose backlog is empty and which, with follow, is caught up at once). The seq is the last printed,
// or the starting cursor when none was printed. Without follow the drained log's return is the moment; with
// follow a printed record reaching the end, a drained store and an already-empty backlog are. A failure
// before that moment hands none, and a retry that gets there hands it then. The log's end is read once at
// the top of the loop when an at-end cursor needs resolving or a follower owes its caught_up line and the
// end is unknown: a failed read warns once and retries in --all, outside it a following feed retries a busy
// read and returns any other failure; no feed read starts while a caught_up line is owed and the end is
// unknown. An at-end cursor without follow returns once the end is read and its joined and caught_up lines
// are handed on.
func runFeed(ctx context.Context, root, name string, opts feedOpts, each func(wire.FeedRecord) error) error {
	after := opts.after
	resolved := !opts.atEnd
	started := opts.after
	var last int64
	hasLast := false
	backlogEnd, backlogKnown := int64(0), false
	caughtUpSent := false
	emitCaughtUp := func() error {
		if caughtUpSent || opts.caughtUp == nil {
			return nil
		}
		seq := started
		if hasLast {
			seq = last
		}
		if err := opts.caughtUp(seq); err != nil {
			return err
		}
		caughtUpSent = true
		return nil
	}
	joinedSent := false
	emitJoined := func() error {
		if joinedSent || opts.joined == nil {
			return nil
		}
		if err := opts.joined(started); err != nil {
			return err
		}
		joinedSent = true
		return nil
	}
	eachRecord := func(r wire.FeedRecord) error {
		if err := each(r); err != nil {
			return err
		}
		last, hasLast = r.Seq, true
		if backlogKnown && last >= backlogEnd {
			return emitCaughtUp()
		}
		return nil
	}
	warned := ""
	warnOnce := func(err error) {
		if err.Error() == warned {
			return
		}
		warned = err.Error()
		warnEvents(name, err)
	}
	if resolved { // a cursor given up front is known before the first read: the join is handed on now
		if err := emitJoined(); err != nil {
			return err
		}
	}
	for {
		if !resolved || (opts.follow && opts.caughtUp != nil && !caughtUpSent && !backlogKnown) {
			end, err := feedEnd(root)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				if opts.all {
					warnOnce(err)
					if !opts.follow {
						return err
					}
				} else if !opts.follow || !store.Busy(err) {
					return fmt.Errorf("events: %w", err)
				}
				if !waitFeedRetry(ctx) {
					return nil
				}
				continue
			}
			warned = ""
			if !resolved {
				after, resolved, started = end, true, end
				backlogEnd, backlogKnown = end, true
				if err := emitJoined(); err != nil {
					return err
				}
				if err := emitCaughtUp(); err != nil {
					return err
				}
				if !opts.follow {
					return nil
				}
			} else {
				backlogEnd, backlogKnown = end, true
				if (hasLast && last >= backlogEnd) || (!hasLast && started >= backlogEnd) {
					if err := emitCaughtUp(); err != nil {
						return err
					}
				}
			}
		}
		seq, err := wire.Feed(ctx, wire.SocketPath(root), root, after, opts.follow, eachRecord)
		after = seq
		var wf *writeFailure
		switch {
		case err == nil:
			if err := emitCaughtUp(); err != nil {
				return err
			}
			return nil
		case ctx.Err() != nil:
			return nil
		case errors.As(err, &wf):
			return wf
		case wire.Absent(err) || opts.follow && wire.FeedAgain(err):
			newSeq, ferr := feedFromStore(ctx, root, after, eachRecord)
			after = newSeq
			var fw *writeFailure
			switch {
			case errors.As(ferr, &fw):
				return fw
			case ctx.Err() != nil:
				return nil
			case ferr != nil:
				if opts.all {
					warnOnce(ferr)
					if !opts.follow {
						return ferr
					}
				} else if !opts.follow || !store.Busy(ferr) {
					return fmt.Errorf("events: %w", ferr)
				}
			default:
				warned = ""
				if err := emitCaughtUp(); err != nil {
					return err
				}
				if !opts.follow {
					return nil
				}
			}
		default:
			if !opts.all {
				return err
			}
			warnOnce(err)
			if !opts.follow {
				return err
			}
		}
		if !waitFeedRetry(ctx) { // serve down or restarting, or a failed project: ask again
			return nil
		}
	}
}

// waitFeedRetry waits feedRetry or ctx's end: true when the wait ran out.
func waitFeedRetry(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(feedRetry):
		return true
	}
}

// warnEvents prints one project's failure line on stderr (--all: it never ends the other projects).
func warnEvents(name string, err error) {
	warnMu.Lock()
	defer warnMu.Unlock()
	fmt.Fprintf(os.Stderr, "WARN events %s: %v\n", name, err)
}

var warnMu sync.Mutex

// writeFailure is a record's print or flush failing: the write's own error, returned unwrapped to the caller
// (FAIL in one project, WARN in --all) and never retried.
type writeFailure struct{ err error }

func (e *writeFailure) Error() string { return e.err.Error() }
func (e *writeFailure) Unwrap() error { return e.err }

// printAndFlush prints r and flushes it (a follower's reader sees each line as it comes), serialized so
// side-by-side projects' lines never interleave.
func printAndFlush(r wire.FeedRecord, asJSON, all bool, name string) error {
	return flushPrinted(func() error { return printFeedRecord(r, asJSON, all, name) })
}

// printFeedStepAndFlush prints name's joined, caught_up or left line at seq and flushes it under the same
// lock as the records.
func printFeedStepAndFlush(name, step string, seq int64, asJSON bool) error {
	return flushPrinted(func() error { return printFeedStep(name, step, seq, asJSON) })
}

// flushPrinted runs print under outMu and flushes it, a failure of either as a *writeFailure.
func flushPrinted(print func() error) error {
	outMu.Lock()
	defer outMu.Unlock()
	if err := print(); err != nil {
		return &writeFailure{err: err}
	}
	if err := out.Flush(); err != nil {
		return &writeFailure{err: err}
	}
	return nil
}

// feedEnd is root's last seq in its store (0: no store yet, or no record): --after end's starting cursor,
// read at the moment the feed first reads the project. A var so a test can fail it once (feedRetry shortens
// the wait).
var feedEnd = func(root string) (int64, error) {
	db, err := store.OpenAt(root)
	if err != nil || db == nil {
		return 0, err
	}
	defer db.Close()
	var seq int64
	if err := db.QueryRow("SELECT COALESCE(MAX(seq), 0) FROM events").Scan(&seq); err != nil {
		return 0, err
	}
	return seq, nil
}

// feedFromStore hands each record of root's store after seq to each, in seq order (serve down: the feed's down
// path, wire.FeedSince as serve reads it); the last seq handed on. No store yet: none. A var so a test can
// observe a store read that finds it locked.
var feedFromStore = func(ctx context.Context, root string, seq int64, each func(wire.FeedRecord) error) (int64, error) {
	db, err := store.OpenAt(root)
	if err != nil || db == nil {
		return seq, err
	}
	defer db.Close()
	for {
		if err := ctx.Err(); err != nil {
			return seq, err
		}
		recs, err := wire.FeedSince(db, seq, wire.FeedPage)
		if err != nil {
			return seq, err
		}
		for _, r := range recs {
			if err := each(r); err != nil {
				return seq, err
			}
			seq = r.Seq
		}
		if len(recs) < wire.FeedPage {
			return seq, nil
		}
	}
}

// projectCursor is name's starting cursor under opts. A join that is not at the start (initial false) takes
// its end whatever a cursor list says, unless the name left this feed at this root before it, in which
// case it resumes after its left line's seq (last, left). At the start: end takes the end, a list names a
// project's seq (an unnamed project its end), and with no --after the project starts at 0, as one project's
// does.
func projectCursor(opts eventsOptions, name string, initial bool, last int64, left bool) (after int64, atEnd bool) {
	switch {
	case !initial && left:
		return last, false
	case !initial:
		return 0, true
	case opts.afterEnd:
		return 0, true
	case opts.cursors != nil:
		if seq, ok := opts.cursors[name]; ok {
			return seq, false
		}
		return 0, true
	default:
		return opts.after, false
	}
}

// eventsAll is `obor events --all`: every project list() names, each through runFeed side by side, its records
// handed to emit (the printed line, serialized there) in arrival order across projects and seq order within
// one, its joined seq to joined once per join before its records, and its caught_up seq to caughtUp once per
// join after them. Without follow each project's records after its cursor, then exit (1 when a project failed,
// its WARN already printed), with no left line. With follow it rereads list() every reread: a new project
// joins at its end, a project list() no longer names stops — once its follower has stopped, its last seq
// goes to left (never at ctx's own end) — and one that comes back at the same root resumes after its left
// line's seq, with a new joined line (at another root, or when it never joined, it joins at its end);
// ctx's end stops all and exits 0. The first write failure with follow warns once, stops every follower
// and exits 1: every project's lines share the one stdout. A cursor name list() does not know is ignored
// (projectCursor only ever looks a listed project's name up).
func eventsAll(ctx context.Context, opts eventsOptions, list func() []project.Project, reread time.Duration,
	emit func(name string, r wire.FeedRecord) error, joined func(name string, seq int64) error,
	caughtUp func(name string, seq int64) error, left func(name string, seq int64) error) int {
	noteFailure := func(name string, err error) {
		var wf *writeFailure
		if errors.As(err, &wf) {
			warnEvents(name, wf.err)
		}
	}
	if !opts.follow {
		projects := list()
		var wg sync.WaitGroup
		var mu sync.Mutex
		bad := false
		for _, p := range projects {
			after, atEnd := projectCursor(opts, p.Name, true, 0, false)
			wg.Add(1)
			go func(p project.Project, after int64, atEnd bool) {
				defer wg.Done()
				each := func(r wire.FeedRecord) error { return emit(p.Name, r) }
				feed := feedOpts{all: true, atEnd: atEnd, after: after,
					joined:   func(seq int64) error { return joined(p.Name, seq) },
					caughtUp: func(seq int64) error { return caughtUp(p.Name, seq) }}
				if err := runFeed(ctx, p.Root, p.Name, feed, each); err != nil {
					noteFailure(p.Name, err)
					mu.Lock()
					bad = true
					mu.Unlock()
				}
			}(p, after, atEnd)
		}
		wg.Wait()
		if bad {
			return 1
		}
		return 0
	}
	type running struct {
		root   string
		cancel context.CancelFunc
		done   chan struct{}
		// joined and lastSeq are written by the follower goroutine and read by the supervisor only after
		// done closes: whether its joined line was handed on, and the last seq it handed on for the name.
		joined  bool
		lastSeq int64
	}
	runningByName := map[string]*running{}
	supCtx, stopAll := context.WithCancel(ctx)
	defer stopAll()
	var writeFailed atomic.Bool
	var failOnce sync.Once
	fail := func(name string, err error) {
		var wf *writeFailure
		if !errors.As(err, &wf) {
			return
		}
		failOnce.Do(func() {
			writeFailed.Store(true)
			warnEvents(name, wf.err)
			stopAll()
		})
	}
	type departedProject struct {
		root string
		seq  int64
	}
	departed := map[string]departedProject{} // a name's root and left seq when it left (only the supervisor)
	start := func(p project.Project, initial bool) {
		if supCtx.Err() != nil {
			return
		}
		var last int64
		var leftHere bool
		if d, ok := departed[p.Name]; ok && d.root == p.Root {
			last, leftHere = d.seq, true
		}
		after, atEnd := projectCursor(opts, p.Name, initial, last, leftHere)
		pctx, cancel := context.WithCancel(supCtx)
		done := make(chan struct{})
		rp := &running{root: p.Root, cancel: cancel, done: done}
		runningByName[p.Name] = rp
		go func() {
			defer close(done)
			each := func(r wire.FeedRecord) error {
				if err := emit(p.Name, r); err != nil {
					return err
				}
				rp.lastSeq = r.Seq
				return nil
			}
			feed := feedOpts{follow: true, all: true, atEnd: atEnd, after: after,
				joined: func(seq int64) error {
					if err := joined(p.Name, seq); err != nil {
						return err
					}
					rp.joined, rp.lastSeq = true, seq
					return nil
				},
				caughtUp: func(seq int64) error {
					if err := caughtUp(p.Name, seq); err != nil {
						return err
					}
					rp.lastSeq = seq
					return nil
				}}
			if err := runFeed(pctx, p.Root, p.Name, feed, each); err != nil {
				fail(p.Name, err) // a write failure ends the feed: runFeed's other failures warn and retry inside
			}
		}()
	}
	syncList := func(initial bool) {
		if supCtx.Err() != nil {
			return
		}
		listed := list()
		byName := make(map[string]project.Project, len(listed))
		for _, p := range listed {
			byName[p.Name] = p
		}
		for name, rp := range runningByName {
			if lp, ok := byName[name]; !ok || lp.Root != rp.root {
				rp.cancel()
				delete(runningByName, name)
				<-rp.done // stopped before its left line: no record of the name follows it until a new joined
				if rp.joined && supCtx.Err() == nil {
					if err := left(name, rp.lastSeq); err != nil {
						fail(name, err)
						return
					}
					departed[name] = departedProject{root: rp.root, seq: rp.lastSeq}
				}
			}
		}
		for _, p := range listed {
			if supCtx.Err() != nil {
				return
			}
			if _, ok := runningByName[p.Name]; !ok {
				start(p, initial)
			}
		}
	}
	syncList(true)
	ticker := time.NewTicker(reread)
	defer ticker.Stop()
	for {
		select {
		case <-supCtx.Done():
			for _, rp := range runningByName {
				rp.cancel()
			}
			for _, rp := range runningByName {
				<-rp.done
			}
			if writeFailed.Load() {
				return 1
			}
			return 0
		case <-ticker.C:
			syncList(false)
		}
	}
}

// feedStepLine is one --all feed line (joined, caught_up or left) as JSON: its project and the seq a
// consumer stores as that project's cursor.
type feedStepLine struct {
	Project string `json:"project"`
	Kind    string `json:"kind"`
	Step    string `json:"step"`
	Seq     int64  `json:"seq"`
}

// printFeedStep prints name's feed line at seq: its JSON line, or its text form ("<name> joined after
// <seq>", "<name> caught up at <seq>" or "<name> left at <seq>").
func printFeedStep(name, step string, seq int64, asJSON bool) error {
	if asJSON {
		b, err := json.Marshal(feedStepLine{Project: name, Kind: "feed", Step: step, Seq: seq})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s\n", b)
		return err
	}
	switch step {
	case "joined":
		_, err := fmt.Fprintf(out, "%s joined after %d\n", name, seq)
		return err
	case "left":
		_, err := fmt.Fprintf(out, "%s left at %d\n", name, seq)
		return err
	default:
		_, err := fmt.Fprintf(out, "%s caught up at %d\n", name, seq)
		return err
	}
}

// feedRecordNamed is one --all record as JSON: the record, its task's ref, and its project.
type feedRecordNamed struct {
	wire.FeedRecord
	Project string `json:"project"`
}

// printFeedRecord prints r as obor events shows it: its JSON line, or the text line (describe.Describe's
// wording of it when it has one). With all, JSON carries "project" and the text line starts with it.
func printFeedRecord(r wire.FeedRecord, asJSON, all bool, name string) error {
	if asJSON {
		var b []byte
		var err error
		if all {
			b, err = json.Marshal(feedRecordNamed{FeedRecord: r, Project: name})
		} else {
			b, err = json.Marshal(r)
		}
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s\n", b)
		return err
	}
	var line string
	if all {
		line = fmt.Sprintf("%s %d %s %s %s %s", name, r.Seq, r.TS, r.Task, r.Kind, r.Step)
	} else {
		line = fmt.Sprintf("%d %s %s %s %s", r.Seq, r.TS, r.Task, r.Kind, r.Step)
	}
	if r.Ref != "" {
		line += " ref " + r.Ref
	}
	if d := describe.Describe(r.Record); d.Line != "" {
		line += " — " + d.Line
	}
	_, err := fmt.Fprintln(out, line)
	return err
}
