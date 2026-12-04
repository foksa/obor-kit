package main

import (
	"slices"
	"strings"
	"testing"
)

func TestSessionToolNames(t *testing.T) {
	record := strings.Join([]string{
		`{"type":"user","message":{"content":"hello"}}`,
		`{"type":"api-request-shape","shape":{"tools":[{"name":"Bash"},{"name":"Agent"}]}}`,
		`not json`,
		`{"type":"api-request-shape","shape":{"tools":[{"name":"mcp__obor__job_next"},{"name":"Bash"},{"name":""}]}}`,
		`{"type":"api-request-shape","shape":{"tools":[]}}`,
	}, "\n")
	names, shapes := sessionToolNames(record)
	if want := []string{"Agent", "Bash", "mcp__obor__job_next"}; !slices.Equal(names, want) {
		t.Errorf("sessionToolNames names = %q, want %q", names, want)
	}
	if shapes != 2 {
		t.Errorf("sessionToolNames shapes = %d, want 2 (a shape with no tools names none)", shapes)
	}
}

func TestSessionToolNamesNoShapeIsNoList(t *testing.T) {
	for _, record := range []string{"", `{"type":"tools-used","tools":["Bash"]}`, "not json\n"} {
		if names, shapes := sessionToolNames(record); names != nil || shapes != 0 {
			t.Errorf("sessionToolNames(%q) = %q, %d; want no list", record, names, shapes)
		}
	}
}

func TestDeniedTools(t *testing.T) {
	deny := deniedTools([]byte(`{"permissions":{"deny":["Agent","Workflow","Bash(rm:*)"]},"autoMemoryEnabled":false}`))
	if want := []string{"Agent", "Workflow", "Bash(rm:*)"}; !slices.Equal(deny, want) {
		t.Errorf("deniedTools = %q, want %q", deny, want)
	}
	for _, settings := range []string{"not json", `{"permissions":{}}`, `{"autoMemoryEnabled":false}`} {
		if deny := deniedTools([]byte(settings)); deny != nil {
			t.Errorf("deniedTools(%q) = %q, want none", settings, deny)
		}
	}
}
