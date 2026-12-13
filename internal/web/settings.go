package web

// The machine settings page's routes: GET /api/settings (the file as it is, with the registry's
// projects, the mute choices resolved on this host and the desktop backend's state), POST
// /api/settings/save (the whole sparse document, under settings.Save's lock and revision check —
// the first write obor web makes itself, not a request to a serve) and POST /api/settings/test (a
// fixed server-made note through the desktop backend only, bypassing the settings decision, allowed
// while the file is bad). Save answers the current settings answer on success and on conflict (409);
// an invalid document is 400 with the error. No route is behind web.control: that switch gates agent
// control, not the owner's own settings.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sort"
	"time"

	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

// DesktopNotifier is the machine's desktop notification backend, the only one a test note proves
// (never a terminal's toast): Show submits one note and names the backend that took it, Info is the
// passive read GET /api/settings reports. cmd/obor wires the platform's (the obor app on macOS,
// D-Bus on Linux); a test wires a fake.
type DesktopNotifier interface {
	Show(ctx context.Context, n osnotify.Note) (backend string, err error)
	Info() NotifyInfo
}

// NotifyInfo is the desktop backend GET /api/settings reports: its name ("app", "dbus", "" for
// none), on macOS whether the installed app can take notes and the authorization it last reported
// with its age in seconds (AuthorizationUpdated its Unix time honoured; the age is read here, under
// the server's clock). Nothing predicts a terminal's toast.
type NotifyInfo struct {
	Backend              string `json:"backend"`
	Capable              *bool  `json:"capable,omitempty"`
	Authorization        string `json:"authorization,omitempty"`
	AuthorizationUpdated int64  `json:"authorization_updated,omitempty"`
	AuthorizationAge     *int64 `json:"authorization_age,omitempty"`
}

// SettingsAnswer is GET /api/settings (and a save's success and conflict answers): the file's path,
// revision (config.Rev's form; settings.AbsentRev for no file), its load error and unknown-key
// warnings, its sparse values, the defaults Decide applies, every listed project's row (stopped
// included: its mute and its effective kinds), the entries left behind for no listed project, the
// quiet hours now, the host's zone, the host-resolved mute choices and the desktop backend.
type SettingsAnswer struct {
	Path        string              `json:"path"`
	Rev         string              `json:"rev"`
	Error       string              `json:"error,omitempty"`
	Warnings    []string            `json:"warnings"`
	Settings    settings.Settings   `json:"settings"`
	Defaults    settings.Settings   `json:"defaults"`
	Projects    []SettingsProject   `json:"projects"`
	LeftBehind  []LeftBehindProject `json:"left_behind"`
	Quiet       QuietStatus         `json:"quiet"`
	Zone        string              `json:"zone"`
	MuteChoices []MuteChoice        `json:"mute_choices"`
	Notify      NotifyInfo          `json:"notify"`
}

// SettingsProject is one listed project in the settings answer: its name, whether it is stopped,
// whether it is muted now and until when (Unix seconds; 0: no expiry), and its effective kinds
// (the project's explicit value, else the machine's, else the default).
type SettingsProject struct {
	Name      string                 `json:"name"`
	Stopped   bool                   `json:"stopped"`
	Muted     bool                   `json:"muted"`
	MuteUntil int64                  `json:"mute_until"`
	Kinds     map[osnotify.Kind]bool `json:"kinds"`
}

// LeftBehindProject is a settings entry for a name no listed project has: what it held, never
// deleted automatically (the page offers Remove, which saves a document without it).
type LeftBehindProject struct {
	Name  string                 `json:"name"`
	Mute  string                 `json:"mute,omitempty"`
	Kinds map[osnotify.Kind]bool `json:"kinds,omitempty"`
}

// QuietStatus is the quiet hours now: on, and until when (Unix seconds; absent when off).
type QuietStatus struct {
	Now bool  `json:"now"`
	End int64 `json:"end,omitempty"`
}

