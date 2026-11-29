package main

// PI-S3's decision: the fields tests/conformance/pi_paths.mjs prints (the extension's path for a write or an edit
// against the installed pi's resolveToCwd). This file carries no build tag, so its test runs in `go test ./...` (like
// report.go); the row itself is static.go's, behind the conformance tag.

import (
	"fmt"
	"strings"
)

// piPathsResult is pi_paths.mjs's output: the resolveToCwd it read, one row per path form (the guard's path and pi's)
// and the forms the two resolve otherwise.
type piPathsResult struct {
	Package string `json:"package"`
	Rows    []struct {
		Path  string `json:"path"`
		Guard string `json:"guard"`
		PI    string `json:"pi"`
	} `json:"rows"`
	Diffs []string `json:"diffs"`
}

// piPathsVerdict is PI-S3's line for r read against pi version, which pi/verified-version names as verified: PASS when
// every form agrees, FAIL naming each form the guard checks and pi writes otherwise (the guard would allow a write
// outside the path it checked).
func piPathsVerdict(r piPathsResult, version, verified string) (status, fact string) {
	switch {
	case len(r.Rows) == 0:
		return "FAIL", "tests/conformance/pi_paths.mjs ran no path case"
	case len(r.Diffs) > 0:
		return "FAIL", fmt.Sprintf("pi %s resolves a path otherwise than the guard checks it: %s", version,
			strings.Join(r.Diffs, "; "))
	}
	return "PASS", fmt.Sprintf("pi %s (verified on %s): the guard checks the path pi writes for the %d forms toolEvent maps",
		version, verified, len(r.Rows))
}
