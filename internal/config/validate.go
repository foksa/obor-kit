package config

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"obor/internal/agents"
	"obor/internal/roles"
	"obor/internal/spec"
)

var (
	simpleKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// PrefixRe is what a project prefix (and an obor init --prefix) must match.
	PrefixRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,7}$`)
)

// Validate is `obor config validate`: "FAIL <path>: <why>" per problem, and "WARN …" notes that are no failure (a
// merge.by_path.no_check glob overlapping a rule's glob, an agent named like another lane).
// Shapes are checked by the load (types by Load, unknown keys by LoadForValidate); these are the checks a typed decode cannot make.
func (c *Config) Validate(o ValidateOptions) (warns, fails []string) {
	v := &validator{c: c, d: &c.Data, trunkExists: o.Trunk}
	v.top()
	v.fixedCommands()
	v.models()
	v.laneArgs()
	v.lanes()
	v.difficulty()
	v.classes()
	v.flakeRegex()
	v.nightlyCommands()
	v.integrator()
	v.customRoles()
	v.roleDocs()
	v.optional()
	v.laneNames()
	v.trunk()
	v.workflow()
	v.mergeStyle()
	v.laneEnv()
	v.web()
	v.projectFiles()
	v.leftoverKindFiles()
	for _, w := range TrackedLinkWarnings(c.LaneLinks(), o.Tracked) {
		v.warns = append(v.warns, "WARN "+w)
	}
	return append(c.warnings(o), v.warns...), v.fails
}

// TrackedLinkWarnings is the note on each lanes.links entry that the main checkout tracks (tracked answers for a
// path; nil: none): a worktree has a tracked file from git, so its link is not needed. The one text of `obor config
// validate` and obor init's plugin-links step, which print it after "WARN ".
func TrackedLinkWarnings(links []string, tracked func(path string) bool) []string {
	if tracked == nil {
		return nil
	}
	var warns []string
	for _, link := range links {
		if link != "" && tracked(link) {
			warns = append(warns, "lanes.links "+link+" is tracked: the link is no longer needed")
		}
	}
	return warns
}

// pluginKind: agents.kinds.<k>.plugin is executable and its describe answers with k's manifest
// (agents.PluginLoader.Check: it runs the command once). The kind as it answered is the one the rest of the
// validation checks efforts against (no cache needed, a stale one not read).
func (v *validator) pluginKind(k string) {
	path := ".agents.kinds" + key(k) + ".plugin"
	switch {
	case agents.Plugins == nil:
		v.fail(path, "this obor binary runs no plugin kinds")
	default:
		kind, err := agents.Plugins.Check(k, v.c.KindCommand(k))
		if err != nil {
			v.fail(path, err.Error())
			return
		}
		if v.described == nil {
			v.described = map[string]agents.Kind{}
		}
		v.described[k] = kind
	}
}

// projectFiles: the notes each agent kind has on the project's committed CLI config in the main checkout (
// agents.Kinds.ProjectWarnings): a file that does not parse, a key that switches part of obor off. Never a failure. A plugin
// kind pluginKind described answers as described (the config's has no manifest before a cache).
func (v *validator) projectFiles() {
	if v.c.Root == "" {
		return
	}
	for _, w := range v.c.Kinds().ProjectWarnings(v.c.Root, os.ReadFile, v.described) {
		v.warns = append(v.warns, "WARN "+w)
	}
}

// leftoverKindFiles: a file in a kind's `.obor/<kind>/` dir, which nothing reads: each is a warning naming the file
// the kind reads the setting from (agents.ProjectConfig), and the file its MCP servers belong in when that is another
// (agents.MCPProjectFile, Claude's .mcp.json).
func (v *validator) leftoverKindFiles() {
	if v.c.Root == "" {
		return
	}
	for _, name := range v.c.Kinds().Names() {
		dir := filepath.Join(".obor", name)
		entries, _ := os.ReadDir(filepath.Join(v.c.Root, dir))
		k, _ := v.c.Kind(name)
		if d := v.described[name]; d != nil {
			k = d
		}
		move := "the CLI's project config file"
		if f := agents.ProjectConfigOf(k); f != "" {
			move = f
		}
		if m := agents.MCPProjectFileOf(k); m != "" {
			move += " (an MCP server definition to " + m + ")"
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			v.warns = append(v.warns, "WARN "+filepath.Join(dir, e.Name())+
				": nothing reads it; move the setting to "+move)
		}
	}
}

// ValidateOptions are what Validate cannot know itself; a nil func skips its check.
type ValidateOptions struct {
	Overlap func(a, b string) bool // two path globs may match a common path (spec.Overlap)
	// Tracked: git tracks the path in the main checkout (lanes.links entries are noted when it does); nil: skipped.
	Tracked func(path string) bool
	// Trunk: refs/heads/<branch> resolves in the main checkout (merge.target_branch's check); nil: asks git, and a
	// directory that is no repository has no trunk to check.
	Trunk func(branch string) bool
}

