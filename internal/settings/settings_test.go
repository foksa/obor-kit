package settings_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/project"
	"obor/internal/settings"
)

// on is a bool's pointer (a settings value the file set).
func on(v bool) *bool { return &v }

// intp is an int's pointer.
func intp(v int) *int { return &v }

// kinds builds a kinds map from alternating kind and bool.
func kinds(pairs ...any) map[osnotify.Kind]bool {
	m := map[osnotify.Kind]bool{}
	for i := 0; i < len(pairs); i += 2 {
		m[pairs[i].(osnotify.Kind)] = pairs[i+1].(bool)
	}
	return m
}

// Decide's table: the kind off (machine, then the project's explicit value), the defaults (idle and
// lead_asks off unless set), the mute (on, until in the past, until in the future), quiet hours
// across midnight with restart_failed through them, the lead handling a needs_you, and the zero
// policy's kinds.
func TestDecide(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 13, 23, 0, 0, 0, time.UTC)
	belgrade, err := time.LoadLocation("Europe/Belgrade")
	if err != nil {
		t.Fatal(err)
	}
	fold0245 := time.Date(2026, 10, 25, 0, 45, 0, 0, time.UTC).In(belgrade) // the first 02:45 in Belgrade
	muteUntil := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	quiet := &settings.Quiet{From: "22:00", To: "08:00"}
	project := func(mute string, ks map[osnotify.Kind]bool) map[string]settings.Project {
		return map[string]settings.Project{"proj": {Mute: mute, Kinds: ks}}
	}
	for _, c := range []struct {
		name    string
		s       settings.Settings
		project string
		kind    osnotify.Kind
		at      time.Time
		lead    bool
		want    settings.Outcome
		reason  string
	}{
		{name: "the zero settings show a needs_you with no lead running",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindNeedsYou, at: now, want: settings.OutcomeShown},
		{name: "idle is off by default, unset by the file",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindIdle, at: now,
			want: settings.OutcomeDropped, reason: "off in settings"},
		{name: "lead_asks is off by default, unset by the file",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindLeadAsks, at: now,
			want: settings.OutcomeDropped, reason: "off in settings"},
		{name: "idle set on at the machine shows",
			s:       settings.Settings{Notifications: settings.Notifications{Kinds: kinds(osnotify.KindIdle, true)}},
			project: "proj", kind: osnotify.KindIdle, at: now, want: settings.OutcomeShown},
		{name: "a needs_you with the lead running is dropped by default (lead_handles_needs absent)",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindNeedsYou, at: now, lead: true,
			want: settings.OutcomeDropped, reason: "the lead handles it"},
		{name: "lead_handles_needs false: a needs_you with the lead running shows",
			s:       settings.Settings{Notifications: settings.Notifications{LeadHandlesNeeds: on(false)}},
			project: "proj", kind: osnotify.KindNeedsYou, at: now, lead: true, want: settings.OutcomeShown},
		{name: "no lead running: a needs_you shows under lead_handles_needs true",
			s:       settings.Settings{Notifications: settings.Notifications{LeadHandlesNeeds: on(true)}},
			project: "proj", kind: osnotify.KindNeedsYou, at: now, want: settings.OutcomeShown},
		{name: "dialog with the lead running shows (the lead check is needs_you's alone)",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindDialog, at: now, lead: true,
			want: settings.OutcomeShown},
		{name: "lead_asks set on with the lead running shows",
			s:       settings.Settings{Notifications: settings.Notifications{Kinds: kinds(osnotify.KindLeadAsks, true)}},
			project: "proj", kind: osnotify.KindLeadAsks, at: now, lead: true, want: settings.OutcomeShown},
		{name: "the machine's kind off drops",
			s:       settings.Settings{Notifications: settings.Notifications{Kinds: kinds(osnotify.KindIdle, false)}},
			project: "proj", kind: osnotify.KindIdle, at: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC),
			want: settings.OutcomeDropped, reason: "off in settings"},
		{name: "the project's explicit on over a machine off shows",
			s: settings.Settings{Notifications: settings.Notifications{
				Kinds:    kinds(osnotify.KindIdle, false),
				Projects: project("", kinds(osnotify.KindIdle, true))}},
			project: "proj", kind: osnotify.KindIdle, at: now, want: settings.OutcomeShown},
		{name: "the project's explicit off over a machine on drops",
			s: settings.Settings{Notifications: settings.Notifications{
				Kinds:    kinds(osnotify.KindDialog, true),
				Projects: project("", kinds(osnotify.KindDialog, false))}},
			project: "proj", kind: osnotify.KindDialog, at: now, want: settings.OutcomeDropped, reason: "off in settings"},
		{name: "a mute on drops",
			s:       settings.Settings{Notifications: settings.Notifications{Projects: project("on", nil)}},
			project: "proj", kind: osnotify.KindNeedsYou, at: now, want: settings.OutcomeDropped, reason: "muted"},
		{name: "a mute until in the past shows",
			s:       settings.Settings{Notifications: settings.Notifications{Projects: project(muteUntil(-time.Hour), nil)}},
			project: "proj", kind: osnotify.KindNeedsYou, at: now, want: settings.OutcomeShown},
		{name: "a mute until in the future drops",
			s:       settings.Settings{Notifications: settings.Notifications{Projects: project(muteUntil(time.Hour), nil)}},
			project: "proj", kind: osnotify.KindNeedsYou, at: now, want: settings.OutcomeDropped, reason: "muted"},
		{name: "quiet hours across midnight hold a dialog",
			s:       settings.Settings{Notifications: settings.Notifications{Quiet: quiet}},
			project: "proj", kind: osnotify.KindDialog, at: now, want: settings.OutcomeHeld, reason: "quiet hours"},
		{name: "Belgrade fall fold: at the first 02:45 a 22:00-02:30 quiet is over, a dialog shows",
			s:       settings.Settings{Notifications: settings.Notifications{Quiet: &settings.Quiet{From: "22:00", To: "02:30"}}},
			project: "proj", kind: osnotify.KindDialog, at: fold0245, want: settings.OutcomeShown},
		{name: "outside quiet hours shows",
			s:       settings.Settings{Notifications: settings.Notifications{Quiet: quiet}},
			project: "proj", kind: osnotify.KindDialog, at: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC),
			want: settings.OutcomeShown},
		{name: "restart_failed goes through quiet hours",
			s:       settings.Settings{Notifications: settings.Notifications{Quiet: quiet}},
			project: "proj", kind: osnotify.KindRestartFailed, at: now, want: settings.OutcomeShown},
		{name: "a terminal_gone note shows by default, the lead running or not",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindTerminalGone, at: now, lead: true, want: settings.OutcomeShown},
		{name: "an internet_open note, of no project, shows by default",
			s: settings.Settings{}, kind: osnotify.KindInternetOpen, at: now, want: settings.OutcomeShown},
		{name: "an internet_open note the machine turned off is dropped",
			s:    settings.Settings{Notifications: settings.Notifications{Kinds: map[osnotify.Kind]bool{osnotify.KindInternetOpen: false}}},
			kind: osnotify.KindInternetOpen, at: now, want: settings.OutcomeDropped, reason: "off in settings"},
		{name: "quiet hours hold a terminal_gone note",
			s:       settings.Settings{Notifications: settings.Notifications{Quiet: quiet}},
			project: "proj", kind: osnotify.KindTerminalGone, at: now, want: settings.OutcomeHeld, reason: "quiet hours"},
		{name: "a kind off drops inside quiet hours, held it is not",
			s: settings.Settings{Notifications: settings.Notifications{
				Kinds: kinds(osnotify.KindDialog, false), Quiet: quiet}},
			project: "proj", kind: osnotify.KindDialog, at: now, want: settings.OutcomeDropped, reason: "off in settings"},
		{name: "a mute drops inside quiet hours, held it is not",
			s: settings.Settings{Notifications: settings.Notifications{
				Quiet: quiet, Projects: project("on", nil)}},
			project: "proj", kind: osnotify.KindDialog, at: now, want: settings.OutcomeDropped, reason: "muted"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, reason := settings.Decide(c.s, c.project, c.kind, c.at, c.lead)
			if got != c.want || reason != c.reason {
				t.Errorf("Decide = (%q, %q), want (%q, %q)", got, reason, c.want, c.reason)
			}
		})
	}
}

