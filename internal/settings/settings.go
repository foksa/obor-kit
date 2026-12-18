// Package settings is the machine-wide settings file (~/.obor/settings.json, version 1) and the
// notification decision: which kinds of owner note show, for which project, at what time. Save is
// the file's one writer (obor web's settings save): under a file lock, a revision check against the
// fresh read, Validate and a private write; a hand editor ignores the lock, so Save promises
// detection of a change visible at the compare, not exclusion of one.
package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"obor/internal/config"
	"obor/internal/osnotify"
	"obor/internal/project"
)

// Settings is the settings file's shape, version 1. Its field comments are the reference for each key.
// A key this package does not know is dropped with a warning, and the known keys apply; a file that
// does not parse (bad JSON, another version, a value of the wrong type or out of range) is an error
// and applies nothing.
type Settings struct {
	// Version is the shape of this file: 1 (absent, or null, means 1; another version is refused).
	Version *int `json:"version,omitempty"`
	// Notifications is `notifications`: what the owner is shown.
	Notifications Notifications `json:"notifications,omitzero"`
}

// Notifications is `notifications`.
type Notifications struct {
	// Kinds is kinds.<kind>: whether notes of that kind show, by kind. Absent is on, except idle and
	// lead_asks, which are off unless set: the owner asked for neither by default (a project that sits
	// idle, a lead that asks him a question it can usually answer itself). A project's explicit value
	// (Projects.<name>.Kinds) wins over this one's.
	Kinds map[osnotify.Kind]bool `json:"kinds,omitempty"`
	// LeadHandlesNeeds is lead_handles_needs: whether a needs_you note is dropped while the project's
	// lead agent runs (he is the one who acts on a needs-you, and is at his pane). Absent is true.
	LeadHandlesNeeds *bool `json:"lead_handles_needs,omitempty"`
	// WaitDelay is wait_delay: seconds a dialog or lead-asks state must last before its note goes
	// (0..3600). Absent is 60 seconds, the trial default the settings page starts from.
	WaitDelay *int `json:"wait_delay,omitempty"`
	// Click is click: what a click on a desktop note opens on macOS, "terminal" (the target's pane in its
	// terminal, obor web when that pane cannot be focused) or "web" (obor web's page). Absent is
	// "terminal". Linux ignores it.
	Click string `json:"click,omitempty"`
	// Quiet is quiet: the quiet hours (absent: none).
	Quiet *Quiet `json:"quiet,omitempty"`
	// Projects is projects.<name>: a project's mute and its kinds, keyed by the registry's name
	// (project.NameAt).
	Projects map[string]Project `json:"projects,omitempty"`
}

// Quiet is `notifications.quiet`: a daily quiet period in local time.
type Quiet struct {
	// Enabled is whether the hours are on. Absent (the object exists) is on.
	Enabled *bool `json:"enabled,omitempty"`
	// From is the period's start, local "HH:MM" (config.ParseClock). It is required when the object
	// exists, as To is, and the two differ.
	From string `json:"from,omitempty"`
	// To is the period's end, local "HH:MM", exclusive. A To before From crosses midnight: the period
	// that starts on one day ends the next.
	To string `json:"to,omitempty"`
}

// Project is `notifications.projects.<name>`.
type Project struct {
	// Mute is "on" (muted until unmuted) or an RFC 3339 time (muted until then; a time passed is no
	// mute). Absent is not muted.
	Mute string `json:"mute,omitempty"`
	// Kinds is the project's kinds.<kind>, kept explicit even when it equals the machine's: a value
	// here wins over Notifications.Kinds for this project.
	Kinds map[osnotify.Kind]bool `json:"kinds,omitempty"`
}

// Path is the settings file for env: project.StateHome(env)/settings.json, absolute. An env with no
// absolute state home (an empty HOME and no OBOR_STATE_HOME override) is an error.
func Path(env project.Env) (string, error) {
	home := project.StateHome(env)
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("obor: settings path: HOME is unset and OBOR_STATE_HOME does not give an absolute path (%q)", home)
	}
	return filepath.Join(home, "settings.json"), nil
}