type validator struct {
	c     *Config
	d     *Data
	warns []string
	fails []string
	// trunkExists is ValidateOptions.Trunk
	trunkExists func(branch string) bool
	// described are the plugin kinds as their describe answered (pluginKind), for the model refs' efforts
	described map[string]agents.Kind
}

func (v *validator) fail(path, why string) { v.fails = append(v.fails, "FAIL "+path+": "+why) }

// key is a path step: .name, or ["name"] when name is no identifier.
func key(k string) string {
	if simpleKey.MatchString(k) {
		return "." + k
	}
	return "[" + Compact(k) + "]"
}

func idx(i int) string { return "[" + strconv.Itoa(i) + "]" }

// top: the version is the shape this obor reads, the agent prefix is set, and the project name holds no comma.
func (v *validator) top() {
	if v.d.Version == nil || *v.d.Version != ShapeVersion {
		v.fail(".version", fmt.Sprintf("must be %d, got %s", ShapeVersion, Compact(v.d.Version)))
	}
	if p := v.d.Project.AgentPrefix; p == "" {
		v.fail(".project.agent_prefix", "required string, got null")
	} else if !PrefixRe.MatchString(p) {
		v.fail(".project.agent_prefix", "must match "+PrefixRe.String()+", got "+Compact(p))
	}
	if n := v.d.Project.Name; strings.Contains(n, ",") {
		v.fail(".project.name", "a project name holds no comma, got "+Compact(n)+": rename it (obor setup rename)")
	}
}

// fixedCommands: commands names none of the commands obor runs by a fixed name (FixedCommands): each has its home in
// its group, and commands.<name> of one would never run.
func (v *validator) fixedCommands() {
	for _, name := range v.d.Commands.Keys {
		if at, fixed := FixedCommands[name]; fixed {
			v.fail(".commands"+key(name), "obor runs "+name+" from "+strings.Join(at, ".")+": move it there")
		}
	}
}

// lanes: the count is not negative.
func (v *validator) lanes() {
	if n := v.d.Lanes.Count; n < 0 {
		v.fail(".lanes.count", fmt.Sprintf("must be a non-negative integer (how many lanes), got %d", n))
	}
}

// models: every agents.models entry has a name a model ref can carry (modelName) and names a kind with a bridge
// (Config.Kind), every agents.kinds key too; no kinds args carry a bare `--` (obor adds the first prompt after its
// own options, so a `--` would turn --settings and --resume into positionals); each role names a known model with an
// effort its kind takes, and an object row other than the worker's, the driver's and a custom role's with verbs (an
// integration) names its model (modelRef passes an empty ref, so the row is checked here, on the merged rows).
func (v *validator) models() {
	bridged := func(path, kind string) {
		if _, ok := v.c.Kind(kind); !ok {
			v.fail(path, Compact(kind)+" is not a supported kind: use one of "+strings.Join(v.c.Kinds().Names(), ", "))
		}
	}
	a := v.d.Agents
	for _, k := range a.Models.Keys {
		if why := modelName(k); why != "" {
			v.fail(".agents.models"+key(k), why)
		}
		if e := a.Models.M[k]; e.Kind == "" {
			v.fail(".agents.models"+key(k)+".kind", "required ("+strings.Join(v.c.Kinds().Names(), ", ")+")")
		} else {
			bridged(".agents.models"+key(k)+".kind", e.Kind)
		}
	}
	for _, k := range a.Kinds.Keys {
		e := a.Kinds.M[k]
		_, kit := KitKinds[k]
		if e.Plugin != "" {
			v.pluginKind(k)
		} else if !kit {
			bridged(".agents.kinds"+key(k), k)
		}
		if e.JobNote != "" {
			v.warns = append(v.warns, "WARN .agents.kinds"+key(k)+".job_note: move it to AGENTS.md (project rules) — obor adds the kind's own note")
		}
		if slices.Contains(e.Args, "--") {
			v.fail(".agents.kinds"+key(k)+".args", "`--` is not allowed: obor adds the first prompt itself")
		}
		v.hookOff(".agents.kinds"+key(k)+".args", e.Args, k)
	}
	for _, k := range a.Roles.Keys {
		e, path := a.Roles.M[k], ".agents.roles"+key(k)
		if e.Object {
			path += ".model"
		}
		if e.Object && e.Model == "" && k != "worker" && k != roles.Driver && !integration(k, e) {
			v.fail(path, "required in an object row: name a model, or for a custom role an integration (a script or "+
				"service, never started as an agent) list its verbs (only the worker's and the driver's row take neither)")
		}
		v.modelRef(path, e.Model, false)
	}
}

