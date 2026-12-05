package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"obor/internal/spec"
)

// The setup edit: the owner changes one setup value from obor web's Setup page (the lead with obor
// nightly on|off), and serve, the one writer, writes .obor/config.json and commits it. Exactly these keys are
// editable (shape 2's names):
//
//	agents.difficulty.<level>   the level's ordered list of model refs (<model>[:<effort>])
//	agents.roles.<role>         a configured role's model ref
//	lanes.count                 how many lanes (L-01 … L-NN)
//	agents.kinds.<kind>.args    the args appended to every start of a kind
//	nightly.at                  the nightly's switch: a local time "HH:MM" (on, every night then) or null (off)
//	web.control                 obor web's control switch: "off" or "on"
//
// Any other key stays obor setup's or a hand edit's. A key names one member of shape 2, and so does the write.
//
// A key .obor/local.json overrides (the key itself, a member of it, or an ancestor local.json replaces) is refused:
// writing it to config.json would report success and change nothing that runs.

// Change is one setup edit applied to a config.json: its new bytes (in the file's own layout, Relayout) and the key's
// value before and after, each one line of JSON ("" for a value the config leaves unset).
type Change struct {
	Doc      []byte
	Old, New string
	// Dropped are the lanes a lower lanes count removes: serve refuses the edit while one of them has a task.
	Dropped []string
}

// Rev is a config.json's revision as the Setup page reads it: the sha256 of its bytes, its first 16 hex
// characters. A setup edit names the revision its page read, and serve refuses it when the file is another one now:
// another tab, the lead or a hand edit changed it since (an edit built from a stale page never undoes theirs).
func Rev(doc []byte) string {
	sum := sha256.Sum256(doc)
	return hex.EncodeToString(sum[:8])
}

// EditKeys are the editable keys as patterns, for errors.
const EditKeys = "agents.difficulty.<level>, agents.roles.<role>, lanes.count, agents.kinds.<kind>.args, nightly.at, web.control"

// Edit is the change of the setup value at key to val (JSON) in doc, the bytes of c's config.json, and c's local.json
// as it is, an error names why the key is not editable, val not a value it takes (an unknown level, role or kind, a
// model ref naming no model or an effort its kind does not take) or the key is one .obor/local.json overrides (edit it
// there: the committed value would not count). Edit does not validate the whole config: the caller loads the result
// (LoadWith) and runs Validate.
func (c *Config) Edit(doc []byte, key string, val json.RawMessage) (Change, error) {
	parts := strings.Split(key, ".")
	switch {
	case len(parts) == 3 && parts[0] == "agents" && parts[1] == "difficulty":
		return c.editLevel(doc, parts[2], val)
	case len(parts) == 3 && parts[0] == "agents" && parts[1] == "roles":
		return c.editRole(doc, parts[2], val)
	case key == "lanes.count":
		return c.editLanes(doc, val)
	case len(parts) == 4 && parts[0] == "agents" && parts[1] == "kinds" && parts[3] == "args":
		return c.editKindArgs(doc, parts[2], val)
	case key == "nightly.at":
		return c.editNightlyAt(doc, val)
	case key == "web.control":
		return c.editWebControl(doc, val)
	}
	return Change{}, fmt.Errorf("%s is not an editable key (%s)", Compact(key), EditKeys)
}

// editLevel sets agents.difficulty.<level> to a list of model refs, each naming a model of c.
func (c *Config) editLevel(doc []byte, level string, val json.RawMessage) (Change, error) {
	if !slices.Contains(spec.Levels, level) {
		return Change{}, fmt.Errorf("%s is not a level: %s", Compact(level), strings.Join(spec.Levels, ", "))
	}
	var refs []string
	if err := json.Unmarshal(val, &refs); err != nil || refs == nil {
		return Change{}, fmt.Errorf("agents.difficulty.%s takes a list of model refs", level)
	}
	for _, ref := range refs {
		if err := c.CheckModelRef(ref); err != nil {
			return Change{}, fmt.Errorf("agents.difficulty.%s: %v", level, err)
		}
	}
	old := Compact(c.DifficultyList(level))
	return c.change("agents.difficulty."+level, doc, []string{"agents", "difficulty", level}, refs, old, Compact(refs))
}