// Eligible's table: Decide's first step alone (kind on, not muted, not a needs_you the lead
// handles) — quiet hours do not make a note ineligible, so the morning summary applies this
// step at a period's end where Decide would hold.
func TestEligible(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 13, 23, 0, 0, 0, time.UTC)
	quiet := &settings.Quiet{From: "22:00", To: "08:00"}
	for _, c := range []struct {
		name    string
		s       settings.Settings
		project string
		kind    osnotify.Kind
		at      time.Time
		lead    bool
		want    bool
	}{
		{name: "a needs_you with no lead running is eligible",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindNeedsYou, at: now, want: true},
		{name: "a needs_you with the lead running is ineligible by default",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindNeedsYou, at: now, lead: true},
		{name: "lead_handles_needs false: a needs_you with the lead running is eligible",
			s:       settings.Settings{Notifications: settings.Notifications{LeadHandlesNeeds: on(false)}},
			project: "proj", kind: osnotify.KindNeedsYou, at: now, lead: true, want: true},
		{name: "a dialog with the lead running is eligible (the lead check is needs_you's alone)",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindDialog, at: now, lead: true, want: true},
		{name: "lead_asks off by default is ineligible",
			s: settings.Settings{}, project: "proj", kind: osnotify.KindLeadAsks, at: now},
		{name: "its kind off is ineligible",
			s:       settings.Settings{Notifications: settings.Notifications{Kinds: kinds(osnotify.KindDialog, false)}},
			project: "proj", kind: osnotify.KindDialog, at: now},
		{name: "the project muted is ineligible",
			s: settings.Settings{Notifications: settings.Notifications{
				Projects: map[string]settings.Project{"proj": {Mute: "on"}}}},
			project: "proj", kind: osnotify.KindNeedsYou, at: now},
		{name: "inside quiet hours an eligible kind stays eligible",
			s:       settings.Settings{Notifications: settings.Notifications{Quiet: quiet}},
			project: "proj", kind: osnotify.KindDialog, at: now, want: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := settings.Eligible(c.s, c.project, c.kind, c.at, c.lead); got != c.want {
				t.Errorf("Eligible = %v, want %v", got, c.want)
			}
		})
	}
}

