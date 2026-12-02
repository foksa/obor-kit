// Package roles is the single source for the built-in roles and their runtime defaults, and the shape of a custom role
// (a roles.<name> row of the config, or one of the kit's default rows): config.Role is the one lookup of both.
package roles

import (
	"fmt"
	"obor/internal/agents"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type CwdRule string
type WriteProfile string

const (
	CwdProject CwdRule = "project"
	CwdLane    CwdRule = "lane"
	// CwdRoleWorktree is a worktree serve owns, <lanes.dir>/<role> (the reviewer, the deep dive, the integrator),
	// detached; never a lane. Serve moves the reviewer's and the deep dive's to the head it hands them.
	CwdRoleWorktree  CwdRule      = "role-worktree"
	WriteNone        WriteProfile = "none"
	WriteAll         WriteProfile = "all"
	WriteSpec        WriteProfile = "spec"
	WriteReviewsOnly WriteProfile = "reviews"
	WriteList        WriteProfile = "list" // a custom role: only its WritePaths (none: writes nothing)
)

// Role records the defaults shared by setup, config validation, and the guard.
// EnvValue is the role's OBOR_ROLE value: every role has one (triage too), so the derived identity covers it.
type Role struct {
	Name         string
	EnvValue     string
	AgentSuffix  string
	Cwd          CwdRule
	Write        WriteProfile
	Stoppable    bool
	Dispatchable bool
	// Skill is the role's skill, the dir name under the kit's skills/ (the lead's "lead": skills/lead/SKILL.md): a
	// fresh start of a kind that takes a plugin's slash command gets it as /obor:<Skill>, any other kind a plain
	// prompt naming the file (StartPrompt); "" a role with no skill.
	Skill       string
	Optional    bool // counts (known agents, collisions) only when roles.<name> is configured
	GitReadOnly bool // runs git reads only (the guard's read list); the lead commits its files
	// Custom is a role a config row defines, a kit default row or the project's own: main checkout, git
	// read-only, never lane-bound or dispatchable, no push, writes only WritePaths.
	Custom bool
	// WritePaths are a custom role's writes, relative to the root: "dir/" a directory, anything else one file.
	WritePaths []string
	// Verbs are a custom role's wire methods serve admits it to as it admits the lead and the owner (
	// roles.<name>.verbs, each one of Verbs): an integration's role takes a task and briefs the lead. They add rights,
	// never remove one; a built-in role has none.
	Verbs []string
	// Seeds are the files setup role copies for a custom role when missing: a write path → its kit template under
	// templates/ (triage's docs/BUGS.md).
	Seeds map[string]string
}

var table = []Role{
	{Name: "lead", EnvValue: "lead", AgentSuffix: "lead", Cwd: CwdProject, Write: WriteAll, Skill: "lead"},
	// The integrator runs in its own worktree, not the merge scratch, where gates run: a review job may check
	// out the candidate there; its resolve jobs still work in the scratch the job names. Serve adds it (the launcher,
	// obor setup role) but never moves it.

	{Name: "integrator", EnvValue: "integrator", AgentSuffix: "int", Cwd: CwdRoleWorktree, Write: WriteNone},
	{Name: "worker", EnvValue: "worker", AgentSuffix: "<lane>", Cwd: CwdLane, Write: WriteSpec, Stoppable: true, Dispatchable: true},
	// The reviewer and the deep dive read their own worktree (a merge hold would put merges in the main checkout):
	// serve moves it to the head it hands them, so merges never wait. Their files go to the main checkout's
	// reviews.dir (the guard's WriteReviewsOnly).
	{Name: "reviewer", EnvValue: "reviewer", AgentSuffix: "rev", Cwd: CwdRoleWorktree, Write: WriteReviewsOnly, GitReadOnly: true},
	{Name: "deep_dive", EnvValue: "deep_dive", AgentSuffix: "deep-dive", Cwd: CwdRoleWorktree, Write: WriteReviewsOnly, Optional: true, GitReadOnly: true},
	// The owner's drive agent (obor drive): in a lane, with the worker's write limits and push denial, but it
	// commits on its branch, pulls no jobs, has no Stop-hook report demand and no wrong-tab guard. Never configured
	// (no roles.driver): obor drive starts it, named Drive's way.
	{Name: Driver, EnvValue: Driver, AgentSuffix: "drive", Cwd: CwdLane, Write: WriteSpec, Optional: true},
}

// defaultRows are the custom roles the kit ships (advisor, researcher and triage left the table): a config row of
// the name sets its model (a string) or replaces its write list (an object with write). Their doc is the project's
// <paths.agents>/<name>.md, else the kit's templates/agents/<name>.md.
var defaultRows = []Role{
	Custom("advisor", []string{"docs/research/", "docs/plan/"}),
	Custom("researcher", []string{"docs/research/"}),
	seeded(Custom("triage", []string{"docs/BUGS.md"}), "docs/BUGS.md", "BUGS.md"),
}

func seeded(r Role, path, template string) Role {
	r.Seeds = map[string]string{path: template}
	return r
}

// DefaultRow is the kit's default row of a custom role name.
func DefaultRow(name string) (Role, bool) {
	for _, r := range defaultRows {
		if r.Name == name {
			return r, true
		}
	}
	return Role{}, false
}

// DefaultRows returns a copy of the kit's default rows, in their order.
func DefaultRows() []Role { return append([]Role(nil), defaultRows...) }

// Custom is the custom role name writing only write: an advisor-like role in the main checkout, its agent
// <prefix>-<name, _ → ->, OBOR_ROLE=<name>.
func Custom(name string, write []string) Role {
	return Role{Name: name, EnvValue: name, AgentSuffix: strings.ReplaceAll(name, "_", "-"), Cwd: CwdProject,
		Write: WriteList, WritePaths: write, Optional: true, GitReadOnly: true, Custom: true}
}

// Verbs are the wire methods a custom role's roles.<name>.verbs may name: the lead's and the owner's calls an
// integration needs to take a task (spec_set, dispatch), follow it (watch) and brief the lead or a role agent (send,
// brief). The names are internal/app/wire's Method* (its test keeps the two alike); serve's admission of each reads
// HasVerb.
var Verbs = []string{"spec_set", "dispatch", "watch", "send", "brief"}

// HasVerb: r is a custom role whose verbs name method.
func (r Role) HasVerb(method string) bool {
	return r.Custom && slices.Contains(r.Verbs, method)
}

// CustomNameRE is what a custom role's name must match.
var CustomNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}$`)

// CheckCustomName is why name cannot name a custom role (nil: it can): it must match CustomNameRE and be neither a
// table role's name nor its agent suffix (its own suffix, _ → -, neither), nor reserved (none, leads).
func CheckCustomName(name string) error {
	if !CustomNameRE.MatchString(name) {
		return fmt.Errorf("a custom role's name must match %s", CustomNameRE)
	}
	if name == "none" || name == "leads" { // the role of a session with none; the removed roles.leads
		return fmt.Errorf("%s is reserved", name)
	}
	suffix := strings.ReplaceAll(name, "_", "-")
	for _, r := range table {
		for _, n := range []string{name, suffix} {
			if n == r.Name || n == r.AgentSuffix || n == strings.ReplaceAll(r.Name, "_", "-") {
				return fmt.Errorf("collides with the built-in role %s (its name or agent suffix)", r.Name)
			}
		}
	}
	return nil
}

// DocFile is the file name of the role's text: a custom role's <name>.md, a table role's with _ → - (deep-dive.md).
func (r Role) DocFile() string {
	if r.Custom {
		return r.Name + ".md"
	}
	return strings.ReplaceAll(r.Name, "_", "-") + ".md"
}

// Driver is the owner's drive agent's role.
const Driver = "driver"

// DriveAgent is the drive agent's name in a lane whose worker is worker: <worker>-drive, a name of its own so its pane
// (in the owner's tab) never shares a label with the lane's worker pane.
func DriveAgent(worker string) string { return worker + "-drive" }

// LaneBound: role works in a lane worktree and edits only there (the worker, the driver).
func LaneBound(role string) bool { return role == "worker" || role == Driver }

// NoSubagents: role starts with its CLI's subagent tools off (the worker, the owner's drive agent, the integrator).
// Subagents are for read-only work; a lane's turn and the integrator's are not.
func NoSubagents(role string) bool { return LaneBound(role) || role == "integrator" }

// All returns a copy of the built-in table in its stable order (config.Config.Roles adds the custom rows).
func All() []Role { return append([]Role(nil), table...) }

// Lookup returns the table entry for a role name (a built-in role; config.Config.Role also finds custom ones).
func Lookup(name string) (Role, bool) {
	for _, role := range table {
		if role.Name == name {
			return role, true
		}
	}
	return Role{}, false
}

// LookupEnv finds a role by its OBOR_ROLE value. Roles without an exported env value are not found.
func LookupEnv(value string) (Role, bool) {
	for _, role := range table {
		if value != "" && role.EnvValue == value {
			return role, true
		}
	}
	return Role{}, false
}

// AgentName is the table default: <prefix>-<role suffix>, a worker's suffix from its lane name (a name is
// derived, never configured).
func (r Role) AgentName(prefix, lane string) string {
	suffix := r.AgentSuffix
	if r.Name == "worker" {
		suffix = strings.ToLower(lane)
	}
	if suffix == "" || prefix == "" {
		return ""
	}
	return prefix + "-" + suffix
}

// LaneAgent returns the name of a lane's worker: <prefix>-<lane lower> (the name is derived, no lane row names
// one). The bare lane lower (o-01) is no name: agent names are machine-wide, and another project's agent may be
// named like a lane here.
func LaneAgent(lane, prefix string) string {
	return prefix + "-" + strings.ToLower(lane)
}

// SkillFile is the role's skill file in kit: <kit>/skills/<Skill>/SKILL.md, the one file of every kind. "" when the
// role has no skill or there is no kit to name.
func (r Role) SkillFile(kit string) string {
	if r.Skill == "" || kit == "" {
		return ""
	}
	return filepath.Join(kit, "skills", r.Skill, "SKILL.md")
}

// StartPrompt is the first prompt of a fresh start of kind k in this role, from the skill the role names: a kind
// that takes a plugin's slash command as its first prompt (agents.Caps.Skills) gets /obor:<skill> (the lead's
// /obor:lead); any other kind, none included, gets a plain prompt naming the skill file in kit (`[obor] read
// <kit>/skills/lead/SKILL.md and follow it`). "" when the role has no skill, or kind k takes no slash command and kit
// is "" (there is no file to name).
func (r Role) StartPrompt(k agents.Kind, kit string) string {
	if r.Skill == "" {
		return ""
	}
	if k != nil && k.Caps().Skills {
		return "/obor:" + r.Skill
	}
	if file := r.SkillFile(kit); file != "" {
		return "[obor] read " + file + " and follow it"
	}
	return ""
}

// HandoffPrompt is StartPrompt's handoff form, for a fresh session that continues from a Handoff: the role's slash
// command with the argument `handoff` (the lead's `/obor:lead handoff`), else its skill-file prompt with the argument
// spelled out (`[obor] read <kit>/skills/lead/SKILL.md and follow it, with the argument handoff`); "" where StartPrompt
// is.
func (r Role) HandoffPrompt(k agents.Kind, kit string) string {
	p := r.StartPrompt(k, kit)
	switch {
	case p == "":
		return ""
	case strings.HasPrefix(p, "/"): // a slash command takes its argument as a word
		return p + " handoff"
	default: // a sentence: a bare ` handoff` would read as part of it
		return p + ", with the argument handoff"
	}
}
