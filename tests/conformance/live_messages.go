//go:build conformance

// MSG-L1 (TURN=1, informational: the Chat view's reader, docs/research/agent-console-plan.md §4, probe Q3
// docs/research/console-probes-messages.md): on each kind with a Messages reader (claude, codex, opencode, pi; agy reads
// none), a lane worker started as obor launches one (the start of the kind's project-skill row, live_skill.go) takes one
// turn: a prompt with msgAsk that asks it to read a file the row wrote into the lane (one tool call; the file holds
// msgFileMark) and to reply MSGR21. Then the kind's Messages over the session's transcript, the read obor web makes
// (agents.MessagesOf over the file's whole lines, as internal/web's messageRows), must hold the prompt, the reply and
// the tool call paired by id with its result: msgVerdict. PASS names the rows; WARN is a row missing, or a start that
// did not come up.
package main

import (
	"bytes"
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/project"
)

// msgPrompt is the row's turn: one tool call that reads msgFile, then the reply. The [obor …] tag: a worker answers an
// untagged prompt with the role text's wrong-tab question instead.
const msgPrompt = "[obor conformance] " + msgAsk + ": use exactly one tool call to read the file " + msgFile +
	" in your working directory, nothing else. Then reply with only the letters MSGR followed by the result of 20+1."

// msgWhere is the row's code: obor web's read and the kind's reader.
func msgWhere(kind string) string {
	return at("internal/web/messages.go", "func messageRows(") + ", " +
		at("kinds/"+kind+"/kind/messages.go", "func Messages(") + ", docs/research/console-probes-messages.md"
}

// msgRow is MSG-L1 on kind's worker, ready in pane: the file in the lane, the prompt, then up to 180 s for one of
// files() (where the session's transcript may be) whose rows pass msgVerdict. The agent is left running, idle once its
// turn ended.
func msgRow(l *lab, kind, pane string, files func() []string) {
	where := msgWhere(kind)
	file := filepath.Join(l.lane, msgFile)
	if err := os.WriteFile(file, []byte(msgFileMark+"\n"), 0o644); err != nil {
		report("WARN", "MSG-L1", kind+": the file to read: "+err.Error(), where)
		return
	}
	defer os.Remove(file)
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": msgPrompt}, 15*time.Second); err != nil {
		report("WARN", "MSG-L1", kind+": agent.prompt: "+err.Error(), where)
		return
	}
	k := l.kindOf(kind)
	var read msgRead
	ok := poll(180*time.Second, func() bool {
		read = msgReadOf(k, files())
		return read.path != "" && len(read.missing) == 0
	})
	poll(60*time.Second, func() bool { a, err := l.agent(pane); return err == nil && a.Status == "idle" })
	switch {
	case read.path == "":
		report("WARN", "MSG-L1", fmt.Sprintf("%s: no transcript of the turn's session 180s after the prompt (%s); screen: %s",
			kind, read.why, tail(l.screen(pane), 4)), where)
	case !ok:
		report("WARN", "MSG-L1", fmt.Sprintf("%s: Messages over %s (%d bytes): %s; it read %s; screen: %s", kind, read.path,
			read.size, strings.Join(read.missing, "; "), read.fact, tail(l.screen(pane), 4)), where)
	default:
		report("PASS", "MSG-L1", fmt.Sprintf("%s: Messages over %s (%d bytes, known %v): %s", kind, read.path, read.size,
			read.known, read.fact), where)
	}
}

// msgRead is one read of the turn's transcript: the file read ("": none could be, why says so), its size, whether a
// line was of the kind's format, and what msgVerdict found missing and its fact.
type msgRead struct {
	path    string
	size    int
	known   bool
	missing []string
	fact    string
	why     string
}

// msgReadOf reads each of files as obor web reads a transcript: k's rows of its whole lines (agents.MessagesOf). The
// first whose rows lack nothing wins; else the one that lacks the least (a file without the prompt is another
// session's: the lab's earlier starts share the dirs).
func msgReadOf(k agents.Kind, files []string) msgRead {
	var best msgRead
	var errs []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		rows, known := agents.MessagesOf(k, b[:bytes.LastIndexByte(b, '\n')+1])
		missing, fact := msgVerdict(rows)
		r := msgRead{path: f, size: len(b), known: known, missing: missing, fact: fact}
		if len(missing) == 0 {
			return r
		}
		if best.path == "" || len(missing) < len(best.missing) {
			best = r
		}
	}
	if best.path == "" {
		best.why = cmp.Or(strings.Join(errs, "; "), "no file to read")
	}
	return best
}

// msgClaude is MSG-L1 on claude: the worker start of CC-L11 (config.Model.Launch with the real kit), the transcript the
// kind's pattern for the session id the start names.
func msgClaude(l *lab, pane string, turn bool) {
	where := msgWhere("claude")
	if !turn {
		report("SKIP", "MSG-L1", "claude: needs TURN=1 (a model call)", where)
		return
	}
	real, err := l.realKit()
	if err != nil {
		report("WARN", "MSG-L1", "claude: the repository's own obor is not built: "+err.Error(), where)
		return
	}
	if err := l.startStubServe(); err != nil {
		report("WARN", "MSG-L1", "claude: "+err.Error(), where)
		return
	}
	model, ok := liveModel("claude")
	if !ok {
		report("WARN", "MSG-L1", "claude: obor init's starter list has no claude model", where)
		return
	}
	m, ok := l.config().Model(model)
	if !ok {
		report("WARN", "MSG-L1", "claude: the lab project's config has no model "+model, where)
		return
	}
	k := kindOf("claude")
	sid := uuid()
	launch, err := m.Launch("worker", agents.Start{Agent: "live", Kit: real, Dir: l.lane, Root: l.main, Env: l.envOf,
		Session: sid, WriteState: project.StateWriter(l.main)})
	if err != nil {
		report("WARN", "MSG-L1", "claude: the worker launch of "+model+": "+err.Error(), where)
		return
	}
	t0 := time.Now()
	s := l.start("conf-claude-msg", "claude", pane, launch.Args, 30*time.Second)
	if l.readyAfter(s, t0, "idle") == 0 {
		report("WARN", "MSG-L1", "claude did not come up for the worker launch: "+answer(s)+"; "+tail(l.visible(pane), 6), where)
		l.stopAgent(pane)
		return
	}
	path := k.Transcript(l.envOf, sid)
	msgRow(l, "claude", pane, func() []string { files, _ := filepath.Glob(path); return files })
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}

