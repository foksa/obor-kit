package kind

import (
	"os"

	"obor/internal/agents"
)

// EffortsFile is the cached `pi --help` thinking levels, relative to HOME: one file for every project and lane.
const EffortsFile = ".obor/pi/efforts"

// efforts is the thinking levels `pi --help` lists, from the cache under HOME: a hit costs a stat and a small read, a
// miss runs the CLI once per binary. The list is read in a temp dir (outside the start's project) and without
// --approve, so no project extension loads.
func efforts() agents.EffortList {
	return agents.HelpEfforts{File: EffortsFile, Program: Name, Flag: "--thinking", Stderr: true, Dir: os.TempDir()}.List()
}
