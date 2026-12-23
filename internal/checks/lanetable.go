package checks

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"obor/internal/app/port"
	"obor/internal/config"
	"obor/internal/project"
	"obor/internal/store"
)

// The lane table (from package lanes): each configured lane's worktree as git and the store's lanes table
// (read-only) say; obor status and obor serve's app.Lanes read it.

// NewLaneTable is the lane table of a loaded config: its git reads run under ctx (a canceled request or serve
// pass ends them).
func NewLaneTable(ctx context.Context, cfg *config.Config) *LaneTable {
	return &LaneTable{ctx: ctx, Cfg: cfg, Root: cfg.Root, Now: time.Now().Unix()}
}

// LaneTable is the project's lanes as their worktrees, git and the store's lanes table say, computed once per command.
type LaneTable struct {
	ctx  context.Context // the git reads' (NewLaneTable)
	Cfg  *config.Config
	Root string
	Now  int64
	// Git is the git command the table's reads run (nil: project.GitCtx): a test counts them.
	Git func(ctx context.Context, dir string, args ...string) (string, error)

	once     sync.Once
	states   []port.Lane
	rowsOnce sync.Once
	rows     map[string]store.LaneRow // the lanes table, by lane, read once
	rowsErr  error                    // why it cannot be read (no database yet: nil, no rows)
}

// git is the table's git: project.GitCtx unless a test injected Git.
func (p *LaneTable) git(dir string, args ...string) (string, error) {
	if p.Git != nil {
		return p.Git(p.ctx, dir, args...)
	}
	return project.GitCtx(p.ctx, dir, args...)
}

// States is every configured lane's row, in config order (computed once, lanes in parallel).
func (p *LaneTable) States() []port.Lane {
	p.once.Do(func() {
		ls := p.Cfg.Lanes()
		p.states = make([]port.Lane, len(ls))
		var wg sync.WaitGroup
		for i, l := range ls {
			wg.Add(1)
			go func() {
				defer wg.Done()
				p.states[i] = p.LaneState(l)
			}()
		}
		wg.Wait()
	})
	return p.states
}

// LaneState is one lane's row: missing when serve's add of the lane has not finished (its project.LaneAddMarker is
// there: no git read, whatever the worktree holds; Reason says so) or the lane dir is no worktree of its own, else the
// one free rule
// (port.FreeState: free, dirty-free, working, unknown) over the store's row of the lane (its task, whether that task
// landed: serve's projection; the head its submission pinned), the lane's HEAD (read from its git files, or git's
// rev-parse when those do not resolve it) and its own uncommitted changes (Paths: project.LaneDirt's, which leaves
// obor's own links out). Its git reads run in the lane dir (status; headMerged's only for a landed row whose HEAD is
// not its recorded head); the one read of the main checkout is the link set's, only when an untracked entry is a link;
// what serve does for its task is the task's phase. Unknown: git or the store could not tell (Reason says why), never
// free. A status or merge-base that ran out of time leaves the row's Late beside that answer, for obor web to show.
func (p *LaneTable) LaneState(l config.Lane) port.Lane {
	// The agent is derived from the lane (no row stores it).
	s := port.Lane{Name: l.Name, Dir: l.Dir, State: port.LaneMissing, Agent: p.Cfg.AgentName("worker", l.Name)}
	switch _, err := os.Lstat(project.LaneAddMarker(p.Root, l.Name)); {
	case err == nil:
		s.Reason = "serve's add of the lane has not finished (obor setup lane " + l.Name + ")"
		return s
	case !os.IsNotExist(err): // cannot tell whether an add is pending: never free
		return unknown(s, "lane add marker: "+err.Error())
	}
	if !project.IsDir(l.Dir) {
		return s
	}
	head, branch := "", ""
	fromFiles := false
	if repo, err := project.Find(l.Dir); err == nil {
		if repo.Top != l.Dir && repo.Top != project.Physical(l.Dir) {
			return s
		}
		if h, b, err := repo.Head(); err == nil {
			head, branch, fromFiles = h, b, true
		}
	}
	if !fromFiles {
		// --symbolic-full-name applies to the names after it: HEAD's sha first, then its ref.
		out, err := p.git(l.Dir, "rev-parse", "--show-toplevel", "HEAD", "--symbolic-full-name", "HEAD")
		if err != nil {
			return unknown(s, "git rev-parse: "+p.cause(err).Error())
		}
		f := strings.Split(strings.TrimSpace(out), "\n")
		if len(f) != 3 || (f[0] != l.Dir && f[0] != project.Physical(l.Dir)) {
			return s
		}
		head = f[1]
		branch, _ = strings.CutPrefix(f[2], "refs/heads/")
		if branch == f[2] {
			branch = ""
		}
	}
	s.Branch = branch
	s.Task = p.Cfg.TaskFromBranch(s.Branch)
	paths, err := project.LaneDirt(p.Cfg, l.Dir, p.git)
	if err != nil {
		err = p.cause(err)
		s = unknown(s, "git status: "+err.Error())
		if rows, rowsErr := p.Rows(); rowsErr == nil && errors.Is(err, context.DeadlineExceeded) {
			row := rows[l.Name]
			s.Late = &port.LateLane{State: port.FreeState(&row, head, false, nil), Why: s.Reason}
		}
		return s
	}
	s.Paths = paths
	// An unreadable store cannot tell whether a task holds the lane: unknown, never free. A fresh project has
	// no store, not an unreadable one: store.ReadLanesAt says so with no rows and no error.
	rows, err := p.Rows()
	if err != nil {
		return unknown(s, "store: "+err.Error())
	}
	row := rows[l.Name]
	s.State = port.FreeState(&row, head, s.Dirty(), func() bool { return p.headMerged(l.Dir, head) })
	// a read whose failure is no error here (headMerged, the link set) may be cut off
	if end := p.ctx.Err(); errors.Is(end, context.DeadlineExceeded) {
		s.Late = &port.LateLane{State: s.State, Why: "git: " + end.Error()}
	}
	return p.Stored(s)
}