// Load reads the settings file for env (Read, without its revision). A missing file is the zero
// Settings (the defaults Decide applies: idle and lead_asks off, every other kind on, the default
// delay, no quiet hours, no mute, the lead handling needs-yous) and no error. Unknown v1 keys are
// returned in warnings (one line each, sorted) and dropped; the known keys apply. Any other failure
// (bad JSON, a value of the wrong type, or a value Validate refuses: another version, a wait_delay
// out of 0..3600, a click other than "terminal" or "web", a quiet clock that does not parse or two
// equal clocks, a mute that is neither "on" nor an RFC 3339 time) is an error and the returned
// Settings is the zero one.
func Load(env project.Env) (Settings, []string, error) {
	s, warnings, _, err := Read(env)
	return s, warnings, err
}

// Read is Load with the revision of the one read it parsed: config.Rev of the file's bytes (also
// when they do not parse, so a reader can name what it saw), AbsentRev for no file, and "" when the
// path or the read itself failed. rev and the returned Settings always come from the same bytes —
// a reader that shows both (obor web's settings answer) never reads the file twice, so the values
// it shows cannot carry a later revision than the one they were read under.
func Read(env project.Env) (Settings, []string, string, error) {
	path, err := Path(env)
	if err != nil {
		return Settings{}, nil, "", err
	}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Settings{}, nil, AbsentRev, nil
	case err != nil:
		return Settings{}, nil, "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	rev := config.Rev(b)
	if !json.Valid(b) {
		return Settings{}, nil, rev, fmt.Errorf("obor: %s is not valid JSON", path)
	}
	top, err := members(path, "", json.RawMessage(b))
	if err != nil {
		return Settings{}, nil, rev, err
	}
	var s Settings
	var warnings []string
	for key, raw := range top {
		switch key {
		case "version":
			if string(bytes.TrimSpace(raw)) == "null" {
				continue
			}
			var v int
			if err := strict(raw, &v); err != nil {
				return Settings{}, nil, rev, typeErr(path, key, err)
			}
			s.Version = &v
		case "notifications":
			if string(bytes.TrimSpace(raw)) == "null" {
				continue
			}
			n, err := parseNotifications(path, raw, &warnings)
			if err != nil {
				return Settings{}, nil, rev, err
			}
			s.Notifications = n
		default:
			warnings = append(warnings, unknown(key))
		}
	}
	if err := Validate(s); err != nil {
		return Settings{}, nil, rev, fmt.Errorf("obor: %s: %v", path, err)
	}
	sort.Strings(warnings)
	return s, warnings, rev, nil
}

// AbsentRev is the revision of no file: the base a save names when the read it builds on found no
// settings file.
const AbsentRev = "absent"

// ErrConflict is a save whose base is not the file's current revision: the file changed since the
// read base names (another tab, the lead or a hand edit).
var ErrConflict = errors.New("the settings file changed since it was read")

// ErrInvalid is a save Validate refuses: the proposed document is not one the file takes.
var ErrInvalid = errors.New("invalid settings")

// saveWait bounds a save's wait for the settings lock: a web write, never a wait for minutes.
const saveWait = 10 * time.Second

