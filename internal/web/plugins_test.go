package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"obor/internal/plugins"
	"obor/internal/project"
	"obor/internal/testkit"
)

// The stored secrets of the plugin tests: no answer may hold one.
const (
	tokenSecret = "tok-31337-never-shown"
	keySecret   = "key-90210-never-shown"
)

const formManifest = `{"api":1,"name":"form","version":"1.2.0","description":"Every kind <b>of</b> setting","run":{"command":["sh","-c","true"]},
"needs":{"programs":["sh"],"network":["api.example.com"],"obor":["events --all"]},"colour":"red","settings":[
{"key":"token","title":"Token","type":"secret","required":true},
{"key":"key","title":"Key","type":"secret","default":"default-never-shown"},
{"key":"chat","title":"Chat id","type":"string","required":true},
{"key":"prefix","title":" ","type":"string","default":"obor: "},
{"key":"minutes","title":"Minutes","type":"number","min":1,"max":60,"default":5},
{"key":"low","title":"Low","type":"number","min":1},
{"key":"high","title":"High","type":"number","max":9.5},
{"key":"stopped","title":"Stopped too","type":"boolean","default":true},
{"key":"colour","title":"Colour","type":"choice","choices":[{"value":"amber","title":"Amber"},{"value":"grey","title":"Grey"}]}]}`

// v1 is a settings file that holds values, a JSON object.
func v1(values string) string { return `{"version":1,"values":` + values + `}` }