// editLanes sets lanes.count (a whole number, 0 or more): the lanes past it are in Change.Dropped.
func (c *Config) editLanes(doc []byte, val json.RawMessage) (Change, error) {
	var n int
	if err := json.Unmarshal(val, &n); err != nil || n < 0 {
		return Change{}, fmt.Errorf("lanes.count takes a whole number (L-01 … L-NN)")
	}
	ch, err := c.change("lanes.count", doc, []string{"lanes", "count"}, n, Compact(c.Data.Lanes.Count), Compact(n))
	for i := n + 1; i <= c.LaneCount(); i++ {
		ch.Dropped = append(ch.Dropped, LaneName(i))
	}
	return ch, err
}

// editNightlyAt switches the nightly: a local time "HH:MM" sets nightly.at (on, every night at it), null
// deletes it (off); anything else is refused.
func (c *Config) editNightlyAt(doc []byte, val json.RawMessage) (Change, error) {
	var at *string
	ok := json.Unmarshal(val, &at) == nil
	if ok && at != nil {
		_, _, ok = ParseClock(*at)
	}
	if !ok {
		return Change{}, fmt.Errorf("nightly.at takes a local time HH:MM (00:00 to 23:59), or null (off)")
	}
	var v any
	newLine := ""
	if at != nil {
		v, newLine = *at, Compact(*at)
	}
	return c.change("nightly.at", doc, []string{"nightly", "at"}, v, unsetOr(c.Data.Nightly.At), newLine)
}

// editWebControl sets web.control: "off" (the default: obor web reads only) or "on" (it prompts, interrupts and resumes
// too).
func (c *Config) editWebControl(doc []byte, val json.RawMessage) (Change, error) {
	var v string
	if err := json.Unmarshal(val, &v); err != nil || (v != WebControlOff && v != WebControlOn) {
		return Change{}, fmt.Errorf("web.control takes %q or %q (obor web's prompt, interrupt and resume switch)", WebControlOff,
			WebControlOn)
	}
	return c.change("web.control", doc, []string{"web", "control"}, v, Compact(c.WebControl()), Compact(v))
}

// editKindArgs sets agents.kinds.<kind>.args: a list of args with no bare -- (obor adds the first prompt itself); an empty
// list drops the key.
func (c *Config) editKindArgs(doc []byte, kind string, val json.RawMessage) (Change, error) {
	if _, ok := c.Kind(kind); !ok {
		return Change{}, fmt.Errorf("%s is not a kind (kinds: %s)", Compact(kind), strings.Join(c.Kinds().Names(), ", "))
	}
	var args []string
	if err := json.Unmarshal(val, &args); err != nil {
		return Change{}, fmt.Errorf("agents.kinds.%s.args takes a list of strings", kind)
	}
	if slices.Contains(args, "--") {
		return Change{}, fmt.Errorf("agents.kinds.%s.args: `--` is not allowed: obor adds the first prompt itself", kind)
	}
	var v any = args
	if len(args) == 0 {
		v = nil
	}
	old := ""
	if cur := c.Data.Agents.Kinds.M[kind].Args; len(cur) > 0 {
		old = Compact(cur)
	}
	newLine := ""
	if len(args) > 0 {
		newLine = Compact(args)
	}
	return c.change("agents.kinds."+kind+".args", doc, []string{"agents", "kinds", kind, "args"}, v, old, newLine)
}

// editRole sets a configured role's model ref; a role always names its model, so "" and null are refused. A
// custom role's object row keeps its write list: its model is agents.roles.<role>.model.
func (c *Config) editRole(doc []byte, role string, val json.RawMessage) (Change, error) {
	rc, ok := c.Role(role)
	if !ok || role == "worker" || rc.Role.Optional && !rc.Configured {
		names := []string{}
		for _, rc := range c.RoleAgents() {
			names = append(names, rc.Role.Name)
		}
		return Change{}, fmt.Errorf("%s is not a configured role (roles: %s; a worker's model is its dispatch's)",
			Compact(role), strings.Join(names, ", "))
	}
	var ref string
	if err := json.Unmarshal(val, &ref); err != nil || ref == "" {
		return Change{}, fmt.Errorf("agents.roles.%s takes a model ref (<model>[:<effort>])", role)
	}
	if err := c.CheckModelRef(ref); err != nil {
		return Change{}, fmt.Errorf("agents.roles.%s: %v", role, err)
	}
	key, at := "agents.roles."+role, []string{"agents", "roles", role}
	if c.Data.Agents.Roles.M[role].Object {
		key, at = key+".model", append(at, "model")
	}
	return c.change(key, doc, at, ref, unsetOr(ModelRef(rc.Type, rc.Effort)), Compact(ref))
}

