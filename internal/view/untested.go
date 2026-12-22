package view

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"obor/internal/app/event"
	"obor/internal/config"
	"obor/internal/project"
)

// versionRE is the version token of a tool's `--version` line: the first dotted number after the leading non-digits,
// as scripts/conformance-live reads it. A line without one is the version as it is.
var versionRE = regexp.MustCompile(`^[^0-9]*([0-9]+\.[0-9]+(?:\.[0-9]+)?)`)

// versionOf is line's version token (versionRE), trimmed; a line with no dotted number is returned trimmed as it is.
func versionOf(line string) string {
	line = strings.TrimSpace(line)
	if m := versionRE.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return line
}

// readVersionFacts is the newest version fact per tool in db's log (serve's facts), by tool name.
func readVersionFacts(db *sql.DB) map[string]event.Version {
	out := map[string]event.Version{}
	if db == nil {
		return out
	}
	recs, err := event.Facts(db, event.StepVersion)
	if err != nil {
		return out
	}
	for _, r := range recs {
		if r.Task != event.VersionTask || r.Kind != event.KindFact {
			continue
		}
		var d event.Version
		if json.Unmarshal(r.Data, &d) != nil || d.What == "" || d.Version == "" {
			continue
		}
		out[d.What] = d
	}
	return out
}

// untested is the obor status line's list of agent kinds whose version differs from that kind's last green live
// conformance run (.obor/state/<kind>-live-version): "claude 2.1.355 (was 2.1.352), pi 1.11.0 (was 1.10.0)", by
// tool name; "" when every kind matches or when no kit kind has a live-record file (a project that runs no live
// tier). With at least one record, a kind with no record is listed; "was" is the version fact's Was. herdr and hc
// have no live record and are left out.
func untested(root string, db *sql.DB) string {
	records := map[string]string{}
	for what := range config.KitKinds {
		b, err := os.ReadFile(filepath.Join(project.StateDir(root), what+"-live-version"))
		if err == nil {
			records[what] = strings.TrimSpace(string(b))
		}
	}
	if len(records) == 0 {
		return ""
	}
	facts := readVersionFacts(db)
	var tools []string
	for what := range facts {
		if _, ok := config.KitKinds[what]; ok {
			tools = append(tools, what)
		}
	}
	slices.Sort(tools)
	var parts []string
	for _, what := range tools {
		d := facts[what]
		v := versionOf(d.Version)
		if rec, ok := records[what]; ok && rec == v {
			continue
		}
		part := what + " " + v
		if d.Was != "" {
			part += " (was " + versionOf(d.Was) + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}
