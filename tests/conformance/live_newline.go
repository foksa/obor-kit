//go:build conformance

// NL-L1 (NEWLINE=1 with TERMINAL=herdr|hc|rex): what reaches a program in the scratch tier's shell pane for each way an
// adapter could type a new line that is no Enter (the Terminal view's Shift+Enter, port.KeyNewline): a byte reader in
// raw mode prints the hex of every byte it gets, first in the legacy keyboard mode, then with the kitty keyboard
// protocol's first flag pushed (what an agent's TUI may ask for). Each key's bytes are one line of the report; the row
// passes when obor's own key (port.KeyNewline through the adapter's SendKeys) arrives as something other than a bare
// Enter (0d) in both modes. With NEWLINE=1 a tier runs this row on its shell, then ends the kind: no agent starts.
package main

import (
	"context"
	"os"
	"regexp"
	"strings"
	"time"

	"obor/internal/app/port"
)

const nlPlan = "internal/web/term.go (the Terminal view's Shift+Enter), port.KeyNewline"

// newlineProbe: the run asks for the newline row (NEWLINE=1).
func newlineProbe() bool { return os.Getenv("NEWLINE") == "1" }

// nlKeys are the key names tried as they are, then obor's own (port.KeyNewline), in each mode.
var nlKeys = []string{"shift+enter", "alt+enter", "ctrl+j", port.KeyNewline}

// nlReader prints NLREADY, then each byte it reads as hex; a letter a-h starts a new line ("<letter>:"), k pushes the
// kitty keyboard protocol's flag 1 (KITTY), q pops it and ends (NLEND), the terminal's mode restored. No escape
// sequence a key encodes holds a letter a-h.
const nlReader = `perl -e 'system("stty raw -echo -icrnl -inlcr"); $|=1; print "NLREADY\r\n"; ` +
	`while (sysread(STDIN, $c, 1)) { if ($c eq "q") { print "\e[<u\r\nNLEND\r\n"; last } ` +
	`if ($c eq "k") { print "\e[>1u\r\nKITTY\r\n"; next } ` +
	`if ($c =~ /[a-h]/) { print "\r\n$c:"; next } printf " %02x", ord $c } system("stty sane")'`

// nlShell is NL-L1 on term's shell pane through ctl.
func nlShell(ctl port.PaneControl, term, pane string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	read := func() string { s, _ := ctl.Screen(ctx, pane, 60); return s }
	if err := ctl.Write(ctx, pane, nlReader, true); err != nil {
		report("FAIL", "NL-L1", term+": the byte reader did not start: "+err.Error(), nlPlan)
		return
	}
	if !poll(15*time.Second, func() bool { return strings.Contains(read(), "NLREADY") }) {
		report("FAIL", "NL-L1", term+": the byte reader showed no NLREADY in 15 s: "+tail(read(), 4), nlPlan)
		return
	}
	names, refused := map[string]string{}, map[string]string{}
	mark := 'a'
	pass := func(mode string) {
		for _, k := range nlKeys {
			m := string(mark)
			mark++
			names[m] = mode + " " + k
			if err := ctl.SendKeys(ctx, pane, m, k); err != nil {
				refused[m] = err.Error()
				_ = ctl.SendKeys(ctx, pane, m)
			}
		}
	}
	pass("legacy")
	_ = ctl.SendKeys(ctx, pane, "k")
	pass("kitty")
	_ = ctl.SendKeys(ctx, pane, "q")
	var screen string
	if !poll(30*time.Second, func() bool { screen = read(); return strings.Contains(screen, "NLEND") }) {
		report("FAIL", "NL-L1", term+": the byte reader did not end in 30 s: "+tail(screen, 6), nlPlan)
		_ = ctl.SendKeys(ctx, pane, port.KeyCtrlC)
		return
	}
	got := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^([a-h]):((?: [0-9a-f]{2})*)\s*$`).FindAllStringSubmatch(screen, -1) {
		got[m[1]] = strings.TrimSpace(m[2])
	}
	for c := 'a'; c < mark; c++ {
		m := string(c)
		line := term + ": " + names[m] + " → "
		switch {
		case refused[m] != "":
			line += "refused: " + refused[m]
		case got[m] == "":
			line += "nothing"
		default:
			line += got[m]
		}
		status := "WARN" // a name tried as it is: a fact, no verdict
		if strings.HasSuffix(names[m], " "+port.KeyNewline) {
			status = "PASS"
			if refused[m] != "" || got[m] == "" || got[m] == "0d" {
				status = "FAIL"
			}
		}
		report(status, "NL-L1", line, nlPlan)
	}
}