// QuietAt's table: same-day and crossing-midnight periods (in, before, after, at the bounds), a
// disabled period, and the DST rows (a spring-forward gap resolves to the transition, a fall-back
// fold to its first occurrence).
func TestQuietAt(t *testing.T) {
	t.Parallel()
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	belgrade, err := time.LoadLocation("Europe/Belgrade")
	if err != nil {
		t.Fatal(err)
	}
	utc := time.UTC
	at := func(loc *time.Location, y int, mo time.Month, d, hh, mm int) time.Time {
		return time.Date(y, mo, d, hh, mm, 0, 0, loc)
	}
	quiet := func(from, to string, enabled *bool) settings.Settings {
		return settings.Settings{Notifications: settings.Notifications{Quiet: &settings.Quiet{Enabled: enabled, From: from, To: to}}}
	}
	sameDay := quiet("01:00", "02:00", nil)
	crossing := quiet("22:00", "08:00", nil)
	for _, c := range []struct {
		name       string
		s          settings.Settings
		now        time.Time
		on         bool
		start, end time.Time // zero: none (no period, or the next is not asked of)
	}{
		{name: "no quiet object: off, no bounds",
			s: settings.Settings{}, now: at(utc, 2026, 12, 13, 1, 30)},
		{name: "disabled: off, no bounds",
			s: quiet("22:00", "08:00", on(false)), now: at(utc, 2026, 12, 13, 23, 0)},
		{name: "same-day, in: today's period",
			s: sameDay, now: at(utc, 2026, 12, 13, 1, 30), on: true,
			start: at(utc, 2026, 12, 13, 1, 0), end: at(utc, 2026, 12, 13, 2, 0)},
		{name: "same-day, at From: on",
			s: sameDay, now: at(utc, 2026, 12, 13, 1, 0), on: true,
			start: at(utc, 2026, 12, 13, 1, 0), end: at(utc, 2026, 12, 13, 2, 0)},
		{name: "same-day, at To: off, tomorrow's period is next",
			s: sameDay, now: at(utc, 2026, 12, 13, 2, 0),
			start: at(utc, 2026, 12, 14, 1, 0), end: at(utc, 2026, 12, 14, 2, 0)},
		{name: "same-day, before From: today's period is next",
			s: sameDay, now: at(utc, 2026, 12, 13, 0, 30),
			start: at(utc, 2026, 12, 13, 1, 0), end: at(utc, 2026, 12, 13, 2, 0)},
		{name: "crossing, in the evening: starts today, ends tomorrow",
			s: crossing, now: at(utc, 2026, 12, 13, 23, 0), on: true,
			start: at(utc, 2026, 12, 13, 22, 0), end: at(utc, 2026, 12, 14, 8, 0)},
		{name: "crossing, in the morning: started yesterday, ends today",
			s: crossing, now: at(utc, 2026, 12, 13, 3, 0), on: true,
			start: at(utc, 2026, 12, 12, 22, 0), end: at(utc, 2026, 12, 13, 8, 0)},
		{name: "crossing, at midday: tonight's period is next",
			s: crossing, now: at(utc, 2026, 12, 13, 12, 0),
			start: at(utc, 2026, 12, 13, 22, 0), end: at(utc, 2026, 12, 14, 8, 0)},
		{name: "spring gap: a To in the gap ends at the transition instant",
			s: quiet("01:00", "02:30", nil), now: at(ny, 2026, 3, 8, 1, 30), on: true,
			start: at(ny, 2026, 3, 8, 1, 0), end: at(ny, 2026, 3, 8, 3, 0)},
		{name: "spring gap: just after the transition is off, tomorrow's period next",
			s: quiet("01:00", "02:30", nil), now: at(ny, 2026, 3, 8, 3, 15),
			start: at(ny, 2026, 3, 9, 1, 0), end: at(ny, 2026, 3, 9, 2, 30)},
		{name: "spring night across midnight: in at 03:30 EDT, bounds the EST evening and the EDT morning",
			s: crossing, now: at(ny, 2026, 3, 8, 3, 30), on: true,
			start: at(ny, 2026, 3, 7, 22, 0), end: at(ny, 2026, 3, 8, 8, 0)},
		{name: "fall fold: in at the first 01:15, the period ends at the first 01:30",
			s: quiet("00:30", "01:30", nil), now: time.Date(2026, 11, 1, 5, 15, 0, 0, time.UTC).In(ny), on: true,
			start: time.Date(2026, 11, 1, 0, 30, 0, 0, ny), end: time.Date(2026, 11, 1, 1, 30, 0, 0, ny)},
		{name: "fall fold: at the second 01:15 the period is over, tomorrow's is next",
			s: quiet("00:30", "01:30", nil), now: time.Date(2026, 11, 1, 6, 15, 0, 0, time.UTC).In(ny),
			start: at(ny, 2026, 11, 2, 0, 30), end: at(ny, 2026, 11, 2, 1, 30)},
		{name: "Belgrade fall fold: at the first 02:45 a 22:00-02:30 period is over, tonight's is next",
			s: quiet("22:00", "02:30", nil), now: time.Date(2026, 10, 25, 0, 45, 0, 0, time.UTC).In(belgrade),
			start: at(belgrade, 2026, 10, 25, 22, 0), end: at(belgrade, 2026, 10, 26, 2, 30)},
		{name: "Belgrade fall fold: at the first 02:45 a 02:30-08:00 period is on, from the first 02:30",
			s: quiet("02:30", "08:00", nil), now: time.Date(2026, 10, 25, 0, 45, 0, 0, time.UTC).In(belgrade), on: true,
			start: time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC).In(belgrade), end: at(belgrade, 2026, 10, 25, 8, 0)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			on, start, end := settings.QuietAt(c.s, c.now)
			if on != c.on || !start.Equal(c.start) || !end.Equal(c.end) {
				t.Errorf("QuietAt(%v) = (%v, %v, %v), want (%v, %v, %v)",
					c.now.Format(time.RFC3339), on, start.Format(time.RFC3339), end.Format(time.RFC3339),
					c.on, c.start.Format(time.RFC3339), c.end.Format(time.RFC3339))
			}
		})
	}
}

