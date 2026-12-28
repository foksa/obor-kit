// Package config loads a project's effective config: .obor/local.json merged into .obor/config.json as JSON (objects
// merge key by key; null, lists and scalars are replaced: jq's *), decoded over the defaults, then the derived keys
// (lanes.dir, the merge scratch, claude settings).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"obor/internal/agents"
	"obor/internal/roles"
	"obor/internal/terminal"
)

// AgentNameRE is what an agent name obor starts must match.
var AgentNameRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// ErrNoConfig: the project has no .obor/config.json (exit 3; hooks no-op).
var ErrNoConfig = errors.New("no config")

// Data is the config file's shape, version 2 (docs/research/config-shape.md §2): eleven top-level keys, ten groups by
// what they are about and the version. Its field comments are the reference for each key. A key it does not name is
// dropped with a warning, or failed by obor config validate.
type Data struct {
	// Version is the shape of this file: 2.
	Version *int    `json:"version,omitempty"`
	Project Project `json:"project"`
	Lanes   Lanes   `json:"lanes"`
	Agents  Agents  `json:"agents"`
	Rules   Rules   `json:"rules"`
	Merge   Merge   `json:"merge"`
	Nightly Nightly `json:"nightly,omitzero"`
	// Commands are the project's own commands, commands.<name>: named in merge.by_path.rules[].run,
	// merge.by_path.guard or nightly.also_run, or run by `obor run <name>`. The seven commands obor runs by a fixed
	// name live in their groups (Config.Command finds them).
	Commands Ordered[Command] `json:"commands"`
	Checks   Checks           `json:"checks,omitzero"`
	Reviews  Reviews          `json:"reviews,omitzero"`
	Web      Web              `json:"web,omitzero"`
}

// Web is `web`: obor web's control switch.
type Web struct {
	// Control is whether obor web may prompt and interrupt agents and resume a lane worker's task: "off" (the default:
	// the page reads the screen and status only) or "on" (it prompts, interrupts and resumes too). Serve refuses a
	// web-sourced prompt, interrupt or resume while off; the owner's shell (source cli) is never gated.
	Control string `json:"control,omitempty"`
}

// The values of web.control.
const (
	WebControlOff = "off"
	WebControlOn  = "on"
)

// ShapeVersion is the config shape this obor reads: Data's. obor config validate fails a file that says another one.
const ShapeVersion = 2

// p is a path: one key per step.
func p(keys ...string) []string { return keys }

// Project is `project`: what the project is called and what its ids look like.
type Project struct {
	// Name is the name obor send, obor projects and the web page use. Default: the directory's name.
	Name string `json:"name,omitempty"`
	// AgentPrefix: agents are named <prefix>-lead, <prefix>-int, <prefix>-l-01.
	AgentPrefix string `json:"agent_prefix,omitempty"`
	// TaskIDPattern is what a task id looks like (Go RE2). Default T-[0-9]+[a-z]?.
	TaskIDPattern string `json:"task_id_pattern"`
}

// Lanes is `lanes`: how many lanes, where they are and what every lane gets.
type Lanes struct {
	// Count is how many lanes: L-01 … L-NN.
	Count int `json:"count,omitempty"`
	// Dir is the directory of the lane worktrees. Default ../<repo>-wt.
	Dir string `json:"dir"`
	// TaskBranch is the branch a lane works on, {id} the task's. Default task/{id}.
	TaskBranch string `json:"task_branch"`
	// Links are paths symlinked from the main checkout into every lane (untracked files a lane needs).
	Links []string `json:"links"`
	// Setup is the command that prepares a new lane (also run in the merge scratch, the nightly's worktree and a role
	// worktree serve moves to a head).
	Setup Command `json:"setup,omitzero"`
	// Ready is the command that says a lane is still set up.
	Ready Command `json:"ready,omitzero"`
	// CPUs are the CPUs every process in a lane may use (OBOR_LANE_CPUS; Env's {cpus}). Default 2.
	CPUs *int `json:"cpus,omitempty"`
	// Env is the env every process in a lane gets beside the generic facts, NAME: value; {cpus} stands for CPUs
	// Unset: only the facts.
	Env map[string]string `json:"env,omitempty"`
}

// Agents is `agents`: which model does what, and how each agent CLI starts.
type Agents struct {
	// Roles is the model of each role, `<model>[:<effort>]`; an object {model, write, verbs, subagents} defines a
	// custom role (a built-in's object takes only model and subagents).
	Roles Roles `json:"roles"`
	// Difficulty is the models a hard, medium or simple task goes to, first free one first; every level is required.
	Difficulty map[string][]string `json:"difficulty,omitempty"`
	// Kinds is kinds.<kind>: extra args for every start of that CLI, a note for its work jobs (the kind's own is the
	// kind's; a config note belongs in the project's AGENTS.md, and config validate warns of it), a plugin kind's
	// executable.
	Kinds Ordered[KindEntry] `json:"kinds,omitzero"`
	// Models is models.<name> {kind, id}: the project's models, the one place a model name resolves (Config.Model).
	Models Ordered[ModelEntry] `json:"models,omitzero"`
	// HandoffTokens is the context size above which the lead is reminded to hand off. Default 500000.
	HandoffTokens *int64 `json:"handoff_tokens,omitempty"`
	// Confirmed: the owner went through the models above with the lead; false or absent: the lead asks.
	Confirmed *bool `json:"confirmed,omitempty"`
	// DocsDir is where the project's role docs are. Default docs/agents.
	DocsDir string `json:"docs_dir,omitempty"`
}

// Rules is `rules`: what an agent may not do.
type Rules struct {
	// MayPush are the roles that may git push. Default: none.
	MayPush []string `json:"may_push,omitzero"`
	// ProtectedFiles are the files only the lead edits, unless a task's spec unlocks one.
	ProtectedFiles []string `json:"protected_files"`
	// DenyCommands are shell commands denied for every agent.
	DenyCommands []DenyCommand `json:"deny_commands,omitzero"`
}

// DenyCommand is rules.deny_commands[i]: a command the agent guard denies for every role. Match is a regex on
// the resolved command line (the program by its basename, its words one space apart, quotes removed); Alone denies a
// matching command run alone (and so also two at once), without it only two matching commands run at once — a
// sibling background unit pair, xargs -P, parallel — are denied. Message is the deny line.
type DenyCommand struct {
	Match   string `json:"match"`
	Alone   bool   `json:"alone,omitempty"`
	Message string `json:"message"`
}

// Merge is `merge`: what a merge must pass and where it lands.
type Merge struct {
	// TargetBranch is the branch tasks merge into. Default main.
	TargetBranch string `json:"target_branch"`
	// Workflow is how a task lands: one of WorkflowKinds; absent: scratch-ff.
	Workflow string `json:"workflow,omitempty"`
	// Style is the commit a task lands as: one of MergeStyles; absent: merge.
	Style string `json:"style,omitempty"`
	// Compile is what the merge slot runs on every merge.
	Compile Command `json:"compile,omitzero"`
	// Check is what every merge must pass (run in the task's lane); the full check when by_path picks no smaller one.
	Check Command `json:"check,omitzero"`
	// ByPath picks a smaller check by the changed paths (design "Change-based merge checks").
	ByPath ByPath `json:"by_path,omitzero"`
	// Retest runs a red check's failing tests once more; {tests} is their names joined by its join (default |).
	Retest Command `json:"retest,omitzero"`
	// After runs in the main checkout after a merge, only when one of its when_changed globs changed.
	After Command `json:"after,omitzero"`
}

