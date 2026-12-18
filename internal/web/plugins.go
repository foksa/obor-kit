package web

// The Settings page's plugin routes over internal/plugins: GET /api/plugins (the list, each plugin's state, manifest and
// settings), GET /api/plugins/log, POST /api/plugins/save (one plugin's settings, all or nothing) and POST
// /api/plugins/enable. The supervisor of the obor web that runs the plugins reads what the two writes change from the
// files, so any obor web takes them. A stored secret is in no answer: a setting of type secret has Set and no Value, the
// supervisor takes the secrets out of the log and the last output line when it writes them, and no error repeats a value. The
// texts of a manifest were cleaned when it was parsed; the others are cleaned here.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"obor/internal/config"
	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/version"
)

// pluginLogLines is how many lines of a plugin's log GET /api/plugins/log answers.
const pluginLogLines = 200

// Who runs the plugins, as PluginsAnswer.Runner says it.
const (
	RunnerHere  = "here"  // this obor web
	RunnerOther = "other" // another one, RunnerPID
	RunnerNone  = "none"  // none now
)

// PluginsAnswer is GET /api/plugins and a write's answer: why the list does not load (no plugin then), who runs the
// plugins, and each plugin in the list's order.
type PluginsAnswer struct {
	Error     string      `json:"error,omitempty"`
	Runner    string      `json:"runner"`
	RunnerPID int         `json:"runner_pid,omitempty"`
	Plugins   []PluginRow `json:"plugins"`
}

// PluginRow is one plugin of the list. State and Reason are PluginState.Describe's words. Since and NextStart are Unix
// seconds (0: none). NeedsYou is whether it waits for the owner, OnSave what a save of its settings does to it (start or
// restart; "": nothing), and EmptyRequired how many required settings a start would find empty. Refusal is, for one that
// cannot start, the CLI's sentence on why and what to do (plugins.StartRefusal on the PATH state.json records).
// ManifestError is why obor-plugin.json does not load: the fields after it are then empty. SettingsError is why its
// settings file cannot be read at all. Installation is installationOf, what an edit was typed for. Rev is formRev, the
// base of a save.
type PluginRow struct {
	Name          string          `json:"name"`
	Version       string          `json:"version"`
	Description   string          `json:"description"`
	Linked        bool            `json:"linked"`
	Source        string          `json:"source"` // the linked directory, or the git repository
	Ref           string          `json:"ref,omitempty"`
	Path          string          `json:"path,omitempty"` // the plugin's directory in the repository
	Commit        string          `json:"commit,omitempty"`
	CommitDate    string          `json:"commit_date,omitempty"`
	Project       string          `json:"project,omitempty"` // the listed project whose checkout a linked directory lies in
	Enabled       bool            `json:"enabled"`
	State         string          `json:"state"`
	Reason        string          `json:"reason"`
	NeedsYou      bool            `json:"needs_you"`
	OnSave        string          `json:"on_save,omitempty"`
	EmptyRequired int             `json:"empty_required,omitempty"`
	Since         int64           `json:"since,omitempty"`
	NextStart     int64           `json:"next_start,omitempty"`
	Restarts      int             `json:"restarts,omitempty"`
	LastLine      string          `json:"last_line,omitempty"`
	Refusal       string          `json:"refusal,omitempty"`
	ManifestError string          `json:"manifest_error,omitempty"`
	Run           string          `json:"run"`
	Needs         PluginNeeds     `json:"needs"`
	Warnings      []string        `json:"warnings"` // the manifest's keys that obor does not know
	Settings      []PluginSetting `json:"settings"`
	SettingsError string          `json:"settings_error,omitempty"`
	Installation  string          `json:"installation"`
	Rev           string          `json:"rev"`
}

// PluginNeeds is what the author says the plugin uses.
type PluginNeeds struct {
	Programs []string `json:"programs"`
	Network  []string `json:"network"`
	Obor     []string `json:"obor"`
}

