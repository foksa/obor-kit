//go:build conformance

// WW-L1 (TURN=1, informational: docs/research/console-probes-while-working.md): what a kind makes of the owner's prompt
// typed while it works, on each terminal. The agent runs a sleep turn (a shell command that touches a began file,
// sleeps wwSleep and touches an ended file, then answers WWA21); a few seconds into the sleep the row types a marker
// prompt (answer WWB42) through serve's owner-prompt path: port.Control's rule in front of the terminal's Prompt, the
// input line kept (ownerPrompt's call), and times the send. It then reads, once the turns settle, whether the marker
// was refused, lost, taken inside the running turn (steers) or run as a turn of its own after it (queued): wwVerdict.
// The row runs in the terminal tiers (TERMINAL=herdr|hc|rex), on a worker started through that terminal's own adapter.
// PASS carries a verdict as a fact; WARN is a marker lost or refused, or a probe that could not be set up (no sleep).
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/herdr"
)

const wwPlan = "docs/research/console-probes-while-working.md"

// wwSleep is the sleep turn's shell sleep: long enough that the marker lands well inside it.
const wwSleep = 40

// wwWhere is the row's code: serve's owner prompt, the rule in front of the terminal's Prompt, each terminal's Prompt.
var wwWhere = at("internal/app/ownerprompt.go", "func (a *App) ownerPromptCall") + ", " +
	at("internal/app/port/terminal.go", "func (g guarded) Prompt") + ", " + wwPlan

// wwRow is WW-L1 on the idle agent of kind in pane on term, controlled through ctl; dir is a directory the agent can
// write (its lane), read its screen or transcript (oldest first).
func wwRow(ctl port.PaneControl, kind, term, pane, dir string, read func() string) {
	ctx := context.Background()
	who := kind + " on " + term
	state := func() string {
		p, err := ctl.Pane(ctx, pane)
		if err != nil {
			return "error"
		}
		return orNone(p.Status)
	}
	if !poll(90*time.Second, func() bool { p, err := ctl.Pane(ctx, pane); return err == nil && p.Ready() }) {
		report("WARN", "WW-L1", who+": the agent is not idle before the sleep turn (status "+state()+")", wwWhere)
		return
	}
	began, ended := filepath.Join(dir, "ww-began"), filepath.Join(dir, "ww-ended")
	_ = os.Remove(began)
	_ = os.Remove(ended)
	sleepTurn := fmt.Sprintf("Run this shell command and wait for it to finish: touch %s && sleep %d && touch %s . "+
		"Then reply with only the letters WWA followed by the result of 20+1.", began, wwSleep, ended)
	if ok, err := ctl.Prompt(ctx, pane, sleepTurn, false); err != nil || !ok {
		report("WARN", "WW-L1", fmt.Sprintf("%s: the sleep turn's prompt: began %v, %v", who, ok, err), wwWhere)
		return
	}
	if !poll(90*time.Second, func() bool { return exists(began) }) {
		report("WARN", "WW-L1", fmt.Sprintf("%s: the agent did not start the sleep in 90 s (status %s); screen: %s", who,
			state(), tail(worded(read()), 4)), wwWhere)
		wwCleanup(ctl, pane)
		return
	}
	time.Sleep(4 * time.Second)
	atSend := state()
	if exists(ended) {
		atSend += ", the sleep already over"
	}

	marker := wwEcho + ". Reply with only the letters WWB followed by the result of 6*7."
	t0 := time.Now()
	into := 0.0
	if fi, err := os.Stat(began); err == nil {
		into = t0.Sub(fi.ModTime()).Seconds()
	}
	sent, err := ctl.Prompt(ctx, pane, marker, false)
	took := time.Since(t0)
	seen := wwSeen{SendErr: err, Began: sent}
	statuses := []string{atSend}
	if sent {
		// Until the marker's answer shows and the agent has been ready for 8 s (30 s after the sleep ended when it does
		// not show), or 180 s: the statuses it went through, when the marker's answer first showed and when the sleep
		// ended.
		var readySince time.Time
		poll(180*time.Second, func() bool {
			s := state()
			if s != statuses[len(statuses)-1] {
				statuses = append(statuses, s)
			}
			if seen.SleepEnd == 0 && exists(ended) {
				seen.SleepEnd = time.Since(t0)
			}
			text := read()
			if seen.MarkAt == 0 && wwAnswerB.MatchString(text) {
				seen.MarkAt = time.Since(t0)
			}
			if s != "idle" && s != "done" {
				readySince = time.Time{}
				return false
			}
			if readySince.IsZero() {
				readySince = time.Now()
			}
			ready := time.Since(readySince)
			return ready > 8*time.Second && seen.MarkAt > 0 || ready > 30*time.Second && seen.SleepEnd > 0
		})
		seen.Text = read()
	}
	verdict, why := wwVerdict(seen)
	fact := fmt.Sprintf("%s: %s (%s); the send took %.2fs, %.0fs into the %ds sleep (status %s); statuses after it: %s; "+
		"sleep ended %s, WWB42 %s after the send", who, verdict, why, took.Seconds(), into, wwSleep, atSend,
		strings.Join(statuses, " → "), since(seen.SleepEnd), since(seen.MarkAt))
	if err != nil && sent {
		fact += "; the terminal answered: " + err.Error()
	}
	fact += "; its lines: " + wwLines(seen.Text)
	switch verdict {
	case wwQueued, wwSteers:
		report("PASS", "WW-L1", fact, wwWhere)
	default:
		report("WARN", "WW-L1", fact+"; screen: "+tail(worded(read()), 4), wwWhere)
		wwCleanup(ctl, pane)
	}
}