// Save writes s to the settings file for env, whole and sparse (version 1 written in), and returns
// the new file's revision (config.Rev of its bytes). Under a bounded project.NewLock on the sibling
// settings.json.lock it reads the file fresh: base must be that read's revision (config.Rev's form,
// or AbsentRev for no file), or the save is ErrConflict and nothing is written. A document Validate
// refuses is ErrInvalid, also unwritten. The write is project.WritePrivate (0600, temp and rename);
// a final symlink at the settings path is refused, never written through or replaced.
func Save(env project.Env, base string, s Settings) (string, error) {
	path, err := Path(env)
	if err != nil {
		return "", err
	}
	lock := project.NewLock(path + ".lock")
	lock.Output = io.Discard
	ctx, cancel := context.WithTimeout(context.Background(), saveWait)
	defer cancel()
	if err := lock.Wait(ctx, saveWait); err != nil {
		return "", fmt.Errorf("obor: cannot save %s: %v", path, err)
	}
	defer lock.Unlock()
	b, err := os.ReadFile(path)
	cur := AbsentRev
	switch {
	case err == nil:
		cur = config.Rev(b)
	case errors.Is(err, os.ErrNotExist):
	default:
		return "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	if base != cur {
		return "", fmt.Errorf("%w (base %s, file %s)", ErrConflict, base, cur)
	}
	if err := Validate(s); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("obor: %s is a symlink: refusing to write the settings file through a link", path)
	}
	doc := s
	version := 1
	doc.Version = &version
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", fmt.Errorf("obor: cannot marshal the settings: %v", err)
	}
	out = append(out, '\n')
	if err := project.WritePrivate(path, out); err != nil {
		return "", fmt.Errorf("obor: cannot write %s: %v", path, err)
	}
	return config.Rev(out), nil
}

// Validate is whether s is a document the settings file takes, as Load reads one: version 1 (absent
// is 1), every kind name a known kind, a wait_delay in 0..3600, a click "terminal" or "web", quiet
// clocks that parse and differ, a project mute "on" or an RFC 3339 time, and no empty project name.
// Its error names the key.
func Validate(s Settings) error {
	if s.Version != nil && *s.Version != 1 {
		return fmt.Errorf("version %d (only version 1 is supported)", *s.Version)
	}
	n := s.Notifications
	if err := validateKinds("notifications.kinds", n.Kinds); err != nil {
		return err
	}
	if n.WaitDelay != nil && (*n.WaitDelay < 0 || *n.WaitDelay > 3600) {
		return fmt.Errorf("notifications.wait_delay %d out of range 0..3600", *n.WaitDelay)
	}
	if n.Click != "" && n.Click != ClickTerminal && n.Click != ClickWeb {
		return fmt.Errorf("notifications.click %q is neither %q nor %q", n.Click, ClickTerminal, ClickWeb)
	}
	if n.Quiet != nil {
		if _, _, ok := config.ParseClock(n.Quiet.From); !ok {
			return fmt.Errorf("notifications.quiet.from %q is not a HH:MM time", n.Quiet.From)
		}
		if _, _, ok := config.ParseClock(n.Quiet.To); !ok {
			return fmt.Errorf("notifications.quiet.to %q is not a HH:MM time", n.Quiet.To)
		}
		if n.Quiet.From == n.Quiet.To {
			return fmt.Errorf("notifications.quiet.from and notifications.quiet.to must differ (both %q)", n.Quiet.From)
		}
	}
	names := make([]string, 0, len(n.Projects))
	for name := range n.Projects {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if name == "" {
			return errors.New("notifications.projects: a project name is empty")
		}
		at := "notifications.projects." + name
		p := n.Projects[name]
		if err := validateKinds(at+".kinds", p.Kinds); err != nil {
			return err
		}
		if p.Mute != "" && p.Mute != "on" {
			if _, err := time.Parse(time.RFC3339, p.Mute); err != nil {
				return fmt.Errorf("%s.mute %q is neither \"on\" nor an RFC 3339 time", at, p.Mute)
			}
		}
	}
	return nil
}

// validateKinds is whether every key of kinds is a known kind.
func validateKinds(at string, kinds map[osnotify.Kind]bool) error {
	for kind := range kinds {
		if !kind.Valid() {
			return fmt.Errorf("%s: %q is not a known notification kind", at, string(kind))
		}
	}
	return nil
}