// integration: the row is a custom role's with verbs: an out-of-process integration (docs/agents/integrations.md), run
// by a script or a service and never started as an agent, so it names no model. A built-in role's verbs are refused
// by customRoles and never make its row one.
func integration(name string, e RoleEntry) bool {
	_, table := roles.Lookup(name)
	return !table && len(e.Verbs) > 0
}

// laneArgs: a model its kind refuses on a lane's start (Kinds.LaneRefusal: a Split kind's StartEnv with StrictMCP)
// FAILs when a worker's difficulty level names it, and WARNs for a role that never takes a lane. A model no level or
// role names is not asked: no start uses its args.
func (v *validator) laneArgs() {
	for _, name := range v.c.ModelNames() {
		if !v.c.modelUsed(name) {
			continue
		}
		m, ok := v.c.Model(name)
		if !ok {
			continue
		}
		why := v.c.Kinds().LaneRefusal(m.Kind, m.Args, v.described)
		if why == "" {
			continue
		}
		path := ".agents.models" + key(name)
		if v.laneModel(name) {
			v.fail(path, "kind "+m.Kind+" refuses its args on a lane's start: "+why)
			continue
		}
		v.warns = append(v.warns, "WARN "+path+": kind "+m.Kind+" refuses its args on a lane's start: "+why+
			" (no worker level or drive names this model)")
	}
}

// laneModel: model is one a lane's start runs: a worker's difficulty level names it. The drive agent, a lane's other
// role, starts the hard level's first model unless the owner names one at `obor drive --model`, so the levels carry it.
func (v *validator) laneModel(model string) bool {
	for _, level := range spec.Levels {
		for _, ref := range v.c.DifficultyList(level) {
			if name, _ := ParseModelRef(ref); name == model {
				return true
			}
		}
	}
	return false
}

// gatingCommands are the commands a merge or the nightly gates on, a by_path rule's run beside them:
// nightly.also_run must name none of them.
var gatingCommands = []string{"lane_setup", "compile", "check", "check_milestone", "guard"}

// nightlyCommands: every nightly.also_run entry is a defined command and no gating command — nightly runs it
// non-gating, after its gates.
func (v *validator) nightlyCommands() {
	gating := slices.Clone(gatingCommands)
	for _, rule := range v.d.Merge.ByPath.Rules {
		gating = append(gating, rule.Run...)
	}
	for i, name := range v.d.Nightly.AlsoRun {
		path := ".nightly.also_run" + idx(i)
		if _, ok := v.c.Command(name); !ok {
			v.fail(path, "no commands"+key(name)+": define it, or remove it")
			continue
		}
		if slices.Contains(gating, name) {
			v.fail(path, Compact(name)+" is a gating command: nightly runs it as a gate, never non-gating")
		}
	}
}

// classes: merge.by_path.rules names are unique and also_on_full is refused on a full rule, which already
// runs merge.check.
func (v *validator) classes() {
	seen := map[string]int{}
	for i, rule := range v.d.Merge.ByPath.Rules {
		at := ".merge.by_path.rules" + idx(i)
		if rule.Full && rule.AlsoOnFull {
			v.fail(at+".also_on_full", "meaningless with full: true: a full rule already runs merge.check")
		}
		if j, dup := seen[rule.Name]; dup {
			v.fail(at+".name", "duplicate of .merge.by_path.rules"+idx(j)+".name ("+Compact(rule.Name)+")")
			continue
		}
		seen[rule.Name] = i
	}
}

// flakeRegex: checks.output.failed_test and failed_package are set together, and each compiles and captures its name
// in the group named for it. Both unset is fine: no flake parsing.
func (v *validator) flakeRegex() {
	o := v.d.Checks.Output
	pair := []string{o.FailedTest, o.FailedPackage}
	names := []string{".checks.output.failed_test", ".checks.output.failed_package"}
	switch {
	case pair[0] == "" && pair[1] == "":
		return
	case pair[0] == "" || pair[1] == "":
		missing := names[0]
		if pair[1] == "" {
			missing = names[1]
		}
		v.fail(missing, "required beside the other one: the failed-test line and the failed-package line go together")
		return
	}
	for i, group := range []string{"test", "package"} {
		at := names[i]
		re, err := regexp.Compile(pair[i])
		if err != nil {
			v.fail(at, "is no regexp: "+err.Error())
			continue
		}
		if re.SubexpIndex(group) < 0 {
			v.fail(at, "has no (?P<"+group+">…) named group: the name to read from the line")
		}
	}
}