// pluginServer is obor web over a temp state home with one linked plugin, form (formManifest), and its settings file
// ("" for none).
func pluginServer(t *testing.T, settings string) (*Server, project.Env, time.Time) {
	t.Helper()
	home := t.TempDir()
	env := testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": home, "HOME": home, "PATH": "/opt/bin:/usr/bin"})
	now := time.Date(2026, 12, 18, 12, 44, 0, 0, time.Local)
	src := filepath.Join(home, "work", "form")
	writeFile(t, filepath.Join(src, plugins.ManifestFile), formManifest)
	setList(t, env, plugins.Entry{Name: "form", Source: src, Linked: true, Enabled: true})
	if settings != "" {
		writeFile(t, settingsPath(t, env, "form"), settings)
	}
	return &Server{Env: env, clock: func() time.Time { return now }, Listed: func() []project.ListedProject { return nil }}, env, now
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func settingsPath(t *testing.T, env project.Env, name string) string {
	t.Helper()
	path, err := plugins.SettingsPath(env, name)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// setList makes entries the whole list.
func setList(t *testing.T, env project.Env, entries ...plugins.Entry) {
	t.Helper()
	if _, err := plugins.UpdateList(env, func(l *plugins.List) error { l.Plugins = entries; return nil }); err != nil {
		t.Fatal(err)
	}
}

func saveState(t *testing.T, env project.Env, name string, st plugins.PluginState) {
	t.Helper()
	_, rev, err := plugins.ReadState(env)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.SaveState(env, rev, plugins.State{Plugins: map[string]plugins.PluginState{name: st}}); err != nil {
		t.Fatal(err)
	}
}

// noSecret fails when body holds one of the stored or default secrets.
func noSecret(t *testing.T, what string, r *httptest.ResponseRecorder) {
	t.Helper()
	for _, secret := range []string{tokenSecret, keySecret, "never-shown"} {
		if strings.Contains(r.Body.String(), secret) {
			t.Errorf("%s: the answer holds the secret %q: %s", what, secret, r.Body.String())
		}
	}
}

func pluginsOf(t *testing.T, r *httptest.ResponseRecorder) PluginsAnswer {
	t.Helper()
	var ans PluginsAnswer
	decode(t, r, &ans)
	return ans
}

func settingOf(t *testing.T, row PluginRow, key string) PluginSetting {
	t.Helper()
	i := slices.IndexFunc(row.Settings, func(s PluginSetting) bool { return s.Key == key })
	if i < 0 {
		t.Fatalf("no setting %q in %+v", key, row.Settings)
	}
	return row.Settings[i]
}

// TestPluginsRoute: GET /api/plugins is the manifest, the state in obor's words and the stored values, a secret only as
// set, a stored value the manifest refuses with what is wrong.
func TestPluginsRoute(t *testing.T) {
	t.Parallel()
	s, env, now := pluginServer(t, v1(`{"token":{"secret":"`+tokenSecret+`"},"chat":"42","minutes":0,"stopped":false}`))
	saveState(t, env, "form", plugins.PluginState{State: plugins.StateFailing, Restarts: 7,
		LastExit: &plugins.Exit{Code: 1, At: now.Add(-time.Second)}, NextStart: now.Add(59 * time.Second),
		LastLine: "refused •••\x07"})
	r := get(t, s.Handler(), "/api/plugins")
	if r.Code != http.StatusOK {
		t.Fatalf("GET /api/plugins: %d %s", r.Code, r.Body.String())
	}
	noSecret(t, "GET /api/plugins", r)
	ans := pluginsOf(t, r)
	if ans.Error != "" || ans.Runner != RunnerNone || len(ans.Plugins) != 1 {
		t.Fatalf("answer %+v, want one plugin that nothing runs", ans)
	}
	p := ans.Plugins[0]
	if p.Name != "form" || p.Version != "1.2.0" || p.Description != "Every kind <b>of</b> setting" || !p.Linked || !p.Enabled ||
		p.Run != "sh -c true" || !slices.Equal(p.Needs.Programs, []string{"sh"}) || len(p.Warnings) != 1 || p.Rev == "" {
		t.Errorf("plugin %+v, want the manifest's facts", p)
	}
	if p.State != plugins.StateFailing || p.Reason != "exit 1, 7 restarts · tries again every 60 s" || p.Restarts != 7 ||
		p.NextStart != now.Add(59*time.Second).Unix() || p.LastLine != "refused •••" {
		t.Errorf("state %q %q, last line %q", p.State, p.Reason, p.LastLine)
	}
	if !p.NeedsYou || p.OnSave != plugins.OnSaveRestart || p.EmptyRequired != 0 {
		t.Errorf("needs you %v, on save %q, %d required empty; want true, restart, none", p.NeedsYou, p.OnSave, p.EmptyRequired)
	}
	if tok := settingOf(t, p, "token"); !tok.Set || tok.Value != nil {
		t.Errorf("token %+v, want set and no value", tok)
	}
	if key := settingOf(t, p, "key"); key.Set || key.Default != "set" {
		t.Errorf("key %+v, want not set, its default only as set", key)
	}
	if m := settingOf(t, p, "minutes"); m.Value != float64(0) || m.Problem != "Must be 1 to 60" {
		t.Errorf("minutes %+v, want the stored 0 with its problem", m)
	}
	if c := settingOf(t, p, "chat"); c.Value != "42" || c.Problem != "" || !c.Required {
		t.Errorf("chat %+v", c)
	}
	if b := settingOf(t, p, "stopped"); b.Value != false || b.Default != true {
		t.Errorf("stopped %+v, want the stored off beside the default on", b)
	}
	if blank := settingOf(t, p, "prefix"); blank.Title != "" || blank.Set {
		t.Errorf("prefix %+v, want no title: the author's shows nothing", blank)
	}
}

// TestPluginsRouteEmptyRequired: the required settings a start would find empty are counted, one whose stored value is
// refused not among them.
func TestPluginsRouteEmptyRequired(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]int{"": 2, v1(`{"chat":""}`): 2, v1(`{"chat":5}`): 1, v1(`{"token":{"secret":"a"},"chat":"42"}`): 0} {
		s, _, _ := pluginServer(t, file)
		if p := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0]; p.EmptyRequired != want {
			t.Errorf("with %q: %d required settings empty, want %d", file, p.EmptyRequired, want)
		}
	}
}