// MuteChoice is one host-resolved end a project's mute menu offers: its id, its end in Unix
// seconds (0: indefinite) and the exact mute value the file takes for it ("on", or an RFC 3339
// time). The choices: 1 hour, 3 hours, until the end of the next quiet period (or of the period
// now, or the next 08:00 with no quiet hours set), and indefinite.
type MuteChoice struct {
	ID    string `json:"id"`
	Until int64  `json:"until"`
	Mute  string `json:"mute"`
}

// settingsKinds are the note kinds, the closed set the effective kinds are read over.
var settingsKinds = []osnotify.Kind{
	osnotify.KindNeedsYou, osnotify.KindDialog, osnotify.KindLeadAsks, osnotify.KindIdle, osnotify.KindRestartFailed,
}

// envOf is the machine environment the settings file lives in (the real one unless a test injects).
func (s *Server) envOf() project.Env {
	if s.Env != nil {
		return s.Env
	}
	return project.OSEnv
}

// settingsAPI is GET /api/settings: the current answer, read fresh.
func (s *Server) settingsAPI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsAnswer())
}

// settingsAnswer is the settings file and the machine around it now, under the server's clock.
func (s *Server) settingsAnswer() SettingsAnswer {
	env := s.envOf()
	now := s.feedTime()
	path, perr := settings.Path(env)
	file, warns, lerr := settings.Load(env)
	rev := ""
	errText := ""
	switch {
	case lerr != nil:
		errText = lerr.Error()
	case perr != nil:
		errText = perr.Error()
	}
	if perr == nil {
		b, rerr := os.ReadFile(path)
		switch {
		case rerr == nil:
			rev = config.Rev(b)
		case errors.Is(rerr, os.ErrNotExist):
			rev = settings.AbsentRev
		case errText == "":
			errText = "obor: cannot read " + path + ": " + rerr.Error()
		}
	}
	if warns == nil {
		warns = []string{}
	}
	listed := s.listed()
	names := map[string]bool{}
	projects := []SettingsProject{}
	for _, p := range listed {
		names[p.Name] = true
		muted, until := settings.Muted(file, p.Name, now)
		projects = append(projects, SettingsProject{
			Name: p.Name, Stopped: p.Stopped, Muted: muted, MuteUntil: until,
			Kinds: effectiveKinds(file, p.Name),
		})
	}
	left := []LeftBehindProject{}
	held := make([]string, 0, len(file.Notifications.Projects))
	for name := range file.Notifications.Projects {
		if !names[name] {
			held = append(held, name)
		}
	}
	sort.Strings(held)
	for _, name := range held {
		p := file.Notifications.Projects[name]
		left = append(left, LeftBehindProject{Name: name, Mute: p.Mute, Kinds: p.Kinds})
	}
	on, _, end := settings.QuietAt(file, now)
	quiet := QuietStatus{Now: on}
	if on {
		quiet.End = end.Unix()
	}
	zone, _ := now.Zone()
	if zone == "" {
		zone = now.Format("-0700")
	}
	notify := NotifyInfo{}
	if s.Desktop != nil {
		notify = s.Desktop.Info()
		if notify.AuthorizationUpdated > 0 {
			age := now.Unix() - notify.AuthorizationUpdated
			if age < 0 {
				age = 0
			}
			notify.AuthorizationAge = &age
		}
	}
	return SettingsAnswer{
		Path: path, Rev: rev, Error: errText, Warnings: warns,
		Settings: file, Defaults: settings.Defaults(),
		Projects: projects, LeftBehind: left, Quiet: quiet, Zone: zone,
		MuteChoices: muteChoices(file, now), Notify: notify,
	}
}

// effectiveKinds is project's effective kinds in file: every kind, decided by settings.KindOn.
func effectiveKinds(file settings.Settings, project string) map[osnotify.Kind]bool {
	kinds := make(map[osnotify.Kind]bool, len(settingsKinds))
	for _, kind := range settingsKinds {
		kinds[kind] = settings.KindOn(file, project, kind)
	}
	return kinds
}