// PluginSetting is one setting in the manifest's order with its stored value. Title is "" when the author's shows
// nothing: the page then names the key. Set is whether a value is stored, Value that value: never a secret's. A secret's
// Default is the word "set", never the default itself. Problem is why the stored value is not one the setting takes.
type PluginSetting struct {
	Key         string         `json:"key"`
	Title       string         `json:"title"`
	Type        string         `json:"type"`
	Description string         `json:"description,omitempty"`
	Required    bool           `json:"required"`
	Default     any            `json:"default,omitempty"`
	Min         *float64       `json:"min,omitempty"`
	Max         *float64       `json:"max,omitempty"`
	Choices     []PluginChoice `json:"choices,omitempty"`
	Set         bool           `json:"set"`
	Value       any            `json:"value,omitempty"`
	Problem     string         `json:"problem,omitempty"`
}

// PluginChoice is one value of a choice setting.
type PluginChoice struct {
	Value string `json:"value"`
	Title string `json:"title"`
}

// PluginLog is GET /api/plugins/log: the log's last lines, the newest last.
type PluginLog struct {
	Lines []string `json:"lines"`
}

// pluginsAPI is GET /api/plugins.
func (s *Server) pluginsAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.pluginsAnswer(r))
}

// pluginsAnswer is the plugins now, read fresh.
func (s *Server) pluginsAnswer(r *http.Request) PluginsAnswer {
	env := s.envOf()
	ans := PluginsAnswer{Runner: RunnerNone, Plugins: []PluginRow{}}
	if path, err := plugins.SupervisorLockPath(env); err == nil {
		if lock := project.NewLock(path); lock.Held() {
			ans.Runner = RunnerOther
			if ans.RunnerPID, _ = strconv.Atoi(lock.Holder()); ans.RunnerPID == os.Getpid() {
				ans.Runner, ans.RunnerPID = RunnerHere, 0
			}
		}
	}
	list, err := plugins.LoadList(env)
	if err != nil {
		ans.Error = pluginError(err)
		return ans
	}
	if len(list.Plugins) == 0 {
		return ans
	}
	state, err := plugins.LoadState(env)
	if err != nil { // the supervisor writes the next one over it: until then each state is the list's
		state = plugins.State{}
	}
	for _, e := range list.Plugins {
		ans.Plugins = append(ans.Plugins, s.pluginRow(r, e, state))
	}
	return ans
}

// pluginRow is the listed plugin e.
func (s *Server) pluginRow(r *http.Request, e plugins.Entry, state plugins.State) PluginRow {
	env, now := s.envOf(), s.feedTime()
	row := PluginRow{Name: e.Name, Linked: e.Linked, Source: plugins.Clean(e.Source), Ref: plugins.Clean(e.Ref),
		Path: plugins.Clean(e.Path), Commit: e.Commit, Enabled: e.Enabled, Warnings: []string{}, Settings: []PluginSetting{},
		Needs: PluginNeeds{Programs: []string{}, Network: []string{}, Obor: []string{}}}
	if e.Linked {
		row.Project = s.projectAt(plugins.ProjectCheckout(e.Source))
	} else if dir, err := plugins.CodeDir(env, e.Name, e.Commit); err == nil && s.CommitDate != nil {
		if at := s.CommitDate(r.Context(), dir, e.Commit); !at.IsZero() {
			row.CommitDate = at.Format("2 Jan 2006")
		}
	}

	m, warnings, merr := plugins.EntryManifest(env, e, version.Version)
	st := state.Shown(env, e, merr)
	word, reason := st.Describe(now)
	row.State, row.Reason = word, plugins.Clean(reason)
	row.NeedsYou, row.OnSave = st.NeedsOwner(e.Enabled), st.OnSave(e.Enabled)
	row.Since, row.NextStart, row.Restarts = unixOrZero(st.Since), unixOrZero(st.NextStart), st.Restarts
	row.LastLine = plugins.Clean(st.LastLine)
	if merr != nil {
		row.ManifestError = plugins.ManifestReason(merr)
		return row
	}
	row.Version, row.Description, row.Run = m.Version, m.Description, m.Run.CommandLine()
	row.Warnings = append(row.Warnings, warnings...)
	row.Needs.Programs = append(row.Needs.Programs, m.Needs.Programs...)
	row.Needs.Network = append(row.Needs.Network, m.Needs.Network...)
	row.Needs.Obor = append(row.Needs.Obor, m.Needs.Obor...)
	if st.State == plugins.StateCannotStart && state.Path != "" {
		if root, err := plugins.EntryRoot(env, e); err == nil {
			row.Refusal = plugins.Clean(plugins.StartRefusal(state.Path, true, e.Name, root, m))
		}
	}
	row.Installation = installationOf(e, m)
	stored, err := plugins.ReadStored(env, m)
	if err != nil {
		row.SettingsError = pluginError(err)
		return row
	}
	row.Rev = formRev(e, m, stored.Rev)
	for _, key := range plugins.MissingRequired(m, stored.Values) {
		if _, refused := stored.Refused[key]; !refused { // a refused value is there, with its problem
			row.EmptyRequired++
		}
	}
	for _, set := range m.Settings {
		row.Settings = append(row.Settings, pluginSetting(set, stored))
	}
	return row
}