// TestPluginsRouteWhoRunsThem: the obor web that holds the supervisor's lock runs the plugins; another one is named by
// its pid.
func TestPluginsRouteWhoRunsThem(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, "")
	path, err := plugins.SupervisorLockPath(env)
	if err != nil {
		t.Fatal(err)
	}
	lock := project.NewLock(path)
	if got, err := lock.Try(); err != nil || !got {
		t.Fatalf("precondition: hold the lock: %v %v", got, err)
	}
	defer lock.Unlock()
	if ans := pluginsOf(t, get(t, s.Handler(), "/api/plugins")); ans.Runner != RunnerHere || ans.RunnerPID != 0 {
		t.Errorf("runner %q %d, want here", ans.Runner, ans.RunnerPID)
	}
	writeFile(t, path, "4121\n")
	if ans := pluginsOf(t, get(t, s.Handler(), "/api/plugins")); ans.Runner != RunnerOther || ans.RunnerPID != 4121 {
		t.Errorf("runner %q %d, want other, 4121", ans.Runner, ans.RunnerPID)
	}
}

// macAppPATH is the PATH macOS gives an app.
const macAppPATH = "/usr/bin:/bin:/usr/sbin:/sbin"

// TestPluginsRouteRefusal: a plugin that cannot start carries the CLI's sentence on the PATH the supervisor recorded,
// not on this process's; one in another state carries none.
func TestPluginsRouteRefusal(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, "")
	list, err := plugins.LoadList(env)
	if err != nil {
		t.Fatal(err)
	}
	src := list.Plugins[0].Source
	writeFile(t, plugins.ManifestPath(src), strings.Replace(formManifest, `"programs":["sh"]`, `"programs":["no-such-program"]`, 1))
	m, _, err := plugins.EntryManifest(env, list.Plugins[0], "")
	if err != nil {
		t.Fatal(err)
	}
	want := plugins.StartRefusal(macAppPATH, true, "form", src, m)
	if !strings.Contains(want, "no-such-program") || !strings.Contains(want, "/usr/sbin") {
		t.Fatalf("precondition: the CLI's sentence %q names the program and the directories", want)
	}
	for state, want := range map[string]string{plugins.StateCannotStart: want, plugins.StateFailing: ""} {
		if err := os.RemoveAll(statePath(t, env)); err != nil {
			t.Fatal(err)
		}
		if _, err := plugins.SaveState(env, plugins.AbsentRev, plugins.State{Path: macAppPATH, Plugins: map[string]plugins.PluginState{
			"form": {State: state, Reason: plugins.MissingProgramReason("no-such-program", plugins.WebPath)}}}); err != nil {
			t.Fatal(err)
		}
		p := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0]
		if p.State != state || p.Refusal != want {
			t.Errorf("%s: state %q, refusal %q; want %q", state, p.State, p.Refusal, want)
		}
	}
}

