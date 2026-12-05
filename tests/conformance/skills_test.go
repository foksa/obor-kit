package main

// The repository's own project-skill link. The live skill rows (CC-L11, CX-L5, OC-L9, AG-L18, PI-L16) lay a synthetic
// .claude/skills in the lab's lane (live_skill.go), so this test is what guards the repository's own link, which ships
// the skills to Claude under skills/lead/agent-setup.md's "a skill" row: .claude/skills -> ../.agents/skills.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepoClaudeSkillsLink(t *testing.T) {
	// go test runs in tests/conformance, so the repository root is two levels up.
	link := filepath.Join("..", "..", ".claude", "skills")
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("%s: %v", link, err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is not a symlink (mode %s)", link, fi.Mode())
	}
	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("%s: %v", link, err)
	}
	const want = "../.agents/skills"
	if got != want {
		t.Errorf("%s -> %s, want %s", link, got, want)
	}
	if fi, err := os.Stat(link); err != nil || !fi.IsDir() {
		t.Errorf("%s does not resolve to a directory: %v", link, err)
	}
}