// formRev is the revision of what a plugin's form is drawn from: installationOf and fileRev, the settings file's revision.
// A value typed for one installation or type is never saved into another.
func formRev(e plugins.Entry, m plugins.Manifest, fileRev string) string {
	return config.Rev([]byte(installationOf(e, m) + " " + fileRev))
}

// installationOf is a hash of the list entry's source and commit and of its settings' keys and types.
func installationOf(e plugins.Entry, m plugins.Manifest) string {
	of := []string{e.Source, strconv.FormatBool(e.Linked), e.Ref, e.Path, e.Commit}
	for _, s := range m.Settings {
		of = append(of, s.Key, string(s.Type))
	}
	b, _ := json.Marshal(of) // strings always encode
	return config.Rev(b)
}

// pluginSetting is the setting s with its stored value.
func pluginSetting(s plugins.Setting, stored plugins.Stored) PluginSetting {
	out := PluginSetting{Key: s.Key, Title: s.Title, Type: string(s.Type), Description: s.Description, Required: s.Required,
		Default: s.Default, Min: s.Min, Max: s.Max}
	if strings.IndexFunc(s.Title, func(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) }) < 0 {
		out.Title = ""
	}
	for _, c := range s.Choices {
		out.Choices = append(out.Choices, PluginChoice(c))
	}
	value, ok := stored.Values[s.Key]
	raw, refused := stored.Refused[s.Key]
	if refused {
		out.Set, out.Problem = true, storedProblem(s, raw)
	}
	if s.Type == plugins.TypeSecret {
		if v, ok := value.(plugins.Secret); ok {
			out.Set = v.Set()
		}
		if d, ok := s.Default.(plugins.Secret); ok && !d.Set() {
			out.Default = nil
		}
		return out
	}
	if ok {
		out.Set, out.Value = true, value
	} else if refused {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			switch v.(type) {
			case string, float64, bool: // a list or an object fits no field
				out.Value = v
			}
		}
	}
	return out
}

// storedProblem is settingProblem for a value in the settings file, where a secret is an object.
func storedProblem(s plugins.Setting, raw json.RawMessage) string {
	if s.Type == plugins.TypeSecret {
		return "Not stored as a secret: enter it again"
	}
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return "Stored as a secret: enter it again"
	}
	return settingProblem(s, raw)
}

// settingProblem is what the page says under the setting s when raw is not a value it takes. It never holds the value.
func settingProblem(s plugins.Setting, raw json.RawMessage) string {
	switch s.Type {
	case plugins.TypeNumber:
		var n *float64
		if json.Unmarshal(raw, &n) != nil || n == nil {
			return "Not a number"
		}
		switch {
		case s.Min != nil && s.Max != nil:
			return "Must be " + number(*s.Min) + " to " + number(*s.Max)
		case s.Min != nil:
			return "Must be " + number(*s.Min) + " or more"
		case s.Max != nil:
			return "Must be " + number(*s.Max) + " or less"
		}
		return "Not a number"
	case plugins.TypeChoice:
		return "Not one of the choices"
	case plugins.TypeBoolean:
		return "Must be on or off"
	}
	return "Must be text"
}