// integrator: every project needs one. serve dispatches and merges only for a project with
// agents.roles.integrator, so without the entry nothing lands: a project written without the role would
// otherwise look valid and only queue up work.
func (v *validator) integrator() {
	if _, ok := v.d.Agents.Roles.entry("integrator"); !ok {
		v.fail(".agents.roles.integrator", "required: serve dispatches and merges nothing without an integrator")
	}
}

// optional checks the optional settings: agents.handoff_tokens, rules.may_push, rules.deny_commands
// nightly.at, checks.cpus_per_check, lanes.cpus.
func (v *validator) optional() {
	v.nonNegative(".agents.handoff_tokens", v.d.Agents.HandoffTokens)
	v.allowPush(v.d.Rules.MayPush)
	v.denyCommands(v.d.Rules.DenyCommands)
	if at := v.d.Nightly.At; at != "" {
		if _, _, ok := ParseClock(at); !ok {
			v.fail(".nightly.at", "must be a local time HH:MM (00:00 to 23:59), got "+Compact(at))
		}
	}
	if n := v.d.Checks.CPUsPerCheck; n != nil && *n < 1 {
		v.fail(".checks.cpus_per_check", fmt.Sprintf("must be a positive integer, got %d", *n))
	}
	if n := v.d.Lanes.CPUs; n != nil && *n < 1 {
		v.fail(".lanes.cpus", fmt.Sprintf("must be a positive integer, got %d", *n))
	}
}

// laneEnv: lanes.env's names are env names and its values' one placeholder is {cpus}: a value's other {…}
// is a typo, and obor substitutes nothing else.
func (v *validator) laneEnv() {
	env := v.d.Lanes.Env
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		path := ".lanes.env" + key(k)
		if !simpleKey.MatchString(k) {
			v.fail(path, "is no env name: letters, digits and _ only, not starting with a digit, got "+Compact(k))
		}
		for _, ph := range laneEnvPlaceholder.FindAllString(env[k], -1) {
			if ph != LaneCPUsPlaceholder {
				v.fail(path, "unknown placeholder "+ph+": the one placeholder is "+LaneCPUsPlaceholder+" (lanes.cpus)")
			}
		}
	}
}

// laneEnvPlaceholder is a {…} in a lanes.env value; {cpus} is the one validate takes (LaneCPUsPlaceholder).
var laneEnvPlaceholder = regexp.MustCompile(`\{[^}]*\}`)

// workflow: merge.workflow names a kind serve has an implementation of.
func (v *validator) workflow() {
	if k := v.d.Merge.Workflow; k != "" && !slices.Contains(WorkflowKinds, k) {
		v.fail(".merge.workflow", "must be one of "+strings.Join(WorkflowKinds, ", ")+", got "+Compact(k))
	}
}

// mergeStyle: merge.style is one of MergeStyles.
func (v *validator) mergeStyle() {
	if k := v.d.Merge.Style; k != "" && !slices.Contains(MergeStyles, k) {
		v.fail(".merge.style", "must be one of "+strings.Join(MergeStyles, ", ")+", got "+Compact(k))
	}
}

// web: web.control is "off" (the default) or "on".
func (v *validator) web() {
	switch v.d.Web.Control {
	case "", WebControlOff, WebControlOn:
	default:
		v.fail(".web.control", fmt.Sprintf("must be %q or %q, got %s", WebControlOff, WebControlOn,
			Compact(v.d.Web.Control)))
	}
}

// nonNegative: absent, or not negative (the decode made it an integer).
func (v *validator) nonNegative(path string, n *int64) {
	if n != nil && *n < 0 {
		v.fail(path, fmt.Sprintf("must be a non-negative integer, got %d", *n))
	}
}

// allowPush: rules.may_push is a list of roles ("lead"); an empty entry fails, one that names no role allows
// nothing: WARN.
func (v *validator) allowPush(entries []string) {
	for _, e := range entries {
		if e == "" {
			v.fail(".rules.may_push", `must be a list of roles (e.g. ["lead"])`)
			return
		}
	}
	for _, e := range entries {
		rc, ok := v.c.Role(e)
		switch {
		case !ok:
			v.warns = append(v.warns, "WARN .rules.may_push: "+Compact(e)+" is no role: it allows no push")
		case rc.Role.Custom:
			v.fail(".rules.may_push", Compact(e)+" is a custom role: it never pushes (remove it)")
		}
	}
}

// denyCommands: every rules.deny_commands entry has a match that compiles and the message the guard denies with
// An empty match is refused too: it would deny every command.
func (v *validator) denyCommands(rules []DenyCommand) {
	for i, r := range rules {
		path := ".rules.deny_commands" + idx(i)
		switch {
		case r.Match == "":
			v.fail(path+".match", "required: a regular expression on the resolved command line")
		default:
			if _, err := regexp.Compile(r.Match); err != nil {
				v.fail(path+".match", "must be a regular expression: "+strings.TrimPrefix(err.Error(), "error parsing regexp: "))
			}
		}
		if r.Message == "" {
			v.fail(path+".message", "required: the text the guard denies with")
		}
	}
}