// Stored is s with what the store says of its task: how long ago its task_done was recorded and the model it runs.
func (p *LaneTable) Stored(s port.Lane) port.Lane {
	s.DoneAge = nil
	if fin := p.finished(s.Task); fin != 0 {
		age := max(p.Now-fin, 0)
		s.DoneAge = &age
	}
	s.Type = p.taskType(s)
	return s
}

// cause is why a git read failed with err: the context's error once the reads' time is over (a git it ended says only
// which signal ended it), else err.
func (p *LaneTable) cause(err error) error {
	if end := p.ctx.Err(); end != nil {
		return end
	}
	return err
}

// headMerged: head (the lane's HEAD read for this check) is in the target branch's history (merge.target_branch), read
// in the lane dir (the merge evidence of a landed row whose HEAD is not the head its submission recorded: a rewritten
// history, a hand merge with no submission); git failing proves nothing.
func (p *LaneTable) headMerged(dir, head string) bool {
	_, err := p.git(dir, "merge-base", "--is-ancestor", head, "refs/heads/"+p.Cfg.MainBranch())
	return err == nil
}

// unknown is s as a lane whose read failed: state unknown, why a git or store error. Its branch and task, when
// the git read that failed came after them, still say which task the lane holds.
func unknown(s port.Lane, why string) port.Lane {
	s.State, s.Reason = port.LaneUnknown, why
	return s
}

// taskType is the model lane s runs, without its effort: project.RowModel's answer for
// the lane's row, kept only while git says the lane works on the row's task (a free lane whose row keeps its last
// task runs none).
func (p *LaneTable) taskType(s port.Lane) string {
	rows, _ := p.Rows()
	row := rows[s.Name]
	if s.State != port.LaneWorking || s.Task == "" || row.Task != s.Task {
		return ""
	}
	ref, _ := project.RowModel(row)
	typ, _ := config.ParseModelRef(ref)
	return typ
}

// Lanes is port.Lanes from today's lane table (obor serve's app.Lanes): a lane's task is open while the lane works
// (its row's task has not landed); its agent is derived from the lane (LaneState). A lane whose git or store read failed is unknown, with
// its reason: dispatch never picks it.
type Lanes struct{}

func (Lanes) Lanes(ctx context.Context, root string) ([]port.Lane, error) {
	cfg, err := config.Load(root)
	if err != nil {
		return nil, err
	}
	lp := NewLaneTable(ctx, cfg)
	out := lp.States() // this call's own table: its rows are changed in place; an unknown lane carries its error
	for i := range out {
		l := &out[i]
		l.Dir = project.Physical(l.Dir)
		if l.State != port.LaneWorking {
			l.Task = ""
		}
	}
	return out, nil
}

// Rows is the store's lanes table by lane, read once (read-only); an error when the database or its lanes table
// cannot be read, with no rows. A project with no database yet has no rows and no error.
func (p *LaneTable) Rows() (map[string]store.LaneRow, error) {
	p.rowsOnce.Do(func() {
		p.rows, p.rowsErr = store.ReadLanesAt(p.Root)
	})
	return p.rows, p.rowsErr
}

// finished is when task's task_done was recorded (its lane row's finished; 0: none, or "" task).
func (p *LaneTable) finished(task string) int64 {
	rows, _ := p.Rows()
	for _, row := range rows {
		if task != "" && row.Task == task {
			return row.Finished
		}
	}
	return 0
}

// MergeEvidenceBy reads, with git run by git (git -C <root> args…), whether HEAD's log
// holds a commit whose subject is "Merge <id>: …" (the gate's merge of the task, merge.style merge) or starts with
// "<id>:" (the gate's commit under merge.style squash, a lane commit a merge brought in, or a squash by hand): either
// style's history reads as merged. Task branches are not looked at. An error when git cannot read the log. Serve's Scratch.Landed reads
// it for a task merged by hand (the merged fact that sets the lane row's landed); the lane table itself never
// reads the main checkout.
func (p *LaneTable) MergeEvidenceBy(id string, git func(args ...string) (string, error)) (bool, error) {
	out, err := git("log", "-F", "--grep="+id+":", "--format=\x1e%s", "HEAD")
	if err != nil {
		return false, err
	}
	for _, rec := range strings.Split(out, "\x1e") {
		lines := strings.Split(strings.TrimRight(rec, "\n"), "\n")
		if len(lines) == 0 {
			continue
		}
		if strings.HasPrefix(lines[0], "Merge "+id+":") || strings.HasPrefix(lines[0], id+":") {
			return true, nil
		}
	}
	return false, nil
}