func statePath(t *testing.T, env project.Env) string {
	t.Helper()
	path, err := plugins.StatePath(env)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// TestPluginsRouteStoredAsSecret: a stored object under a setting of another type has its own problem and no value in
// the answer, and a save that leaves it says the same.
func TestPluginsRouteStoredAsSecret(t *testing.T) {
	t.Parallel()
	const problem = "Stored as a secret: enter it again"
	object := ` {"secret":"` + tokenSecret + `"}`
	s, _, _ := pluginServer(t, v1(`{"token":{"secret":"a"},"chat":`+object+`,"minutes":`+object+`,"stopped":`+object+`,"colour":`+object+`}`))
	r := get(t, s.Handler(), "/api/plugins")
	noSecret(t, "GET /api/plugins", r)
	p := pluginsOf(t, r).Plugins[0]
	keys := []string{"chat", "minutes", "stopped", "colour"}
	for _, key := range keys {
		if got := settingOf(t, p, key); !got.Set || got.Value != nil || got.Problem != problem {
			t.Errorf("%s %+v, want set, no value and %q", key, got, problem)
		}
	}
	r = post(s.Handler(), "/api/plugins/save", saveBody(t, p.Rev, map[string]any{"prefix": "x"}), DefaultListen)
	if r.Code != http.StatusBadRequest {
		t.Fatalf("save: %d %s, want 400", r.Code, r.Body.String())
	}
	noSecret(t, "a save", r)
	var refused PluginSaveRefusal
	decode(t, r, &refused)
	for _, key := range keys {
		if refused.Errors[key] != problem {
			t.Errorf("the save's %s: %q, want %q", key, refused.Errors[key], problem)
		}
	}
}

// TestPluginsRouteBareSecret: text stored under a setting that is a secret is refused with its own problem and is not in
// the answer.
func TestPluginsRouteBareSecret(t *testing.T) {
	t.Parallel()
	s, _, _ := pluginServer(t, v1(`{"token":"`+tokenSecret+`","chat":"42"}`))
	r := get(t, s.Handler(), "/api/plugins")
	noSecret(t, "GET /api/plugins", r)
	if got := settingOf(t, pluginsOf(t, r).Plugins[0], "token"); !got.Set || got.Value != nil || got.Problem != "Not stored as a secret: enter it again" {
		t.Errorf("token %+v, want set, no value and its problem", got)
	}
}

// TestPluginsRouteOtherForm: of a settings file without a version the page gets an empty form and no value, and a save of
// the entered settings replaces the file.
func TestPluginsRouteOtherForm(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, `{"token":"`+tokenSecret+`","chat":"chat-never-shown","minutes":7}`)
	saveState(t, env, "form", plugins.PluginState{State: plugins.StateNeedsSettings, Reason: plugins.SettingsFormReason()})
	r := get(t, s.Handler(), "/api/plugins")
	noSecret(t, "GET /api/plugins", r)
	p := pluginsOf(t, r).Plugins[0]
	if p.State != plugins.StateNeedsSettings || !strings.Contains(p.Reason, "enter the settings again") || p.SettingsError != "" ||
		p.EmptyRequired != 2 || len(p.Settings) != 9 {
		t.Fatalf("plugin %+v, want what to do and a form with its two required settings empty", p)
	}
	for _, set := range p.Settings {
		if set.Set || set.Value != nil || set.Problem != "" {
			t.Errorf("%s %+v, want it empty", set.Key, set)
		}
	}
	r = post(s.Handler(), "/api/plugins/save", saveBody(t, p.Rev, map[string]any{"token": keySecret, "chat": "43"}), DefaultListen)
	noSecret(t, "a save", r)
	if r.Code != http.StatusOK || settingOf(t, pluginsOf(t, r).Plugins[0], "chat").Value != "43" {
		t.Errorf("save: %d %s, want the entered settings", r.Code, r.Body.String())
	}
}

// TestPluginsRouteWhatIsBroken: a list, a manifest or a settings file that does not load is said where it belongs.
func TestPluginsRouteWhatIsBroken(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, `["`+tokenSecret+`"`)
	r := get(t, s.Handler(), "/api/plugins")
	noSecret(t, "a broken settings file", r)
	p := pluginsOf(t, r).Plugins[0]
	if !strings.Contains(p.SettingsError, plugins.SettingsFile) || len(p.Settings) != 0 {
		t.Errorf("settings error %q with %d settings, want the file named and no form", p.SettingsError, len(p.Settings))
	}

	list, err := plugins.LoadList(env)
	if err != nil {
		t.Fatal(err)
	}
	manifest := plugins.ManifestPath(list.Plugins[0].Source)
	writeFile(t, manifest, strings.Replace(formManifest, `"name":"form"`, `"name":"other"`, 1))
	if p := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0]; p.ManifestError != plugins.OtherNameReason("other", "form") ||
		p.Name != "form" || len(p.Settings) != 0 {
		t.Errorf("a manifest of another plugin: %+v, want its error and no form", p)
	}

	path, _ := plugins.ListPath(env)
	writeFile(t, path, "{")
	ans := pluginsOf(t, get(t, s.Handler(), "/api/plugins"))
	if !strings.Contains(ans.Error, path) || len(ans.Plugins) != 0 {
		t.Errorf("a broken list: %+v, want the path and no plugin", ans)
	}
}