// customRoles: each agents.roles.<name> that is no table role defines a custom role: a name
// roles.CheckCustomName takes, write paths inside the project and outside .obor/, and its doc
// <agents.docs_dir>/<name>.md (a kit default row may use the kit's). A table role takes a model ref string, or
// an object with only model and subagents; the drive agent's takes only subagents (obor drive starts it, so its
// row names no model).
func (v *validator) customRoles() {
	for _, k := range v.d.Agents.Roles.Keys {
		e, path := v.d.Agents.Roles.M[k], ".agents.roles"+key(k)
		if r, table := roles.Lookup(k); table {
			switch {
			case r.Name == roles.Driver &&
				!(e.Object && e.Subagents != nil && e.Model == "" && e.Write == nil && len(e.Verbs) == 0 && len(e.Args) == 0):
				v.fail(path, "the drive agent's role is not configured: obor drive starts it")
			case len(e.Verbs) > 0:
				v.fail(path+".verbs", "a built-in role's rights are its own: verbs are a custom role's")
			case e.Object && (e.Write != nil || len(e.Args) > 0):
				v.fail(path, "a built-in role's object takes only model and subagents")
			}
			continue
		}
		if err := roles.CheckCustomName(k); err != nil {
			v.fail(path, err.Error()+", got "+Compact(k))
			continue
		}
		for i, w := range e.Write {
			if why := writePathProblem(w); why != "" {
				v.fail(path+".write"+idx(i), why+", got "+Compact(w))
			}
		}
		v.roleArgs(path, e)
		v.verbs(path, e.Verbs)
		if _, isDefault := roles.DefaultRow(k); isDefault {
			continue
		}
		if doc := v.c.RoleDoc(k); !regularFile(filepath.Join(v.c.Root, doc)) {
			v.fail(path, "no role doc: write "+doc+" (what the role does, what it writes)")
		}
	}
}

// roleArgs: a custom role's args (agents.roles.<name>.args.<kind>) name a kind the config has, no list carries a bare
// `--` and no flag switches the kind's hooks off (hookOff), and a list for the kind of the role's model is what its
// start appends: none matching it is a WARN.
func (v *validator) roleArgs(path string, e RoleEntry) {
	for _, kind := range slices.Sorted(maps.Keys(e.Args)) {
		at := path + ".args" + key(kind)
		if _, ok := v.c.Kind(kind); !ok {
			v.fail(at, Compact(kind)+" is not a supported kind: use one of "+strings.Join(v.c.Kinds().Names(), ", "))
			continue
		}
		args := e.Args[kind]
		if slices.Contains(args, "--") {
			v.fail(at, "`--` is not allowed: obor adds the first prompt itself")
		}
		v.hookOff(at, args, kind)
	}
	if len(e.Args) == 0 {
		return
	}
	model, _ := ParseModelRef(e.Model)
	m, ok := v.c.Model(model)
	if !ok {
		return // models() names the ref's own problem
	}
	if _, ok := e.Args[m.Kind]; !ok {
		v.warns = append(v.warns, "WARN "+path+".args: no "+m.Kind+" list, the kind of its model "+Compact(e.Model)+
			": a start of the role appends none")
	}
}

// kindAt is kind name as validate sees it: the one a plugin's describe just answered (v.described), else the config's.
func (v *validator) kindAt(name string) (agents.Kind, bool) {
	if k := v.described[name]; k != nil {
		return k, true
	}
	return v.c.Kind(name)
}

// hookOff: args may not name a flag that switches the kind's hooks off (agents.HookOffOf): obor's guard rides on them.
func (v *validator) hookOff(path string, args []string, kind string) {
	k, ok := v.kindAt(kind)
	if !ok {
		return
	}
	if why := hookOffArg(args, agents.HookOffOf(k)); why != "" {
		v.fail(path, why)
	}
}

// hookOffArg is why args name a flag of h that switches the hooks off ("" none): a flag of h.Flags, or h.SettingsFlag's
// value, which is an inline JSON settings object, naming h.SettingsKey true.
func hookOffArg(args []string, h agents.HookOff) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		for _, f := range h.Flags {
			if a == f || strings.HasPrefix(a, f+"=") {
				return f + " turns off obor's guard hooks (the kind's hooks): remove it from the args"
			}
		}
		if h.SettingsFlag == "" || h.SettingsKey == "" {
			continue
		}
		val, ok := "", false
		switch {
		case a == h.SettingsFlag && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			val, ok = args[i+1], true
			i++
		case strings.HasPrefix(a, h.SettingsFlag+"="):
			val, ok = strings.TrimPrefix(a, h.SettingsFlag+"="), true
		}
		if ok && settingsTrue(val, h.SettingsKey) {
			return h.SettingsFlag + " " + h.SettingsKey + " turns off obor's guard hooks (the kind's hooks): remove it from the args"
		}
	}
	return ""
}

