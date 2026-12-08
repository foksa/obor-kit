package kind

import "obor/internal/agents"

// EffortsFile is the cached `claude --help` effort list, relative to HOME: one file for every project and lane.
const EffortsFile = ".obor/claude/efforts"

// cliEfforts is the effort values `claude --help` lists, from the cache under HOME: a hit costs a stat and a small
// read, a miss runs the CLI once per binary.
func cliEfforts() agents.EffortList {
	return agents.HelpEfforts{File: EffortsFile, Program: Name, Flag: "--effort"}.List()
}