// ByPath is merge.by_path: the checks chosen by changed path (Classify takes it whole).
type ByPath struct {
	// Guard is a command (by name) that must pass before a smaller check is trusted. Unset: every merge runs
	// merge.check.
	Guard string `json:"guard,omitempty"`
	// NoCheck are files that need no check of their own. Default docs/**.
	NoCheck []string `json:"no_check,omitzero"`
	// Rules: a change inside a rule's paths runs the commands in its run instead of merge.check.
	Rules List[PathRule] `json:"rules,omitzero"`
}

// PathRule is one merge.by_path.rules entry.
type PathRule struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
	// Run are the commands, by name.
	Run  []string `json:"run,omitzero"`
	Full bool     `json:"full,omitempty"`
	// AlsoOnFull runs them after merge.check too when the merge is a full one: a lane with a file only this
	// rule covers, beside an unmatched one, still runs it. Meaningless with Full: obor config validate refuses the pair.
	AlsoOnFull bool `json:"also_on_full,omitempty"`
}

// Nightly is `nightly`: the nightly run on the target branch.
type Nightly struct {
	// At is the local time of the nightly ("HH:MM"); absent: no nightly.
	At string `json:"at,omitempty"`
	// SlowCheck is the slow tier: the nightly runs lanes.setup, merge.check, then this, and is RED when one fails.
	SlowCheck Command `json:"slow_check,omitzero"`
	// AlsoRun are commands, by name, run after those, in order; a failure is a WARN line, never RED. A name
	// must be a defined command and no gating one.
	AlsoRun []string `json:"also_run,omitzero"`
}

// Checks is `checks`: how checks run on this machine and how their output is read.
type Checks struct {
	// HeavyAtOnce is how many commands marked "heavy": true run at once on this machine. Default 2.
	HeavyAtOnce *int `json:"heavy_at_once,omitempty"`
	// CPUsPerCheck is exported to a check as CHECK_CPUS. Default: cores / heavy_at_once, at least 1.
	CPUsPerCheck *int `json:"cpus_per_check,omitempty"`
	// SlotDir is where the slot files are. Default /tmp/obor-check-slots.
	SlotDir string `json:"slot_dir,omitempty"`
	Output  Output `json:"output,omitzero"`
}

// Output is checks.output: how a check's output is read.
type Output struct {
	// Summary is the part of a check's output that goes into its result line.
	Summary string `json:"summary,omitempty"`
	// Failure picks the lines of a red check's output that go into the RED line.
	Failure string `json:"failure,omitempty"`
	// FailedTest and FailedPackage read the failing tests and packages from those lines (the name in the
	// group test, package), for the retest and obor flakes. Unset: no flake parsing.
	FailedTest    string `json:"failed_test,omitempty"`
	FailedPackage string `json:"failed_package,omitempty"`
}

// Reviews is `reviews`.
type Reviews struct {
	// Dir is where the reviewer writes an open review. Default docs/reviews.
	Dir string `json:"dir,omitempty"`
	// HardTasks is whether a merged Difficulty: hard task asks for a review by itself. Default true.
	HardTasks *bool `json:"hard_tasks,omitempty"`
	// DueAfter is how many unreviewed merges make obor status say a review is due (more than it). Default 3; 0: never.
	DueAfter *int `json:"due_after,omitempty"`
}

// DefaultReviewDueAfter is reviews.due_after when the file sets none: more than this many unreviewed merges make
// obor status say a review is due.
const DefaultReviewDueAfter = 3

// ReviewHardTasks is reviews.hard_tasks (default true): whether a merged Difficulty: hard task asks for a review by
// itself.
func (c *Config) ReviewHardTasks() bool {
	return c == nil || c.Data.Reviews.HardTasks == nil || *c.Data.Reviews.HardTasks
}

// ReviewDueAfter is reviews.due_after (default DefaultReviewDueAfter; 0: never due): more than this many unreviewed
// merges make obor status say a review is due.
func (c *Config) ReviewDueAfter() int {
	if c == nil || c.Data.Reviews.DueAfter == nil {
		return DefaultReviewDueAfter
	}
	return *c.Data.Reviews.DueAfter
}

// DefaultMainBranch is merge.target_branch when the file sets none.
const DefaultMainBranch = "main"

// MainBranch is merge.target_branch, the branch tasks merge into (DefaultMainBranch when the file sets none).
func (c *Config) MainBranch() string {
	if c.Data.Merge.TargetBranch != "" {
		return c.Data.Merge.TargetBranch
	}
	return DefaultMainBranch
}

// The workflow kinds serve has an implementation of (internal/checks' ScratchFF: the merge slot, the lane test, the
// fast-forward publish).
const DefaultWorkflow = "scratch-ff"

var WorkflowKinds = []string{DefaultWorkflow}

// WorkflowKind is merge.workflow, else DefaultWorkflow.
func (c *Config) WorkflowKind() string {
	if c != nil && c.Data.Merge.Workflow != "" {
		return c.Data.Merge.Workflow
	}
	return DefaultWorkflow
}

// The merge styles: how the gate commits a task's merge onto the target. MergeStyleMerge is a merge commit (its
// parents the target and the submitted sha); MergeStyleSquash is one commit whose one parent is the target, with the
// merge's tree.
const (
	MergeStyleMerge  = "merge"
	MergeStyleSquash = "squash"
)

var MergeStyles = []string{MergeStyleMerge, MergeStyleSquash}

// MergeStyle is merge.style, else MergeStyleMerge.
func (c *Config) MergeStyle() string {
	if c != nil && c.Data.Merge.Style != "" {
		return c.Data.Merge.Style
	}
	return MergeStyleMerge
}

// KindFile is where the project's terminal kind is recorded: <root>/.obor/state/terminal-kind, one line. obor init and
// obor lead's move write the caller's terminal there (project.RecordKind, the one writer); Config.TerminalKind is its
// one reader.
func KindFile(root string) string {
	return filepath.Join(root, ".obor", "state", "terminal-kind")
}

// kindRecord is KindFile as read at a config's load: the kind it names ("": none or an empty file) and whether the
// file is there.
type kindRecord struct {
	name     string
	recorded bool
}

// readKind is KindFile at root (none for root ""): an absent or empty record is none, any other read
// failure is an error naming the path.
func readKind(root string) (kindRecord, error) {
	if root == "" {
		return kindRecord{}, nil
	}
	b, err := os.ReadFile(KindFile(root))
	if errors.Is(err, os.ErrNotExist) {
		return kindRecord{}, nil
	}
	if err != nil {
		return kindRecord{}, fmt.Errorf("obor: cannot read %s: %w", KindFile(root), err)
	}
	return kindRecord{name: strings.TrimSpace(string(b)), recorded: true}, nil
}

// TerminalKind is the terminal kind the project runs: KindFile's, read at the config's load; else the default
// terminal's (terminal.Default).
func (c *Config) TerminalKind() string {
	switch {
	case c == nil:
	case c.kind.recorded && c.kind.name != "":
		return c.kind.name
	}
	return terminal.Default.Name
}

// KindAt is TerminalKind of the project at root, read with no config load.
func KindAt(root string) (string, error) {
	kind, err := readKind(root)
	if err != nil {
		return "", err
	}
	return (&Config{kind: kind}).TerminalKind(), nil
}

// KindRecorded is whether KindFile was there at the config's load.
func (c *Config) KindRecorded() bool { return c != nil && c.kind.recorded }

// OnTerminal is a config of no project with kind as its terminal kind (recorded): what obor init builds its terminal
// from before the project has a config.
func OnTerminal(kind string) *Config { return &Config{kind: kindRecord{name: kind, recorded: true}} }