// settingsTrue is whether the inline JSON settings object val names key true (a dotted key, its objects by part).
func settingsTrue(val, key string) bool {
	m, err := agents.JSONObject([]byte(val))
	if err != nil {
		return false
	}
	var cur any = m
	for _, part := range strings.Split(key, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		cur = obj[part]
	}
	on, ok := cur.(bool)
	return ok && on
}

// verbs: each of a custom role's verbs (agents.roles.<name>.verbs) is a wire method a role may be granted
// (roles.Verbs), named once.
func (v *validator) verbs(path string, verbs []string) {
	seen := map[string]bool{}
	for i, m := range verbs {
		switch {
		case !slices.Contains(roles.Verbs, m):
			v.fail(path+".verbs"+idx(i), "unknown wire method "+Compact(m)+": a verb is one of "+strings.Join(roles.Verbs, ", "))
		case seen[m]:
			v.fail(path+".verbs"+idx(i), m+" is listed twice")
		}
		seen[m] = true
	}
}

// writePathProblem is why a custom role's write path w cannot be one ("": it can): it is relative to the project
// root, stays inside it and not in .obor/ (obor's own state).
func writePathProblem(w string) string {
	clean := path.Clean(w)
	switch {
	case w == "":
		return "an empty path"
	case strings.HasPrefix(w, "/") || clean == ".." || strings.HasPrefix(clean, "../"):
		return "outside the project: a write path is relative to its root"
	case clean == "." || clean == ".obor" || strings.HasPrefix(clean, ".obor/"):
		return "in .obor/: obor's own state is no role's to write"
	}
	return ""
}

// roleDocs: a role doc under agents.docs_dir (first line "# Role: …") named like a custom role the config has no row for
// is no role's (no agent runs it: a row removed, or never added): WARN. A kit default row's doc is not (obor init stubs
// one for each, configured or not).
func (v *validator) roleDocs() {
	dir := v.c.AgentsDir()
	entries, _ := os.ReadDir(filepath.Join(v.c.Root, dir))
	for _, ent := range entries {
		name, ok := strings.CutSuffix(ent.Name(), ".md")
		if _, isDefault := roles.DefaultRow(name); !ok || isDefault || roles.CheckCustomName(name) != nil {
			continue
		}
		if rc, known := v.c.Role(name); known && rc.Configured {
			continue
		}
		b, err := os.ReadFile(filepath.Join(v.c.Root, dir, ent.Name()))
		if err != nil || !bytes.HasPrefix(b, []byte("# Role:")) {
			continue
		}
		v.warns = append(v.warns, "WARN .agents.roles"+key(name)+": "+path.Join(dir, ent.Name())+" is a role doc but"+
			" agents.roles."+name+" is not set: no agent runs it (add the row, or remove the doc)")
	}
}

// regularFile: p is a regular file.
func regularFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// laneNames: no name of a lane's worker is a role's agent.
func (v *validator) laneNames() {
	names := []string{}
	if rc, _ := v.c.Role("worker"); rc.Configured {
		names = append(names, rc.Agent)
	}
	for _, rc := range v.c.RoleAgents() {
		names = append(names, rc.Agent)
	}
	roleAgents := Unique(names...)
	for _, lane := range v.c.Lanes() {
		laneAgent := v.c.LaneAgent(lane.Name)
		for _, agent := range roleAgents {
			if laneAgent == agent {
				v.fail(".lanes", "lane "+lane.Name+"'s agent "+Compact(laneAgent)+" collides with a role agent")
			}
		}
		v.bareLaneName(lane.Name, roleAgents)
	}
}

// bareLaneName: a role agent named like lane's lowercase name (l-02) is no name of lane (lookups take no bare lane
// name) but reads like one: WARN.
func (v *validator) bareLaneName(lane string, roleAgents []string) {
	lower := strings.ToLower(lane)
	for _, agent := range roleAgents {
		if agent == lower {
			v.warns = append(v.warns, "WARN .lanes: agent "+Compact(agent)+" is named like lane "+lane+
				" but is not its agent (lookups take no bare lane name)")
		}
	}
}

