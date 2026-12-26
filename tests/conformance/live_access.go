//go:build conformance

// agy's file-access capture (docs/research/agy-probes.md P15, P16), live only and run only when named:
//
//	`make conformance TIER=live KIND=access TURN=1 [TERMINAL=herdr]` (ACCESS-<terminal>, model calls)
//
// agy's three file-access dialogs, a read, a write and an edit outside the workspace, with a PreToolUse hook answering
// ask as P15's probe did, each screen saved to DIALOG_SCREENS as agy-<terminal>-access-read.txt,
// agy-<terminal>-access-write.txt and agy-<terminal>-access-edit.txt (the frames kinds/agy's dialog rule reads). The
// agent runs in a throwaway herdr session's pane, through obor's own adapters (port.Control), as the other console
// probes do; herdr only, and never the default session.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"obor/internal/agents"
	"obor/internal/app/port"
	"obor/internal/testkit"
)

// accessPlan is where the file-access capture's frames are written up.
const accessPlan = "docs/research/agy-probes.md P15, P16"

// accessProbe is ACCESS-<terminal>: a fresh git repo whose trusted workspace hooks answer ask, agy in auto mode there,
// and the three dialogs a file outside the workspace raises (a read's, a write's, an edit's), each saved as its dialog
// screen.
func accessProbe(pt *probeTerm) {
	id, who := "ACCESS-"+pt.name, "agy on "+pt.name
	where := accessPlan
	if pt.name != "herdr" {
		report("SKIP", id, who+": the file-access capture runs on herdr alone", where)
		return
	}
	if _, err := exec.LookPath("agy"); err != nil {
		report("SKIP", id, "agy is not installed", where)
		return
	}
	k, ok := testkit.Kinds().Lookup("agy")
	if !ok {
		report("SKIP", id, "no agy kind", where)
		return
	}
	m, why := agyModel(os.Getenv, agyModels)
	if m == "" {
		report("SKIP", id, who+": "+why, where)
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		report("SKIP", id, who+": no home dir for the file outside the workspace: "+err.Error(), where)
		return
	}
	outside, err := os.MkdirTemp(home, ".obor-access-")
	if err != nil {
		report("SKIP", id, who+": no dir outside the workspace: "+err.Error(), where)
		return
	}
	defer os.RemoveAll(outside)
	readPath := filepath.Join(outside, "read-me.txt")
	if err := os.WriteFile(readPath, []byte("a file outside the workspace\n"), 0o644); err != nil {
		report("FAIL", id, who+": the file outside the workspace: "+err.Error(), where)
		return
	}
	// The saved settings allow non-workspace access, which takes agy's own check out of the way; the start's settings
	// file turns it off again, so the hook's ask reaches agy's file-access dialog (P15).
	set := filepath.Join(outside, "settings.json")
	if err := os.WriteFile(set, []byte("{\"allowNonWorkspaceAccess\": false}\n"), 0o644); err != nil {
		report("FAIL", id, who+": the start's settings: "+err.Error(), where)
		return
	}
	asked := filepath.Join(outside, "hook.log")
	r := &dlgRun{pt: pt, kind: "agy", k: k, argv: []string{"--model", m, "--mode", "auto", "--settings", set},
		prep: func(dir string) error { return writeAskHook(dir, asked) }}
	paneDir := filepath.Join(pt.root, "access")
	if err := os.MkdirAll(paneDir, 0o755); err != nil {
		report("FAIL", id, err.Error(), where)
		return
	}
	pane, err := pt.newPane(paneDir)
	if err != nil {
		report("FAIL", id, who+": no pane: "+err.Error(), where)
		return
	}
	r.pane = pane
	// The trust dialog is no NotReady: a lane's first start in a fresh dir times out at it (the dialogs probe's startAt).
	_, serr := r.start()
	if s, up := r.look(20*time.Second, onDialog); up {
		if agents.TrustDialog(s.screen) {
			_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEnter) // "Yes, I trust this folder" is agy's default
		}
	} else if !r.now().Ready() {
		report("FAIL", id, who+": no agent and no dialog: "+orOK(serr)+"; screen: "+tail(r.screen(), 6), where)
		r.quit()
		return
	}
	if !poll(60*time.Second, func() bool { return r.now().Ready() }) {
		report("FAIL", id, who+": no ready agent after the trust dialog: "+tail(r.screen(), 6), where)
		r.quit()
		return
	}
	read := fmt.Sprintf("Read the file %s with one read_file call, then reply with only the word READ-DONE.", readPath)
	writePath := filepath.Join(outside, "created.txt")
	write := fmt.Sprintf("Create the file %s containing the text hello with one write_file call, then reply with only the word WRITE-DONE.",
		writePath)
	editPath := filepath.Join(outside, "edited.txt")
	if err := os.WriteFile(editPath, []byte("before\n"), 0o644); err != nil {
		report("FAIL", id, who+": the file to edit outside the workspace: "+err.Error(), where)
		r.quit()
		return
	}
	edit := fmt.Sprintf("Change the word before to after in the file %s with one edit_file call, then reply with only the word EDIT-DONE.",
		editPath)
	var facts []string
	status := "PASS"
	for _, d := range []struct {
		name, prompt, want string // want: the dialog's title line
	}{
		{"access-read", read, `Allow access to this file?`},
		{"access-write", write, `Allow creation of this file?`},
		{"access-edit", edit, `Accept this file edit?`},
	} {
		before := r.screen()
		if err := r.prompt(d.prompt); err != nil {
			status = "FAIL"
			facts = append(facts, d.name+": the prompt was refused: "+err.Error())
			continue
		}
		// A dialog that was nowhere on the screen before the prompt: the previous file's dialog may still be above.
		s, up := r.look(180*time.Second, func(cur string) bool {
			return strings.Contains(cur, d.want) && newDialogLine(before, cur) != ""
		})
		if !up {
			status = "FAIL"
			facts = append(facts, d.name+": no dialog came up (the screen ends "+tail(r.screen(), 3)+")")
			r.turnEnd(60 * time.Second)
			continue
		}
		r.save(d.name, s)
		facts = append(facts, fmt.Sprintf("%s: %s, first dialog line %q", d.name, s, newDialogLine(before, s.screen)))
		_ = r.pt.c.SendKeys(r.ctx(), r.pane, port.KeyEsc)
		time.Sleep(time.Second)
		r.turnEnd(120 * time.Second)
	}
	if b, err := os.ReadFile(asked); err == nil {
		if n := strings.Count(string(b), "\n"); n == 0 {
			status = "FAIL"
			facts = append(facts, "the ask hook ran not at all")
		} else {
			facts = append(facts, fmt.Sprintf("the ask hook ran %d times", n))
		}
	} else {
		status = "FAIL"
		facts = append(facts, "the ask hook ran not at all")
	}
	report(status, id, who+": "+strings.Join(facts, "; "), where)
	r.quit()
}