// Defaults is the machine policy Decide applies when the file sets nothing: every kind on except
// idle and lead_asks, the lead handling needs-yous, a 60 second wait delay, a click opening the
// terminal. As a sparse document it can stand beside a file's own values. The kinds, the lead rule,
// the delay and the click are read through kindOn, leadHandlesNeeds, Delay and Click over the zero
// settings, so the defaults cannot drift from the decision.
func Defaults() Settings {
	version := 1
	delay := int(Delay(Settings{}) / time.Second)
	handles := leadHandlesNeeds(Settings{})
	kinds := make(map[osnotify.Kind]bool, len(osnotify.Kinds()))
	for _, kind := range osnotify.Kinds() {
		kinds[kind] = kindOn(Settings{}, "", kind)
	}
	return Settings{
		Version: &version,
		Notifications: Notifications{
			Kinds:            kinds,
			LeadHandlesNeeds: &handles,
			WaitDelay:        &delay,
			Click:            Click(Settings{}),
		},
	}
}

// KindOn is whether kind shows for project in s: the project's explicit value, else the machine's,
// else the kind's default. It is Decide's kind rule, for a reader that presents effective values.
func KindOn(s Settings, project string, kind osnotify.Kind) bool { return kindOn(s, project, kind) }

// Muted is project's mute in s at now: muted reports whether it holds now, until its end in Unix
// seconds (0: no expiry, an indefinite "on" mute, or not muted).
func Muted(s Settings, project string, now time.Time) (bool, int64) {
	p, ok := s.Notifications.Projects[project]
	if !ok {
		return false, 0
	}
	if p.Mute == "on" {
		return true, 0
	}
	until, err := time.Parse(time.RFC3339, p.Mute)
	if err != nil || !now.Before(until) {
		return false, 0
	}
	return true, until.Unix()
}

// unknown is the warning for a dropped key at its dotted path.
func unknown(at string) string { return fmt.Sprintf("unknown key %q ignored", at) }

// parseNotifications decodes one notifications object.
func parseNotifications(path string, raw json.RawMessage, warnings *[]string) (Notifications, error) {
	var n Notifications
	ms, err := members(path, "notifications", raw)
	if err != nil {
		return Notifications{}, err
	}
	for key, v := range ms {
		switch key {
		case "kinds":
			kinds, err := parseKinds(path, "notifications.kinds", v, warnings)
			if err != nil {
				return Notifications{}, err
			}
			n.Kinds = kinds
		case "lead_handles_needs":
			var handles *bool
			if err := strict(v, &handles); err != nil {
				return Notifications{}, typeErr(path, "notifications.lead_handles_needs", err)
			}
			n.LeadHandlesNeeds = handles
		case "wait_delay":
			var delay *int
			if err := strict(v, &delay); err != nil {
				return Notifications{}, typeErr(path, "notifications.wait_delay", err)
			}
			n.WaitDelay = delay
		case "click":
			var click *string
			if err := strict(v, &click); err != nil {
				return Notifications{}, typeErr(path, "notifications.click", err)
			}
			if click != nil {
				n.Click = *click
			}
		case "quiet":
			if string(bytes.TrimSpace(v)) == "null" {
				continue
			}
			q, err := parseQuiet(path, v, warnings)
			if err != nil {
				return Notifications{}, err
			}
			n.Quiet = q
		case "projects":
			ps, err := parseProjects(path, v, warnings)
			if err != nil {
				return Notifications{}, err
			}
			n.Projects = ps
		default:
			*warnings = append(*warnings, unknown("notifications."+key))
		}
	}
	return n, nil
}

// parseQuiet decodes one quiet object (its clocks' values are Validate's check).
func parseQuiet(path string, raw json.RawMessage, warnings *[]string) (*Quiet, error) {
	q := &Quiet{}
	ms, err := members(path, "notifications.quiet", raw)
	if err != nil {
		return nil, err
	}
	for key, v := range ms {
		switch key {
		case "enabled":
			var enabled *bool
			if err := strict(v, &enabled); err != nil {
				return nil, typeErr(path, "notifications.quiet.enabled", err)
			}
			q.Enabled = enabled
		case "from":
			if err := strict(v, &q.From); err != nil {
				return nil, typeErr(path, "notifications.quiet.from", err)
			}
		case "to":
			if err := strict(v, &q.To); err != nil {
				return nil, typeErr(path, "notifications.quiet.to", err)
			}
		default:
			*warnings = append(*warnings, unknown("notifications.quiet."+key))
		}
	}
	return q, nil
}