// wwCleanup leaves the agent ready for its quit: a turn still running is interrupted, a text left in its box cleared.
func wwCleanup(ctl port.PaneControl, pane string) {
	ctx := context.Background()
	if p, err := ctl.Pane(ctx, pane); err == nil && !p.Ready() {
		_ = ctl.SendKeys(ctx, pane, port.KeyEsc)
		_ = ctl.WaitStatus(ctx, pane, []string{"idle", "done"}, 30*time.Second)
	}
	_ = ctl.SendKeys(ctx, pane, port.KeyCtrlU)
}

// wwRead is where kind's answers show: pi's session files under the terminal tiers' session dir (hcLaunch; its view
// stops following the latest message), else screen.
func wwRead(l *lab, kind string, screen func() string) func() string {
	if kind == "pi" {
		dir := filepath.Join(l.root, "pi-sessions")
		return func() string { return piSessions(dir) }
	}
	return screen
}

// wwLines is text's lines that carry a mark of the row (the prompts' and the answers', JSON lines cut around it),
// oldest first, for the fact: where the marker and the answers landed.
func wwLines(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		i := strings.Index(line, "WW")
		if i < 0 {
			continue
		}
		line = strings.TrimSpace(line[max(i-40, 0):min(i+60, len(line))])
		if len(out) == 0 || out[len(out)-1] != line {
			out = append(out, line)
		}
	}
	return orNone(strings.Join(out, " / "))
}

