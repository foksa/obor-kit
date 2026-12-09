package herdr

// setup.go: port.TerminalSetup over herdr. What obor setup and obor init ask of the terminal in neutral terms
// (a pane for a role, herdr's own setting for a restart, a project rename) is laid out here in herdr's: tabs,
// workspaces, splits, the workspace label, and its config.toml. Where a pane goes is not decided here: Place reads
// herdr's tabs into app/layout's types and carries out its answer.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"obor/internal/app/layout"
	"obor/internal/app/port"
	"obor/internal/project"
)

// Setup is port.TerminalSetup over the herdr socket: one obor setup or obor init run (it remembers the workspace the
// run made, and the panes its last Panes answer listed).
type Setup struct {
	*Socket
	// Env is the run's environment: PATH finds the herdr CLI (a project rename), HERDR_CONFIG_PATH and HOME herdr's
	// config (the resume hint).
	Env project.Env

	made    string // the workspace this run created for the project, "" when none
	madeTab string // made's first tab (herdr's bare shell), "" when none or its close settled
	last    []Pane // the panes Panes listed last, herdr's fields kept: Place lays out against them
}

var _ port.TerminalSetup = (*Setup)(nil)

// Panes is pane.list; the answer, with each pane's tab and workspace, is what the next Place lays out against (setup
// reads the panes once per start and places against that moment).
func (h *Setup) Panes(ctx context.Context) ([]port.Pane, error) {
	ps, err := h.panesAt(ctx)
	if err != nil {
		return nil, err
	}
	h.last = ps
	return corePanes(ps), nil
}

// --- placement -----------------------------------------------------------------------------

// Place makes a new pane for p (see port.Placement): it gathers the tabs of the project's workspace (the one whose
// panes work in the project) and the tab In names (tabsOf), asks layout.Place where the pane goes, and does what the
// answer says: a split of that tab, a new tab named so, or the refusal. A new tab goes to the project's workspace, a new one named after the
// project when none has a pane of it; never the caller's or herdr's active workspace.
func (h *Setup) Place(ctx context.Context, p port.Placement) (string, error) {
	panes := h.last
	if panes == nil {
		var err error
		if panes, err = h.panesAt(ctx); err != nil {
			return "", project.Failf("herdr pane list failed")
		}
	}
	a := layout.Ask{Kind: p.Kind, Group: p.Group, In: p.In, MaxPanes: p.Project.MaxPanes, Tabs: tabsOf(panes, p.Project, p.In)}
	a.Home = "the " + p.Project.Name + " workspace"
	ans := layout.Place(a)
	switch {
	case ans.Refused != "":
		return "", project.Failf("%s", ans.Refused)
	case ans.New != "":
		if ans.Said != "" {
			say(p, "%s", ans.Said)
		}
		return h.newTab(ctx, panes, p, ans.New)
	}
	return h.split(ctx, panes, p, ans.Tab.ID)
}

// tabsOf is the tabs the decision is asked about, in herdr's order: those of the project's workspace (projectWorkspace;
// none when no workspace is the project's) and the tab in names, the user's own choice (obor setup --tab) wherever it
// is: split still never touches a pane of another project. Their panes are as layout takes them: herdr cannot tell a
// person's shell from another project's pane by more than its cwd, so no pane is aside (a shell blocks a kind); a pane
// whose cwd is unknown or not the project's is of no kind either, so it blocks (its tab may be another project's),
// but the lead's pane keeps its kind (leadPane) wherever it works.
func tabsOf(panes []Pane, pr port.PlaceProject, in string) []layout.Tab {
	ws := projectWorkspace(panes, pr.Has)
	var tabs []layout.Tab
	at := map[string]int{}
	for _, p := range panes {
		if ws == "" || p.Workspace != ws {
			if in == "" || p.Tab != in {
				continue
			}
		}
		i, ok := at[p.Tab]
		if !ok {
			i = len(tabs)
			at[p.Tab] = i
			tabs = append(tabs, layout.Tab{ID: p.Tab})
		}
		var kind port.PaneKind
		switch {
		case leadPane(p, pr.KindOf):
			kind = port.KindLead
		case p.Cwd != "" && pr.Has(p.Cwd):
			kind = paneKind(p, pr.KindOf)
		}
		tabs[i].Panes = append(tabs[i].Panes, layout.Pane{Kind: kind})
	}
	return tabs
}