// TestPluginsRouteSource: a git plugin has its commit's date, a linked one the listed project whose
// checkout it lies in, and none where that project is not listed.
func TestPluginsRouteSource(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, "")
	list, err := plugins.LoadList(env)
	if err != nil {
		t.Fatal(err)
	}
	linked := list.Plugins[0]
	root, err := filepath.EvalSymlinks(filepath.Dir(linked.Source))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, ".obor", "config.json"), "{}")
	if p := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0]; plugins.ProjectCheckout(linked.Source) != root || p.Project != "" {
		t.Errorf("project %q of a checkout %q that is not listed, want none", p.Project, plugins.ProjectCheckout(linked.Source))
	}
	s.Listed = func() []project.ListedProject {
		return []project.ListedProject{{Project: project.Project{Name: "myapp", Root: root}}}
	}
	commit := strings.Repeat("3f", 20)
	var asked string
	s.CommitDate = func(_ context.Context, dir, c string) time.Time {
		asked = dir + " " + c
		return time.Date(2026, 12, 18, 1, 0, 0, 0, time.UTC)
	}
	git := plugins.Entry{Name: "git-one", Source: "https://example.com/o/r", Ref: "main", Commit: commit}
	setList(t, env, linked, git)
	rows := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins
	if len(rows) != 2 || rows[0].Project != "myapp" || rows[0].CommitDate != "" {
		t.Fatalf("rows %+v, want the linked one in myapp first", rows)
	}
	dir, _ := plugins.CodeDir(env, "git-one", commit)
	if g := rows[1]; g.CommitDate != "18 Dec 2026" || g.Commit != commit || g.Ref != "main" || g.State != plugins.StateDisabled ||
		asked != dir+" "+commit {
		t.Errorf("git plugin %+v (asked %q), want its commit and date, disabled", g, asked)
	}
}

// saveBody is a save of form on base.
func saveBody(t *testing.T, base string, set map[string]any, clear ...string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"name": "form", "base": base, "set": set, "clear": clear})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestPluginSave: a save writes the changed values beside the stored ones, takes a cleared key out of the file and
// answers the plugins with no secret.
func TestPluginSave(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, v1(`{"token":{"secret":"`+tokenSecret+`"},"chat":"42","prefix":"x","gone":"stale"}`))
	rev := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0].Rev
	r := post(s.Handler(), "/api/plugins/save",
		saveBody(t, rev, map[string]any{"key": keySecret, "minutes": 7, "stopped": false, "colour": "grey", "chat": "43"}, "prefix"), DefaultListen)
	if r.Code != http.StatusOK {
		t.Fatalf("save: %d %s", r.Code, r.Body.String())
	}
	noSecret(t, "a save", r)
	p := pluginsOf(t, r).Plugins[0]
	if p.Rev == rev || settingOf(t, p, "chat").Value != "43" || !settingOf(t, p, "key").Set || settingOf(t, p, "prefix").Set {
		t.Errorf("answer %+v, want the saved values on a new revision", p)
	}
	var doc struct{ Values map[string]any }
	b, err := os.ReadFile(settingsPath(t, env, "form"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	secret := func(text string) any { return map[string]any{"secret": text} }
	file, want := doc.Values, map[string]any{"token": secret(tokenSecret), "key": secret(keySecret), "chat": "43", "minutes": float64(7), "stopped": false, "colour": "grey"}
	if len(file) != len(want) {
		t.Errorf("file %v, want %v", file, want)
	}
	for k, v := range want {
		if !reflect.DeepEqual(file[k], v) {
			t.Errorf("file's %s = %v, want %v", k, file[k], v)
		}
	}
	// The same values again: the file does not change, so the list asks for the restart.
	before, _ := plugins.LoadList(env)
	if r := post(s.Handler(), "/api/plugins/save", saveBody(t, p.Rev, map[string]any{"key": keySecret}), DefaultListen); r.Code != http.StatusOK {
		t.Fatalf("the same save: %d %s", r.Code, r.Body.String())
	}
	if after, _ := plugins.LoadList(env); after.Plugins[0].Restarts != before.Plugins[0].Restarts+1 {
		t.Errorf("restarts %d after %d, want one more", after.Plugins[0].Restarts, before.Plugins[0].Restarts)
	}
}

// TestPluginSaveOldRevision: a save on a revision the file does not have any more is 409 with the plugins as they are,
// and writes nothing.
func TestPluginSaveOldRevision(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, v1(`{"token":{"secret":"`+tokenSecret+`"},"chat":"42"}`))
	rev := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0].Rev
	now := v1(`{"token":{"secret":"` + tokenSecret + `"},"chat":"changed"}`)
	writeFile(t, settingsPath(t, env, "form"), now)
	r := post(s.Handler(), "/api/plugins/save", saveBody(t, rev, map[string]any{"key": keySecret}), DefaultListen)
	if r.Code != http.StatusConflict {
		t.Fatalf("save on an old revision: %d %s, want 409", r.Code, r.Body.String())
	}
	noSecret(t, "a conflict", r)
	if p := pluginsOf(t, r).Plugins[0]; settingOf(t, p, "chat").Value != "changed" || p.Rev == rev {
		t.Errorf("409 answer %+v, want the file as it is now", p)
	}
	if b, _ := os.ReadFile(settingsPath(t, env, "form")); string(b) != now {
		t.Errorf("the file is %s, want it unchanged", b)
	}
}