// WebControl is web.control: "off" (the default) or "on". A value validate refuses reads as off.
func (c *Config) WebControl() string {
	if c != nil && c.Data.Web.Control == WebControlOn {
		return WebControlOn
	}
	return WebControlOff
}

// WebControlOn is whether obor web may prompt and interrupt agents and resume a worker's task (web.control is "on").
func (c *Config) WebControlOn() bool { return c.WebControl() == WebControlOn }

// Command is a command: commands.<name>, or one of the seven obor runs by a fixed name in its group (FixedCommands).
// A string is {cmd}, null or absent is unset. Name is the name it is run by. When (merge.after's when_changed) and
// Join (merge.retest's join) mean something only there.
type Command struct {
	Name    string   `json:"-"`
	Cmd     string   `json:"cmd"`
	Timeout int      `json:"timeout,omitempty"`
	Heavy   bool     `json:"heavy,omitempty"` // takes a machine-wide check slot (obor run)
	When    []string `json:"when_changed,omitzero"`
	Join    string   `json:"join,omitempty"`
}

type command Command // Command without its JSON methods

func (c *Command) UnmarshalJSON(b []byte) error {
	switch b[0] {
	case 'n':
		*c = Command{}
		return nil
	case '"':
		*c = Command{}
		return json.Unmarshal(b, &c.Cmd)
	}
	return strict(b, (*command)(c))
}

// MarshalJSON writes a command that is only a cmd as its string (null when unset).
func (c Command) MarshalJSON() ([]byte, error) {
	if Compact(command(c)) == Compact(command{Cmd: c.Cmd}) {
		if c.Cmd == "" {
			return []byte("null"), nil
		}
		return []byte(Compact(c.Cmd)), nil
	}
	return []byte(Compact(command(c))), nil
}

// Roles is agents.roles: agents.roles.<name> in config order, a table role's model ref or a custom role's row
// (RoleEntry; a null member is no member).
type Roles struct {
	Ordered[RoleEntry]
}

func (r *Roles) UnmarshalJSON(b []byte) error {
	*r = Roles{}
	if string(b) == "null" {
		return nil
	}
	ms, ok := object(b)
	if !ok {
		return errors.New("agents.roles: must be an object")
	}
	var kept []member
	for _, m := range ms {
		if string(m.Val) != "null" {
			kept = append(kept, m)
		}
	}
	return r.Ordered.UnmarshalJSON(joinMembers(kept))
}

// entry is agents.roles.<name>; ok false when not configured.
func (r *Roles) entry(name string) (RoleEntry, bool) {
	e, ok := r.M[name]
	return e, ok
}

// RoleEntry is agents.roles.<name>: a model ref string ("": configured, no model named), or a custom role's
// object {"model": "<ref>", "write": ["<dir>/", "<file>"], "verbs": ["spec_set", …], "args": {"<kind>": […]},
// "subagents": true|false} (Object; a built-in's object takes only model and subagents: validate fails the rest).
// Write is nil when the entry names no write list (a string, or an object without write: a kit default row
// keeps its own). Verbs are the wire methods serve admits the role to (roles.Verbs; a built-in role has none: validate
// fails them). Args are the CLI's own flags a start of the role appends for the kind of its model
// (agents.roles.<name>.args.<kind>: a list for another kind is ignored). Subagents is whether a start of the role
// keeps its CLI's subagent tools (Config.Subagents resolves it; nil is unset, the default rule).
type RoleEntry struct {
	Model     string              `json:"model"`
	Write     []string            `json:"write,omitzero"`
	Verbs     []string            `json:"verbs,omitzero"`
	Args      map[string][]string `json:"args,omitzero"`
	Subagents *bool               `json:"subagents,omitempty"`
	Object    bool                `json:"-"`
}

func (e *RoleEntry) UnmarshalJSON(b []byte) error {
	*e = RoleEntry{}
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &e.Model)
	}
	var o struct {
		Model     string              `json:"model"`
		Write     *[]string           `json:"write"`
		Verbs     []string            `json:"verbs"`
		Args      map[string][]string `json:"args"`
		Subagents *bool               `json:"subagents"`
	}
	if err := strict(b, &o); err != nil {
		return err
	}
	e.Model, e.Object, e.Verbs, e.Args, e.Subagents = o.Model, true, o.Verbs, o.Args, o.Subagents
	if o.Write != nil {
		e.Write = append([]string{}, *o.Write...)
	}
	return nil
}

func (e RoleEntry) MarshalJSON() ([]byte, error) {
	if !e.Object {
		return []byte(Compact(e.Model)), nil
	}
	type plain RoleEntry
	return []byte(Compact(plain(e))), nil
}

// SetupConfirmed is the owner's answer to the setup table (agents.confirmed): absent is not confirmed.
func (c *Config) SetupConfirmed() bool {
	return c.Data.Agents.Confirmed != nil && *c.Data.Agents.Confirmed
}

// SetupConfirmedSet: the config has agents.confirmed at all (false is an answer; absent is not).
func (c *Config) SetupConfirmedSet() bool { return c.Data.Agents.Confirmed != nil }

// MergeSummaryRegex is checks.output.summary: the part of a check's output that goes into its result line.
func (c *Config) MergeSummaryRegex() string { return c.Data.Checks.Output.Summary }

// MergeFailGrep is checks.output.failure: the lines of a red check's output that go into the RED line.
func (c *Config) MergeFailGrep() string { return c.Data.Checks.Output.Failure }

// MergeFlakeRegex is checks.output's failed_test and failed_package, as the pair the flake parse reads (nil when both
// are unset).
func (c *Config) MergeFlakeRegex() []string {
	o := c.Data.Checks.Output
	if o.FailedTest == "" && o.FailedPackage == "" {
		return nil
	}
	return []string{o.FailedTest, o.FailedPackage}
}

// MergeGuard is merge.by_path.guard: the command that must pass before a smaller check is trusted.
func (c *Config) MergeGuard() string { return c.Data.Merge.ByPath.Guard }

// MergeNightlyCommands is nightly.also_run: the commands `obor nightly` runs after its gating checks, in order.
func (c *Config) MergeNightlyCommands() []string { return c.Data.Nightly.AlsoRun }

// ByPath is merge.by_path as a value: what classifies a merge (Classify's guard, no-check files and rules) takes it
// whole.
func (c *Config) ByPath() ByPath { return c.Data.Merge.ByPath }

// DefaultRetestJoin is merge.retest.join's default: a regexp's alternatives separator, the form a retest's -run takes.
const DefaultRetestJoin = "|"

// RetestJoin is merge.retest.join, else DefaultRetestJoin.
func (c *Config) RetestJoin() string {
	if c != nil && c.Data.Merge.Retest.Join != "" {
		return c.Data.Merge.Retest.Join
	}
	return DefaultRetestJoin
}

// NightlyAt is nightly.at ("HH:MM" local time): when obor serve runs the nightly full check; "" is never.
func (c *Config) NightlyAt() string { return c.Data.Nightly.At }

// ReportSections are the sections a worker's task_done report must have, each a `Name:` label: built in, the
// done_file_sections key they came from is retired.
var ReportSections = []string{"Summary", "Self-check", "Skipped", "Open questions"}