func number(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

// projectAt is the name of the listed project at root, "" for any other root.
func (s *Server) projectAt(root string) string {
	if root == "" {
		return ""
	}
	for _, p := range s.listed() {
		if at, err := filepath.EvalSymlinks(p.Root); err == nil && at == root || p.Root == root {
			return plugins.Clean(p.Name)
		}
	}
	return ""
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// pluginError is err as the page shows it.
func pluginError(err error) string { return plugins.Clean(strings.TrimPrefix(err.Error(), "obor: ")) }

// pluginEntry is the listed plugin name; ok false when the answer is written: a list that does not load, or no such
// plugin.
func (s *Server) pluginEntry(w http.ResponseWriter, name string) (e plugins.Entry, ok bool) {
	list, err := plugins.LoadList(s.envOf())
	if err != nil {
		fail(w, http.StatusInternalServerError, pluginError(err))
		return e, false
	}
	i := slices.IndexFunc(list.Plugins, func(e plugins.Entry) bool { return e.Name == name })
	if i < 0 {
		fail(w, http.StatusNotFound, "no plugin named "+strconv.Quote(plugins.Clean(name)))
		return e, false
	}
	return list.Plugins[i], true
}

// changeableEntry is pluginEntry for a write: 400 too for a plugin that is being removed.
func (s *Server) changeableEntry(w http.ResponseWriter, name string) (e plugins.Entry, ok bool) {
	if e, ok = s.pluginEntry(w, name); !ok {
		return e, false
	}
	if err := e.Changeable(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return e, false
	}
	return e, true
}

// pluginLogAPI is GET /api/plugins/log?name=.
func (s *Server) pluginLogAPI(w http.ResponseWriter, r *http.Request) {
	e, ok := s.pluginEntry(w, r.URL.Query().Get("name"))
	if !ok {
		return
	}
	lines, err := plugins.LogTail(s.envOf(), e.Name, pluginLogLines)
	if err != nil {
		fail(w, http.StatusInternalServerError, pluginError(err))
		return
	}
	writeJSON(w, http.StatusOK, PluginLog{Lines: append([]string{}, lines...)})
}

// pluginSaveBody is POST /api/plugins/save's body: the plugin, the revision its edits began on (a row's Rev), the values to set by key (a secret as its text) and the keys to take out of the file.
type pluginSaveBody struct {
	Name  string                     `json:"name"`
	Base  string                     `json:"base"`
	Set   map[string]json.RawMessage `json:"set"`
	Clear []string                   `json:"clear"`
}

// PluginSaveRefusal is a save's 400: what is wrong, and the message of each setting that needs a change.
type PluginSaveRefusal struct {
	Error  string            `json:"error"`
	Errors map[string]string `json:"errors"`
}

// pluginSaveAPI is POST /api/plugins/save: the stored values with the body's changes, written when every setting of the
// manifest then holds. A base of another file, installation or schema is 409 with the current answer, a setting that does not hold 400 with a message per
// key; nothing is written then. The supervisor restarts the plugin for the changed file.
func (s *Server) pluginSaveAPI(w http.ResponseWriter, r *http.Request) {
	var b pluginSaveBody
	if !readBody(w, r, &b) {
		return
	}
	if b.Name == "" || b.Base == "" {
		fail(w, http.StatusBadRequest, "name and base (the revision the page read) are required")
		return
	}
	e, ok := s.changeableEntry(w, b.Name)
	if !ok {
		return
	}
	env := s.envOf()
	m, _, err := plugins.EntryManifest(env, e, version.Version)
	if err != nil {
		fail(w, http.StatusBadRequest, plugins.ManifestReason(err))
		return
	}
	stored, err := plugins.ReadStored(env, m)
	if err != nil {
		fail(w, http.StatusInternalServerError, pluginError(err))
		return
	}
	if formRev(e, m, stored.Rev) != b.Base {
		writeJSON(w, http.StatusConflict, s.pluginsAnswer(r))
		return
	}
	values, problems := changedSettings(m, stored, b)
	if len(problems) > 0 {
		what := "1 setting needs a change"
		if len(problems) > 1 {
			what = fmt.Sprintf("%d settings need a change", len(problems))
		}
		writeJSON(w, http.StatusBadRequest, PluginSaveRefusal{Error: "Nothing was saved: " + what + ".", Errors: problems})
		return
	}
	rev, err := plugins.SaveSettings(env, m, stored.Rev, values)
	switch {
	case errors.Is(err, plugins.ErrConflict):
		writeJSON(w, http.StatusConflict, s.pluginsAnswer(r))
		return
	case err != nil:
		fail(w, http.StatusInternalServerError, pluginError(err))
		return
	}
	if rev == stored.Rev && e.Enabled { // the same file restarts nothing by itself, and the page says it was restarted
		if err := plugins.RequestRestart(env, e.Name); err != nil {
			fail(w, http.StatusInternalServerError, "saved, but not restarted: "+pluginError(err))
			return
		}
	}
	writeJSON(w, http.StatusOK, s.pluginsAnswer(r))
}

// changedSettings is the stored values with b's changes, and what is wrong per key: a value the setting does not take
// (a stored one that b leaves as it is included), a required one that is empty, a key the manifest does not have.
func changedSettings(m plugins.Manifest, stored plugins.Stored, b pluginSaveBody) (plugins.Values, map[string]string) {
	values, problems := stored.Values, map[string]string{}
	left := map[string]bool{}
	for key := range b.Set {
		left[key] = true
	}
	for _, key := range b.Clear {
		left[key] = true
	}
	for _, s := range m.Settings {
		raw, set := b.Set[s.Key]
		changed := left[s.Key]
		delete(left, s.Key)
		if !changed {
			if raw, refused := stored.Refused[s.Key]; refused {
				problems[s.Key] = storedProblem(s, raw)
			}
			continue
		}
		delete(values, s.Key)
		if !set || string(raw) == `""` {
			continue
		}
		v, err := typedValue(s, raw)
		if err != nil {
			problems[s.Key] = settingProblem(s, raw)
			continue
		}
		values[s.Key] = v
	}
	for _, key := range plugins.MissingRequired(m, values) {
		if problems[key] == "" {
			problems[key] = "Required"
		}
	}
	for key := range left {
		problems[plugins.Clean(key)] = "The plugin has no such setting"
	}
	return values, problems
}

// typedValue is raw, what the owner typed on the page, as a value of s: a secret comes as its text.
func typedValue(s plugins.Setting, raw json.RawMessage) (any, error) {
	if s.Type != plugins.TypeSecret {
		return plugins.ParseValue(s, raw)
	}
	var text *string
	if json.Unmarshal(raw, &text) != nil || text == nil {
		return nil, errors.New("expected text")
	}
	return plugins.NewSecret(*text), nil
}

// pluginEnableBody is POST /api/plugins/enable's body.
type pluginEnableBody struct {
	Name    string `json:"name"`
	Enabled *bool  `json:"enabled"`
}

// pluginEnableAPI is POST /api/plugins/enable: the plugin on or off in the list, answered with the plugins as they are
// then.
func (s *Server) pluginEnableAPI(w http.ResponseWriter, r *http.Request) {
	var b pluginEnableBody
	if !readBody(w, r, &b) {
		return
	}
	if b.Name == "" || b.Enabled == nil {
		fail(w, http.StatusBadRequest, "name and enabled are required")
		return
	}
	if _, ok := s.changeableEntry(w, b.Name); !ok {
		return
	}
	if err := plugins.SetEnabled(s.envOf(), b.Name, *b.Enabled); err != nil {
		fail(w, http.StatusInternalServerError, pluginError(err))
		return
	}
	writeJSON(w, http.StatusOK, s.pluginsAnswer(r))
}