// worded is text without its lines that carry no letter or digit (a TUI's rules and borders) and without a TUI's key
// hint line, so a screen's last lines are what the agent said (agy's quota notice sits above its input box).
func worded(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "for shortcuts") || !strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// exists: a file is at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// since is a duration after the send for a fact ("never" for none).
func since(d time.Duration) string {
	if d == 0 {
		return "never"
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

// liveOnHerdr is the terminal tier on herdr (TERMINAL=herdr): each kind's worker started through obor's own herdr
// adapter (port.Control on herdr.Socket) in a throwaway session of its own (newLab), then WW-L1. A run without TURN=1
// has no row to run.
func liveOnHerdr(kinds []string, turn bool) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	stopped := make(chan struct{})
	go interrupt(sig, stopped, os.Stderr, os.Exit)
	defer signal.Stop(sig)
	herdrBin, err := exec.LookPath("herdr")
	if err != nil {
		report("SKIP", "WW-L1", "herdr is not installed", wwPlan)
		return
	}
	out.note("herdr " + herdrVersion(herdrBin))
	for _, kind := range kinds {
		switch {
		case kind == "herdr":
			report("SKIP", "WW-L1", "herdr is a terminal, not an agent kind: TERMINAL=herdr runs claude, codex, opencode, agy and pi", wwPlan)
			continue
		case !turn && !screenProbe() && !reflowProbe() && !fitProbe() && !newlineProbe(): // the screen rows read the idle agent without a turn, as on hc and Rex; the Fit and newline rows only the shell
			report("SKIP", "WW-L1", kind+" on herdr: needs TURN=1 (model calls)", wwPlan)
			continue
		}
		if _, err := exec.LookPath(kind); err != nil {
			report("SKIP", "WW-L1", kind+" is not installed", wwPlan)
			continue
		}
		select {
		case <-stopped:
			return
		default:
		}
		l, err := newLab(kind, herdrBin)
		if err != nil {
			report("FAIL", "WW-L1", kind+" on herdr: the throwaway session could not be set up: "+err.Error(), wwPlan)
			if l != nil {
				l.close()
			}
			continue
		}
		herdrTermKind(l, kind, turn)
		l.close()
	}
}

// herdrTermKind is one kind's start on herdr as the hc and Rex tiers start it (hcLaunch's worker launch, the env line,
// startPastDialog through the adapter), WW-L1 (SCREEN=1: the screen rows, the working and dialog ones with turn), then
// the quit.
func herdrTermKind(l *lab, kind string, turn bool) {
	where := at("internal/herdr/start.go", "func (s *Socket) Start") + ", " + wwPlan
	pane, err := l.workspace("conf-ww-"+kind, l.lane)
	if err != nil {
		report("FAIL", "WW-L1", kind+" on herdr: no workspace in the lane: "+err.Error(), where)
		return
	}
	start, k, err := hcLaunch(l, kind)
	if err != nil {
		report("FAIL", "WW-L1", kind+" on herdr: the launch cannot be built: "+err.Error(), where)
		return
	}
	home, _ := os.UserHomeDir()
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane,
		"XDG_CONFIG_HOME": envOr("XDG_CONFIG_HOME", filepath.Join(home, ".config")),
		"XDG_STATE_HOME":  envOr("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))}
	for k, v := range hcUpdatesOff {
		paneEnv[k] = v
	}
	if kind == "agy" { // its project MCP file and hooks name `obor`: the scratch kit's stub is the obor on the pane's PATH
		paneEnv["PATH"] = filepath.Join(l.kit, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")
	}
	for k, v := range start.Env {
		paneEnv[k] = v
	}
	if code, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || code != 0 {
		report("FAIL", "WW-L1", fmt.Sprintf("%s on herdr: the env line failed (status %d, %v)", kind, code, err), where)
		return
	}
	ctl := port.Control(&herdr.Socket{Path: l.sock, Timeout: 25 * time.Second})
	if screenProbe() {
		scShell(ctl, "herdr", pane, herdrForms(l, pane), func() string { return scHerdrExtra(l, pane) })
		start.Args = scArgs(kind, start.Args)
	}
	if reflowProbe() {
		rfDocs("herdr", rfHerdrDocs(l.herdr))
		t := rfHerdr(l, pane)
		rfShell(ctl, t, pane, rfHerdrExtra(ctl, l, t, pane))
		rfHerdrControl(ctl, l, t, pane)
		rfPushShell(ctl, t, pane)
	}
	if fitProbe() {
		hs := &herdr.Socket{Path: l.sock, Timeout: 25 * time.Second}
		fitShell(ctl, hs, hs, "herdr", rfHerdr(l, pane), pane)
		fitWeb("herdr", l.main, hs, hs, ctl, pane)
		return
	}
	if newlineProbe() {
		nlShell(ctl, "herdr", pane)
		return
	}
	p, _, err := startPastDialog(context.Background(), ctl, port.AgentStart{Pane: pane, Label: "cf-l-01", Kind: kind,
		Program: agents.Programs(k)[0], Argv: start.Args, Bound: 45 * time.Second})
	if err != nil && agents.TrustDialog(l.visible(pane)) {
		// herdr gives up on a folder-trust dialog as a timeout, not NotReady: answered as startPastDialog answers one
		// (Claude's default option is "No, exit": down, then Enter; Codex's is "Trust and continue": Enter).
		keys := []string{port.KeyEnter}
		if kind == agents.Default {
			keys = []string{"down", port.KeyEnter}
		}
		_ = ctl.SendKeys(context.Background(), pane, keys...)
		if poll(45*time.Second, func() bool { q, e := ctl.Pane(context.Background(), pane); p = q; return e == nil && q.Ready() }) {
			err = nil
		}
	}
	if err != nil {
		report("FAIL", "WW-L1", kind+" on herdr: the start did not come up: "+err.Error()+"; screen: "+tail(l.screen(pane), 4), where)
		l.stopAgent(pane)
		return
	}
	if p.ID != "" {
		pane = p.ID
	}
	switch {
	case screenProbe():
		scRow(ctl, kind, "herdr", pane, herdrForms(l, pane), turn)
	case reflowProbe():
		rfAgent(ctl, kind, "herdr", pane, rfHerdr(l, pane), turn)
		rfPushAgent(ctl, kind, "herdr", pane, rfHerdr(l, pane), turn)
	default:
		wwRow(ctl, kind, "herdr", pane, l.lane, wwRead(l, kind, func() string { return l.screen(pane) }))
	}
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}