// Defaults is a fresh copy each call: decoding reuses a slice's backing array. A null in the files leaves a default.
func Defaults() Data {
	return Data{
		Project: Project{TaskIDPattern: "T-[0-9]+[a-z]?"},
		Lanes:   Lanes{TaskBranch: "task/{id}", Links: []string{}},
		Agents:  Agents{DocsDir: "docs/agents"},
		Rules:   Rules{ProtectedFiles: []string{}},
		Merge:   Merge{TargetBranch: DefaultMainBranch},
		Web:     Web{Control: WebControlOff},
	}
}

// Config is the effective config of the project at Root.
type Config struct {
	Root       string
	Data       Data
	json       []byte   // Data as JSON, for Get
	local      []byte   // .obor/local.json's bytes (nil: none), for Edit's override check
	unknownErr error    // LoadReader's warning when read dropped an unknown key
	unknownIn  []string // the unknown keys config.json itself has (the others are local.json's), for LoadForValidate
	kinds      agents.Kinds
	kind       kindRecord // KindFile as read at load (TerminalKind)
}

// Load builds the effective config of the project whose main checkout is root (absolute, physical): config.json and
// local.json merged as JSON (mergeConfig), decoded once over the defaults, then the derived keys. A key this binary does not
// know (the config is newer than the binary, or the key was retired) is ignored with one warning per key and process
// on Warn, for every command, hook, reader and serve alike: only obor config validate
// (LoadForValidate) refuses one.
func Load(root string) (*Config, error) {
	c, unknown, err := read(root)
	for _, key := range unknown {
		warnUnknown(root, key)
	}
	return c, err
}

// LoadForValidate is Load for obor config validate (and the merge guard that runs it), the one strict place:
// unknown are its FAIL lines, one per key this binary does not know, naming it and its file; cfg is the
// config without them, for the other checks. Nothing goes to Warn. Every other error is Load's.
func LoadForValidate(root string) (cfg *Config, unknown []string, err error) {
	c, keys, err := read(root)
	if err != nil {
		return nil, nil, err
	}
	for _, key := range keys {
		file := "local.json"
		if slices.Contains(c.unknownIn, key) {
			file = "config.json"
		}
		why := "unknown to this obor (retired, or newer than this binary): delete it"
		if use, ok := retiredKeys[key]; ok {
			why = "retired: use " + use
		}
		unknown = append(unknown, "FAIL ."+key+": "+why+" (.obor/"+file+")")
	}
	return c, unknown, nil
}

// retiredKeys is what validate's FAIL line names in place of a key this obor retired, by the key's dotted path.
var retiredKeys = map[string]string{
	"lanes.list":       "lanes.count (how many lanes)",
	"project.terminal": "the terminal kind is recorded in .obor/state/terminal-kind (obor init, obor lead)",
}

// LoadHook is Load for the hooks: a key this binary does not know is ignored, as Load does, but
// returned in unknown instead of warned of on Warn (the SessionStart hook names them; the others say nothing). Every
// other error is Load's: the hooks then fail closed (Fallback).
func LoadHook(root string) (*Config, []string, error) { return read(root) }

// LoadReader is Load for the readers (obor status, obor stop/start, obor web): a key this binary does not know (a
// config newer than a long-running obor web, or a key this obor retired) is ignored, and warn names it, instead of
// going to Warn. Every other error is Load's; obor config validate (LoadForValidate) refuses such a config. Every
// loader is lenient, validate strict: that is the contract.
func LoadReader(root string) (cfg *Config, warn string, err error) {
	c, unknown, err := read(root)
	if err != nil {
		return c, "", err
	}
	var warns []string
	if len(unknown) > 0 {
		warns = append(warns, "WARN "+strings.TrimPrefix(c.unknownErr.Error(), "obor: ")+
			" ignored: this obor does not know it — either this binary is older than the config (restart it) or the"+
			" key was retired (obor config validate names it; delete it)")
	}
	return c, strings.Join(warns, "; "), nil
}

// Warn receives Load's warnings.
var Warn io.Writer = os.Stderr

var warned sync.Map // "<file>: <key path>" already warned of in this process

// warnOnce writes line to Warn once per process and id.
func warnOnce(id, line string) {
	if _, dup := warned.LoadOrStore(id, true); !dup {
		fmt.Fprintln(Warn, line)
	}
}

// unknownKey names an unknown key (a dotted path), named as encoding/json names an unknown field.
type unknownKey struct{ file, key string }

func (u unknownKey) Error() string {
	last := u.key[strings.LastIndex(u.key, ".")+1:]
	if last == u.key {
		return fmt.Sprintf("obor: %s: unknown field %q", u.file, u.key)
	}
	return fmt.Sprintf("obor: %s: unknown field %q (%s)", u.file, last, u.key)
}

// read reads and merges the files once and decodes them over the defaults, the keys this binary does not know dropped
// and returned in unknown (dotted paths, file order). err is every other failure (with no config and no unknown).
func read(root string) (*Config, []string, error) { return readWith(root, nil) }

// LoadWith is Load of the project at root with doc in place of its config.json's bytes (local.json read as it
// is): what a config change would load as, before it is written (obor web's setup edit).
func LoadWith(root string, doc []byte) (*Config, error) {
	c, _, err := readWith(root, doc)
	return c, err
}

// LoadMain is Load of the project's .obor/config.json alone, without .obor/local.json: what a migration of the
// committed file decides from (obor setup agents'), so a per-machine overlay adds no reference to it and suppresses
// none of its entries.
func LoadMain(root string) (*Config, error) {
	c, _, err := readWithLocal(root, nil, false)
	return c, err
}

// readWith is readWithLocal with local.json read as it is.
func readWith(root string, doc []byte) (*Config, []string, error) {
	return readWithLocal(root, doc, true)
}

// readWithLocal is read with doc as config.json's bytes (nil: the file's): one struct, one decode; withLocal false
// leaves local.json out. local.json has no version of its own: a key it holds that this binary does not know is an
// unknown key like any other (WARN for readers, refused by validate, decision 2026-11-09).
func readWithLocal(root string, doc []byte, withLocal bool) (*Config, []string, error) {
	names := []string{"config.json", "local.json"}
	var files [2][]byte
	for i, name := range names {
		if i > 0 && !withLocal {
			break
		}
		path := filepath.Join(root, ".obor", name)
		b, err := os.ReadFile(path)
		if i == 0 && doc != nil {
			b, err = doc, nil
		}
		switch {
		case errors.Is(err, os.ErrNotExist) && i == 0:
			return nil, nil, fmt.Errorf("obor: no %s: %w", path, ErrNoConfig)
		case errors.Is(err, os.ErrNotExist):
			continue
		case err != nil:
			return nil, nil, fmt.Errorf("obor: cannot read %s", path)
		case !json.Valid(b):
			return nil, nil, fmt.Errorf("obor: %s is not valid JSON", path)
		}
		if _, ok := object(b); !ok {
			return nil, nil, fmt.Errorf("obor: %s is not a JSON object", path)
		}
		files[i] = b
	}
	merged := files[0]
	if files[1] != nil {
		merged = mergeConfig(files[0], files[1])
	}
	kind, err := readKind(root)
	if err != nil {
		return nil, nil, err
	}
	c := &Config{Root: root, Data: Defaults(), local: files[1], kind: kind}
	merged, unknown := dropUnknown(merged, reflect.TypeOf(c.Data), "")
	if err := strict(merged, &c.Data); err != nil {
		// Name the file at fault: config.json when it fails alone, else local.json.
		name := "local.json"
		if b, _ := dropUnknown(files[0], reflect.TypeOf(c.Data), ""); strict(b, &Data{}) != nil {
			name = "config.json"
		}
		msg := strings.TrimPrefix(err.Error(), "json: ")
		if at := badCommand(merged); at != "" {
			msg = at + ": " + msg
		}
		return nil, nil, fmt.Errorf("obor: %s: %s", filepath.Join(root, ".obor", name), msg)
	}
	c.Data.derive(filepath.Base(root))
	c.kinds = c.buildKinds()
	b, err := json.Marshal(c.Data)
	if err != nil {
		return nil, nil, fmt.Errorf("obor: cannot build the effective config: %w", err)
	}
	c.json = b
	if len(unknown) > 0 { // name config.json when it has one, else local.json
		c.unknownErr = unknownKey{filepath.Join(root, ".obor", "local.json"), unknown[0]}
		if _, c.unknownIn = dropUnknown(files[0], reflect.TypeOf(c.Data), ""); len(c.unknownIn) > 0 {
			c.unknownErr = unknownKey{filepath.Join(root, ".obor", "config.json"), c.unknownIn[0]}
		}
	}
	return c, unknown, nil
}