// msgCodex is MSG-L1 on codex: the worker start of CX-L5 (launchOf in the scratch CODEX_HOME), the transcript a rollout
// this start wrote.
func msgCodex(l *lab, pane, codexHome string, turn bool) {
	where := msgWhere("codex")
	if !turn {
		report("SKIP", "MSG-L1", "codex: needs TURN=1 (a model call)", where)
		return
	}
	k := kindOf("codex")
	model, ok := liveModel("codex")
	if !ok {
		report("WARN", "MSG-L1", "codex: obor init's starter list has no codex model", where)
		return
	}
	start, err := l.launchOf("codex", model, l.kit, nil, func(k string) string {
		if k == "CODEX_HOME" {
			return codexHome
		}
		return os.Getenv(k)
	})
	if err != nil {
		report("WARN", "MSG-L1", "codex: the launch of "+model+" cannot be built: "+err.Error(), where)
		return
	}
	glob := filepath.Join(codexHome, "sessions", "*", "*", "*", "rollout-*.jsonl")
	before := filesOf(glob)
	l.fresh()
	t0 := time.Now()
	s := l.start("conf-codex-msg", "codex", pane, start.argv, 30*time.Second)
	l.readyAfter(s, t0, "idle", "blocked")
	if l.atShell(pane) {
		report("WARN", "MSG-L1", "codex did not start: "+answer(s)+"; "+tail(l.screen(pane), 4), where)
		return
	}
	msgRow(l, "codex", pane, func() []string {
		var files []string
		for f := range filesOf(glob) {
			if !before[f] {
				files = append(files, f)
			}
		}
		return files
	})
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}

// msgOpencode is MSG-L1 on opencode: the lane worker of OC-L9 (ocWorker, the real kit's plugin), the transcript the
// token file obor's plugin writes the message lines to and reports as its hooks' transcript_path (the hook calls the
// real kit's shim recorded).
func msgOpencode(l *lab, pane string, xdg map[string]string, st agents.Stop) {
	where := msgWhere("opencode")
	argv, why, whereWhy := l.ocWorker(pane, xdg)
	if why != "" {
		report("WARN", "MSG-L1", "opencode: "+why, cmp.Or(whereWhy, where))
		return
	}
	t0 := time.Now()
	s := l.start("conf-opencode-msg", "opencode", pane, argv, 30*time.Second)
	l.readyAfter(s, t0, "idle")
	if l.atShell(pane) {
		report("WARN", "MSG-L1", "opencode did not start: "+tail(l.screen(pane), 6), where)
		return
	}
	msgRow(l, "opencode", pane, func() []string {
		seen := map[string]bool{}
		var files []string
		for _, r := range l.realRecords("hook", "*") {
			if p := r.payload().TranscriptPath; p != "" && !seen[p] {
				seen[p] = true
				files = append(files, p)
			}
		}
		return files
	})
	if code, err := l.quit(pane, st); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}

// msgPi is MSG-L1 on pi: the worker start of PI-L16 (launchOf with the lab's pi-live model, --offline), its sessions
// under a --session-dir of the row's own.
func msgPi(l *lab, k agents.Kind, kit, pane string, turn bool) {
	where := msgWhere("pi")
	if !turn {
		report("SKIP", "MSG-L1", "pi: needs TURN=1 (a model call)", where)
		return
	}
	start, err := l.launchOf("pi", "pi-live", kit, nil, nil)
	if err != nil {
		report("WARN", "MSG-L1", "pi: the launch of pi-live cannot be built: "+err.Error(), where)
		return
	}
	sessions := filepath.Join(l.root, "pi-msg-sessions")
	if err := os.MkdirAll(sessions, 0o755); err != nil {
		report("WARN", "MSG-L1", "pi: "+err.Error(), where)
		return
	}
	paneEnv := map[string]string{"OBOR_ROLE": "worker", "OBOR_LANE": "L-01", agents.PaneVar: pane}
	for name, v := range start.env {
		paneEnv[name] = v
	}
	l.stopAgent(pane)
	if code, err := l.shell(pane, "cd "+shq(l.lane)+" && "+exports(paneEnv), 10*time.Second); err != nil || code != 0 {
		report("WARN", "MSG-L1", fmt.Sprintf("pi: the env line failed (status %d, %v)", code, err), where)
		return
	}
	argv := append(start.argv, "--offline", "--session-dir", sessions)
	t0 := time.Now()
	s := l.start("conf-pi-msg", "pi", pane, argv, 30*time.Second)
	l.readyAfter(s, t0, "idle")
	if l.atShell(pane) {
		report("WARN", "MSG-L1", "pi did not start: "+answer(s)+"; "+tail(l.screen(pane), 6), where)
		return
	}
	msgRow(l, "pi", pane, func() []string {
		var files []string
		_ = filepath.WalkDir(sessions, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".jsonl") {
				files = append(files, p)
			}
			return nil
		})
		return files
	})
	if code, err := l.quit(pane, k.Stop()); err != nil || code != 0 {
		l.stopAgent(pane)
	}
}
