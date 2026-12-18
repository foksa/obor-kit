package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata" // TestUntilText's Europe/Berlin on a machine with no zoneinfo

	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
	"obor/internal/testkit"
	"obor/internal/view"
)

// fakeDesktop is a Settings test's desktop backend: it records each note it is handed and answers
// its configured backend (or error) and passive Info.
type fakeDesktop struct {
	mu      sync.Mutex
	backend string
	err     error
	info    NotifyInfo
	shown   []osnotify.Note
}

func (f *fakeDesktop) Show(_ context.Context, n osnotify.Note) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shown = append(f.shown, n)
	return f.backend, f.err
}

func (f *fakeDesktop) Info() NotifyInfo { return f.info }

func (f *fakeDesktop) notes() []osnotify.Note {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]osnotify.Note(nil), f.shown...)
}

// settingsServer is a Server over a temp state home (its settings file), three listed projects (pj
// and the dotted a.b running, old stopped), a fake desktop backend and a clock fixed at noon on
// 2026-12-13 local.
func settingsServer(t *testing.T) (*Server, string, *fakeDesktop, time.Time) {
	t.Helper()
	state := t.TempDir()
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.Local)
	capable := true
	desk := &fakeDesktop{backend: "app", info: NotifyInfo{
		Backend: "app", Capable: &capable, Authorization: "authorized",
		AuthorizationUpdated: now.Add(-2 * time.Minute).Unix(),
	}}
	s := &Server{
		Env: testkit.MapEnv(map[string]string{"OBOR_STATE_HOME": state, "HOME": state}),
		Listed: func() []project.ListedProject {
			return []project.ListedProject{
				{Project: project.Project{Name: "pj", Root: "/work/pj"}},
				{Project: project.Project{Name: "a.b", Root: "/work/ab"}},
				{Project: project.Project{Name: "old", Root: "/work/old"}, Stopped: true},
			}
		},
		Projects: func() []project.Project {
			return []project.Project{{Name: "pj", Root: "/work/pj"}, {Name: "a.b", Root: "/work/ab"}}
		},
		Build:   func(context.Context, string) (view.Project, error) { return view.Project{}, nil },
		Desktop: desk,
		clock:   func() time.Time { return now },
	}
	return s, state, desk, now
}

