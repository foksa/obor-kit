package project

import (
	"strings"

	"obor/internal/config"
)

// LabelOurs: a pane labelled label with herdr's cwd may be cfg's project's (labels are machine-wide, another
// project may use the same names): its cwd in dir (when given), else in the main checkout or a lanes.dir worktree. No
// cwd known: yes, except for a bare <lane lower> label in a lane lookup (dir given; axis's o-01), the name other
// projects share, which only a cwd can confirm. Paths compared physically.
func LabelOurs(cfg *config.Config, label, cwd, dir string) bool {
	if cwd == "" {
		if dir != "" {
			for _, lane := range cfg.Lanes() {
				if strings.ToLower(lane.Name) == label {
					return false
				}
			}
		}
		return true
	}
	c := Physical(cwd)
	in := func(d string) bool {
		d = Physical(d)
		return c == d || strings.HasPrefix(c, d+"/")
	}
	if dir != "" {
		return in(dir)
	}
	return in(cfg.Root) || strings.HasPrefix(c, Physical(cfg.LanesDir())+"/")
}

// AgentPane: a pane labelled label with cwd is an agent's of cfg's project: the label is the agent's name, the cwd the
// project's or the agent's own, whatever runs in it.
func AgentPane(cfg *config.Config, label, cwd string) bool {
	if label == "" {
		return false
	}
	info, ok := cfg.AgentLookup(label, "")
	return ok && (LabelOurs(cfg, label, cwd, "") || info.Cwd != "" && LabelOurs(cfg, label, cwd, info.Cwd))
}
