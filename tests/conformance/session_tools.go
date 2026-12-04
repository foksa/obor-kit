package main

// Claude records an API request's shape as one transcript line ({"type":"api-request-shape","shape":{"tools":[…]}}):
// the list of tools the client offered the model. These read that list and a start's settings file; the live tier
// feeds them.

import (
	"encoding/json"
	"slices"
	"strings"
)

// sessionToolNames is the tool list a session record carries: the names of every tool every API request shape offered,
// each once and sorted, and the number of shapes that named one. A record with no shape (another kind's, or a Claude
// that stops logging it) has no list: nil, 0.
func sessionToolNames(record string) (names []string, shapes int) {
	seen := map[string]bool{}
	for _, line := range strings.Split(record, "\n") {
		var e struct {
			Type  string `json:"type"`
			Shape struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"shape"`
		}
		if json.Unmarshal([]byte(line), &e) != nil || e.Type != "api-request-shape" || len(e.Shape.Tools) == 0 {
			continue
		}
		shapes++
		for _, t := range e.Shape.Tools {
			if t.Name != "" && !seen[t.Name] {
				seen[t.Name] = true
				names = append(names, t.Name)
			}
		}
	}
	slices.Sort(names)
	return names, shapes
}

// deniedTools is the tools a settings file's permissions.deny lists (nil: the file does not parse, or lists none).
func deniedTools(settings []byte) []string {
	var s struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if json.Unmarshal(settings, &s) != nil {
		return nil
	}
	return s.Permissions.Deny
}