// change is c's edit of key: doc with the member at path set to v (nil deletes it), laid out as doc is, with the
// value's old and new lines. It refuses a member .obor/local.json overrides (localRefusal) and one the merged
// config does not take up: either way the file would be written and what runs would not change.
func (c *Config) change(key string, doc []byte, path []string, v any, old, new string) (Change, error) {
	if at := c.localShadow(path); at != "" {
		return Change{}, localRefusal(key, at)
	}
	out, err := EditJSON(doc, path, v)
	if err != nil {
		return Change{}, err
	}
	ch, err := relaid(doc, out, old, new)
	if err != nil {
		return Change{}, err
	}
	if !c.applied(ch.Doc, path, v) {
		return Change{}, localRefusal(key, strings.Join(path, "."))
	}
	return ch, nil
}

// localRefusal is why the setup edit of key is refused: .obor/local.json sets at, so the committed value would not
// count.
func localRefusal(key, at string) error {
	return fmt.Errorf("%s: set in .obor/local.json at %s: edit it there", key, at)
}

// localShadow is the dotted path c's .obor/local.json sets that keeps a value at path from counting: path itself or a
// member of it, or an ancestor local.json replaces with a value that is no object (null, a list, a scalar). "" when
// local.json leaves path alone (an object it sets on the way merges key by key, so the value at path still counts).
func (c *Config) localShadow(path []string) string {
	cur := json.RawMessage(c.local)
	for i, k := range path {
		t := bytes.TrimSpace(cur)
		if len(t) == 0 {
			return ""
		}
		ms, ok := object(t)
		if !ok {
			return strings.Join(path[:i], ".") // a null, list or scalar here replaces everything below it
		}
		cur = nil
		for _, m := range ms {
			if m.Key == k {
				cur = m.Val
			}
		}
		if cur == nil {
			return ""
		}
	}
	return strings.Join(path, ".")
}

// applied reports whether the merged config, doc with c's .obor/local.json, has v at path: what a write to doc would
// leave running. v nil is the key gone (or null).
func (c *Config) applied(doc []byte, path []string, v any) bool {
	merged := doc
	if len(c.local) > 0 {
		merged = merge(merged, c.local)
	}
	got, err := MemberAt(merged, path)
	if err != nil {
		return false
	}
	want := "null"
	if v != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return false
		}
		want = string(b)
	}
	if got == nil {
		got = []byte("null")
	}
	var b bytes.Buffer // the laid-out file's value against the one line v marshals as
	if err := json.Compact(&b, got); err != nil {
		return false
	}
	return b.String() == want
}

// relaid is the change to out, edited from doc, laid out as doc is.
func relaid(doc, out []byte, old, new string) (Change, error) {
	out, err := Relayout(doc, out)
	if err != nil {
		return Change{}, err
	}
	return Change{Doc: out, Old: old, New: new}, nil
}

// unsetOr is s as one line of JSON, "" for "" (the value is unset).
func unsetOr(s string) string {
	if s == "" {
		return ""
	}
	return Compact(s)
}