// say is one progress line of p.
func say(p port.Placement, format string, a ...any) {
	if p.Say != nil {
		p.Say(fmt.Sprintf(format, a...))
	}
}

// projectWorkspace is the herdr workspace of this project ("" when none): one with a pane whose cwd is the project
// root or under its lanes dir and no pane with a known cwd elsewhere (a shell of another project's workspace
// that cd's into this one does not make that workspace the project's); an unknown cwd counts neither way. Several:
// the one with most project panes, the first of equals in herdr's order. Placement follows it, never the caller's
// workspace when that is another project's (live: obor init from obor-kit's lead pane put axis-maps' panes in
// obor-kit's w5).
func projectWorkspace(panes []Pane, has func(string) bool) string {
	count, foreign := map[string]int{}, map[string]bool{}
	for _, p := range panes {
		switch {
		case p.Workspace == "" || p.Cwd == "":
		case has(p.Cwd):
			count[p.Workspace]++
		default:
			foreign[p.Workspace] = true
		}
	}
	ws, most := "", 0
	for _, p := range panes { // in herdr's order: the first of equals
		if c := count[p.Workspace]; c > most && !foreign[p.Workspace] {
			ws, most = p.Workspace, c
		}
	}
	return ws
}

// paneKind is p's kind by the identity evidence launch reads (launch.Locate's name proof, Socket.Named): the name
// herdr holds for p's live agent, whatever the label says (a person may relabel a running agent's pane); else, no
// live agent named, its label; else the name herdr keeps for it. "" for a pane that names no agent of the project (a
// shell, obor web, a person's own agent).
func paneKind(p Pane, kindOf func(string) port.PaneKind) port.PaneKind {
	if p.Agent != "" && p.Name != "" {
		return kindOf(p.Name)
	}
	if name := cmp.Or(p.Label, p.Name); name != "" {
		return kindOf(name)
	}
	return ""
}

// leadPane: p is the lead's by its live agent (paneKind) or by its label: either keeps its tab the lead's alone.
func leadPane(p Pane, kindOf func(string) port.PaneKind) bool {
	return paneKind(p, kindOf) == port.KindLead || p.Label != "" && kindOf(p.Label) == port.KindLead
}

// inTab is how many panes tab holds.
func inTab(panes []Pane, tab string) int {
	n := 0
	for _, p := range panes {
		if p.Tab == tab {
			n++
		}
	}
	return n
}

// workspace is where this run's new tabs go: the project's workspace; none (no herdr workspace holds a pane of the
// project) → a new workspace named after the project, its first pane a shell in the root, made once a run.
// The caller's or herdr's active workspace is never a fallback: it may be another project's.
func (h *Setup) workspace(ctx context.Context, panes []Pane, p port.Placement) (string, error) {
	if ws := projectWorkspace(panes, p.Project.Has); ws != "" {
		return ws, nil
	}
	if h.made != "" {
		return h.made, nil
	}
	ws, tab, err := h.NewWorkspace(ctx, p.Project.Name, p.Project.Root)
	if err != nil {
		return "", project.Failf("herdr workspace create failed: %v", err)
	}
	h.made, h.madeTab = ws, tab
	say(p, "workspace %s created for %s", ws, p.Project.Name)
	return ws, nil
}

// newTab makes a tab labelled label in the project's workspace (made first when there is none), its pane in p's cwd
// with p's env; the pane's id. The first tab that lands in a workspace this run made closes herdr's own first tab
// beside it (closeFirstTab).
func (h *Setup) newTab(ctx context.Context, panes []Pane, p port.Placement, label string) (string, error) {
	ws, err := h.workspace(ctx, panes, p)
	if err != nil {
		return "", err
	}
	pane, err := h.NewTab(ctx, ws, label, p.Cwd, p.Env...)
	if err != nil {
		return "", project.Failf("herdr tab create failed: %v", err)
	}
	say(p, "tab %s: pane %s", label, pane)
	h.closeFirstTab(ctx, p, pane)
	return pane, nil
}