// TestPluginSaveOtherForm: a save whose base was read of another installation, or of other setting types, is 409 with the
// plugins as they are, and writes nothing, though the settings file is the same.
func TestPluginSaveOtherForm(t *testing.T) {
	t.Parallel()
	file := v1(`{"token":{"secret":"a"},"chat":"42"}`)
	for name, change := range map[string]func(t *testing.T, env project.Env, e plugins.Entry){
		"removed and added from another source": func(t *testing.T, env project.Env, e plugins.Entry) {
			setList(t, env)
			e.Source = filepath.Join(filepath.Dir(e.Source), "other")
			writeFile(t, plugins.ManifestPath(e.Source), formManifest)
			setList(t, env, e)
		},
		"a changed setting type": func(t *testing.T, env project.Env, e plugins.Entry) {
			writeFile(t, plugins.ManifestPath(e.Source), strings.Replace(formManifest, `"title":"Key","type":"secret","default":"default-never-shown"`,
				`"title":"Key","type":"string"`, 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, env, _ := pluginServer(t, file)
			list, err := plugins.LoadList(env)
			if err != nil {
				t.Fatal(err)
			}
			read := func() string { return pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0].Rev }
			rev := read()
			if again := read(); rev == "" || again != rev {
				t.Fatalf("precondition: revision %q, then %q with no change", rev, again)
			}
			change(t, env, list.Plugins[0])
			r := post(s.Handler(), "/api/plugins/save", saveBody(t, rev, map[string]any{"key": keySecret}), DefaultListen)
			if r.Code != http.StatusConflict {
				t.Fatalf("save: %d %s, want 409", r.Code, r.Body.String())
			}
			noSecret(t, "a conflict", r)
			if p := pluginsOf(t, r).Plugins[0]; p.Rev == rev || p.Rev != read() {
				t.Errorf("409 answers revision %q, want the one of now", p.Rev)
			}
			if b, _ := os.ReadFile(settingsPath(t, env, "form")); string(b) != file {
				t.Errorf("the file is %s, want it unchanged", b)
			}
		})
	}
}

// TestPluginInstallation: a row's installation moves with the source, the commit and a setting's type, and not with the
// settings file.
func TestPluginInstallation(t *testing.T) {
	t.Parallel()
	e := plugins.Entry{Name: "form", Source: "https://example.com/a.git", Commit: "c1"}
	m := plugins.Manifest{Settings: []plugins.Setting{{Key: "key", Type: plugins.TypeSecret}}}
	was := installationOf(e, m)
	source, commit := e, e
	source.Source, commit.Commit = "https://example.com/b.git", "c2"
	typed := plugins.Manifest{Settings: []plugins.Setting{{Key: "key", Type: plugins.TypeString}}}
	for what, now := range map[string]string{"source": installationOf(source, m), "commit": installationOf(commit, m), "type": installationOf(e, typed)} {
		if now == was {
			t.Errorf("another %s leaves the installation %q", what, now)
		}
	}

	s, env, _ := pluginServer(t, v1(`{"chat":"42"}`))
	row := func() PluginRow { return pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0] }
	before := row()
	writeFile(t, settingsPath(t, env, "form"), v1(`{"chat":"43"}`))
	after := row()
	if before.Rev == after.Rev {
		t.Fatalf("precondition: the settings file's change leaves the revision %q", after.Rev)
	}
	if before.Installation == "" || after.Installation != before.Installation {
		t.Errorf("installation %q, then %q after a change of the settings file, want the same", before.Installation, after.Installation)
	}
}

