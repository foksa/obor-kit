package launch

import (
	"os"
	"path/filepath"
	"strings"

	"obor/internal/project"
)

// withGuide is a start refusal from the argv build (the model, the kind's start, args, effort) with the installed
// kit's one upgrade line as its last line: the guide of the running binary's kit for the kit's minor. No guide (the
// file is not there): err as it is.
func (l *Launcher) withGuide(err error) error {
	if g := l.guide(); g != "" {
		return project.Fail(err.Error() + "\n" + g)
	}
	return err
}

// guide is the line a refused start ends with: "after an obor upgrade: <kit>/docs/UPGRADE-v<x.y>.md", the path read
// from the running binary's kit when it holds that minor's guide ("" otherwise).
func (l *Launcher) guide() string {
	kit := l.kitRoot()
	if kit == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(kit, "VERSION"))
	if err != nil {
		return ""
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(b)), "v")
	v, _, _ = strings.Cut(v, "-")
	v, _, _ = strings.Cut(v, "+")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return ""
	}
	path := filepath.Join(kit, "docs", "UPGRADE-v"+parts[0]+"."+parts[1]+".md")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return "after an obor upgrade: " + path
}