// closeFirstTab closes the first tab of the workspace this run made (madeTab), once, after the run's first new tab
// lands in it: only when it still holds one pane, in the project root and running no agent (a pane the owner added,
// an agent, or another cwd leaves it); a workspace this run did not make has no madeTab and is never touched. A
// failure to read or close is said once and never fails the placement.
func (h *Setup) closeFirstTab(ctx context.Context, p port.Placement, pane string) {
	tab := h.madeTab
	if tab == "" {
		return
	}
	h.madeTab = "" // settled: never tried, said or closed again this run
	panes, err := h.panesAt(ctx)
	if err != nil {
		say(p, "herdr's first tab %s left in place: %v", tab, err)
		return
	}
	var in []Pane
	for _, q := range panes {
		if q.Tab == tab {
			in = append(in, q)
		}
	}
	if len(in) != 1 || in[0].ID == pane || in[0].Cwd != trimSlash(p.Project.Root) || in[0].Agent != "" {
		return
	}
	if err := h.CloseTab(ctx, tab); err != nil {
		say(p, "herdr's first tab %s left in place: %v", tab, err)
	}
}

// split splits the largest pane of tab a split may use for p's new pane: to the right when it is wider than tall on
// screen (a cell is about twice as tall as wide), else down. Another project's pane is never split: a pane
// may be split when its cwd is unknown or in the project.
func (h *Setup) split(ctx context.Context, panes []Pane, p port.Placement, tab string) (string, error) {
	var in []string
	n := 0
	for _, q := range panes {
		if q.Tab != tab {
			continue
		}
		n++
		if q.Cwd == "" || p.Project.Has(q.Cwd) {
			in = append(in, q.ID)
		}
	}
	if n == 0 {
		return "", project.Failf("no panes in tab %s", tab)
	}
	if len(in) == 0 {
		return "", project.Failf("tab %s holds no pane of this project: pass --new-tab <label> (or --pane <id>)", tab)
	}
	layout, err := h.Layout(ctx, in[0])
	if err != nil {
		return "", project.Failf("herdr pane layout failed: %v", err)
	}
	may := map[string]bool{}
	for _, id := range in {
		may[id] = true
	}
	target, w, ht := "", 0, 0
	for _, r := range layout {
		if !may[r.Pane] {
			continue
		}
		if r.W*r.H >= w*ht { // the last of equals: the newest
			target, w, ht = r.Pane, r.W, r.H
		}
	}
	if target == "" {
		return "", project.Failf("herdr pane layout of tab %s lists no panes", tab)
	}
	dir := "down"
	if w > 2*ht {
		dir = "right"
	}
	pane, err := h.Split(ctx, target, dir, p.Cwd, p.Env...)
	if err != nil {
		return "", project.Failf("herdr pane split %s failed: %v", target, err)
	}
	say(p, "split %s in tab %s: pane %s", target, tab, pane)
	return pane, nil
}

// --- the caller's pane as the lead's ----------------------------------------------------------------------------