// TestPluginSaveRefused: a save with settings that do not hold is 400 with a message per key and without the values, and
// writes nothing. A stored value the manifest refuses counts until it is changed.
func TestPluginSaveRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, file string
		set        map[string]any
		clear      []string
		error      string
		want       map[string]string
	}{
		{"one per kind", v1(`{"token":{"secret":"` + tokenSecret + `"},"chat":"42"}`),
			map[string]any{"minutes": 61, "low": 0, "high": 10, "chat": 5, "stopped": "yes", "colour": "pink", "key": []string{keySecret}}, nil,
			"Nothing was saved: 7 settings need a change.",
			map[string]string{"minutes": "Must be 1 to 60", "low": "Must be 1 or more", "high": "Must be 9.5 or less", "chat": "Must be text",
				"stopped": "Must be on or off", "colour": "Not one of the choices", "key": "Must be text"}},
		{"not a number", v1(`{"token":{"secret":"a"},"chat":"42"}`), map[string]any{"minutes": "soon"}, nil,
			"Nothing was saved: 1 setting needs a change.", map[string]string{"minutes": "Not a number"}},
		{"required ones empty", "", map[string]any{"chat": ""}, nil, "Nothing was saved: 2 settings need a change.",
			map[string]string{"token": "Required", "chat": "Required"}},
		{"a required secret cleared", v1(`{"token":{"secret":"` + tokenSecret + `"},"chat":"42"}`), nil, []string{"token"},
			"Nothing was saved: 1 setting needs a change.", map[string]string{"token": "Required"}},
		{"a stored value left as it is", v1(`{"token":{"secret":"a"},"chat":"42","minutes":99}`), map[string]any{"chat": "43"}, nil,
			"Nothing was saved: 1 setting needs a change.", map[string]string{"minutes": "Must be 1 to 60"}},
		{"a key the manifest does not have", v1(`{"token":{"secret":"a"},"chat":"42"}`), map[string]any{"nope": "x"}, nil,
			"Nothing was saved: 1 setting needs a change.", map[string]string{"nope": "The plugin has no such setting"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, env, _ := pluginServer(t, c.file)
			rev := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0].Rev
			r := post(s.Handler(), "/api/plugins/save", saveBody(t, rev, c.set, c.clear...), DefaultListen)
			if r.Code != http.StatusBadRequest {
				t.Fatalf("save: %d %s, want 400", r.Code, r.Body.String())
			}
			noSecret(t, "a refusal", r)
			var got PluginSaveRefusal
			decode(t, r, &got)
			if got.Error != c.error || len(got.Errors) != len(c.want) {
				t.Errorf("refusal %+v, want %q and %v", got, c.error, c.want)
			}
			for key, msg := range c.want {
				if got.Errors[key] != msg {
					t.Errorf("%s: %q, want %q", key, got.Errors[key], msg)
				}
			}
			if b, _ := os.ReadFile(settingsPath(t, env, "form")); string(b) != c.file {
				t.Errorf("the file is %s, want it unchanged", b)
			}
		})
	}
}

// TestPluginEnable: the switch changes the list and the answer says what follows before the supervisor has acted.
func TestPluginEnable(t *testing.T) {
	t.Parallel()
	s, env, now := pluginServer(t, v1(`{"token":{"secret":"`+tokenSecret+`"},"chat":"42"}`))
	saveState(t, env, "form", plugins.PluginState{State: plugins.StateRunning, PID: 7, Since: now.Add(-time.Hour)})
	for _, c := range []struct {
		on   bool
		want string
	}{{false, plugins.StateStopping}, {true, plugins.StateRunning}} {
		body, _ := json.Marshal(map[string]any{"name": "form", "enabled": c.on})
		r := post(s.Handler(), "/api/plugins/enable", string(body), DefaultListen)
		if r.Code != http.StatusOK {
			t.Fatalf("enable %v: %d %s", c.on, r.Code, r.Body.String())
		}
		noSecret(t, "a switch", r)
		if p := pluginsOf(t, r).Plugins[0]; p.Enabled != c.on || p.State != c.want {
			t.Errorf("enable %v answers enabled %v, %q; want %q", c.on, p.Enabled, p.State, c.want)
		}
		if l, _ := plugins.LoadList(env); l.Plugins[0].Enabled != c.on {
			t.Errorf("the list has enabled %v, want %v", l.Plugins[0].Enabled, c.on)
		}
	}
}