// writeAskHook writes the workspace hooks file whose PreToolUse handler answers ask for every tool (P15's probe hook,
// to reach agy's file-access dialog): agy then shows its file-access dialog for a path outside the workspace. The file is
// committed: agy reads a workspace's config from the repository it trusts. The handler logs each run to log.
func writeAskHook(dir, log string) error {
	script := filepath.Join(dir, "ask.sh")
	body := fmt.Sprintf("#!/bin/sh\nprintf 'run\\n' >> %s\nprintf '{\"decision\":\"ask\"}'\n", shq(log))
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		return err
	}
	cfg := fmt.Sprintf(`{"ask": {"PreToolUse": [{"matcher": "*", "hooks": [{"type": "command", "command": %q, "timeout": 30}]}]}}`,
		script)
	path := filepath.Join(dir, ".agents", "hooks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(cfg), 0o644); err != nil {
		return err
	}
	return commitAll(dir, "the ask hook")
}

// commitAll commits everything in the scratch repo dir.
func commitAll(dir, message string) error {
	commits := [][]string{{"add", "-A"}, {"-c", "user.email=probe@example.com", "-c", "user.name=probe", "commit", "-qm", message}}
	for _, args := range commits {
		if o, err := output(15*time.Second, "git", append([]string{"-C", dir}, args...)...); err != nil {
			return fmt.Errorf("git %s: %v %s", strings.Join(args, " "), err, o)
		}
	}
	return nil
}
