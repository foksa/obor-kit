package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/config"
	"obor/internal/project"
)

// The plugin states, as docs/ui/plugins.md ("States") names them and as state.json stores them.
const (
	StateRunning       = "running"
	StateRestarting    = "restarting"
	StateStopping      = "stopping"
	StateDisabled      = "disabled"
	StateNeedsSettings = "needs settings"
	StateCannotStart   = "cannot start"
	StateFailing       = "failing"
	StateChangedOnDisk = "changed on disk"
)

// The state file's bounds.
const (
	maxStateLen    = 100
	maxReasonLen   = 1000
	maxPIDStartLen = 128
	maxLastLineLen = 1000
	maxWebURLLen   = 2048
	maxPATHLen     = 8192
	maxMembers     = 64
)

// ValidState reports whether state is one of the plugin states.
func ValidState(state string) bool {
	switch state {
	case StateRunning, StateRestarting, StateStopping, StateDisabled,
		StateNeedsSettings, StateCannotStart, StateFailing, StateChangedOnDisk:
		return true
	}
	return false
}

// NeedsOwner reports whether a plugin in p waits for its owner: it is on, and its state ends by their hand.
func (p PluginState) NeedsOwner(enabled bool) bool {
	switch p.State {
	case StateNeedsSettings, StateCannotStart, StateFailing, StateChangedOnDisk:
		return enabled
	}
	return false
}

// What a save of a plugin's settings makes the supervisor do, as OnSave says it.
const (
	OnSaveStart   = "start"
	OnSaveRestart = "restart"
)

// OnSave is what a save of the settings does to a plugin in p: "" for one that is off.
func (p PluginState) OnSave(enabled bool) string {
	switch {
	case !enabled:
		return ""
	case p.State == StateNeedsSettings:
		return OnSaveStart
	}
	return OnSaveRestart
}