// parseProjects decodes the projects object.
func parseProjects(path string, raw json.RawMessage, warnings *[]string) (map[string]Project, error) {
	var out map[string]Project
	ms, err := members(path, "notifications.projects", raw)
	if err != nil {
		return nil, err
	}
	for name, v := range ms {
		at := "notifications.projects." + name
		entry, err := parseProject(path, at, v, warnings)
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = map[string]Project{}
		}
		out[name] = entry
	}
	return out, nil
}

// parseProject decodes one project's object (its mute's value is Validate's check).
func parseProject(path, at string, raw json.RawMessage, warnings *[]string) (Project, error) {
	var p Project
	ms, err := members(path, at, raw)
	if err != nil {
		return Project{}, err
	}
	for key, v := range ms {
		switch key {
		case "mute":
			if err := strict(v, &p.Mute); err != nil {
				return Project{}, typeErr(path, at+".mute", err)
			}
		case "kinds":
			kinds, err := parseKinds(path, at+".kinds", v, warnings)
			if err != nil {
				return Project{}, err
			}
			p.Kinds = kinds
		default:
			*warnings = append(*warnings, unknown(at+"."+key))
		}
	}
	return p, nil
}

// parseKinds decodes one kinds object at prefix. An unknown kind name is a warning and is dropped.
func parseKinds(path, prefix string, raw json.RawMessage, warnings *[]string) (map[osnotify.Kind]bool, error) {
	var out map[osnotify.Kind]bool
	ms, err := members(path, prefix, raw)
	if err != nil {
		return nil, err
	}
	for name, v := range ms {
		kind := osnotify.Kind(name)
		if !kind.Valid() {
			*warnings = append(*warnings, unknown(prefix+"."+name))
			continue
		}
		var on bool
		if err := strict(v, &on); err != nil {
			return nil, typeErr(path, prefix+"."+name, err)
		}
		if out == nil {
			out = map[osnotify.Kind]bool{}
		}
		out[kind] = on
	}
	return out, nil
}

// members is raw as an object's members (null is no members); a non-object is a type error at key.
func members(path, key string, raw json.RawMessage) (map[string]json.RawMessage, error) {
	if string(bytes.TrimSpace(raw)) == "null" {
		return nil, nil
	}
	var ms map[string]json.RawMessage
	if err := strict(raw, &ms); err != nil {
		return nil, typeErr(path, key, err)
	}
	return ms, nil
}

// typeErr names a decode failure at path's key, without encoding/json's prefix.
func typeErr(path, key string, err error) error {
	msg := strings.TrimPrefix(err.Error(), "json: ")
	if key == "" {
		return fmt.Errorf("obor: %s: %s", path, msg)
	}
	return fmt.Errorf("obor: %s: %s: %s", path, key, msg)
}

// strict decodes one JSON value into v.
func strict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data after the JSON value")
	}
	return nil
}

// Outcome is Decide's answer for one note.
type Outcome string

// The outcomes: shown, or not shown — dropped (the kind is off, or the project is muted) or held
// (quiet hours; at a period's end the morning summary lists what is still in force then).
const (
	OutcomeShown   Outcome = "shown"
	OutcomeDropped Outcome = "dropped"
	OutcomeHeld    Outcome = "held"
)

// Eligible is whether a note of kind for project may show apart from quiet hours: its kind on
// for this project, the project not muted now, and not a needs_you the lead handles (the lead
// running, leadRuns, while lead_handles_needs is on). It is Decide's first step, and the one
// eligibility the quiet hours' morning summary applies to each of its items (the summary is
// what quiet hours end in, so the quiet step is the only one it does not apply).
func Eligible(s Settings, project string, kind osnotify.Kind, now time.Time, leadRuns bool) bool {
	ok, _ := eligible(s, project, kind, now, leadRuns)
	return ok
}

