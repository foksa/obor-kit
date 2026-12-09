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
// Serve up: its feed (wire.Feed); serve down: the store, the same records (design rule 7). --follow keeps on:
// serve's stream, and across serve's restart (or while it is down) the store's records then serve again, from
// the last seq printed; with --all it also rereads the project list every 5 s (a new project joins at its end,
// a departed one stops). It ends on INT or TERM (exit 0). FAIL: serve's refusal or an unreadable store
// (exit 1); a usage error exit 2. With --all no project in the cwd is needed.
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

// parseProjectCursors is --all's --after list <name>=<seq>,… read: names and seqs (non-negative), no name
// twice, no empty part.
func parseProjectCursors(s string) (map[string]int64, bool) {
	out := map[string]int64{}
	for _, part := range strings.Split(s, ",") {
		name, seq, found := strings.Cut(part, "=")
		if !found || name == "" || seq == "" || strings.Contains(seq, "=") ||
			strings.ContainsAny(name+seq, " \t\r\n") {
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
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// feedOpts is one project's feed: follow it, in --all company (failures warn and retry instead of failing the
// command), and its starting cursor: after, or atEnd (resolved from the store when the feed first reads it).
type feedOpts struct {
	follow bool
	all    bool
	atEnd  bool
	after  int64
}

// runFeed is one project's feed loop, the one path the single-project and --all commands share: serve's feed,
// the store while serve is down or restarting, then serve again, from the last seq handed on. Without follow
// it returns once the log from the cursor is drained; with follow it streams on until ctx ends it. A failure
// outside --all is returned (a store failure wrapped "events: …": caller prints FAIL). In --all company a
// store or serve failure warns once per episode ("WARN events <name>: …" on stderr) and, with follow, is
// retried after feedRetry instead of returning; without follow it is returned after the warning. A failed
// write of a record returns its *writeFailure.
func runFeed(ctx context.Context, root, name string, opts feedOpts, each func(wire.FeedRecord) error) error {
	after := opts.after
	resolved := !opts.atEnd
	warned := ""
	warnOnce := func(err error) {
		if err.Error() == warned {
			return
		}
		warned = err.Error()
		warnEvents(name, err)
	}
	for {
		if !resolved {
			end, err := feedEnd(root)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				if !opts.all {
					return fmt.Errorf("events: %w", err)
				}
				warnOnce(err)
				if !opts.follow {
					return err
				}
				if !waitFeedRetry(ctx) {
					return nil
				}
				continue
			}
			after, resolved, warned = end, true, ""
		}
		seq, err := wire.Feed(ctx, wire.SocketPath(root), root, after, opts.follow, each)
		after = seq
		var wf *writeFailure
		switch {
		case err == nil || ctx.Err() != nil:
			return nil
		case errors.As(err, &wf):
			return wf
		case wire.Absent(err) || opts.follow && wire.FeedAgain(err):
			newSeq, ferr := feedFromStore(ctx, root, after, each)
			after = newSeq
			var fw *writeFailure
			switch {
			case errors.As(ferr, &fw):
				return fw
			case ctx.Err() != nil:
				return nil
			case ferr != nil:
				if !opts.all {
					return fmt.Errorf("events: %w", ferr)
				}
				warnOnce(ferr)
				if !opts.follow {
					return ferr
				}
			default:
				warned = ""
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
	outMu.Lock()
	defer outMu.Unlock()
	if err := printFeedRecord(r, asJSON, all, name); err != nil {
		return &writeFailure{err: err}
	}
	if err := out.Flush(); err != nil {
		return &writeFailure{err: err}
	}
	return nil
}

// feedEnd is root's last seq in its store (0: no store yet, or no record): --after end's starting cursor,
// read at the moment the feed first reads the project.
func feedEnd(root string) (int64, error) {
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
// path, wire.FeedSince as serve reads it); the last seq handed on. No store yet: none.
func feedFromStore(ctx context.Context, root string, seq int64, each func(wire.FeedRecord) error) (int64, error) {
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

// projectCursor is name's starting cursor under opts: a named seq from a list, else its end (end and a list's
// unnamed projects, and a project that joins while following). The projects listed at the start with no
// --after start at 0, as one project's does.
func projectCursor(opts eventsOptions, name string, initial bool) (after int64, atEnd bool) {
	switch {
	case opts.afterEnd:
		return 0, true
	case opts.cursors != nil:
		if seq, ok := opts.cursors[name]; ok {
			return seq, false
		}
		return 0, true
	case !initial:
		return 0, true
	default:
		return opts.after, false
	}
}

// eventsAll is `obor events --all`: every project list() names, each through runFeed side by side, its records
// handed to emit (the printed line, serialized there) in arrival order across projects and seq order within
// one. Without follow each project's records after its cursor, then exit (1 when a project failed, its WARN
// already printed). With follow it rereads list() every reread: a new project joins at its end, a project
// list() no longer names stops; ctx's end stops all and exits 0. A cursor name list() does not know is
// ignored (projectCursor only ever looks a listed project's name up).
func eventsAll(ctx context.Context, opts eventsOptions, list func() []project.Project, reread time.Duration,
	emit func(name string, r wire.FeedRecord) error) int {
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
			after, atEnd := projectCursor(opts, p.Name, true)
			wg.Add(1)
			go func(p project.Project, after int64, atEnd bool) {
				defer wg.Done()
				each := func(r wire.FeedRecord) error { return emit(p.Name, r) }
				if err := runFeed(ctx, p.Root, p.Name, feedOpts{all: true, atEnd: atEnd, after: after}, each); err != nil {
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
	}
	runningByName := map[string]*running{}
	var dones []chan struct{}
	start := func(p project.Project, initial bool) {
		after, atEnd := projectCursor(opts, p.Name, initial)
		pctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		runningByName[p.Name] = &running{root: p.Root, cancel: cancel, done: done}
		dones = append(dones, done)
		go func() {
			defer close(done)
			each := func(r wire.FeedRecord) error { return emit(p.Name, r) }
			if err := runFeed(pctx, p.Root, p.Name,
				feedOpts{follow: true, all: true, atEnd: atEnd, after: after}, each); err != nil {
				noteFailure(p.Name, err) // a write failure: runFeed's other failures warn and retry inside
			}
		}()
	}
	syncList := func(initial bool) {
		listed := list()
		byName := make(map[string]project.Project, len(listed))
		for _, p := range listed {
			byName[p.Name] = p
		}
		for name, rp := range runningByName {
			if lp, ok := byName[name]; !ok || lp.Root != rp.root {
				rp.cancel()
				delete(runningByName, name)
			}
		}
		for _, p := range listed {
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
		case <-ctx.Done():
			for _, rp := range runningByName {
				rp.cancel()
			}
			for _, done := range dones {
				<-done
			}
			return 0
		case <-ticker.C:
			syncList(false)
		}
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