// badCommand is the dotted path of the first of FixedCommands whose value in doc does not decode ("" when none): the
// decoder names no field for an error a Command's own decode returns (commands.<name> are named by Ordered).
func badCommand(doc []byte) string {
	for _, name := range []string{"lane_setup", "lane_ready", "compile", "check", "retest", "after_merge", "check_milestone"} {
		at := FixedCommands[name]
		if v, _ := MemberAt(doc, at); v != nil && strict(v, &Command{}) != nil {
			return strings.Join(at, ".")
		}
	}
	return ""
}

// warnUnknown tells once per process that key (a dotted path) is ignored.
func warnUnknown(root, key string) {
	warnOnce(root+": "+key, fmt.Sprintf("obor: %s: unknown key %q ignored: this obor does not know it — either this"+
		" binary is older than the config (restart serve) or the key was retired (obor config validate names it; delete"+
		" it)", filepath.Join(root, ".obor"), key))
}

// derive fills what the files leave unset: lanes.dir.
func (d *Data) derive(base string) {
	if d.Lanes.Dir == "" {
		d.Lanes.Dir = "../" + base + "-wt"
	}
}

// Get is the JSON value at path in the effective config: "." is all of it, ".a.b" a key, ".a.0" or ".a[0]" a list
// item, `.a["k"]` a key with any characters but dots. Below a role row both row shapes walk as one object
// (roleWalkObject). ok false when there is no such key.
func (c *Config) Get(path string) (json.RawMessage, bool) {
	cur := json.RawMessage(c.json)
	path = strings.NewReplacer(`["`, ".", `"]`, "", "[", ".", "]", "").Replace(path)
	var at []string
	for _, k := range strings.Split(path, ".") {
		if k == "" {
			continue
		}
		if roleRowPath(at) {
			cur = roleWalkObject(cur)
		}
		at = append(at, k)
		var obj map[string]json.RawMessage
		var list []json.RawMessage
		i, numErr := strconv.Atoi(k)
		switch {
		case json.Unmarshal(cur, &obj) == nil && obj != nil:
			v, ok := obj[k]
			if !ok {
				return nil, false
			}
			cur = v
		case numErr == nil && json.Unmarshal(cur, &list) == nil && i >= 0 && i < len(list):
			cur = list[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// Lookup is Get, then for a key the effective config omits (an unset field with no default) the field's zero value:
// ok false only for a path that is neither set nor a known field. It walks the schema as dropUnknown does: a struct
// field is known whether set or not, but a member of a map, lane type, command etc. and a list index must exist.
func (c *Config) Lookup(path string) (json.RawMessage, bool) {
	if v, ok := c.Get(path); ok {
		return v, true
	}
	t := reflect.TypeOf(c.Data)
	cur := json.RawMessage(c.json)
	path = strings.NewReplacer(`["`, ".", `"]`, "", "[", ".", "]", "").Replace(path)
	for _, k := range strings.Split(path, ".") {
		if k == "" {
			continue
		}
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		member := func() (json.RawMessage, bool) {
			var obj map[string]json.RawMessage
			if json.Unmarshal(cur, &obj) != nil {
				return nil, false
			}
			v, ok := obj[k]
			return v, ok
		}
		if vt, ok := reflect.Zero(t).Interface().(valueTyper); ok {
			v, found := member()
			if !found {
				return nil, false
			}
			t, cur = vt.valueType(), v
			continue
		}
		switch t.Kind() {
		case reflect.Struct:
			f, ok := fieldOf(t, k)
			if !ok {
				return nil, false
			}
			if v, ok := shorthandField(cur, t, f); ok {
				t, cur = f.Type, v
				continue
			}
			t = f.Type
			cur, _ = member()
		case reflect.Map:
			v, found := member()
			if !found {
				return nil, false
			}
			t, cur = t.Elem(), v
		case reflect.Slice:
			var list []json.RawMessage
			i, err := strconv.Atoi(k)
			if err != nil || json.Unmarshal(cur, &list) != nil || i < 0 || i >= len(list) {
				return nil, false
			}
			t, cur = t.Elem(), list[i]
		default:
			return nil, false
		}
	}
	if cur != nil {
		return cur, true
	}
	b, err := json.Marshal(reflect.Zero(t).Interface())
	return b, err == nil
}

// shorthandField is the value of t's field key in cur when cur is a shorthand (a command or lane given as a string,
// which the effective JSON keeps): cur decoded into t, then that field. ok false when cur is no shorthand.
func shorthandField(cur json.RawMessage, t reflect.Type, f reflect.StructField) (json.RawMessage, bool) {
	if len(cur) == 0 || cur[0] == '{' || string(cur) == "null" {
		return nil, false
	}
	v := reflect.New(t)
	if strict(cur, v.Interface()) != nil {
		return nil, false
	}
	b, err := json.Marshal(v.Elem().FieldByIndex(f.Index).Interface())
	return b, err == nil
}

// Raw is `obor config get <path>`'s output: a string as is, anything else as indented JSON; ok false when absent or null.
func (c *Config) Raw(path string) (string, bool) {
	v, ok := c.Lookup(path)
	if !ok || string(v) == "null" {
		return "", false
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s, true
	}
	return strings.TrimSuffix(Pretty(v), "\n"), true
}

// LanesDir is the absolute, lexically normalised lanes dir.
func (c *Config) LanesDir() string { return AbsUnder(c.Root, c.Data.Lanes.Dir) }

// LanesDirSetting is lanes.dir as the config file stores it (relative to the root, or absolute): the template
// placeholder's value; LanesDir is the absolute form.
func (c *Config) LanesDirSetting() string { return c.Data.Lanes.Dir }

// LaneCount is how many lanes the config has: lanes.count (a negative count: none; validate refuses it).
func (c *Config) LaneCount() int { return max(c.Data.Lanes.Count, 0) }

// LaneLinks is lanes.links: the paths symlinked from the main checkout into every lane.
func (c *Config) LaneLinks() []string { return c.Data.Lanes.Links }

// AbsUnder is p if absolute, else root/p, lexically normalised (obor_path_norm).
func AbsUnder(root, p string) string {
	if !strings.HasPrefix(p, "/") {
		p = root + "/" + p
	}
	return filepath.Clean(p)
}

// Lane is one configured lane, pooled (it runs the model its dispatch picks): its agent is stopped once its task
// merged, and every dispatch starts a new one.
type Lane struct {
	Name, Dir string
}

// RoleConfig combines the shared role defaults with effective config overrides.
type RoleConfig struct {
	Role  roles.Role
	Agent string
	// Type is the model agents.roles.<role> names ("": none), Effort the effort after it (`opus:high`; "": the kind's
	// default).
	Type, Effort string
	Configured   bool
}

// AgentInfo is the role, lane, model (Type) and cwd resolved for a configured agent, and the effort its model ref
// names ("": the kind's default). A worker's Type is "": its dispatch picks the model.
type AgentInfo struct {
	Role, Lane, Type, Cwd string
	Effort                string
}

// LaneName is the name of the i-th lane (from 1): L-01 … L-99, L-100 ….
func LaneName(i int) string { return fmt.Sprintf("L-%02d", i) }

// Lanes is the configured lanes in order: L-01 … L-NN (lanes.count), each under the lanes dir.
func (c *Config) Lanes() []Lane {
	dir := c.LanesDir()
	out := make([]Lane, 0, c.LaneCount())
	for i := 1; i <= c.LaneCount(); i++ {
		name := LaneName(i)
		out = append(out, Lane{Name: name, Dir: dir + "/" + name})
	}
	return out
}

// Lane is the configured lane name (ok false: none).
func (c *Config) Lane(name string) (Lane, bool) {
	for _, l := range c.Lanes() {
		if l.Name == name {
			return l, true
		}
	}
	return Lane{}, false
}

// HasLane reports whether name is a configured lane.
func (c *Config) HasLane(name string) bool {
	_, ok := c.Lane(name)
	return ok
}

// DefaultHandoffTokens is handoff_tokens when the config sets none.
const DefaultHandoffTokens = 500000

// HandoffTokens is the handoff threshold (agents.handoff_tokens, else DefaultHandoffTokens; 0: off): the lead's
// reminder.
func (c *Config) HandoffTokens() int64 {
	if n := c.Data.Agents.HandoffTokens; n != nil {
		return *n
	}
	return DefaultHandoffTokens
}

// ProjectName is the name the project answers to: its config's name, else its root's base name ("" for no config).
func (c *Config) ProjectName() string {
	switch {
	case c == nil:
		return ""
	case c.Data.Project.Name != "":
		return c.Data.Project.Name
	}
	return filepath.Base(c.Root)
}

// NoPrefixLine is why an agent name derived from a config without project.agent_prefix is empty.
const NoPrefixLine = "project.agent_prefix is not set: obor init writes it"

// BadAgentName is the refusal line for an agent name that cannot start: an empty one derived from a config with no
// project.agent_prefix names that cause (cfg nil: no config to ask), any other names the name.
func BadAgentName(cfg *Config, name string) string {
	if name == "" && cfg != nil && cfg.Prefix() == "" {
		return NoPrefixLine
	}
	return fmt.Sprintf("bad agent name %q", name)
}

// Name is the name the config stores ("" when it sets none); ProjectName is the one to show.
func (c *Config) Name() string { return c.Data.Project.Name }

// Prefix is the agent prefix the config stores ("" when it sets none).
func (c *Config) Prefix() string { return c.Data.Project.AgentPrefix }

// FixedCommands are the commands obor runs by a fixed name, each with its home in shape 2 (config-shape.md §3): the
// names typed at a prompt and written in logs and steps stay (obor run check, <task>-check.log).
var FixedCommands = map[string][]string{
	"lane_setup":      {"lanes", "setup"},
	"lane_ready":      {"lanes", "ready"},
	"compile":         {"merge", "compile"},
	"check":           {"merge", "check"},
	"retest":          {"merge", "retest"},
	"after_merge":     {"merge", "after"},
	"check_milestone": {"nightly", "slow_check"},
}

// fixed is the command obor runs by the fixed name name (ok false: name is a project command's).
func (d *Data) fixed(name string) (Command, bool) {
	switch name {
	case "lane_setup":
		return d.Lanes.Setup, true
	case "lane_ready":
		return d.Lanes.Ready, true
	case "compile":
		return d.Merge.Compile, true
	case "check":
		return d.Merge.Check, true
	case "retest":
		return d.Merge.Retest, true
	case "after_merge":
		return d.Merge.After, true
	case "check_milestone":
		return d.Nightly.SlowCheck, true
	}
	return Command{}, false
}

// Command is the command run by name: one of the FixedCommands in its group, else commands.<name>; ok false when
// unset (absent, null or no cmd).
func (c *Config) Command(name string) (Command, bool) {
	cmd, ok := c.Data.fixed(name)
	if !ok {
		cmd = c.Data.Commands.M[name]
	}
	cmd.Name = name
	return cmd, cmd.Cmd != ""
}

// ReviewsDirSet is reviews.dir as the file sets it ("" when it sets none; ReviewsDir has the default).
func (c *Config) ReviewsDirSet() string { return c.Data.Reviews.Dir }

// Role is the one role lookup: a table role, a kit default row (roles.DefaultRow) or a custom role a
// agents.roles.<name> row adds, with its configured model ref; the agent's name is derived (roles.AgentName). A row whose
// name cannot name a custom role (roles.CheckCustomName) is no role (validate fails it); the driver is never
// configured (obor drive starts it).
func (c *Config) Role(name string) (RoleConfig, bool) {
	e, set := c.Data.Agents.Roles.entry(name)
	role, ok := roles.Lookup(name)
	switch {
	case ok:
		set = set && name != roles.Driver
	case roles.CheckCustomName(name) != nil:
		return RoleConfig{}, false
	default:
		role, ok = roles.DefaultRow(name)
		switch {
		case !ok && !set:
			return RoleConfig{}, false
		case !ok:
			role = roles.Custom(name, e.Write)
		case e.Write != nil: // an object replaces a default row's write list
			role.WritePaths = e.Write
		}
		role.Verbs = e.Verbs
	}
	rc := RoleConfig{Role: role}
	if role.Name != "worker" {
		rc.Agent = role.AgentName(c.Data.Project.AgentPrefix, "")
	}
	if set {
		rc.Configured = true
		rc.Type, rc.Effort = ParseModelRef(e.Model)
	}
	return rc, true
}

// RoleArgs are a role's args for kind (agents.roles.<name>.args.<kind>): the CLI's own flags a start of the role
// carries after agents.kinds.<kind>.args, apart from them (agents.Start.RoleArgs). nil: the role names none for kind,
// or it is a built-in role (its row takes no args, so a lane's or the drive agent's start never takes one).
func (c *Config) RoleArgs(name, kind string) []string {
	if _, builtin := roles.Lookup(name); builtin {
		return nil
	}
	e, ok := c.Data.Agents.Roles.entry(name)
	if !ok || kind == "" {
		return nil
	}
	return e.Args[kind]
}

// Subagents is whether an agent of role keeps its CLI's subagents (agents.roles.<role>.subagents): the caller of a
// start sets agents.Start.NoSubagents to not it (Model.Launch and launch's buildStart do; a kind's guard reads it
// the same way). Unset (or no row): the default rule, roles.NoSubagents (a worker, the drive agent and the
// integrator run none; every other role keeps them).
func (c *Config) Subagents(role string) bool {
	if c != nil {
		if e, ok := c.Data.Agents.Roles.entry(role); ok && e.Subagents != nil {
			return *e.Subagents
		}
	}
	return !roles.NoSubagents(role)
}

// AgentsDir is agents.docs_dir (default docs/agents): the project's role docs, relative to the root.
func (c *Config) AgentsDir() string {
	if d := strings.Trim(c.Data.Agents.DocsDir, "/"); d != "" {
		return d
	}
	return "docs/agents"
}

// RoleDoc is the project's doc of role name, relative to the root: <agents.docs_dir>/<doc file> (roles.Role.DocFile; a
// custom role's <name>.md). A name no role row knows follows the custom-role rule too.
func (c *Config) RoleDoc(name string) string {
	file := roles.Custom(name, nil).DocFile()
	if rc, ok := c.Role(name); ok {
		file = rc.Role.DocFile()
	}
	return path.Join(c.AgentsDir(), file)
}

// Roles is every role c knows, configured or not: the table's, the kit's default rows, then each other agents.roles.<name>
// that names a custom role, in config order.
func (c *Config) Roles() []RoleConfig {
	var names []string
	for _, r := range roles.All() {
		names = append(names, r.Name)
	}
	for _, r := range roles.DefaultRows() {
		names = append(names, r.Name)
	}
	names = Unique(append(names, c.Data.Agents.Roles.Keys...)...)
	var out []RoleConfig
	for _, name := range names {
		if rc, ok := c.Role(name); ok {
			out = append(out, rc)
		}
	}
	return out
}

// AgentName is the herdr agent name of role (of lane, for a worker): the derived name.
func (c *Config) AgentName(role, lane string) string {
	rc, ok := c.Role(role)
	if !ok {
		return ""
	}
	return rc.Role.AgentName(c.Data.Project.AgentPrefix, lane)
}

// Self is the herdr agent name of the slot role (of lane, for a lane-bound role) holds: a worker's derived name, the
// drive agent's (roles.DriveAgent of its lane's worker), another table role's derived name; "" for no role, a role
// outside the table or a lane-bound role without a lane. The one derivation of "who am I": a name obor can
// derive is never stored (no OBOR_AGENT).
func (c *Config) Self(role, lane string) string {
	switch {
	case role == roles.Driver:
		if w := c.AgentName("worker", lane); w != "" {
			return roles.DriveAgent(w)
		}
		return ""
	case roles.LaneBound(role):
		return c.AgentName("worker", lane)
	}
	return c.AgentName(role, "")
}

// MayPush is the one rule for "this role may push" (the agent guard's checkPush and, for a role, the git pre-push hook
// through `obor whoami --can-push`): a role that is not lane-bound (never a worker's or a driver's) and
// is listed in rules.may_push. A custom role never pushes (validate fails a may_push that lists one). A
// caller with no role is not an agent: the pre-push hook lets it push without asking.
func (c *Config) MayPush(role string) bool {
	rc, _ := c.Role(role)
	return !roles.LaneBound(role) && !rc.Role.Custom && c.PushAllowed(role)
}

// PushAllowed: rules.may_push lists role.
func (c *Config) PushAllowed(role string) bool {
	return role != "" && slices.Contains(c.Data.Rules.MayPush, role)
}

// DenyCommands is rules.deny_commands: the commands the agent guard denies for every role; nil when unset.
func (c *Config) DenyCommands() []DenyCommand { return c.Data.Rules.DenyCommands }

// ProtectedFiles is rules.protected_files: the files only the lead edits, unless a task's spec unlocks one.
func (c *Config) ProtectedFiles() []string { return c.Data.Rules.ProtectedFiles }

// RoleAgents is every role that counts as a role agent, in Roles order: every role but the worker, an optional one
// (deep dive, a custom role, the driver) only when configured. Its agents are the ones obor brief reaches, obor restart
// --stop stops, obor status and obor web list.
func (c *Config) RoleAgents() []RoleConfig {
	var out []RoleConfig
	for _, rc := range c.Roles() {
		if rc.Role.Name != "worker" && (!rc.Role.Optional || rc.Configured) {
			out = append(out, rc)
		}
	}
	return out
}

// RoleDir is where a role agent of role r runs, by its cwd rule: its role worktree <lanes.dir>/<role> (the
// reviewer, the deep dive, the integrator), else the main checkout. A lane-bound role runs in its lane (Lanes), not
// here: the main checkout.
func (c *Config) RoleDir(r roles.Role) string {
	if r.Cwd == roles.CwdRoleWorktree {
		return c.RoleWorktree(r.Name)
	}
	return c.Root
}

// DefaultLaneCPUs is lanes.cpus when unset.
const DefaultLaneCPUs = 2

// LaneCPUs is lanes.cpus, else DefaultLaneCPUs.
func (c *Config) LaneCPUs() int {
	if c != nil && c.Data.Lanes.CPUs != nil {
		return *c.Data.Lanes.CPUs
	}
	return DefaultLaneCPUs
}

// HeavyAtOnce is checks.heavy_at_once: how many commands marked heavy run at once on this machine (false: the file
// sets none).
func (c *Config) HeavyAtOnce() (int, bool) {
	if c.Data.Checks.HeavyAtOnce == nil {
		return 0, false
	}
	return *c.Data.Checks.HeavyAtOnce, true
}

// CPUsPerCheck is checks.cpus_per_check: the CPUs one check may use (CHECK_CPUS; false: the file sets none).
func (c *Config) CPUsPerCheck() (int, bool) {
	if c.Data.Checks.CPUsPerCheck == nil {
		return 0, false
	}
	return *c.Data.Checks.CPUsPerCheck, true
}

// CheckSlotDir is checks.slot_dir: where the check slot files are ("" when the file sets none).
func (c *Config) CheckSlotDir() string { return c.Data.Checks.SlotDir }

// LaneEnv is a lane's env, as NAME=value entries: the generic facts obor exports — OBOR_LANE_CPUS, the lane's
// CPU budget (lanes.cpus) — then lanes.env, its values with {cpus} replaced by that budget, names in order.
// What the env means (a Go build's -p, a test tier) is the project's config line, never obor's code.
func LaneEnv(c *Config) []string {
	n := strconv.Itoa(c.LaneCPUs())
	out := []string{"OBOR_LANE_CPUS=" + n}
	m := c.LaneEnvMap()
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+strings.ReplaceAll(m[k], LaneCPUsPlaceholder, n))
	}
	return out
}

// LaneCPUsPlaceholder is the one placeholder lanes.env's values may carry: lanes.cpus.
const LaneCPUsPlaceholder = "{cpus}"

// LaneEnvMap is lanes.env (nil: none).
func (c *Config) LaneEnvMap() map[string]string {
	if c == nil {
		return nil
	}
	return c.Data.Lanes.Env
}

// WithLaneEnv is vars (a start's kind env, not changed) with LaneEnv added: a lane worker's start of any kind,
// launch's env line and obor setup's pane. A var the config names replaces the one vars had: the config line is the
// policy, obor merges nothing into it.
func WithLaneEnv(vars map[string]string, c *Config) map[string]string {
	out := make(map[string]string, len(vars)+2)
	for k, v := range vars {
		out[k] = v
	}
	for _, kv := range LaneEnv(c) {
		k, v, _ := strings.Cut(kv, "=")
		out[k] = v
	}
	return out
}

// RoleWorktree is the worktree serve owns for role: <lanes.dir>/<role>, never a lane.
func (c *Config) RoleWorktree(role string) string { return filepath.Join(c.LanesDir(), role) }

// RoleWorktrees is the worktree of every table role whose cwd rule is a role worktree, configured or not: a linked
// worktree there is no lane (project.LaneOf).
func (c *Config) RoleWorktrees() []string {
	var out []string
	for _, r := range roles.All() {
		if r.Cwd == roles.CwdRoleWorktree {
			out = append(out, c.RoleWorktree(r.Name))
		}
	}
	return out
}

// ReviewsDir is reviews.dir (default docs/reviews): where the reviewer writes an open review.
func (c *Config) ReviewsDir() string {
	if r := strings.Trim(c.Data.Reviews.Dir, "/"); r != "" {
		return r
	}
	return "docs/reviews"
}

// ReviewWriteDirs are the dirs a WriteReviewsOnly role (the reviewer, the deep dive) writes in the main checkout,
// relative to the root: reviews.dir (default docs/reviews). The guard's write profile and the start's writable dirs
// (RoleWriteDirs) are both these.
func (c *Config) ReviewWriteDirs() []string {
	return []string{c.ReviewsDir()}
}

// RoleWriteDirs are the dirs outside its cwd an agent of role r writes, absolute: the shown folder
// (<root>/.obor/state/shown) for every role, and the reviewer's and the deep dive's reviews folder in the main
// checkout when they write there. A sandboxed kind's start lets it write there (agents.Start.WriteDirs: Codex's
// --add-dir); the guard's write profile does not change, so an agent writes the shown folder through obor show alone.
func (c *Config) RoleWriteDirs(r roles.Role) []string {
	out := []string{filepath.Join(c.StateDir(), "shown")}
	if r.Cwd == roles.CwdRoleWorktree && r.Write == roles.WriteReviewsOnly {
		for _, d := range c.ReviewWriteDirs() {
			out = append(out, filepath.Join(c.Root, d))
		}
	}
	return out
}

// ScratchDir is the merge scratch, <lanes.dir>/merge, absolute.
func (c *Config) ScratchDir() string { return filepath.Join(c.LanesDir(), "merge") }

// laneDirNameRE is a lane worktree's directory name: L-<digits> (LaneName), configured or beyond lanes.count.
var laneDirNameRE = regexp.MustCompile(`^L-[0-9]+$`)

// IsOwnWorktreeName reports whether name is one of obor's worktree directory names directly under lanes.dir: a
// lane name (L-<digits>, configured or beyond lanes.count), a table role's worktree name (RoleWorktrees), or
// the merge scratch (ScratchDir). Any other directory under lanes.dir is not obor's own.
func (c *Config) IsOwnWorktreeName(name string) bool {
	if c == nil || name == "" || strings.ContainsRune(name, filepath.Separator) {
		return false
	}
	if laneDirNameRE.MatchString(name) || name == filepath.Base(c.ScratchDir()) {
		return true
	}
	for _, dir := range c.RoleWorktrees() {
		if filepath.Base(dir) == name {
			return true
		}
	}
	return false
}

// LaneAgent returns the name of this lane's worker: the derived one (no lane row names one).
func (c *Config) LaneAgent(lane string) string {
	return roles.LaneAgent(lane, c.Data.Project.AgentPrefix)
}

// Agents is every agent name c names, by the name rules AgentLookup resolves: each lane's worker and drive agent, then
// each role agent's (the lead, the integrator, every configured role), without repeats.
func (c *Config) Agents() []string {
	var names []string
	for _, lane := range c.Lanes() {
		names = append(names, c.LaneAgent(lane.Name))
		names = append(names, c.Self(roles.Driver, lane.Name))
	}
	for _, rc := range c.RoleAgents() {
		names = append(names, rc.Agent)
	}
	return Unique(names...)
}

// NamesOtherAgent is whether label names an agent c configures (AgentLookup's names) other than any of names: a pane
// labelled it belongs to that agent, so it is no place for one of names. A label c does not name — an old alias, a
// person's note — names nobody. It is the one label rule of a start's placement and of Locate.
func (c *Config) NamesOtherAgent(label string, names ...string) bool {
	if label == "" || slices.Contains(names, label) {
		return false
	}
	_, ok := c.AgentLookup(label, "")
	return ok
}

// AgentLookup follows lane → role precedence (a lane's worker, then its drive agent: Self's driver name of the lane,
// role driver in the lane's worktree), then resolves an unmatched cwd at to a lane's worker.
func (c *Config) AgentLookup(agent, at string) (AgentInfo, bool) {
	for _, lane := range c.Lanes() {
		if agent == c.LaneAgent(lane.Name) {
			return AgentInfo{Role: "worker", Lane: lane.Name, Cwd: lane.Dir}, true
		}
		if d := c.Self(roles.Driver, lane.Name); d != "" && agent == d {
			return AgentInfo{Role: roles.Driver, Lane: lane.Name, Cwd: lane.Dir}, true
		}
	}
	for _, rc := range c.RoleAgents() {
		if rc.Agent != "" && rc.Agent == agent {
			return AgentInfo{Role: rc.Role.Name, Type: rc.Type, Effort: rc.Effort, Cwd: c.RoleDir(rc.Role)}, true
		}
	}
	for _, lane := range c.Lanes() {
		if at != "" && filepath.Clean(at) == filepath.Clean(lane.Dir) {
			return AgentInfo{Role: "worker", Lane: lane.Name, Cwd: lane.Dir}, true
		}
	}
	return AgentInfo{}, false
}

// Unique is values without repeats and empty strings, in order.
func Unique(values ...string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

// TaskIDOK: id matches project.task_id_pattern (Go RE2 syntax) as a whole; a pattern that does not compile matches nothing.
func (c *Config) TaskIDOK(id string) bool {
	re, err := regexp.Compile("^(?:" + c.Data.Project.TaskIDPattern + ")$")
	return err == nil && !strings.Contains(id, "\n") && re.MatchString(id)
}

// TaskIDPattern is project.task_id_pattern: what a task id looks like (Go RE2 syntax).
func (c *Config) TaskIDPattern() string { return c.Data.Project.TaskIDPattern }

// TaskBranch is the branch the lanes.task_branch template names for task id: its {id} replaced, the inverse of
// TaskFromBranch.
func (c *Config) TaskBranch(id string) string {
	return strings.ReplaceAll(c.Data.Lanes.TaskBranch, "{id}", id)
}

// TaskFromBranch is the task id in a branch named by the lanes.task_branch template ("" when none).
func (c *Config) TaskFromBranch(branch string) string {
	pre, suf, ok := strings.Cut(c.Data.Lanes.TaskBranch, "{id}")
	if !ok || len(branch) < len(pre)+len(suf) || !strings.HasPrefix(branch, pre) || !strings.HasSuffix(branch, suf) {
		return ""
	}
	if id := branch[len(pre) : len(branch)-len(suf)]; c.TaskIDOK(id) {
		return id
	}
	return ""
}

// ParseClock reads a local time of day "HH:MM" (nightly.at): its hour and minute; false when s is none.
func ParseClock(s string) (hour, minute int, ok bool) {
	t, err := time.Parse("15:04", s)
	if err != nil || len(s) != 5 {
		return 0, 0, false
	}
	return t.Hour(), t.Minute(), true
}

// DifficultyList is level's model refs in dispatch order: the project's agents.difficulty entry (nil: the config
// names no such level).
func (c *Config) DifficultyList(level string) []string { return c.Data.Agents.Difficulty[level] }

// HasDifficulty: the config sets agents.difficulty at all.
func (c *Config) HasDifficulty() bool { return c.Data.Agents.Difficulty != nil }

// PluginEnabledIn: dir's .claude/settings.json enables an obor plugin (enabledPlugins "obor@<marketplace>": true). A
// lane is a worktree, so an untracked settings file of the main checkout is not there unless it is linked.
func PluginEnabledIn(dir string) bool {
	var settings struct {
		Enabled map[string]any `json:"enabledPlugins"`
	}
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil || json.Unmarshal(b, &settings) != nil {
		return false
	}
	for k, v := range settings.Enabled {
		if strings.HasPrefix(k, "obor@") && v == true {
			return true
		}
	}
	return false
}