// eligible is Eligible with Decide's reason for a note that may not show ("off in settings",
// "muted", "the lead handles it"; "" when eligible).
func eligible(s Settings, project string, kind osnotify.Kind, now time.Time, leadRuns bool) (bool, string) {
	if !kindOn(s, project, kind) {
		return false, "off in settings"
	}
	if mutedAt(s, project, now) {
		return false, "muted"
	}
	if kind == osnotify.KindNeedsYou && leadRuns && leadHandlesNeeds(s) {
		return false, "the lead handles it"
	}
	return true, ""
}

// Decide is the one decision at the moment a note would go: ineligible (Eligible) drops it;
// quiet hours now hold an eligible note, except a restart_failed note, which goes through quiet
// hours (it has no morning recap), and an internet_open one, which does not wait for the morning;
// otherwise it shows. The returned reason is the log line for
// a note that does not show ("off in settings", "muted", "the lead handles it", "quiet hours";
// "" when shown). A project with no entry uses the machine's kinds only. dialog, lead_asks,
// restart_failed, terminal_gone, internet_open and plugin are unaffected by the lead check. An
// internet_open and a plugin note are the machine's, of no project (project "").
func Decide(s Settings, project string, kind osnotify.Kind, now time.Time, leadRuns bool) (Outcome, string) {
	if ok, reason := eligible(s, project, kind, now, leadRuns); !ok {
		return OutcomeDropped, reason
	}
	if on, _, _ := QuietAt(s, now); on && kind != osnotify.KindRestartFailed && kind != osnotify.KindInternetOpen {
		return OutcomeHeld, "quiet hours"
	}
	return OutcomeShown, ""
}

// The values of notifications.click: what a click on a desktop note opens on macOS.
const (
	ClickTerminal = "terminal" // the target's pane in its terminal, obor web when it cannot be focused
	ClickWeb      = "web"      // obor web's page of the target
)

// Click is notifications.click: ClickTerminal or ClickWeb (absent: ClickTerminal).
func Click(s Settings) string {
	if s.Notifications.Click == "" {
		return ClickTerminal
	}
	return s.Notifications.Click
}

// leadHandlesNeeds is notifications.lead_handles_needs (absent: true).
func leadHandlesNeeds(s Settings) bool {
	return s.Notifications.LeadHandlesNeeds == nil || *s.Notifications.LeadHandlesNeeds
}

// defaultWaitDelay is wait_delay when the file does not set it.
const defaultWaitDelay = 60 * time.Second

// Delay is notifications.wait_delay as a duration: how long a dialog or lead-asks wait lasts before
// its note goes (absent: 60 seconds).
func Delay(s Settings) time.Duration {
	if s.Notifications.WaitDelay == nil {
		return defaultWaitDelay
	}
	return time.Duration(*s.Notifications.WaitDelay) * time.Second
}

// kindOn is whether kind shows for project: the project's explicit value, else the machine's, else
// the kind's default (on, except idle and lead_asks, which are off unless set).
func kindOn(s Settings, project string, kind osnotify.Kind) bool {
	if p, ok := s.Notifications.Projects[project]; ok {
		if on, ok := p.Kinds[kind]; ok {
			return on
		}
	}
	if on, ok := s.Notifications.Kinds[kind]; ok {
		return on
	}
	return kind != osnotify.KindIdle && kind != osnotify.KindLeadAsks
}

// mutedAt is whether project is muted at now, through Muted (its end is not needed here).
func mutedAt(s Settings, project string, now time.Time) bool {
	muted, _ := Muted(s, project, now)
	return muted
}

