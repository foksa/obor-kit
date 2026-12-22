//go:build conformance

package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The project-skill rows (T-1768: CC-L11, CX-L5, OC-L9, AG-L18, PI-L16, TURN=1): a lane worker obor starts sees the
// project's skills. The lab's lane gets the repository's own ui-sdk skill as obor-kit lays it out
// (skills/lead/agent-setup.md row "a skill": .agents/skills/<name>, .claude/skills a symlink to ../.agents/skills), the kind starts as obor starts
// a worker, and one turn asks it, using no tool, for that skill's description. The description's opening words in
// the session record are the proof (Codex's: the skill's entry in its list, cxSkillEntry): the CLI put the skill in the model's context (a CLI update that stops loading
// project skills, or a trim of obor's that hides them, is the FAIL). The fact names the SKILL.md path the record
// carries, when it carries one: where the CLI read the skill from.

const (
	skillName = "ui-sdk"
	skillDir  = ".agents/skills/" + skillName
	// skillMarker is the description's opening words; the prompt does not carry them.
	skillMarker = "Builds interfaces with ui-sdk"
	// The [obor …] tag: a worker answers an untagged prompt with the role text's wrong-tab question instead.
	skillPrompt = "[obor conformance] Use no tools. If a skill named ui-sdk is available to you, reply with its description word for word " +
		"and the path of its SKILL.md if you know it. If none is, say so and name the skills you have."
)

var textFieldRE = regexp.MustCompile(`"text"\s*:\s*"((?:[^"\\]|\\.)*)"`)

// lastText is the last "text" field of a JSON session record (the worker's reply: the skills it names instead),
// at most 400 bytes; the record's end when it has none.
func lastText(record string) string {
	if strings.Contains(record, `\"text\"`) { // opencode's parts: JSON inside a quoted column
		record = strings.ReplaceAll(record, `\"`, `"`)
	}
	m := textFieldRE.FindAllStringSubmatch(record, -1)
	if len(m) == 0 {
		return tail(record, 3)
	}
	t := m[len(m)-1][1]
	if len(t) > 400 {
		t = t[:400] + "…"
	}
	return t
}

// skillPathRE finds the skill's SKILL.md path, Codex's short one (r0/ui-sdk/SKILL.md) too.
var skillPathRE = regexp.MustCompile(`[^\s"'()<>\x60]*/ui-sdk/SKILL\.md`)

// installSkill copies the repository's skill into the lab's lane with the .claude/skills symlink beside it, or says
// why it cannot; a description without skillMarker is an error (the row's proof would be gone).
func (l *lab) installSkill() error {
	b, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		return fmt.Errorf("the repository's skill: %v", err)
	}
	if !strings.Contains(string(b), "description: "+skillMarker) {
		return fmt.Errorf("%s/SKILL.md's description no longer starts %q: the row's marker", skillDir, skillMarker)
	}
	err = filepath.WalkDir(skillDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(l.lane, p)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		c, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, c, 0o644)
	})
	if err != nil {
		return fmt.Errorf("copying %s into the lane: %v", skillDir, err)
	}
	link := filepath.Join(l.lane, ".claude", "skills")
	if _, err := os.Lstat(link); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	return os.Symlink(filepath.Join("..", ".agents", "skills"), link)
}

// skillTurn prompts the agent in pane with skillPrompt and waits for read (the kind's session record) to carry each of
// proof (none given: skillMarker); the fact names the SKILL.md path the record carries, or, on a failure, the record's end (the skills
// the worker named instead). The agent is left running.
func (l *lab) skillTurn(pane string, read func() string, proof ...string) (fact string, ok bool) {
	if len(proof) == 0 {
		proof = []string{skillMarker}
	}
	if _, err := l.call("agent.prompt", map[string]any{"target": pane, "text": skillPrompt}, 15*time.Second); err != nil {
		return "agent.prompt: " + err.Error(), false
	}
	text, ok := waitTranscript(180*time.Second, read, proof...)
	return skillFact(text, ok, proof), ok
}

// skillFact is the row's fact for a session record text.
func skillFact(text string, ok bool, proof []string) string {
	if !ok {
		return fmt.Sprintf("the session record carries no %q (of the %s skill) 180s after the prompt; the "+
			"last text in it: %q", proof, skillName, lastText(text))
	}
	where := "no SKILL.md path in the session record"
	if p := skillPathRE.FindString(text); p != "" {
		where = "read from " + p
	}
	what := fmt.Sprintf("its description (%q…) is in the session record", skillMarker)
	if !strings.Contains(text, skillMarker) {
		what = fmt.Sprintf("%q is in the session record, its description is not", proof)
	}
	return fmt.Sprintf("the lane worker sees the %s skill: %s; %s", skillName, what, where)
}

// newFiles is read's text over the files matching glob that are not in before (a record of an earlier start in the
// same home is not this start's).
func newFiles(glob string, before map[string]bool) string {
	files, _ := filepath.Glob(glob)
	var b strings.Builder
	for _, f := range files {
		if before[f] {
			continue
		}
		if c, err := os.ReadFile(f); err == nil {
			b.Write(c)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// filesOf is the set of files matching glob now.
func filesOf(glob string) map[string]bool {
	files, _ := filepath.Glob(glob)
	set := map[string]bool{}
	for _, f := range files {
		set[f] = true
	}
	return set
}