// envWith is an environment with OBOR_STATE_HOME=state and no HOME.
func envWith(state string) project.Env {
	return func(k string) (string, bool) {
		if k == "OBOR_STATE_HOME" {
			return state, true
		}
		return "", false
	}
}

// Load's table: a missing file, a good file, bad JSON, another version, unknown keys (warning, the
// known keys applied, at the top and nested), a bad clock, an out-of-range delay and a bad mute.
func TestLoad(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		file      *string // nil: no file
		wantErr   string  // substring ("" : none)
		wantWarns []string
		check     func(t *testing.T, s settings.Settings)
	}{
		{name: "a missing file is the zero settings, no warning, no error",
			check: func(t *testing.T, s settings.Settings) {
				if s.Version != nil || len(s.Notifications.Kinds) != 0 || s.Notifications.WaitDelay != nil ||
					s.Notifications.Quiet != nil || len(s.Notifications.Projects) != 0 {
					t.Errorf("settings %+v, want the zero value", s)
				}
			}},
		{name: "a good file: every key applied",
			file: strptr(`{"version":1,"notifications":{"kinds":{"idle":false},"wait_delay":30,"lead_handles_needs":false,` +
				`"quiet":{"from":"22:00","to":"08:00"},` +
				`"projects":{"proj":{"mute":"on","kinds":{"dialog":false}}}}}`),
			check: func(t *testing.T, s settings.Settings) {
				if s.Version == nil || *s.Version != 1 {
					t.Errorf("version %v, want 1", s.Version)
				}
				if on, set := s.Notifications.Kinds[osnotify.KindIdle]; !set || on {
					t.Errorf("kinds %v, want idle explicit false", s.Notifications.Kinds)
				}
				if _, set := s.Notifications.Kinds[osnotify.KindDialog]; set {
					t.Errorf("kinds %v, want no dialog entry", s.Notifications.Kinds)
				}
				if s.Notifications.WaitDelay == nil || *s.Notifications.WaitDelay != 30 {
					t.Errorf("wait_delay %v, want 30", s.Notifications.WaitDelay)
				}
				if s.Notifications.LeadHandlesNeeds == nil || *s.Notifications.LeadHandlesNeeds {
					t.Errorf("lead_handles_needs %v, want explicit false", s.Notifications.LeadHandlesNeeds)
				}
				if s.Notifications.Quiet == nil || s.Notifications.Quiet.From != "22:00" || s.Notifications.Quiet.To != "08:00" ||
					s.Notifications.Quiet.Enabled != nil {
					t.Errorf("quiet %+v, want 22:00-08:00, enabled unset", s.Notifications.Quiet)
				}
				p, ok := s.Notifications.Projects["proj"]
				if !ok || p.Mute != "on" || p.Kinds[osnotify.KindDialog] {
					t.Errorf("project %+v (ok %v), want mute on, dialog explicit false", p, ok)
				}
				if _, set := p.Kinds[osnotify.KindDialog]; !set {
					t.Errorf("project kinds %v, want dialog set", p.Kinds)
				}
			}},
		{name: "bad JSON", file: strptr(`{"notifications":`), wantErr: "is not valid JSON"},
		{name: "version 2", file: strptr(`{"version":2}`), wantErr: "version 2"},
		{name: "an unknown top key warns, a known key applies",
			file:      strptr(`{"bogus":1,"notifications":{"kinds":{"idle":false}}}`),
			wantWarns: []string{`unknown key "bogus" ignored`},
			check: func(t *testing.T, s settings.Settings) {
				if on, set := s.Notifications.Kinds[osnotify.KindIdle]; !set || on {
					t.Errorf("kinds %v, want idle explicit false", s.Notifications.Kinds)
				}
			}},
		{name: "an unknown nested key warns, a known key applies",
			file:      strptr(`{"notifications":{"days":["mon"],"kinds":{"idle":false}}}`),
			wantWarns: []string{`unknown key "notifications.days" ignored`},
			check: func(t *testing.T, s settings.Settings) {
				if on, set := s.Notifications.Kinds[osnotify.KindIdle]; !set || on {
					t.Errorf("kinds %v, want idle explicit false", s.Notifications.Kinds)
				}
			}},
		{name: "an unknown kind warns, a known kind applies",
			file:      strptr(`{"notifications":{"kinds":{"bogus_kind":false,"idle":false}}}`),
			wantWarns: []string{`unknown key "notifications.kinds.bogus_kind" ignored`},
			check: func(t *testing.T, s settings.Settings) {
				if len(s.Notifications.Kinds) != 1 {
					t.Errorf("kinds %v, want idle only", s.Notifications.Kinds)
				}
			}},
		{name: "a bad quiet clock", file: strptr(`{"notifications":{"quiet":{"from":"25:00","to":"08:00"}}}`),
			wantErr: "notifications.quiet.from"},
		{name: "equal quiet clocks", file: strptr(`{"notifications":{"quiet":{"from":"08:00","to":"08:00"}}}`),
			wantErr: "must differ"},
		{name: "a wait delay out of range", file: strptr(`{"notifications":{"wait_delay":3601}}`),
			wantErr: "notifications.wait_delay 3601 out of range"},
		{name: "a wait delay of a wrong type", file: strptr(`{"notifications":{"wait_delay":"soon"}}`),
			wantErr: "notifications.wait_delay"},
		{name: "a bad mute", file: strptr(`{"notifications":{"projects":{"proj":{"mute":"tomorrow"}}}}`),
			wantErr: "notifications.projects.proj.mute"},
		{name: "a click of web applies",
			file: strptr(`{"notifications":{"click":"web"}}`),
			check: func(t *testing.T, s settings.Settings) {
				if s.Notifications.Click != settings.ClickWeb {
					t.Errorf("click %q, want web", s.Notifications.Click)
				}
			}},
		{name: "a click that is neither terminal nor web", file: strptr(`{"notifications":{"click":"browser"}}`),
			wantErr: `notifications.click "browser" is neither "terminal" nor "web"`},
		{name: "a click of a wrong type", file: strptr(`{"notifications":{"click":true}}`),
			wantErr: "notifications.click"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			if c.file != nil {
				if err := os.WriteFile(filepath.Join(state, "settings.json"), []byte(*c.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s, warns, err := settings.Load(envWith(state))
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("Load error %v, want one containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if len(warns) != len(c.wantWarns) {
				t.Fatalf("warnings %q, want %q", warns, c.wantWarns)
			}
			for i := range warns {
				if warns[i] != c.wantWarns[i] {
					t.Errorf("warning %d %q, want %q", i, warns[i], c.wantWarns[i])
				}
			}
			if c.check != nil {
				c.check(t, s)
			}
		})
	}
}

func strptr(s string) *string { return &s }

// Delay: wait_delay absent is 60 s; a set value is its seconds, 0 included.
func TestDelay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		delay *int
		want  time.Duration
	}{
		{"absent", nil, time.Minute},
		{"zero", intp(0), 0},
		{"set", intp(90), 90 * time.Second},
	} {
		s := settings.Settings{Notifications: settings.Notifications{WaitDelay: c.delay}}
		if got := settings.Delay(s); got != c.want {
			t.Errorf("%s: Delay %s, want %s", c.name, got, c.want)
		}
	}
}