// Relayout is the JSON document out in the layout of orig, the file it was edited from: one line when orig is one,
// else indented by orig's own indent (its first indented line's leading whitespace, two spaces when it has none), with
// orig's final newline or none. Every member keeps its bytes but for the whitespace between them.
func Relayout(orig, out []byte) ([]byte, error) {
	var b bytes.Buffer
	body := bytes.TrimRight(orig, " \t\r\n")
	if !bytes.Contains(body, []byte("\n")) {
		if err := json.Compact(&b, out); err != nil {
			return nil, err
		}
	} else {
		if err := json.Indent(&b, out, "", indentOf(body)); err != nil {
			return nil, err
		}
	}
	if len(body) < len(orig) && bytes.HasSuffix(orig, []byte("\n")) {
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

// indentOf is the leading whitespace of the first indented line of doc ("  " when none is).
func indentOf(doc []byte) string {
	for _, line := range strings.Split(string(doc), "\n")[1:] {
		if ws := line[:len(line)-len(strings.TrimLeft(line, " \t"))]; ws != "" && len(ws) < len(line) {
			return ws
		}
	}
	return "  "
}

// NewFails is the FAIL lines of after that before does not have: a change is refused for what it breaks, not for a
// problem the config already had.
func NewFails(before, after []string) []string {
	var out []string
	for _, f := range after {
		if !slices.Contains(before, f) {
			out = append(out, f)
		}
	}
	return out
}

// The setup writes: obor setup changes.obor/config.json through these functions, never by a key path of its
// own, so the shape changes in this package (docs/research/config-shape.md §4.4, P1).

// Write is one setup write to a config document: the new document, the key it set (a dotted path) and its value, as
// the caller's "config <key> = <value> (uncommitted)" line says them.
type Write struct {
	Doc      []byte
	Key, Val string
}

// write sets path to v in doc; key is how the caller's line names it.
func write(key string, doc []byte, path []string, v any) (Write, error) {
	out, err := EditJSON(doc, path, v)
	return Write{Doc: out, Key: key, Val: fmt.Sprintf("%v", v)}, err
}

// ProjectDoc is doc (the kit's config example, shape 2) as obor init writes a new project's config: name, prefix,
// terminal (project.terminal, one of terminal.All's names) and lanesDir set, no lanes, project commands, lane links or
// protected files, the commands init detects (lanes.setup, merge.check, nightly.slow_check) null; the example's
// agents.difficulty, agents.models and agents.kinds go (init writes the models and levels of the kinds it detects; a
// kit kind needs no plugin line: KindCommand).
func ProjectDoc(doc []byte, name, prefix, terminal, lanesDir string) ([]byte, error) {
	for _, kv := range []struct {
		path []string
		val  any
	}{
		{p("project", "name"), name}, {p("project", "agent_prefix"), prefix}, {p("project", "terminal"), terminal},
		{p("lanes", "dir"), lanesDir},
		{p("lanes", "count"), 0}, {p("lanes", "list"), nil},
		{p("lanes", "setup"), json.RawMessage(`null`)}, {p("lanes", "ready"), nil},
		{p("merge", "check"), json.RawMessage(`null`)}, {p("nightly", "slow_check"), json.RawMessage(`null`)},
		{p("commands"), nil},
		{p("lanes", "links"), []string{}}, {p("rules", "protected_files"), []string{}},
		{p("agents", "difficulty"), nil}, {p("agents", "models"), nil}, {p("agents", "kinds"), nil},
	} {
		var err error
		if doc, err = EditJSON(doc, kv.path, kv.val); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

// commandPath is where the command run by name lives: its group for one of FixedCommands, else commands.<name>.
func commandPath(name string) []string {
	if at, ok := FixedCommands[name]; ok {
		return at
	}
	return p("commands", name)
}

// SetCommand returns doc with the command run by name = cmd (commandPath).
func SetCommand(doc []byte, name, cmd string) (Write, error) {
	at := commandPath(name)
	return write(strings.Join(at, "."), doc, at, cmd)
}

// SetRoleModel returns doc with agents.roles.<role> = ref.
func SetRoleModel(doc []byte, role, ref string) (Write, error) {
	return write("agents.roles."+role, doc, p("agents", "roles", role), ref)
}

// AddModels returns doc with each of models added to agents.models (a name it has already is set to the entry), in
// models' order after the entries it keeps; the line names the models added.
func AddModels(doc []byte, models []NamedModel) (Write, error) {
	var names []string
	for _, e := range models {
		var err error
		if doc, err = EditJSON(doc, p("agents", "models", e.Name), ModelEntry{Kind: e.Kind, ID: e.ID}); err != nil {
			return Write{}, err
		}
		names = append(names, e.Name)
	}
	return Write{Doc: doc, Key: "agents.models", Val: "+ " + strings.Join(names, ", ")}, nil
}

// MigrateModels returns doc with `obor setup agents`' shared migration: each of fills, an entry without a kind, given
// its kind (its id and every other member kept), then each of add added to agents.models (AddModels); the line names
// both.
func MigrateModels(doc []byte, fills, add []NamedModel) (Write, error) {
	var parts []string
	var names []string
	for _, e := range fills {
		var err error
		if doc, err = EditJSON(doc, p("agents", "models", e.Name, "kind"), e.Kind); err != nil {
			return Write{}, err
		}
		names = append(names, e.Name)
	}
	if len(names) > 0 {
		parts = append(parts, "kind "+strings.Join(names, ", "))
	}
	if len(add) > 0 {
		w, err := AddModels(doc, add)
		if err != nil {
			return Write{}, err
		}
		doc = w.Doc
		parts = append(parts, w.Val)
	}
	return Write{Doc: doc, Key: "agents.models", Val: strings.Join(parts, "; ")}, nil
}

// SetDifficulty returns doc with agents.difficulty = levels.
func SetDifficulty(doc []byte, levels map[string][]string) (Write, error) {
	return write("agents.difficulty", doc, p("agents", "difficulty"), levels)
}

// SetLanes returns doc with lanes.count = n.
func SetLanes(doc []byte, n int) (Write, error) {
	return write("lanes.count", doc, p("lanes", "count"), n)
}

// SetLaneLinks returns doc with lanes.links = links.
func SetLaneLinks(doc []byte, links []string) (Write, error) {
	return write("lanes.links", doc, p("lanes", "links"), links)
}

// SetProjectName returns doc with project.name = name.
func SetProjectName(doc []byte, name string) (Write, error) {
	return write("project.name", doc, p("project", "name"), name)
}

// SetProjectPrefix returns doc with project.agent_prefix = prefix.
func SetProjectPrefix(doc []byte, prefix string) (Write, error) {
	return write("project.agent_prefix", doc, p("project", "agent_prefix"), prefix)
}

// SetSetupConfirmed returns doc with agents.confirmed = confirmed.
func SetSetupConfirmed(doc []byte, confirmed bool) (Write, error) {
	return write("agents.confirmed", doc, p("agents", "confirmed"), confirmed)
}

// RenameProject returns doc with project.name and project.agent_prefix set to the new ones: each only when the file
// has it, or always with force (config.json; a local.json changes only what it overrides). obor setup rename's step 1.
func RenameProject(doc []byte, name, prefix string, force bool) ([]byte, error) {
	out := doc
	for _, kv := range []struct {
		at  []string
		val string
	}{{p("project", "name"), name}, {p("project", "agent_prefix"), prefix}} {
		cur, ok := stringAt(out, kv.at...)
		if cur == kv.val || (!ok && !force) {
			continue
		}
		var err error
		if out, err = EditJSON(out, kv.at, kv.val); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// stringAt is the string member of doc at path; ok false when there is none or it is no string.
func stringAt(doc []byte, path ...string) (string, bool) {
	raw, err := MemberAt(doc, path)
	if err != nil || raw == nil {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// pushPath is rules.may_push in doc.
func pushPath(doc []byte) []string {
	return p("rules", "may_push")
}

// PushEntries is rules.may_push in doc (nil when the file has none, or it is no string list).
func PushEntries(doc []byte) []string {
	raw, err := MemberAt(doc, pushPath(doc))
	if err != nil || raw == nil {
		return nil
	}
	var entries []string
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	return entries
}

// SetPushEntries returns doc with rules.may_push = entries.
func SetPushEntries(doc []byte, entries []string) ([]byte, error) {
	return EditJSON(doc, pushPath(doc), entries)
}

// DropKindPlugins returns doc with agents.kinds.<kind>.plugin removed for each of kinds, the kit kinds' redundant
// plugin lines (`obor setup agents`); a doc with none of them is returned as it is, with an empty Key, and the line
// names the kinds it dropped. Another kind's plugin line, or a kit kind's replacement, stays.
func DropKindPlugins(doc []byte, kinds []string) (Write, error) {
	var dropped []string
	for _, kind := range kinds {
		at := p("agents", "kinds", kind, "plugin")
		raw, err := MemberAt(doc, at)
		if err != nil {
			return Write{}, err
		}
		if raw == nil {
			continue
		}
		if doc, err = EditJSON(doc, at, nil); err != nil {
			return Write{}, err
		}
		dropped = append(dropped, kind)
	}
	if len(dropped) == 0 {
		return Write{}, nil
	}
	return Write{Doc: doc, Key: "agents.kinds", Val: "no plugin line for " + strings.Join(dropped, ", ")}, nil
}

// SeedKindArgs returns doc with agents.kinds.<kind>.args = UpgradeKindArgs[kind] for each of kinds (the entry's other
// members kept); the line names the kinds.
func SeedKindArgs(doc []byte, kinds []string) (Write, error) {
	for _, kind := range kinds {
		var err error
		if doc, err = EditJSON(doc, p("agents", "kinds", kind, "args"), UpgradeKindArgs[kind]); err != nil {
			return Write{}, err
		}
	}
	return Write{Doc: doc, Key: "agents.kinds", Val: "args for " + strings.Join(kinds, ", ")}, nil
}

// AddProtectedFile returns doc with file added to rules.protected_files (the list it has kept, in its order); a doc
// whose list has it already is returned as it is, with an empty Key.
func AddProtectedFile(doc []byte, file string) (Write, error) {
	at := p("rules", "protected_files")
	raw, err := MemberAt(doc, at)
	if err != nil {
		return Write{}, err
	}
	var list []string
	if raw != nil {
		if err := json.Unmarshal(raw, &list); err != nil {
			return Write{}, fmt.Errorf("rules.protected_files: %v", err)
		}
	}
	if slices.Contains(list, file) {
		return Write{Doc: doc}, nil
	}
	out, err := EditJSON(doc, at, append(list, file))
	return Write{Doc: out, Key: "rules.protected_files", Val: "+ " + file}, err
}
