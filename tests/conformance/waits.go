package main

// The WAIT probe matrices run only on request (WAITS set). This file carries no build tag, so its unit tests run in
// `go test ./...`; the live tier that feeds them is behind the conformance tag.

import (
	"os"
	"slices"
	"strings"
)

// waitWanted are those of steps the run asks for: none when WAITS is unset (the normal tier runs no matrix), all of
// them for WAITS=1, else the named ones.
func waitWanted(steps ...string) []string { return wanted("WAITS", steps...) }

// wanted is waitWanted for the variable name.
func wanted(name string, steps ...string) []string {
	v := os.Getenv(name)
	if v == "" {
		return nil
	}
	if v == "1" {
		return steps
	}
	var out []string
	for _, s := range steps {
		if slices.Contains(strings.Split(v, ","), s) {
			out = append(out, s)
		}
	}
	return out
}