// Click: absent is terminal (Defaults says so too); a set value is its own. A click of web saved is the file's
// "click":"web" and loads back as web.
func TestClick(t *testing.T) {
	t.Parallel()
	if got := settings.Click(settings.Settings{}); got != settings.ClickTerminal {
		t.Errorf("Click of no file %q, want terminal", got)
	}
	if got := settings.Defaults().Notifications.Click; got != settings.ClickTerminal {
		t.Errorf("Defaults' click %q, want terminal", got)
	}
	state := t.TempDir()
	env := envWith(state)
	web := settings.Settings{Notifications: settings.Notifications{Click: settings.ClickWeb}}
	if _, err := settings.Save(env, settings.AbsentRev, web); err != nil {
		t.Fatalf("Save: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(state, "settings.json"))
	if err != nil || !strings.Contains(string(b), `"click": "web"`) {
		t.Fatalf("the file %q (%v), want its click web", b, err)
	}
	s, _, err := settings.Load(env)
	if err != nil || settings.Click(s) != settings.ClickWeb {
		t.Errorf("Load = click %q, %v; want web", s.Notifications.Click, err)
	}
}

// Save's table: the absent base on no file (0600, loadable, the returned rev the file's), a stale or
// absent base against an existing file (conflict, unwritten), a correct base, an invalid document
// (refused, unwritten), a final symlink (refused, its target untouched) and no HOME.
func TestSave(t *testing.T) {
	t.Parallel()
	good := settings.Settings{Notifications: settings.Notifications{
		Kinds:     kinds(osnotify.KindIdle, true),
		WaitDelay: intp(30),
		Projects:  map[string]settings.Project{"a.b": {Mute: "on"}},
	}}
	for _, c := range []struct {
		name    string
		base    string            // "" : the file's rev when a file is seeded, else AbsentRev
		file    *string           // seeded settings.json bytes (nil: none)
		link    bool              // settings.json is a symlink to target.json holding file's bytes
		env     project.Env       // "" : the temp state home
		s       settings.Settings // the document saved
		wantErr error             // sentinel (nil: success)
		wantSub string            // substring of the error ("" : any)
	}{
		{name: "absent base on no file writes 0600 and returns the file's rev",
			s: good},
		{name: "absent base against an existing file conflicts, unwritten",
			file: strptr(`{"version":1}` + "\n"), base: settings.AbsentRev, s: good, wantErr: settings.ErrConflict},
		{name: "stale base conflicts, unwritten",
			file: strptr(`{"version":1}` + "\n"), base: "0123456789abcdef", s: good, wantErr: settings.ErrConflict},
		{name: "the file's own rev as base saves over it",
			file: strptr(`{"version":1}` + "\n"), s: good},
		{name: "a wait delay out of range is refused, no file written",
			s:       settings.Settings{Notifications: settings.Notifications{WaitDelay: intp(3601)}},
			wantErr: settings.ErrInvalid, wantSub: "wait_delay"},
		{name: "an unknown kind is refused",
			s: settings.Settings{Notifications: settings.Notifications{
				Kinds: map[osnotify.Kind]bool{"bogus": true}}},
			wantErr: settings.ErrInvalid, wantSub: "bogus"},
		{name: "equal quiet clocks are refused",
			s: settings.Settings{Notifications: settings.Notifications{
				Quiet: &settings.Quiet{From: "08:00", To: "08:00"}}},
			wantErr: settings.ErrInvalid, wantSub: "must differ"},
		{name: "a bad mute is refused",
			s: settings.Settings{Notifications: settings.Notifications{
				Projects: map[string]settings.Project{"proj": {Mute: "tomorrow"}}}},
			wantErr: settings.ErrInvalid, wantSub: "mute"},
		{name: "version 2 is refused",
			s: settings.Settings{Version: intp(2)}, wantErr: settings.ErrInvalid, wantSub: "version 2"},
		{name: "a final symlink is refused and its target untouched",
			file: strptr(`{"version":1}` + "\n"), link: true, s: good, wantSub: "symlink"},
		{name: "no HOME and no state home is an error naming HOME",
			env: func(k string) (string, bool) { return "", false }, s: good, wantSub: "HOME"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			env := c.env
			if env == nil {
				env = envWith(state)
			}
			path := filepath.Join(state, "settings.json")
			seeded := ""
			if c.file != nil {
				seeded = *c.file
				if c.link {
					if err := os.WriteFile(filepath.Join(state, "target.json"), []byte(seeded), 0o600); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink("target.json", path); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(path, []byte(seeded), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(filepath.Join(state, "target.json")); c.link && err != nil {
				t.Fatalf("precondition: the symlink target exists: %v", err)
			}
			base := c.base
			if base == "" {
				if seeded != "" {
					base = config.Rev([]byte(seeded))
				} else {
					base = settings.AbsentRev
				}
			}
			rev, err := settings.Save(env, base, c.s)
			if c.wantErr != nil || c.wantSub != "" {
				if err == nil {
					t.Fatalf("Save = %q, nil; want a refusal", rev)
				}
				if c.wantErr != nil && !errors.Is(err, c.wantErr) {
					t.Fatalf("Save error %v, want one wrapping %v", err, c.wantErr)
				}
				if !strings.Contains(err.Error(), c.wantSub) {
					t.Errorf("Save error %q, want %q in it", err, c.wantSub)
				}
				// Nothing written: the seeded bytes (or no file) stand.
				got, rerr := os.ReadFile(path)
				if c.link {
					got, rerr = os.ReadFile(filepath.Join(state, "target.json"))
				}
				if seeded == "" {
					if !errors.Is(rerr, os.ErrNotExist) {
						t.Errorf("after a refused save: %q exists (%v), want no file", path, rerr)
					}
				} else if string(got) != seeded {
					t.Errorf("after a refused save: file %q, want the seeded %q", got, seeded)
				}
				return
			}
			if err != nil {
				t.Fatalf("Save: %v", err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if rev != config.Rev(b) {
				t.Errorf("Save rev %q, want the file's %q", rev, config.Rev(b))
			}
			if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
				t.Errorf("saved file mode %v, %v; want 0600", fi, err)
			}
			loaded, warns, err := settings.Load(env)
			if err != nil || len(warns) != 0 {
				t.Fatalf("Load of the saved file: %v, %q", err, warns)
			}
			if loaded.Version == nil || *loaded.Version != 1 {
				t.Errorf("saved version %v, want 1 written in", loaded.Version)
			}
			if loaded.Notifications.WaitDelay == nil || *loaded.Notifications.WaitDelay != 30 ||
				!loaded.Notifications.Kinds[osnotify.KindIdle] ||
				loaded.Notifications.Projects["a.b"].Mute != "on" {
				t.Errorf("saved settings %+v, want the good document", loaded.Notifications)
			}
		})
	}
}

// Read's rev is the one read's: AbsentRev for no file, and config.Rev of the very bytes the
// returned settings were parsed from — also when those bytes do not parse or Validate refuses them,
// so a reader showing values under a rev (obor web's settings answer) can never mix two reads.
func TestReadRev(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		file *string
	}{
		{name: "no file: absent rev, zero settings"},
		{name: "a good file: its rev, its values",
			file: strptr(`{"version":1,"notifications":{"wait_delay":42}}` + "\n")},
		{name: "bad JSON: its rev beside the error",
			file: strptr(`{"notifications":`)},
		{name: "an invalid value: its rev beside Validate's error",
			file: strptr(`{"notifications":{"wait_delay":3601}}`)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			state := t.TempDir()
			wantRev := settings.AbsentRev
			if c.file != nil {
				if err := os.WriteFile(filepath.Join(state, "settings.json"), []byte(*c.file), 0o600); err != nil {
					t.Fatal(err)
				}
				wantRev = config.Rev([]byte(*c.file))
			}
			s, _, rev, err := settings.Read(envWith(state))
			if rev != wantRev {
				t.Errorf("rev %q, want %q", rev, wantRev)
			}
			switch {
			case c.file == nil:
				if err != nil || s.Notifications.WaitDelay != nil {
					t.Errorf("Read of no file = %+v, %v; want the zero settings, no error", s.Notifications, err)
				}
			case strings.Contains(*c.file, "42"):
				if err != nil || s.Notifications.WaitDelay == nil || *s.Notifications.WaitDelay != 42 {
					t.Errorf("Read = %+v, %v; want wait_delay 42 from the rev'd bytes", s.Notifications, err)
				}
			default:
				if err == nil || s.Notifications.WaitDelay != nil {
					t.Errorf("Read = %+v, %v; want an error and the zero settings", s.Notifications, err)
				}
			}
		})
	}
}

// Two writers racing on the same base: the lock serializes them, the first wins and the second's
// fresh read names a changed file — exactly one saves.
func TestSaveTwoWritersOneWins(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	env := envWith(state)
	doc := func(delay int) settings.Settings {
		return settings.Settings{Notifications: settings.Notifications{WaitDelay: intp(delay)}}
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	for i, delay := range []int{11, 22} {
		wg.Add(1)
		go func(i, delay int) {
			defer wg.Done()
			<-start
			_, errs[i] = settings.Save(env, settings.AbsentRev, doc(delay))
		}(i, delay)
	}
	close(start)
	wg.Wait()
	wins := 0
	for i, err := range errs {
		if err == nil {
			wins++
			continue
		}
		if !errors.Is(err, settings.ErrConflict) {
			t.Errorf("writer %d: %v, want a conflict", i, err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d writers won, want exactly one (%v)", wins, errs)
	}
	loaded, _, err := settings.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	delay := *loaded.Notifications.WaitDelay
	want := 11
	if errs[1] == nil {
		want = 22
	}
	if delay != want {
		t.Errorf("the file holds wait_delay %d, want the winner's %d", delay, want)
	}
}

// Path: an absolute state home from HOME or OBOR_STATE_HOME; an empty HOME with no override errors.
func TestPath(t *testing.T) {
	t.Parallel()
	home := func(kv map[string]string) project.Env {
		return func(k string) (string, bool) { v, ok := kv[k]; return v, ok }
	}
	for _, c := range []struct {
		name string
		env  project.Env
		want string
	}{
		{name: "HOME", env: home(map[string]string{"HOME": "/home/me"}), want: "/home/me/.obor/settings.json"},
		{name: "OBOR_STATE_HOME over HOME", env: home(map[string]string{
			"HOME": "/home/me", "OBOR_STATE_HOME": "/state"}), want: "/state/settings.json"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := settings.Path(c.env)
			if err != nil || got != c.want {
				t.Errorf("Path = %q, %v; want %q", got, err, c.want)
			}
		})
	}
	t.Run("empty HOME, no override: an error naming HOME", func(t *testing.T) {
		t.Parallel()
		if _, err := settings.Path(home(nil)); err == nil || !strings.Contains(err.Error(), "HOME") {
			t.Errorf("Path error %v, want one naming HOME", err)
		}
		if _, _, err := settings.Load(home(nil)); err == nil {
			t.Error("Load with no HOME: no error, want one")
		}
	})
}