// TakeLead makes the caller's pane p.Pane the lead's home (port.TerminalSetup) when layout.Home says it qualifies over
// herdr's facts: a pane of this herdr, no agent, nothing but its shell (or the command offering it, p.Caller) in the
// foreground, alone in its tab, its workspace holding no pane of another project (a known cwd outside the project, as
// projectWorkspace counts it). Its refusals are Home's texts. Taken: the pane labelled p.Agent, its tab labelled lead, its workspace labelled the
// project's name (serve serves the panes of the workspace labelled so).
func (h *Setup) TakeLead(ctx context.Context, p port.LeadPane) (port.LeadTaken, error) {
	snap, err := h.Snapshot(ctx)
	if err != nil {
		return port.LeadTaken{}, project.Failf("herdr session snapshot failed: %v", err)
	}
	c := layout.Caller{Pane: p.Pane, Project: p.Project.Name, Grouped: true}
	var me *Pane
	for i := range snap.Panes {
		if snap.Panes[i].ID == p.Pane {
			me, c.Found = &snap.Panes[i], true
		}
	}
	if me != nil {
		c.Agent = me.Agent
		// a foreground other than the shell and the command offering the pane (p.Caller's process group); herdr
		// not saying (an error, no process group) is no program
		if pi, err := h.ProcessInfo(ctx, p.Pane); err == nil && pi.FgPGID != 0 && !pi.AtShell() &&
			(p.Caller == 0 || pi.FgPGID != p.Caller) {
			c.Program = cmp.Or(pi.Foreground(), strconv.Itoa(pi.FgPGID))
		}
		c.Tabbed = me.Tab != ""
		c.TabMates = inTab(snap.Panes, me.Tab) - 1
		c.Group = snap.labels()[me.Workspace]
		for _, q := range snap.Panes {
			if q.Workspace == me.Workspace && q.Cwd != "" && !p.Project.Has(q.Cwd) {
				c.Foreign, c.ForeignOf = q.ID, q.Cwd
				break
			}
		}
	}
	if why := layout.Home(c); why != "" {
		return port.LeadTaken{Line: why}, nil
	}
	if err := h.RenamePane(ctx, p.Pane, p.Agent); err != nil {
		return port.LeadTaken{}, project.Failf("herdr pane rename %s %s failed: %v", p.Pane, p.Agent, err)
	}
	if err := h.RenameTab(ctx, me.Tab, layout.Label(port.KindLead)); err != nil {
		return port.LeadTaken{}, project.Failf("herdr tab rename %s failed: %v", me.Tab, err)
	}
	did := fmt.Sprintf("pane %s labelled %s, tab %s labelled %s", p.Pane, p.Agent, me.Tab, layout.Label(port.KindLead))
	if snap.labels()[me.Workspace] != p.Project.Name {
		if err := h.RenameWorkspace(ctx, me.Workspace, p.Project.Name); err != nil {
			return port.LeadTaken{}, project.Failf("herdr workspace rename %s failed: %v", me.Workspace, err)
		}
		did += fmt.Sprintf(", workspace %s labelled %s", me.Workspace, p.Project.Name)
	}
	return port.LeadTaken{Taken: true, Line: did}, nil
}

// LeadSpace touches nothing (port.TerminalSetup): placement takes the caller's workspace for the project by its panes'
// cwd (projectWorkspace), the rule TakeLead checks, so there is nothing to ready before the panes are placed.
func (h *Setup) LeadSpace(ctx context.Context, p port.LeadPane) (port.LeadTaken, error) {
	return port.LeadTaken{Line: "herdr places the project's panes by their cwd"}, nil
}

// --- closing the project ----------------------------------------------------------------------------------------

// CloseProject closes every labelled pane that is the project's (c.Ours): a pane with no label, or another project's,
// stays, whatever tab it shares. herdr removes a tab with its last pane, so no tab of the project is left to close.
func (h *Setup) CloseProject(ctx context.Context, c port.CloseProject) ([]string, error) {
	panes, err := h.panesAt(ctx)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, p := range panes {
		if p.Label == "" || !c.Ours(p.Pane) {
			continue
		}
		if !c.Dry {
			if err := h.Close(ctx, p.ID); err != nil {
				return lines, fmt.Errorf("pane %s (%s): %v", p.ID, p.Label, err)
			}
		}
		lines = append(lines, fmt.Sprintf("pane %s (%s) in tab %s", p.ID, p.Label, p.Tab))
	}
	return lines, nil
}

// --- herdr's setting for a restart ------------------------------------------------------------------------------

// ResumeHint: after a herdr restart obor serve restores obor's panes itself, replacing an agent herdr resumed in one
// (launch.Restorer), so herdr's own resume of them is a double start. Unless herdr's config.toml ($HERDR_CONFIG_PATH,
// else ~/.config/herdr/config.toml) sets `[session] resume_agents_on_restore = false`: the line that saves it, saying
// it is optional and user-global; "" when it is set. A file that does not parse is read as setting nothing, so the
// hint shows: obor cannot tell that it is set. The file is never edited.
func (h *Setup) ResumeHint() string {
	path := h.Env.Get("HERDR_CONFIG_PATH")
	if path == "" {
		path = filepath.Join(h.Env.Get("HOME"), ".config", "herdr", "config.toml")
	}
	if resumeOff(path) {
		return ""
	}
	return "hint: after a herdr restart obor replaces the agents herdr resumes in its panes; to save that double start, " +
		"set resume_agents_on_restore = false under [session] in " + path +
		" (optional; user-global: affects every herdr pane, not only obor's; those come back as shells)"
}