// QuietAt is the quiet period at now, in now's location: on reports whether now is in [start, end),
// and start and end bound the period now is in. Off reports the next period's start and end. No
// quiet object, a disabled one, equal or unparsable clocks: off with zero start and end.
//
// A period starts each day at From and ends at To; a To before From crosses midnight (the period
// starting today ends tomorrow). From and To are wall times resolved in now's location (see
// resolveWall): on a spring-forward day a wall time in the gap resolves to the transition instant,
// the first instant at or after it; on a fall-back day an ambiguous wall time resolves to its first
// occurrence. Membership is by instant, so a period is one continuous interval across a transition.
func QuietAt(s Settings, now time.Time) (on bool, start, end time.Time) {
	q := s.Notifications.Quiet
	if q == nil || q.Enabled != nil && !*q.Enabled {
		return false, time.Time{}, time.Time{}
	}
	fh, fm, fok := config.ParseClock(q.From)
	th, tm, tok := config.ParseClock(q.To)
	if !fok || !tok || fh*60+fm == th*60+tm {
		return false, time.Time{}, time.Time{}
	}
	loc := now.Location()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var nextStart, nextEnd time.Time
	for _, offset := range []int{-1, 0, 1} {
		d := day.AddDate(0, 0, offset)
		st := resolveWall(d, fh, fm, loc)
		endDay := d
		if th*60+tm < fh*60+fm {
			endDay = d.AddDate(0, 0, 1)
		}
		en := resolveWall(endDay, th, tm, loc)
		if !en.After(st) {
			continue // a period the gap swallowed whole: no instant is in it
		}
		if !now.Before(st) && now.Before(en) {
			return true, st, en
		}
		if st.After(now) && (nextStart.IsZero() || st.Before(nextStart)) {
			nextStart, nextEnd = st, en
		}
	}
	return false, nextStart, nextEnd
}

// resolveWall is the instant of the wall time hh:mm on day d in loc. A wall time that occurs twice
// (a fall-back hour) resolves to its earliest matching instant, its first occurrence: time.Date
// picks an occurrence of its own, and in some zones the second. A wall time in a spring-forward
// gap occurs never: it resolves to the transition instant, the first instant whose wall time is at
// or after it (found by searching the seconds before time.Date's shifted answer).
func resolveWall(day time.Time, hh, mm int, loc *time.Location) time.Time {
	target := wallKey(day.Year(), day.Month(), day.Day(), hh, mm, 0)
	asUTC := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, time.UTC)
	// An instant showing this wall time is asUTC shifted back by the zone offset at that instant.
	// The offsets the zone takes in the two days around the wall time (sampled hourly) therefore
	// give every candidate: keep the earliest candidate that shows the wall time. No candidate
	// shows it exactly when the wall time is in a gap.
	seen := map[int]bool{}
	var first time.Time
	for h := -48; h <= 48; h++ {
		_, off := asUTC.Add(time.Duration(h) * time.Hour).In(loc).Zone()
		if seen[off] {
			continue
		}
		seen[off] = true
		cand := asUTC.Add(-time.Duration(off) * time.Second).In(loc)
		if wallKeyOf(cand) == target && (first.IsZero() || cand.Before(first)) {
			first = cand
		}
	}
	if !first.IsZero() {
		return first
	}
	c := time.Date(day.Year(), day.Month(), day.Day(), hh, mm, 0, 0, loc)
	lo, hi := c.Add(-4*time.Hour).Unix(), c.Add(4*time.Hour).Unix()
	for lo < hi {
		mid := lo + (hi-lo)/2
		if wallKeyOf(time.Unix(mid, 0).In(loc)) >= target {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return time.Unix(hi, 0).In(loc)
}

// wallKeyOf is t's wall time in its location as one increasing number.
func wallKeyOf(t time.Time) int64 {
	return wallKey(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second())
}

// wallKey packs a wall date and time of day into one increasing number.
func wallKey(y int, m time.Month, d, hh, mm, ss int) int64 {
	v := int64(y)
	v = v*100 + int64(m)
	v = v*100 + int64(d)
	v = v*100 + int64(hh)
	v = v*100 + int64(mm)
	return v*100 + int64(ss)
}