// writeSettingsFile seeds the state home's settings.json with doc (0600) and returns its revision.
func writeSettingsFile(t *testing.T, state, doc string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(state, "settings.json"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.Rev([]byte(doc))
}

// quote is s as a JSON string.
func quote(s string) string { return `"` + s + `"` }

// GET /api/settings with no file: the absent rev, the zero (sparse) settings beside the defaults
// Decide applies, every listed project (the stopped one marked) with its effective kinds, no
// quiet hours, the host-resolved mute choices and the desktop backend's passive state with its age.
func TestSettingsGETNoFile(t *testing.T) {
	t.Parallel()
	s, state, _, now := settingsServer(t)
	r := get(t, s.Handler(), "/api/settings")
	if r.Code != http.StatusOK {
		t.Fatalf("GET /api/settings: %d %s", r.Code, r.Body.String())
	}
	var ans SettingsAnswer
	decode(t, r, &ans)
	if ans.Path != filepath.Join(state, "settings.json") || ans.Rev != settings.AbsentRev ||
		ans.Error != "" || len(ans.Warnings) != 0 {
		t.Errorf("answer path/rev/error/warnings = %q %q %q %q, want the absent file's", ans.Path, ans.Rev, ans.Error, ans.Warnings)
	}
	if ans.Settings.Version != nil || ans.Settings.Notifications.WaitDelay != nil ||
		len(ans.Settings.Notifications.Kinds) != 0 {
		t.Errorf("settings %+v, want the zero sparse document", ans.Settings)
	}
	d := ans.Defaults.Notifications
	if d.WaitDelay == nil || *d.WaitDelay != 60 || d.LeadHandlesNeeds == nil || !*d.LeadHandlesNeeds ||
		d.Kinds[osnotify.KindIdle] || d.Kinds[osnotify.KindLeadAsks] || !d.Kinds[osnotify.KindDialog] ||
		!d.Kinds[osnotify.KindNeedsYou] || !d.Kinds[osnotify.KindRestartFailed] ||
		!d.Kinds[osnotify.KindTerminalGone] {
		t.Errorf("defaults %+v, want idle and lead_asks off, the rest on, 60s, the lead handling needs", d)
	}
	if d.Click != settings.ClickTerminal || ans.ClickFocus {
		t.Errorf("defaults' click %q, click_focus %v; want terminal, and false on a server without ClickFocus", d.Click,
			ans.ClickFocus)
	}
	s.ClickFocus = true
	var mac SettingsAnswer
	decode(t, get(t, s.Handler(), "/api/settings"), &mac)
	if !mac.ClickFocus {
		t.Errorf("click_focus false on a server with ClickFocus, want true")
	}
	if len(ans.Projects) != 3 {
		t.Fatalf("projects %+v, want pj, a.b and the stopped old", ans.Projects)
	}
	if ans.Unreadable || ans.Settings == nil || ans.Defaults == nil || ans.Quiet == nil {
		t.Fatalf("answer %+v, want a readable answer with its values", ans)
	}
	for _, p := range ans.Projects {
		st := p.State
		if st == nil {
			t.Fatalf("project %+v, want its state", p)
		}
		if st.Muted || st.MuteUntil != 0 || st.MuteUntilText != "" {
			t.Errorf("project %+v, want not muted", st)
		}
		if st.Kinds[osnotify.KindIdle] || !st.Kinds[osnotify.KindDialog] || len(st.Kinds) != len(osnotify.Kinds()) {
			t.Errorf("project %+v, want the default effective kinds over every kind", st)
		}
	}
	if ans.Projects[2].Name != "old" || !ans.Projects[2].Stopped || ans.Projects[0].Stopped {
		t.Errorf("projects %+v, want old stopped and pj running", ans.Projects)
	}
	if len(ans.LeftBehind) != 0 {
		t.Errorf("left_behind %+v, want none with no file", ans.LeftBehind)
	}
	if ans.Quiet.Now || ans.Quiet.End != 0 {
		t.Errorf("quiet %+v, want off with no end", ans.Quiet)
	}
	if ans.Zone == "" {
		t.Error("zone empty, want the host's")
	}
	wantQuietEnd := time.Date(2026, 12, 14, 8, 0, 0, 0, time.Local)
	if len(ans.MuteChoices) != 4 {
		t.Fatalf("mute_choices %+v, want four", ans.MuteChoices)
	}
	choices := ans.MuteChoices
	if choices[0].ID != "1h" || choices[0].Until != now.Add(time.Hour).Unix() ||
		choices[0].Mute != now.Add(time.Hour).Format(time.RFC3339) {
		t.Errorf("choice 0 %+v, want 1h ending %v", choices[0], now.Add(time.Hour))
	}
	if choices[1].ID != "3h" || choices[1].Until != now.Add(3*time.Hour).Unix() {
		t.Errorf("choice 1 %+v, want 3h", choices[1])
	}
	if choices[2].ID != "quiet" || choices[2].Until != wantQuietEnd.Unix() ||
		choices[2].Mute != wantQuietEnd.Format(time.RFC3339) {
		t.Errorf("choice 2 %+v, want the next 08:00 (%v) with no quiet hours set", choices[2], wantQuietEnd)
	}
	if choices[3].ID != "indefinite" || choices[3].Until != 0 || choices[3].Mute != "on" {
		t.Errorf("choice 3 %+v, want indefinite (on, no end)", choices[3])
	}
	n := ans.Notify
	if n.Backend != "app" || n.Capable == nil || !*n.Capable || n.Authorization != "authorized" ||
		n.AuthorizationAge == nil || *n.AuthorizationAge != 120 {
		t.Errorf("notify %+v, want the app capable, authorized, reported 120s ago", n)
	}
}

// GET /api/settings with a file: its rev and sparse values, a project's timed mute and explicit
// kind over the machine's, the dotted project's indefinite mute, quiet hours now with their end,
// the left-behind ghost entry, and the quiet mute choice ending with the period now.
func TestSettingsGETWithFile(t *testing.T) {
	t.Parallel()
	s, state, _, now := settingsServer(t)
	until := now.Add(2 * time.Hour).Format(time.RFC3339)
	doc := `{"version":1,"notifications":{"kinds":{"idle":true},` +
		`"quiet":{"from":"11:00","to":"13:00"},` +
		`"projects":{"pj":{"mute":` + quote(until) + `,"kinds":{"dialog":false}},` +
		`"a.b":{"mute":"on"},"ghost":{"mute":"on","kinds":{"idle":false}}}}}` + "\n"
	rev := writeSettingsFile(t, state, doc)
	r := get(t, s.Handler(), "/api/settings")
	if r.Code != http.StatusOK {
		t.Fatalf("GET /api/settings: %d %s", r.Code, r.Body.String())
	}
	var ans SettingsAnswer
	decode(t, r, &ans)
	if ans.Rev != rev || ans.Error != "" {
		t.Errorf("rev/error = %q %q, want the file's %q and none", ans.Rev, ans.Error, rev)
	}
	if !ans.Settings.Notifications.Kinds[osnotify.KindIdle] {
		t.Errorf("settings %+v, want the file's idle on", ans.Settings.Notifications)
	}
	byName := map[string]SettingsProjectState{}
	for _, p := range ans.Projects {
		if p.State == nil {
			t.Fatalf("project %+v, want its state", p)
		}
		byName[p.Name] = *p.State
	}
	if pj := byName["pj"]; !pj.Muted || pj.MuteUntil != now.Add(2*time.Hour).Unix() ||
		pj.Kinds[osnotify.KindDialog] || !pj.Kinds[osnotify.KindIdle] || !pj.Kinds[osnotify.KindNeedsYou] {
		t.Errorf("pj %+v, want muted until +2h, dialog explicit off, idle the machine's on", pj)
	}
	if ab := byName["a.b"]; !ab.Muted || ab.MuteUntil != 0 {
		t.Errorf("a.b %+v, want muted indefinitely", ab)
	}
	if !ans.Quiet.Now || ans.Quiet.End != time.Date(2026, 12, 13, 13, 0, 0, 0, time.Local).Unix() {
		t.Errorf("quiet %+v, want now with today's 13:00 end", ans.Quiet)
	}
	if len(ans.MuteChoices) != 4 || ans.MuteChoices[2].Until != ans.Quiet.End {
		t.Errorf("mute_choices %+v, want the quiet choice at the period's end %d", ans.MuteChoices, ans.Quiet.End)
	}
	if len(ans.LeftBehind) != 1 {
		t.Fatalf("left_behind %+v, want the ghost only", ans.LeftBehind)
	}
	if g := ans.LeftBehind[0]; g.Name != "ghost" || g.Mute != "on" ||
		g.Kinds[osnotify.KindIdle] || len(g.Kinds) != 1 {
		t.Errorf("left_behind %+v, want ghost holding mute on and idle explicit off", g)
	}
}

// GET /api/settings with a file that does not load: marked unreadable with its error and its rev
// still the file's, and no effective value in any field family — each null on the wire, the project
// rows their name and stopped only. The machine's zone and desktop backend are still answered.
func TestSettingsGETBadFile(t *testing.T) {
	t.Parallel()
	s, state, _, _ := settingsServer(t)
	doc := `{"notifications":{"wait_delay":3601,"projects":{"pj":{"mute":"on"}}}}` + "\n"
	rev := writeSettingsFile(t, state, doc)
	r := get(t, s.Handler(), "/api/settings")
	if r.Code != http.StatusOK {
		t.Fatalf("GET /api/settings: %d %s", r.Code, r.Body.String())
	}
	var ans SettingsAnswer
	decode(t, r, &ans)
	if !ans.Unreadable || !strings.Contains(ans.Error, "wait_delay") || ans.Rev != rev {
		t.Errorf("unreadable/error/rev = %v %q %q, want marked unreadable with the load error and the file's rev %q",
			ans.Unreadable, ans.Error, ans.Rev, rev)
	}
	if ans.Zone == "" || ans.Notify.Backend != "app" {
		t.Errorf("zone/notify = %q %+v, want the machine's beside the error", ans.Zone, ans.Notify)
	}
	var wire struct {
		Settings    json.RawMessage              `json:"settings"`
		Defaults    json.RawMessage              `json:"defaults"`
		Projects    []map[string]json.RawMessage `json:"projects"`
		LeftBehind  json.RawMessage              `json:"left_behind"`
		Quiet       json.RawMessage              `json:"quiet"`
		MuteChoices json.RawMessage              `json:"mute_choices"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Projects) != 3 {
		t.Fatalf("projects %v, want the three listed rows", wire.Projects)
	}
	for _, c := range []struct {
		family string
		got    []json.RawMessage
	}{
		{"machine", []json.RawMessage{wire.Settings, wire.Defaults}},
		{"project", []json.RawMessage{wire.Projects[0]["state"], wire.Projects[1]["state"], wire.Projects[2]["state"]}},
		{"left-behind", []json.RawMessage{wire.LeftBehind}},
		{"quiet", []json.RawMessage{wire.Quiet, wire.MuteChoices}},
	} {
		for i, raw := range c.got {
			if string(raw) != "null" {
				t.Errorf("%s value %d = %s, want null: no value derived from a failed read", c.family, i, raw)
			}
		}
	}
	p := ans.Projects[2]
	if p.Name != "old" || !p.Stopped || len(wire.Projects[2]) != 3 {
		t.Errorf("project row %+v (%d keys), want old, stopped, its state null and nothing else", p, len(wire.Projects[2]))
	}
}

// The answer's ends on a host in UTC+1 read on the host's clock, its zone and offset beside them:
// quiet hours ending 08:00, a project's mute, a left-behind mute and the mute menu's choices.
func TestSettingsHostTimes(t *testing.T) {
	t.Parallel()
	s, state, _, _ := settingsServer(t)
	cet := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 13, 23, 30, 0, 0, cet)
	s.clock = func() time.Time { return now }
	doc := `{"notifications":{"quiet":{"from":"22:00","to":"08:00"},"projects":{` +
		`"pj":{"mute":"2026-12-14T00:30:00Z"},"ghost":{"mute":"2026-12-16T08:00:00Z"}}}}` + "\n"
	writeSettingsFile(t, state, doc)
	var ans SettingsAnswer
	decode(t, get(t, s.Handler(), "/api/settings"), &ans)
	if ans.Unreadable || ans.Quiet == nil || len(ans.Projects) == 0 || ans.Projects[0].State == nil ||
		len(ans.LeftBehind) != 1 || len(ans.MuteChoices) != 4 {
		t.Fatalf("answer %+v, want a readable answer with every family", ans)
	}
	if ans.Zone != "CET" || ans.Offset != 3600 {
		t.Errorf("zone/offset = %q %d, want CET 3600", ans.Zone, ans.Offset)
	}
	if !ans.Quiet.Now || ans.Quiet.EndText != "08:00 tomorrow" {
		t.Errorf("quiet %+v, want now, ending 08:00 tomorrow", ans.Quiet)
	}
	if st := ans.Projects[0].State; st.MuteUntilText != "01:30 tomorrow" {
		t.Errorf("pj's mute end text %q, want 01:30 tomorrow (00:30 UTC on the host's clock)", st.MuteUntilText)
	}
	if g := ans.LeftBehind[0]; g.MuteUntilText != "Dec 16, 09:00" {
		t.Errorf("ghost's mute end text %q, want Dec 16, 09:00", g.MuteUntilText)
	}
	var texts []string
	for _, c := range ans.MuteChoices {
		texts = append(texts, c.UntilText)
	}
	if want := []string{"00:30 tomorrow", "02:30 tomorrow", "08:00 tomorrow", ""}; !slices.Equal(texts, want) {
		t.Errorf("mute choice texts %q, want %q", texts, want)
	}
}

// untilText words an end on now's clock: its time today, "… tomorrow", a later day's date, and an
// end past a DST change in that day's offset.
func TestUntilText(t *testing.T) {
	t.Parallel()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	cet := time.FixedZone("CET", 3600)
	now := time.Date(2026, 12, 13, 12, 41, 0, 0, cet)
	beforeDST := time.Date(2026, 3, 28, 12, 0, 0, 0, berlin) // CET; DST starts 03-29 02:00
	for _, c := range []struct {
		name    string
		at, now time.Time
		want    string
	}{
		{"later today: its time", time.Date(2026, 12, 13, 18, 0, 0, 0, cet), now, "18:00"},
		{"tomorrow", time.Date(2026, 12, 14, 8, 0, 0, 0, cet), now, "08:00 tomorrow"},
		{"a later day: its date", time.Date(2026, 12, 18, 9, 30, 0, 0, cet), now, "Dec 18, 09:30"},
		{"another zone's end on now's clock", time.Date(2026, 12, 14, 2, 0, 0, 0, time.UTC), now, "03:00 tomorrow"},
		{"past a DST change: the new offset", beforeDST.Add(24 * time.Hour), beforeDST, "13:00 tomorrow"},
	} {
		if got := untilText(c.at, c.now); got != c.want {
			t.Errorf("%s: untilText(%v, %v) = %q, want %q", c.name, c.at, c.now, got, c.want)
		}
	}
}

// POST /api/settings/save on no file: 200 with the fresh answer (its rev the saved file's, 0600),
// the dotted project's entry saved whole, and a second save chained on the first's rev.
func TestSettingsSaveOK(t *testing.T) {
	t.Parallel()
	s, state, _, _ := settingsServer(t)
	h := s.Handler()
	body := `{"base":"absent","settings":{"notifications":{"wait_delay":30,"projects":{"a.b":{"mute":"on"}}}}}`
	w := post(h, "/api/settings/save", body, DefaultListen)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	var ans SettingsAnswer
	decode(t, w, &ans)
	path := filepath.Join(state, "settings.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Rev == settings.AbsentRev || ans.Rev != config.Rev(b) {
		t.Errorf("answer rev %q, want the saved file's %q", ans.Rev, config.Rev(b))
	}
	if ans.Settings.Notifications.WaitDelay == nil || *ans.Settings.Notifications.WaitDelay != 30 ||
		ans.Settings.Notifications.Projects["a.b"].Mute != "on" {
		t.Errorf("answer settings %+v, want the saved document", ans.Settings.Notifications)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("saved file %v, %v; want 0600", fi, err)
	}
	loaded, _, err := settings.Load(s.Env)
	if err != nil || loaded.Notifications.Projects["a.b"].Mute != "on" {
		t.Errorf("Load of the saved file: %+v, %v; want a.b muted (the dotted name whole)", loaded.Notifications, err)
	}
	// A second save on the first's rev.
	body = `{"base":` + quote(ans.Rev) + `,"settings":{"notifications":{"wait_delay":45}}}`
	w = post(h, "/api/settings/save", body, DefaultListen)
	if w.Code != http.StatusOK {
		t.Fatalf("second save: %d %s", w.Code, w.Body.String())
	}
	loaded, _, err = settings.Load(s.Env)
	if err != nil || loaded.Notifications.WaitDelay == nil || *loaded.Notifications.WaitDelay != 45 {
		t.Errorf("after the second save: %+v, %v; want wait_delay 45", loaded.Notifications, err)
	}
}

// POST /api/settings/save on a stale base: 409 with the current answer — its rev, its settings and
// the conflict in its error — and the file untouched.
func TestSettingsSaveConflict(t *testing.T) {
	t.Parallel()
	s, state, _, _ := settingsServer(t)
	doc := `{"version":1,"notifications":{"wait_delay":10}}` + "\n"
	rev := writeSettingsFile(t, state, doc)
	w := post(s.Handler(), "/api/settings/save",
		`{"base":"absent","settings":{"notifications":{"wait_delay":30}}}`, DefaultListen)
	if w.Code != http.StatusConflict {
		t.Fatalf("save on a stale base: %d %s, want 409", w.Code, w.Body.String())
	}
	var ans SettingsAnswer
	decode(t, w, &ans)
	if !strings.Contains(ans.Error, "changed since it was read") || ans.Rev != rev {
		t.Errorf("409 answer error/rev = %q %q, want the conflict and the current rev %q", ans.Error, ans.Rev, rev)
	}
	if ans.Settings.Notifications.WaitDelay == nil || *ans.Settings.Notifications.WaitDelay != 10 {
		t.Errorf("409 answer settings %+v, want the file's current wait_delay 10", ans.Settings.Notifications)
	}
	b, _ := os.ReadFile(filepath.Join(state, "settings.json"))
	if string(b) != doc {
		t.Errorf("file after the conflict = %q, want the seeded %q", b, doc)
	}
}

// POST /api/settings/save refuses an invalid document and a malformed body with 400, writing nothing.
func TestSettingsSaveInvalid(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, body, want string }{
		{"out of range delay", `{"base":"absent","settings":{"notifications":{"wait_delay":3601}}}`, "wait_delay"},
		{"unknown kind", `{"base":"absent","settings":{"notifications":{"kinds":{"bogus":true}}}}`, "bogus"},
		{"no base", `{"settings":{}}`, "base"},
		{"no settings", `{"base":"absent"}`, "base"},
		{"unknown field", `{"base":"absent","settings":{},"extra":1}`, "unreadable body"},
		{"not json", `not json`, "unreadable body"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, state, _, _ := settingsServer(t)
			w := post(s.Handler(), "/api/settings/save", c.body, DefaultListen)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.want) {
				t.Errorf("save %s: %d %s, want 400 naming %q", c.body, w.Code, w.Body.String(), c.want)
			}
			if _, err := os.Stat(filepath.Join(state, "settings.json")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("after the refused save: stat err %v, want no file written", err)
			}
		})
	}
}

// The settings writes keep the page's own checks: a POST from another origin or under a foreign
// Host is 403 (nothing written), and every settings route refuses the wrong method with 405.
func TestSettingsOriginAndMethodRefusals(t *testing.T) {
	t.Parallel()
	s, state, _, _ := settingsServer(t)
	h := s.Handler()
	const body = `{"base":"absent","settings":{"notifications":{"wait_delay":30}}}`
	w := post(h, "/api/settings/save", body, DefaultListen,
		func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") })
	if w.Code != http.StatusForbidden {
		t.Errorf("save from another origin: %d %s, want 403", w.Code, w.Body.String())
	}
	w = post(h, "/api/settings/save", body, "evil.example:8787")
	if w.Code != http.StatusForbidden {
		t.Errorf("save under a foreign Host: %d %s, want 403", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(state, "settings.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after the refused saves: stat err %v, want no file written", err)
	}
	for _, c := range []struct{ method, url string }{
		{http.MethodGet, "/api/settings/save"},
		{http.MethodGet, "/api/settings/test"},
		{http.MethodPut, "/api/settings/save"},
	} {
		w := at(h, c.method, c.url, DefaultListen)
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
			t.Errorf("%s %s: %d (Allow %q), want 405 with Allow POST", c.method, c.url, w.Code, w.Header().Get("Allow"))
		}
	}
	w = post(h, "/api/settings", `{}`, DefaultListen)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /api/settings (the GET route): %d %s, want 405", w.Code, w.Body.String())
	}
}

// POST /api/settings/test submits the fixed server-made note through the fake desktop backend and
// answers what it submitted and through which backend — also while the settings file is bad; a
// backend that refuses is 502 with its reason.
func TestSettingsTestNote(t *testing.T) {
	t.Parallel()
	s, state, desk, _ := settingsServer(t)
	h := s.Handler()
	w := post(h, "/api/settings/test", `{}`, DefaultListen)
	if w.Code != http.StatusOK {
		t.Fatalf("test note: %d %s", w.Code, w.Body.String())
	}
	var ans SettingsTestAnswer
	decode(t, w, &ans)
	if ans.Backend != "app" || ans.Title != testNoteTitle || ans.Body != testNoteBody {
		t.Errorf("answer %+v, want the app backend and the fixed note", ans)
	}
	notes := desk.notes()
	if len(notes) != 1 || notes[0].Title != testNoteTitle || notes[0].Body != testNoteBody || notes[0].Kind != "" {
		t.Fatalf("submitted notes %+v, want the one fixed, kindless note", notes)
	}
	writeSettingsFile(t, state, `{"notifications":`+"\n")
	if w := post(h, "/api/settings/test", `{}`, DefaultListen); w.Code != http.StatusOK {
		t.Errorf("test note with a bad file: %d %s, want 200", w.Code, w.Body.String())
	}
	desk.err = errors.New("boom")
	w = post(h, "/api/settings/test", `{}`, DefaultListen)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "boom") {
		t.Errorf("a refusing backend: %d %s, want 502 naming boom", w.Code, w.Body.String())
	}
}

// /api/projects rows carry muted, mute_until and its host-clock text from one read of the settings
// taken outside the build loop: a timed mute's end, an indefinite mute's 0, and both on a row whose
// view fails; a settings file that does not load leaves muted null on every row.
func TestProjectsMutedFields(t *testing.T) {
	t.Parallel()
	s, state, _, now := settingsServer(t)
	s.Projects = func() []project.Project {
		return []project.Project{
			{Name: "pj", Root: "/work/pj"}, {Name: "a.b", Root: "/work/ab"}, {Name: "bad", Root: "/work/bad"},
		}
	}
	s.Build = func(_ context.Context, root string) (view.Project, error) {
		if root == "/work/bad" {
			return view.Project{}, errors.New("no view")
		}
		return view.Project{}, nil
	}
	h := s.Handler()
	until := now.Add(2 * time.Hour)
	doc := `{"version":1,"notifications":{"projects":{"pj":{"mute":` + quote(until.Format(time.RFC3339)) +
		`},"a.b":{"mute":"on"},"bad":{"mute":"on"}}}}` + "\n"
	var entries []ProjectsEntry
	decode(t, get(t, h, "/api/projects"), &entries)
	muted := func(e ProjectsEntry) bool { return e.Muted != nil && *e.Muted }
	for _, e := range entries {
		if e.Muted == nil || *e.Muted || e.MuteUntil != 0 {
			t.Errorf("before the file: %+v, want not muted", e)
		}
	}
	writeSettingsFile(t, state, doc)
	decode(t, get(t, h, "/api/projects"), &entries)
	if len(entries) != 3 {
		t.Fatalf("/api/projects %+v, want three rows", entries)
	}
	byName := map[string]ProjectsEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	if e := byName["pj"]; !muted(e) || e.MuteUntil != until.Unix() || e.MuteUntilText != "14:00" {
		t.Errorf("pj %+v, want muted until %d, 14:00 on the host's clock", e, until.Unix())
	}
	if e := byName["a.b"]; !muted(e) || e.MuteUntil != 0 || e.MuteUntilText != "" {
		t.Errorf("a.b %+v, want muted with no expiry", e)
	}
	if e := byName["bad"]; !muted(e) || e.MuteUntil != 0 || e.Error == "" {
		t.Errorf("bad %+v, want muted beside its view error", e)
	}
	writeSettingsFile(t, state, `{"notifications":`+"\n")
	r := get(t, h, "/api/projects")
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(r.Body.Bytes(), &raw); err != nil || len(raw) != 3 {
		t.Fatalf("/api/projects with a bad file: %v %s, want three rows", err, r.Body.String())
	}
	for _, e := range raw {
		if string(e["muted"]) != "null" || string(e["mute_until"]) != "0" || e["mute_until_text"] != nil {
			t.Errorf("row %s with a bad file: muted %s mute_until %s, want muted null and no end", e["name"], e["muted"], e["mute_until"])
		}
	}
}

// /api/projects rows carry the host's zone and offset at the server's clock, equal to the Settings
// answer's pair at the same clock, so the sidebar names the clock a mute end is on.
func TestProjectsZoneOffsetMatchSettings(t *testing.T) {
	t.Parallel()
	s, _, _, _ := settingsServer(t)
	h := s.Handler()
	var ans SettingsAnswer
	decode(t, get(t, h, "/api/settings"), &ans)
	if ans.Zone == "" {
		t.Fatalf("precondition: /api/settings %+v, want the host's zone", ans)
	}
	var entries []ProjectsEntry
	decode(t, get(t, h, "/api/projects"), &entries)
	if len(entries) == 0 {
		t.Fatalf("precondition: /api/projects %+v, want its rows", entries)
	}
	for _, e := range entries {
		if e.Zone != ans.Zone || e.Offset != ans.Offset {
			t.Errorf("row %s zone/offset = %q %d, want the Settings answer's %q %d at the same clock",
				e.Name, e.Zone, e.Offset, ans.Zone, ans.Offset)
		}
	}
}
