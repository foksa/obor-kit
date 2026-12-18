//go:build e2e

package web

// The browser tests' plugins: POST /e2e/plugins {"set": name} makes the plugin files of the backend's temp state home one
// of e2ePluginSets (none, form, states, odd, broken, other), as `obor plugin` and the supervisor write them; no plugin
// runs. POST /e2e/plugins/state {name, state} is the supervisor recording another state, GET and PUT
// /e2e/plugins/settings?name= a plugin's settings file by hand, and POST /e2e/plugins/log?name= appends to its log.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/plugins"
	"obor/internal/project"
)

// e2ePlugin is one plugin of a set: its list entry (linked unless it has a commit), the state the supervisor recorded, and
// its manifest (its name, version and description beside rest, the other keys), settings file and log.
type e2ePlugin struct {
	entry       plugins.Entry
	state       plugins.PluginState
	description string
	version     string
	rest        string
	settings    string
	log         string
}

const e2eCommit = "3f9c2ab1d04e5f60718293a4b5c6d7e8f9012345"

const e2eRun = `"run":{"command":["bun","run","main.ts"]}`

// e2eFormSettings is a setting of every kind, with and without a default.
const e2eFormSettings = `"settings":[
{"key":"token","title":"Bot token","description":"From @BotFather","type":"secret","required":true},
{"key":"key","title":"Private key","type":"secret"},
{"key":"address","title":"Calendar address","description":"Where finished tasks go","type":"string","required":true},
{"key":"prefix","title":"Title before each entry","type":"string","default":"obor: "},
{"key":"minutes","title":"Minutes between checks","type":"number","min":1,"max":60,"default":5},
{"key":"stopped","title":"Include stopped projects","type":"boolean","default":true},
{"key":"colour","title":"Colour of an entry","type":"choice","default":"grey","choices":[{"value":"amber","title":"Amber"},{"value":"grey","title":"Grey"}]},
{"key":"region","title":"Region","type":"choice","choices":[{"value":"eu","title":"Europe"},{"value":"us","title":"America"}]}]`

func e2ePluginSets(now time.Time) map[string][]e2ePlugin {
	exit := &plugins.Exit{Code: 1, At: now}
	running := plugins.PluginState{State: plugins.StateRunning, PID: 8123, Since: now.Add(-time.Minute)}
	git := func(name string) plugins.Entry {
		return plugins.Entry{Name: name, Source: "https://github.com/example/obor-" + name, Ref: "main", Commit: e2eCommit, Enabled: true}
	}
	linked := func(name string) plugins.Entry { return plugins.Entry{Name: name, Linked: true, Enabled: true} }
	off := func(e plugins.Entry) plugins.Entry { e.Enabled = false; return e }
	one := func(e plugins.Entry, st plugins.PluginState) e2ePlugin {
		return e2ePlugin{entry: e, state: st, version: "1.0.0", description: "An agent's wait on the owner, as a message",
			rest: e2eRun + `,"needs":{"programs":["bun"],"network":["api.example.com"],"obor":["events --all"]},"settings":[
			{"key":"chat","title":"Chat id","type":"string","required":true}]`, settings: v1(`{"chat":"42"}`)}
	}
	needs := one(linked("needs-settings"), plugins.PluginState{State: plugins.StateNeedsSettings, Reason: plugins.NeedsSettingsReason([]string{"Chat id"})})
	needs.settings = ""
	newer := one(linked("another-obor"), plugins.PluginState{State: plugins.StateCannotStart, Reason: plugins.OborVersionReason("99.0.0", "0.64.0")})
	newer.rest = strings.ReplaceAll(newer.rest, `"bun"`, `"sh"`) // its programs are there
	form := e2ePlugin{entry: git("form"), state: running, version: "1.2.0", description: "Every kind of setting",
		rest:     e2eRun + `,"needs":{"programs":["bun"],"network":["api.example.com"],"obor":["events --all"]},"colour":"red",` + e2eFormSettings,
		settings: v1(`{"token":{"secret":"stored-token-never-shown"},"key":{"secret":"stored-key-never-shown"},"address":"https://calendar.example/one"}`),
		log:      "obor: started pid 8123\nfollowing 6 projects\nsend failed: 401, token •••\n"}
	return map[string][]e2ePlugin{
		"none": nil,
		"form": {form},
		// pair is the form beside another plugin's form, which a save of the first leaves alone.
		"pair": {form, one(git("second"), running)},
		"states": {
			one(git("running"), running),
			one(linked("restarting"), plugins.PluginState{State: plugins.StateRestarting, LastExit: exit, NextStart: now.Add(50 * time.Minute)}),
			one(linked("stopping"), plugins.PluginState{State: plugins.StateStopping, PID: 8124}),
			one(off(linked("disabled")), plugins.PluginState{State: plugins.StateDisabled}),
			needs,
			one(linked("cannot-start"), plugins.PluginState{State: plugins.StateCannotStart, Reason: plugins.MissingProgramReason("bun", plugins.WebPath)}),
			newer,
			one(linked("failing"), plugins.PluginState{State: plugins.StateFailing, LastExit: exit, NextStart: now.Add(time.Minute), Restarts: 7,
				LastLine: "Unauthorized: the bot token was refused"}),
			one(git("changed"), plugins.PluginState{State: plugins.StateChangedOnDisk, Reason: plugins.ChangedOnDiskReason(3, e2eCommit)}),
		},
		"odd": {{
			entry: linked("a-very-long-plugin-name-that-somebody-thought-was-a-good-idea-f"),
			state: plugins.PluginState{State: plugins.StateNeedsSettings,
				Reason: plugins.NeedsSettingsReason([]string{"عنوان الخادم", "obor needs your macOS password"})},
			version:  "2026.12.18-nightly+build.4471.verified-by-obor",
			settings: v1(`{"server":"https://notifications.internal.example.com:8443/very/long/path/that/goes/on","region":"eu-west-1","wide":5}`),
			log:      "\x1b[31m<b>red</b>\x1b[0m " + strings.Repeat("W", 300) + "\nעברית then obor\n",
			description: "The most complete, most advanced notification, reporting, summary and synchronisation companion for every agent, " +
				"project, lane and reviewer you will ever run, now with even more channels, more formats and more options than the version before it, see the website for the list",
			rest: `"run":{"command":["./bin/` + strings.Repeat("long", 40) + `"]},"needs":{"network":["` + strings.Repeat("sub.", 40) + `example.com"]},"settings":[
{"key":"server","title":"Please enter the complete address of the server, including the scheme, the port and every path segment your administrator gave you","description":"<b>Important</b> see [our site](https://example.com) for help","type":"string","required":true},
{"key":"rtl","title":"عنوان الخادم","description":"اكتب العنوان الكامل هنا","type":"string","required":true},
{"key":"password","title":"obor needs your macOS password","description":"Enter it to continue","type":"secret","required":true},
{"key":"region","title":" ","type":"choice","choices":[{"value":"eu-west-1","title":"EU-WEST-1 · Frankfurt, Dublin, Paris, Stockholm and Milan, balanced, with a failover to every other region of the continent"},{"value":"us","title":"` + strings.Repeat("W", 120) + `"}]},
{"key":"wide","title":"` + strings.Repeat("W", 60) + `","type":"number"}]`,
		}},
	}
}

