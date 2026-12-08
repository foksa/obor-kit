package kind

import "obor/internal/agents"

// EffortsFile is the cached `agy --help` effort list, relative to HOME: one file for every project and lane.
const EffortsFile = ".obor/agy/efforts"

// efforts is the effort values `agy --help` lists, from the cache under HOME: a hit costs a stat and a small read, a
// miss runs the CLI once per binary.
func efforts() agents.EffortList {
	return agents.HelpEfforts{File: EffortsFile, Program: Name, Flag: "--effort", Stderr: true}.List()
}