// trunk: refs/heads/<merge.target_branch> resolves in the main checkout; serve pauses the project when it does not.
func (v *validator) trunk() {
	name := v.d.Merge.TargetBranch
	if name == "" {
		return
	}
	exists := v.trunkExists
	if exists == nil {
		if !isGitRepo(v.c.Root) {
			return // no repository to look in (a bare config directory)
		}
		exists = func(branch string) bool {
			return gitCmd("-C", v.c.Root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
		}
	}
	if !exists(name) {
		v.fail(".merge.target_branch", "refs/heads/"+name+" does not exist: set merge.target_branch: your trunk is not "+
			name)
	}
}

// isGitRepo reports whether root is a repository checkout from its files: .git (a linked worktree's or separate git
// dir's gitdir file, or a git dir) or root itself a bare git dir, holding HEAD and objects.
func isGitRepo(root string) bool {
	gitDir := filepath.Join(root, ".git")
	fi, err := os.Stat(gitDir)
	if err == nil {
		if !fi.IsDir() {
			b, readErr := os.ReadFile(gitDir)
			if readErr != nil {
				return false
			}
			dir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
			if !ok {
				return false
			}
			dir = strings.TrimSpace(dir)
			if dir == "" {
				return false
			}
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(root, dir)
			}
			gitDir = dir
			if fi, err = os.Stat(gitDir); err != nil || !fi.IsDir() {
				return false
			}
		}
	} else {
		gitDir = root // a bare repository
	}
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); err != nil {
		return false
	}
	common := gitDir
	if b, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		dir := strings.TrimSpace(string(b))
		if dir == "" {
			return false
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(gitDir, dir)
		}
		common = dir
	}
	fi, err = os.Stat(filepath.Join(common, "objects"))
	return err == nil && fi.IsDir()
}

// gitCmd is a read-only git command: it carries obor's git environment, GIT_OPTIONAL_LOCKS=0 (project.GitEnv's rule: a
// read takes no index.lock). project imports this package, so the rule is kept here, not called.
func gitCmd(args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_OPTIONAL_LOCKS=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0")
	return cmd
}

// ReloadRule is when serve reads a changed config: its merge loop loads the config at each pass, so a change counts at
// serve's next pass, no restart.
const ReloadRule = "serve reads it at its next pass (no restart)"

// StartKeys are the config keys serve loads once, at its start, so a change to one counts at `obor serve`'s next start:
// project.name (its logs and the machine's project list it registers then), project.agent_prefix (the agent names it
// derives), agents.roles.integrator (whether it merges at all), agents.roles.lead (the lead's name)
// and agents.models.<the lead's model>.kind (the kind its outbox routes to, resolved with the lead's role).
var StartKeys = []string{"project.name", "project.agent_prefix", "agents.roles.integrator", "agents.roles.lead",
	"agents.models.<the lead's model>.kind"}

// ReloadLine is `obor config validate`'s OK line: ReloadRule, then the keys a restart is for (StartKeys, the lead
// model's kind beside the lead's role).
func ReloadLine() string {
	return "OK: " + ReloadRule + ". It reads these once, at its start (restart obor serve for those): " +
		strings.Join(StartKeys, ", ")
}

// NoCompile is the end of the warning that a project has no merge.compile: what a moved gate runs then.
const NoCompile = "a moved candidate re-runs the full check (no compile)"

// NoCompileWarning is the warning `obor init` gives when merge.compile is empty and merge.target_branch is the
// repository's default branch (DefaultBranch): a candidate whose target moved re-runs merge.check before it lands on
// the branch people ship. def is that branch when the caller has read it; "" reads it here. "" otherwise, and outside a
// repository.
func (c *Config) NoCompileWarning(def string) string {
	name := c.Data.Merge.TargetBranch
	if c.Data.Merge.Compile.Cmd != "" || name == "" || c.Root == "" {
		return ""
	}
	if def == "" {
		def = DefaultBranch(func(args ...string) (string, error) {
			out, err := gitCmd(append([]string{"-C", c.Root}, args...)...).Output()
			return string(out), err
		})
	}
	if def != name {
		return ""
	}
	return "merge.compile is empty and merge.target_branch " + name + " is the default branch: " + NoCompile
}

// DefaultBranch is a repository's default branch: origin's HEAD, else the checked-out branch ("" when neither reads).
// git runs one git command in the repository and gives its stdout.
func DefaultBranch(git func(args ...string) (string, error)) string {
	for _, args := range [][]string{
		{"symbolic-ref", "-q", "--short", "refs/remotes/origin/HEAD"}, {"symbolic-ref", "-q", "--short", "HEAD"},
	} {
		out, err := git(args...)
		if def := strings.TrimPrefix(strings.TrimSpace(out), "origin/"); err == nil && def != "" {
			return def
		}
	}
	return ""
}