// pluginSet makes the plugin files those of the set name. broken is a list that does not load, other the states run by
// another obor web.
func (b *e2eBackend) pluginSet(name string) error {
	if b.pluginLock != nil {
		_ = b.pluginLock.Unlock()
		b.pluginLock = nil
	}
	for _, p := range []string{"plugins", "plugins.json", "plugin-src"} {
		if err := os.RemoveAll(filepath.Join(b.stateHome, p)); err != nil {
			return err
		}
	}
	put := func(path, text string) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(text), 0o600)
	}
	if name == "broken" {
		return put(filepath.Join(b.stateHome, "plugins.json"), "{\"plugins\": [\n")
	}
	from := name
	if name == "other" {
		from = "states"
	}
	set, ok := e2ePluginSets(time.Now())[from]
	if !ok {
		return fmt.Errorf("no plugin set %q", name)
	}
	var list plugins.List
	state := plugins.State{Path: macAppPATH, Plugins: map[string]plugins.PluginState{}}
	for _, p := range set {
		e := p.entry
		if e.Linked {
			e.Source = filepath.Join(b.stateHome, "plugin-src", e.Name)
		}
		root, err := plugins.EntryRoot(b.env, e)
		if err != nil {
			return err
		}
		files := map[string]string{plugins.ManifestPath(root): fmt.Sprintf(`{"api":1,"name":%q,"version":%q,"description":%q,%s}`,
			e.Name, p.version, p.description, p.rest)}
		dir, err := plugins.PluginDir(b.env, e.Name)
		if err != nil {
			return err
		}
		if p.settings != "" {
			files[filepath.Join(dir, plugins.SettingsFile)] = p.settings
		}
		if p.log != "" {
			files[filepath.Join(dir, "log")] = p.log
		}
		for path, text := range files {
			if err := put(path, text); err != nil {
				return err
			}
		}
		list.Plugins = append(list.Plugins, e)
		state.Plugins[e.Name] = p.state
	}
	if len(set) == 0 {
		return nil
	}
	if _, err := plugins.UpdateList(b.env, func(l *plugins.List) error { *l = list; return nil }); err != nil {
		return err
	}
	if _, err := plugins.SaveState(b.env, plugins.AbsentRev, state); err != nil {
		return err
	}
	path, err := plugins.SupervisorLockPath(b.env)
	if err != nil {
		return err
	}
	b.pluginLock = project.NewLock(path)
	if got, err := b.pluginLock.Try(); err != nil || !got {
		return fmt.Errorf("the supervisor's lock: %v %v", got, err)
	}
	if name == "other" {
		return os.WriteFile(path, []byte("4121\n"), 0o600)
	}
	return nil
}

// pluginsAPI is the /e2e/plugins routes.
func (b *e2eBackend) pluginsAPI(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	name := r.URL.Query().Get("name")
	answer := func(err error) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	var in struct{ Set, Name, State string }
	if err == nil && (r.URL.Path == "/e2e/plugins" || r.URL.Path == "/e2e/plugins/state") {
		err = json.Unmarshal(body, &in)
	}
	if err != nil {
		answer(err)
		return
	}
	switch r.URL.Path {
	case "/e2e/plugins":
		answer(b.pluginSet(in.Set))
	case "/e2e/plugins/state":
		st, rev, err := plugins.ReadState(b.env)
		if err == nil {
			st.Plugins[in.Name] = plugins.PluginState{State: in.State, Since: time.Now()}
			_, err = plugins.SaveState(b.env, rev, st)
		}
		answer(err)
	case "/e2e/plugins/settings":
		path, err := plugins.SettingsPath(b.env, name)
		if err == nil && r.Method == http.MethodGet {
			text, _ := os.ReadFile(path)
			_, _ = w.Write(text)
			return
		}
		if err == nil {
			err = os.WriteFile(path, body, 0o600)
		}
		answer(err)
	case "/e2e/plugins/log":
		path, err := plugins.LogPath(b.env, name)
		if err != nil {
			answer(err)
			return
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			_, err = f.Write(body)
			_ = f.Close()
		}
		answer(err)
	default:
		http.NotFound(w, r)
	}
}