// TestPluginBeingRemoved: a plugin that is being removed shows as stopping and takes no write, so no settings file with a
// secret is left behind it.
func TestPluginBeingRemoved(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, "")
	list, err := plugins.LoadList(env)
	if err != nil {
		t.Fatal(err)
	}
	e := list.Plugins[0]
	e.Removing = true
	setList(t, env, e)
	if p := pluginsOf(t, get(t, s.Handler(), "/api/plugins")).Plugins[0]; p.State != plugins.StateStopping {
		t.Errorf("state %q, want stopping", p.State)
	}
	for url, body := range map[string]string{
		"/api/plugins/save":   saveBody(t, plugins.AbsentRev, map[string]any{"token": tokenSecret, "chat": "42"}),
		"/api/plugins/enable": `{"name":"form","enabled":false}`,
	} {
		r := post(s.Handler(), url, body, DefaultListen)
		noSecret(t, url, r)
		if r.Code != http.StatusBadRequest || !strings.Contains(r.Body.String(), "is being removed") {
			t.Errorf("POST %s: %d %s, want 400", url, r.Code, r.Body.String())
		}
	}
	if _, err := os.Stat(settingsPath(t, env, "form")); !os.IsNotExist(err) {
		t.Errorf("a settings file was written (%v)", err)
	}
	if l, _ := plugins.LoadList(env); !l.Plugins[0].Enabled {
		t.Error("the switch changed the list")
	}
}

// TestPluginLogRoute: the last 200 lines, cleaned.
func TestPluginLogRoute(t *testing.T) {
	t.Parallel()
	s, env, _ := pluginServer(t, "")
	h := s.Handler()
	var ans PluginLog
	decode(t, get(t, h, "/api/plugins/log?name=form"), &ans)
	if ans.Lines == nil || len(ans.Lines) != 0 {
		t.Errorf("no log: %+v, want no lines", ans)
	}
	path, err := plugins.LogPath(env, "form")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.Repeat("old\n", 300)+"\x1b[31msent\x1b[0m ••• to 42\n")
	decode(t, get(t, h, "/api/plugins/log?name=form"), &ans)
	if len(ans.Lines) != pluginLogLines || ans.Lines[pluginLogLines-1] != "sent ••• to 42" {
		t.Errorf("%d lines ending in %q", len(ans.Lines), ans.Lines[len(ans.Lines)-1])
	}
}

// TestPluginRoutesRefuse: an unknown plugin is 404, a body without its fields 400, another origin 403, and a GET of a
// write route 405.
func TestPluginRoutesRefuse(t *testing.T) {
	t.Parallel()
	s, _, _ := pluginServer(t, "")
	h := s.Handler()
	if r := get(t, h, "/api/plugins/log?name=nope"); r.Code != http.StatusNotFound {
		t.Errorf("the log of an unknown plugin: %d, want 404", r.Code)
	}
	for _, c := range []struct {
		url, body string
		code      int
	}{
		{"/api/plugins/save", `{"name":"nope","base":"absent"}`, http.StatusNotFound},
		{"/api/plugins/save", `{"name":"form"}`, http.StatusBadRequest},
		{"/api/plugins/enable", `{"name":"nope","enabled":true}`, http.StatusNotFound},
		{"/api/plugins/enable", `{"name":"form"}`, http.StatusBadRequest},
	} {
		if r := post(h, c.url, c.body, DefaultListen); r.Code != c.code {
			t.Errorf("POST %s %s: %d %s, want %d", c.url, c.body, r.Code, r.Body.String(), c.code)
		}
	}
	for _, url := range []string{"/api/plugins/save", "/api/plugins/enable"} {
		other := func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }
		if r := post(h, url, `{"name":"form","enabled":false,"base":"absent"}`, DefaultListen, other); r.Code != http.StatusForbidden {
			t.Errorf("POST %s from another origin: %d, want 403", url, r.Code)
		}
		if r := get(t, h, url); r.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: %d, want 405", url, r.Code)
		}
	}
}