// resumeOff: config.toml at path sets [session] resume_agents_on_restore = false; a file that is absent or does not
// parse sets nothing.
func resumeOff(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var cfg struct {
		Session struct {
			ResumeAgentsOnRestore *bool `toml:"resume_agents_on_restore"`
		} `toml:"session"`
	}
	if _, err := toml.Decode(string(b), &cfg); err != nil {
		return false
	}
	v := cfg.Session.ResumeAgentsOnRestore
	return v != nil && !*v
}

// --- project rename ----------------------------------------------------------------------------------------------

// RenameProject renames the workspace labelled old to name (`herdr workspace rename`, the herdr CLI on Env's PATH) and
// relabels every pane of the project's workspaces (labelled old, or name: a rerun, or only the prefix changes) whose
// label relabel maps to another (`herdr pane rename`), so a later start in it is not refused for "labelled pj-o-01, not
// ob-o-01"; the other labels stay. No herdr on PATH: Warn, done by hand; herdr not running: nothing to do.
func (h *Setup) RenameProject(ctx context.Context, old, name string, relabel func(string) string) (port.Renamed, error) {
	bin, err := project.LookPath(h.Env.Get("PATH"), "herdr")
	if err != nil {
		return port.Renamed{Warn: true, Line: fmt.Sprintf("herdr is not on PATH: rename the workspace %s to %s and relabel "+
			"its panes by hand (herdr pane rename)", old, name)}, nil
	}
	call := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Env = append(os.Environ(), "PATH="+h.Env.Get("PATH"))
		return cmd.Output()
	}
	out, err := call("workspace", "list")
	if err != nil { // herdr is not running: no workspace either
		return port.Renamed{Already: true, Line: "herdr lists no workspaces"}, nil
	}
	var list struct {
		Result struct {
			Workspaces []struct {
				ID    string `json:"workspace_id"`
				Label string `json:"label"`
			} `json:"workspaces"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return port.Renamed{}, project.Failf("herdr workspace list: unreadable answer: %v", err)
	}
	var renamed []string
	spaces := map[string]bool{}
	for _, w := range list.Result.Workspaces {
		switch w.Label {
		case name:
			spaces[w.ID] = true
		case old:
			spaces[w.ID] = true
			if _, err := call("workspace", "rename", w.ID, name); err != nil {
				return port.Renamed{}, project.Failf("herdr workspace rename %s %s failed: %v", w.ID, name, err)
			}
			renamed = append(renamed, w.ID)
		}
	}
	relabelled, err := relabelPanes(call, spaces, relabel)
	if err != nil {
		return port.Renamed{}, err
	}
	var did []string
	if len(renamed) > 0 {
		did = append(did, fmt.Sprintf("workspace %s: %s → %s", strings.Join(renamed, ", "), old, name))
	}
	if len(relabelled) > 0 {
		did = append(did, "pane labels "+strings.Join(relabelled, ", "))
	}
	if len(did) == 0 {
		return port.Renamed{Already: true,
			Line: fmt.Sprintf("no workspace is labelled %s, no pane label follows the old prefix", old)}, nil
	}
	return port.Renamed{Line: strings.Join(did, "; ")}, nil
}

// relabelPanes renames each pane of the workspaces in spaces whose label relabel maps to a new one; "<pane> <old> →
// <new>" for each.
func relabelPanes(call func(...string) ([]byte, error), spaces map[string]bool, relabel func(string) string) ([]string, error) {
	out, err := call("pane", "list")
	if err != nil {
		return nil, project.Failf("herdr pane list failed: %v", err)
	}
	var list struct {
		Result struct {
			Panes []struct {
				ID    string `json:"pane_id"`
				Space string `json:"workspace_id"`
				Label string `json:"label"`
			} `json:"panes"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, project.Failf("herdr pane list: unreadable answer: %v", err)
	}
	var done []string
	for _, p := range list.Result.Panes {
		next := relabel(p.Label)
		if !spaces[p.Space] || next == p.Label {
			continue
		}
		if _, err := call("pane", "rename", p.ID, next); err != nil {
			return nil, project.Failf("herdr pane rename %s %s failed: %v", p.ID, next, err)
		}
		done = append(done, fmt.Sprintf("%s %s → %s", p.ID, p.Label, next))
	}
	return done, nil
}