// warnings: merge.by_path.no_check globs (default docs/**, as Classify's) that may share a path with a rule's glob
// (that rule's files would merge guard-only), a used model with no id of a kind that takes one, a seeded kind with a
// model and no agents.kinds.<kind>.args key (KindArgsFills: no agent of it starts; one only .obor/local.json's models
// use names local.json, where setup cannot seed it), and a kind's own args list that
// does not set a seed policy flag the CLI's project file does not set either (KindArgsWarnings).
func (c *Config) warnings(o ValidateOptions) []string {
	var out []string
	neutral := c.Data.Merge.ByPath.NoCheck
	if neutral == nil {
		neutral = []string{"docs/**"}
	}
	for _, n := range neutral {
		for _, rule := range c.Data.Merge.ByPath.Rules {
			for _, glob := range rule.Paths {
				if o.Overlap != nil && n != "" && glob != "" && o.Overlap(n, glob) {
					out = append(out, "WARN merge.by_path.no_check glob "+n+" overlaps rule "+rule.Name+" glob "+glob)
				}
			}
		}
	}
	for _, name := range c.ModelNames() { // a kind's own default model may refuse requests, and effort needs one
		m, _ := c.Model(name)
		if kd, known := c.Kind(m.Kind); known && kd.Caps().ModelArg && m.ID == "" && c.modelUsed(name) {
			out = append(out, "WARN agents.models."+name+": "+m.Kind+" model without a model id (the kind's own default "+
				"may not work, and an effort needs one): set its \"id\"")
		}
	}
	fills := c.KindArgsFills() // no agent of the kind starts until setup writes the key
	var local []string
	if len(fills) > 0 && c.Root != "" { // a kind only local.json's models use: setup cannot seed it, so name local.json
		if shared, err := LoadMain(c.Root); err == nil {
			local = c.KindArgsLocal(shared)
		}
	}
	for _, kind := range fills {
		if slices.Contains(local, kind) {
			out = append(out, "WARN "+KindArgsLocalNote(kind))
			continue
		}
		out = append(out, "WARN agents.kinds."+kind+".args: absent, so no "+kind+" agent starts: run obor setup agents")
	}
	for _, w := range c.KindArgsWarnings() { // a project's own list that lost a seed flag on upgrade
		out = append(out, "WARN "+w)
	}
	return out
}

// modelName is why name cannot be a model's name ("": it can): a model ref is `<model>[:<effort>]` and a spec's
// Model: line a comma-separated list of refs, so a name has no ":", no "," and no whitespace, and is not empty.
func modelName(name string) string {
	const rule = "a model name has no \":\" (the effort separator), \",\" (the Model: list separator) or whitespace"
	if name == "" {
		return "a model name is not empty"
	}
	for _, r := range name {
		switch {
		case r == ':' || r == ',':
			return fmt.Sprintf("has %q: %s", r, rule)
		case unicode.IsSpace(r):
			return fmt.Sprintf("has whitespace (%q): %s", r, rule)
		}
	}
	return ""
}

// difficulty: agents.difficulty names every level (spec.Levels), each a list of models the config knows (each may
// name an effort), and no other key.
func (v *validator) difficulty() {
	keys := make([]string, 0, len(v.d.Agents.Difficulty))
	for k := range v.d.Agents.Difficulty {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, level := range spec.Levels {
		if _, ok := v.d.Agents.Difficulty[level]; !ok {
			v.fail(".agents.difficulty."+level, "required: the models a "+level+" task goes to, a list of model refs")
		}
	}
	for _, k := range keys {
		if !slices.Contains(spec.Levels, k) {
			v.fail(".agents.difficulty"+key(k), "is not a level: use "+strings.Join(spec.Levels, ", "))
			continue
		}
		for i, t := range v.d.Agents.Difficulty[k] {
			v.modelRef(".agents.difficulty"+key(k)+idx(i), t, true)
		}
	}
}

// modelRef: a model ref `<model>[:<effort>]` at path names a model of the config and, with an effort, one its kind
// takes (CheckModelRef, a plugin kind's efforts as its describe answered); "" passes unless required.
func (v *validator) modelRef(path, ref string, required bool) {
	if ref == "" && !required {
		return
	}
	if err := v.c.checkModelRef(ref, v.described); err != nil {
		v.fail(path, err.Error())
	}
}

// modelUsed: a level, a role or an agent of c names model.
func (c *Config) modelUsed(model string) bool { return slices.Contains(c.UsedModels(), model) }

// UsedModels are the models a level, a role or an agent of c names, known or not, in level (hard, medium, simple),
// role, agent order.
func (c *Config) UsedModels() []string {
	var refs []string
	for _, level := range spec.Levels {
		refs = append(refs, c.DifficultyList(level)...)
	}
	for _, k := range c.Data.Agents.Roles.Keys {
		refs = append(refs, c.Data.Agents.Roles.M[k].Model)
	}
	var out []string
	for _, ref := range refs {
		out = append(out, func() string { name, _ := ParseModelRef(ref); return name }())
	}
	return Unique(out...)
}