// PluginState is what the supervisor last saw of one plugin.
type PluginState struct {
	PID       int       `json:"pid,omitempty"`
	PIDStart  string    `json:"pid_start,omitempty"`
	PGID      int       `json:"pgid,omitempty"`
	Since     time.Time `json:"since,omitzero"`
	State     string    `json:"state,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Restarts  int       `json:"restarts,omitempty"`
	LastExit  *Exit     `json:"last_exit,omitempty"`
	NextStart time.Time `json:"next_start,omitzero"`
	LastLine  string    `json:"last_line,omitempty"`
	// Members are processes of the group besides its leader. A leader can end before its children do, and then one of
	// them still proves that the group is the plugin's.
	Members []Member `json:"members,omitempty"`
}

// Member is one process of a plugin's group: its pid and start time.
type Member struct {
	PID   int    `json:"pid"`
	Start string `json:"start"`
}

// Exit is a plugin process's last exit and when it happened.
type Exit struct {
	Code   int       `json:"code"`
	Signal string    `json:"signal,omitempty"`
	At     time.Time `json:"at,omitzero"`
}

// State is ~/.obor/plugins/state.json, version 1, keyed by plugin name.
type State struct {
	Version *int                   `json:"version,omitempty"`
	Plugins map[string]PluginState `json:"plugins,omitempty"`
	// WebURL is the last known OBOR_WEB_URL, "" while there is none: it stays when Tailscale cannot be asked.
	WebURL string `json:"web_url,omitempty"`
	// Path is the PATH the supervisor had at its start: the directories a plugin's programs are looked up on, even
	// from a terminal with another PATH.
	Path string `json:"path,omitempty"`
	// Noted is the state (one of noteState's) that each plugin's owner note tells of, while there is one.
	Noted map[string]string `json:"noted,omitempty"`
}

// Shown is the listed plugin e's state as the Settings page shows it: what the supervisor recorded, or what
// follows from the list where the supervisor has not acted on it yet. manifestErr is why e's manifest does not load.
func (s State) Shown(env project.Env, e Entry, manifestErr error) PluginState {
	p, recorded := s.Plugins[e.Name]
	switch {
	case e.Removing, !e.Enabled && p.PID > 0:
		return PluginState{State: StateStopping}
	case !e.Enabled:
		return PluginState{State: StateDisabled}
	case !recorded && manifestErr != nil:
		if root, err := EntryRoot(env, e); err == nil {
			if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
				return PluginState{State: StateCannotStart, Reason: NoDirectoryReason()}
			}
		}
		return PluginState{State: StateCannotStart, Reason: ManifestReason(manifestErr)}
	case !recorded || p.State == StateDisabled:
		return PluginState{State: StateRestarting}
	}
	return p
}

// Describe is the state's word and its reason line as the CLI and obor web show them at now: one place
// for the wording, so both say the same. A state's reason is empty when it shows none.
func (p PluginState) Describe(now time.Time) (state, reason string) {
	switch p.State {
	case StateRunning:
		return StateRunning, p.runningReason(now)
	case StateRestarting:
		return StateRestarting, p.restartingReason(now)
	case StateStopping:
		return StateStopping, ""
	case StateDisabled:
		return StateDisabled, ""
	case StateNeedsSettings:
		return StateNeedsSettings, p.Reason
	case StateCannotStart:
		return StateCannotStart, p.Reason
	case StateFailing:
		return StateFailing, p.failingReason(now)
	case StateChangedOnDisk:
		return StateChangedOnDisk, p.Reason
	}
	return p.State, p.Reason
}

// runningReason is "since 08:02 today", with the restarts count when any.
func (p PluginState) runningReason(now time.Time) string {
	var parts []string
	if !p.Since.IsZero() {
		parts = append(parts, "since "+sinceText(p.Since, now))
	}
	if p.Restarts > 0 {
		parts = append(parts, restartsText(p.Restarts))
	}
	if len(parts) == 0 {
		return p.Reason
	}
	return strings.Join(parts, " · ")
}

// restartingReason is "exit 1 at 12:41:07 · starts again in 8 s", or "starting" before a first start.
func (p PluginState) restartingReason(now time.Time) string {
	if p.LastExit == nil {
		return "starting"
	}
	first := exitText(p.LastExit)
	if !p.LastExit.At.IsZero() {
		first += " at " + p.LastExit.At.In(now.Location()).Format("15:04:05")
	}
	if !p.NextStart.IsZero() {
		if secs := secondsUntil(p.NextStart, now); secs > 0 {
			first += fmt.Sprintf(" · starts again in %d s", secs)
		} else {
			first += " · starting now"
		}
	}
	return first
}

// failingReason is "exit 1, 7 restarts · tries again every 60 s".
func (p PluginState) failingReason(now time.Time) string {
	var parts []string
	var exited, restarted []string
	if p.LastExit != nil {
		exited = append(exited, exitText(p.LastExit))
	}
	if p.Restarts > 0 {
		restarted = append(restarted, restartsText(p.Restarts))
	}
	if len(exited) > 0 || len(restarted) > 0 {
		parts = append(parts, strings.Join(append(exited, restarted...), ", "))
	}
	interval := 60
	if p.LastExit != nil && !p.LastExit.At.IsZero() && !p.NextStart.IsZero() {
		if d := int(p.NextStart.Sub(p.LastExit.At).Round(time.Second) / time.Second); d > 0 {
			interval = d
		}
	}
	parts = append(parts, fmt.Sprintf("tries again every %d s", interval))
	return strings.Join(parts, " · ")
}

// sinceText is t's clock as a day relative to now: "08:02 today", "22:10 yesterday", else "2026-12-16 22:10".
func sinceText(t, now time.Time) string {
	t = t.In(now.Location())
	td := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	nd := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch int(nd.Sub(td).Hours() / 24) {
	case 0:
		return t.Format("15:04") + " today"
	case 1:
		return t.Format("15:04") + " yesterday"
	}
	return t.Format("2006-01-02 15:04")
}

// exitText is an exit as its reason words it: "exit 1" or "signal SIGTERM".
func exitText(e *Exit) string {
	if e.Signal != "" {
		return "signal " + Clean(e.Signal)
	}
	return fmt.Sprintf("exit %d", e.Code)
}

// restartsText is a restart count: "1 restart", "7 restarts".
func restartsText(n int) string {
	if n == 1 {
		return "1 restart"
	}
	return fmt.Sprintf("%d restarts", n)
}

// secondsUntil is the whole seconds from now to next, rounded up; 0 when next is not after now.
func secondsUntil(next, now time.Time) int {
	d := next.Sub(now)
	if d <= 0 {
		return 0
	}
	secs := int(d / time.Second)
	if d%time.Second != 0 {
		secs++
	}
	return secs
}

// NeedsSettingsReason words the settings that block a start from their titles: one "Chat id is not set",
// two "Bot token and Chat id are not set", three or more "Bot token, Chat id and one more".
func NeedsSettingsReason(titles []string) string {
	list, n := titleList(titles)
	switch n {
	case 1:
		return list + " is not set"
	case 2:
		return list + " are not set"
	}
	return list
}

// RefusedSettingsReason words the settings whose stored value is not one they take from their titles: "the stored value
// does not fit, enter it again: Chat id".
func RefusedSettingsReason(titles []string) string {
	list, n := titleList(titles)
	if n == 1 {
		return "the stored value does not fit, enter it again: " + list
	}
	return "the stored values do not fit, enter them again: " + list
}

// SettingsFormReason is a settings.json in a form this obor does not read: another version, or none.
func SettingsFormReason() string {
	return "its " + SettingsFile + " is not in the form this obor reads: enter the settings again"
}

// titleList is titles as a reason lists them, "A", "A and B", "A, B and one more" or "A, B and 2 more", and how many
// they are. One that shows nothing is left out.
func titleList(titles []string) (list string, n int) {
	clean := make([]string, 0, len(titles))
	for _, t := range titles {
		if t = Clean(t); t != "" {
			clean = append(clean, t)
		}
	}
	switch len(clean) {
	case 0:
		return "", 0
	case 1:
		return clean[0], 1
	case 2:
		return clean[0] + " and " + clean[1], 2
	case 3:
		return clean[0] + ", " + clean[1] + " and one more", 3
	}
	return fmt.Sprintf("%s, %s and %d more", clean[0], clean[1], len(clean)-2), len(clean)
}

// Whose PATH a program is looked for on, as MissingProgramReason words it.
const (
	WebPath      = "obor web's PATH"
	TerminalPath = "this terminal's PATH"
)

// MissingProgramReason is "bun is not on obor web's PATH", path naming whose it is.
func MissingProgramReason(program, path string) string {
	return Clean(program) + " is not on " + path
}

// noRecordedPath says why the terminal's PATH is checked: obor web has not run yet.
const noRecordedPath = "no PATH is recorded yet: obor web has not run"

// TerminalPathNotice is the line plugin commands print before asking when obor web has recorded no PATH: the
// programs were checked on this terminal's PATH. "" when a PATH is recorded.
func TerminalPathNotice(recorded bool) string {
	if recorded {
		return ""
	}
	return noRecordedPath + ", so the programs were checked on " + TerminalPath
}

// NoProgramReason is "its program ./main is not there or cannot be run", for a command that names a path.
func NoProgramReason(program string) string {
	return "its program " + Clean(program) + " is not there or cannot be run"
}

// StartErrorReason is "it did not start: <error> · tries again every 60 s".
func StartErrorReason(err error) string {
	return "it did not start: " + Clean(err.Error()) + " · tries again every 60 s"
}

// OtherNameReason is a manifest that names another plugin than the list does.
func OtherNameReason(manifest, list string) string {
	return fmt.Sprintf("obor-plugin.json names the plugin %s, the list names it %s", Clean(manifest), Clean(list))
}

// OborVersionReason is "it needs obor 0.66.0 or later; this is 0.64.0".
func OborVersionReason(need, have string) string {
	return fmt.Sprintf("it needs obor %s or later; this is %s", Clean(need), Clean(have))
}

// PlatformReason is "it runs only on darwin and linux; this is windows".
func PlatformReason(platforms []string, platform string) string {
	clean := make([]string, 0, len(platforms))
	for _, p := range platforms {
		clean = append(clean, Clean(p))
	}
	var list string
	switch len(clean) {
	case 0:
		list = "another platform"
	case 1:
		list = clean[0]
	default:
		list = strings.Join(clean[:len(clean)-1], ", ") + " and " + clean[len(clean)-1]
	}
	return fmt.Sprintf("it runs only on %s; this is %s", list, Clean(platform))
}

// APIReason is "it needs plugin api 2; this obor speaks api 1".
func APIReason(need, have int) string {
	return fmt.Sprintf("it needs plugin api %d; this obor speaks api %d", need, have)
}

// NoDirectoryReason is "its directory is not there".
func NoDirectoryReason() string { return "its directory is not there" }

// ManifestLoadReason is "obor-plugin.json does not load: <error>".
func ManifestLoadReason(err error) string {
	if err == nil {
		return "obor-plugin.json does not load"
	}
	return "obor-plugin.json does not load: " + Clean(err.Error())
}

// ChangedOnDiskReason is "3 files differ from 3f9c2ab · not started".
func ChangedOnDiskReason(files int, commit string) string {
	word := "files differ"
	if files == 1 {
		word = "file differs"
	}
	return fmt.Sprintf("%d %s from %s · not started", files, word, reasonCommit(commit))
}

// UnreadableCommitReason is "its commit 3f9c2ab cannot be read · not started": nothing tells whether its files are it.
func UnreadableCommitReason(commit string) string {
	return "its commit " + reasonCommit(commit) + " cannot be read · not started"
}

// reasonCommit is a commit as a reason shows it: its first 7 characters.
func reasonCommit(commit string) string {
	if len(commit) > 7 {
		commit = commit[:7]
	}
	return Clean(commit)
}

// ReadState reads the plugin state file: a missing file is the zero State and AbsentRev; the returned rev is
// config.Rev of the bytes parsed.
func ReadState(env project.Env) (State, string, error) {
	path, err := StatePath(env)
	if err != nil {
		return State{}, "", err
	}
	s, rev, err := readStateFile(path)
	if err != nil {
		return State{}, "", err
	}
	return s, rev, nil
}

// LoadState is ReadState without its revision.
func LoadState(env project.Env) (State, error) {
	s, _, err := ReadState(env)
	return s, err
}

// StartPath is the PATH plugin start checks use: the PATH the supervisor recorded in state.json at its start, or
// this terminal's PATH when none is recorded (recorded false: obor web has not run yet). err is a
// state file that does not load.
func StartPath(env project.Env) (path string, recorded bool, err error) {
	st, _, err := ReadState(env)
	if err != nil {
		return "", false, err
	}
	if st.Path != "" {
		return st.Path, true, nil
	}
	return env.Get("PATH"), false, nil
}

// SaveState writes s to the plugin state file under a bounded lock, checking base against its fresh revision
// (ErrConflict) and validating s (ErrInvalid), atomically (0600 in a 0700 directory), refusing a final symlink. It
// returns the new file's revision.
func SaveState(env project.Env, base string, s State) (string, error) {
	path, err := StatePath(env)
	if err != nil {
		return "", err
	}
	if err := ensurePrivateDir(filepath.Dir(path)); err != nil {
		return "", fmt.Errorf("obor: cannot prepare %s: %v", filepath.Dir(path), err)
	}
	lock, err := lockFile(path)
	if err != nil {
		return "", err
	}
	defer lock.Unlock()
	if err := checkBase(path, base); err != nil {
		return "", err
	}
	if err := ValidateState(s); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	doc := s
	version := 1
	doc.Version = &version
	out, err := marshalDoc(doc)
	if err != nil {
		return "", fmt.Errorf("obor: cannot encode the plugin state: %v", err)
	}
	if err := refuseSymlink(path); err != nil {
		return "", err
	}
	if err := writePrivate(path, out); err != nil {
		return "", fmt.Errorf("obor: cannot write %s: %v", path, err)
	}
	return config.Rev(out), nil
}

// ValidateState checks s: version 1 (absent is 1), every plugin name valid, its state one of the plugin states,
// pids and restarts not negative, its strings in bounds, and each note about a state that has one.
func ValidateState(s State) error {
	if s.Version != nil && *s.Version != 1 {
		return fmt.Errorf("version %d (only version 1 is supported)", *s.Version)
	}
	if err := checkText(s.WebURL, "web_url", maxWebURLLen); err != nil {
		return err
	}
	if err := checkText(s.Path, "path", maxPATHLen); err != nil {
		return err
	}
	for name, state := range s.Noted {
		if !ValidName(name) || !noteState(state) {
			return fmt.Errorf("noted.%s: %q is not a state with a note", name, state)
		}
	}
	for name, p := range s.Plugins {
		at := "plugins." + name
		if !ValidName(name) {
			return fmt.Errorf("%s: invalid plugin name", at)
		}
		if p.PID < 0 {
			return fmt.Errorf("%s.pid %d is negative", at, p.PID)
		}
		if p.PGID < 0 {
			return fmt.Errorf("%s.pgid %d is negative", at, p.PGID)
		}
		if p.Restarts < 0 {
			return fmt.Errorf("%s.restarts %d is negative", at, p.Restarts)
		}
		if !ValidState(p.State) {
			return fmt.Errorf("%s.state %q is not a plugin state", at, p.State)
		}
		if err := checkText(p.PIDStart, at+".pid_start", maxPIDStartLen); err != nil {
			return err
		}
		if err := checkText(p.Reason, at+".reason", maxReasonLen); err != nil {
			return err
		}
		if err := checkText(p.LastLine, at+".last_line", maxLastLineLen); err != nil {
			return err
		}
		if len(p.Members) > maxMembers {
			return fmt.Errorf("%s.members: more than %d", at, maxMembers)
		}
		for i, m := range p.Members {
			if m.PID <= 0 {
				return fmt.Errorf("%s.members[%d].pid %d is not a pid", at, i, m.PID)
			}
			if err := checkText(m.Start, fmt.Sprintf("%s.members[%d].start", at, i), maxPIDStartLen); err != nil {
				return err
			}
		}
		if p.LastExit != nil {
			if err := checkText(p.LastExit.Signal, at+".last_exit.signal", 64); err != nil {
				return err
			}
		}
	}
	return nil
}

// readStateFile reads and validates the state at path.
func readStateFile(path string) (State, string, error) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return State{}, AbsentRev, nil
	case err != nil:
		return State{}, "", fmt.Errorf("obor: cannot read %s: %v", path, err)
	}
	rev := config.Rev(b)
	if !bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) || !json.Valid(b) {
		return State{}, rev, fmt.Errorf("obor: %s is not a JSON object", path)
	}
	var s State
	if err := decodeStrict(b, &s); err != nil {
		return State{}, rev, fmt.Errorf("obor: %s: %v", path, err)
	}
	if err := ValidateState(s); err != nil {
		return State{}, rev, fmt.Errorf("obor: %s: %v", path, err)
	}
	return s, rev, nil
}