// muteChoices are the mute menu's host-resolved ends at now under file's quiet hours.
func muteChoices(file settings.Settings, now time.Time) []MuteChoice {
	choice := func(id string, until time.Time) MuteChoice {
		return MuteChoice{ID: id, Until: until.Unix(), Mute: until.Format(time.RFC3339)}
	}
	_, _, end := settings.QuietAt(file, now)
	if end.IsZero() { // no quiet hours (or a disabled period): the next 08:00 local
		end = time.Date(now.Year(), now.Month(), now.Day(), 8, 0, 0, 0, now.Location())
		if !end.After(now) {
			end = end.AddDate(0, 0, 1)
		}
	}
	return []MuteChoice{
		choice("1h", now.Add(time.Hour)),
		choice("3h", now.Add(3*time.Hour)),
		choice("quiet", end),
		{ID: "indefinite", Until: 0, Mute: "on"},
	}
}

// settingsSaveBody is POST /api/settings/save's body: the revision the page read (base) and the
// whole sparse document it saves (settings). Absent either is a 400.
type settingsSaveBody struct {
	Base     string             `json:"base"`
	Settings *settings.Settings `json:"settings"`
}

// settingsSaveAPI is POST /api/settings/save: settings.Save under its lock and revision check.
// Success and conflict both answer the current settings answer (200, or 409 with the conflict in
// its error); an invalid document is 400 with the error, and nothing is written then either.
func (s *Server) settingsSaveAPI(w http.ResponseWriter, r *http.Request) {
	var b settingsSaveBody
	if !readBody(w, r, &b) {
		return
	}
	if b.Base == "" || b.Settings == nil {
		fail(w, http.StatusBadRequest, "base (the revision the page read, or absent) and settings (the whole document) are required")
		return
	}
	if _, err := settings.Save(s.envOf(), b.Base, *b.Settings); err != nil {
		switch {
		case errors.Is(err, settings.ErrConflict):
			ans := s.settingsAnswer()
			if ans.Error != "" {
				ans.Error = err.Error() + "; " + ans.Error
			} else {
				ans.Error = err.Error()
			}
			writeJSON(w, http.StatusConflict, ans)
		case errors.Is(err, settings.ErrInvalid):
			fail(w, http.StatusBadRequest, err.Error())
		default:
			fail(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, s.settingsAnswer())
}

// testNoteTitle and testNoteBody are the fixed server-made test note: no caller text, no kind (it
// bypasses the decision), no target.
const (
	testNoteTitle = "obor: test note"
	testNoteBody  = "This is a test note from obor web: this machine's desktop notifications reach you."
)

// testNoteWait bounds a test note's submission to the desktop backend.
const testNoteWait = 10 * time.Second

// SettingsTestAnswer is POST /api/settings/test's answer: what it submitted — the backend that
// took the note and the fixed note itself.
type SettingsTestAnswer struct {
	Backend string `json:"backend"`
	Title   string `json:"title"`
	Body    string `json:"body"`
}

// settingsTestAPI is POST /api/settings/test: a fixed note through the desktop backend, no
// terminal, bypassing the decision and allowed while the settings file is bad. A submission the
// backend refuses is 502 with its reason.
func (s *Server) settingsTestAPI(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if !readBody(w, r, &b) {
		return
	}
	if s.Desktop == nil {
		fail(w, http.StatusServiceUnavailable, "no desktop notification backend on this machine")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), testNoteWait)
	defer cancel()
	backend, err := s.Desktop.Show(ctx, osnotify.Note{Title: testNoteTitle, Body: testNoteBody})
	if err != nil {
		msg := err.Error()
		if backend != "" {
			msg = backend + ": " + msg
		}
		fail(w, http.StatusBadGateway, msg)
		return
	}
	writeJSON(w, http.StatusOK, SettingsTestAnswer{Backend: backend, Title: testNoteTitle, Body: testNoteBody})
}
