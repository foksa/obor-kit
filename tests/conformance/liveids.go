package main

// liveIDs are each kind's live rows, for the SKIP lines when the kind cannot run. Every case id a kind's live tier
// reports is here (liveids_test.go fails on one that is not).
var liveIDs = map[string][]string{
	"herdr":    {"H-L1", "H-L2", "H-L3", "H-L4", "H-L5", "H-L6", "H-L7", "H-L8", "H-L9", "H-L12", "H-L13", "H-L14", "H-L15", "H-L16", "H-L17", "H-L18"},
	"claude":   {"CC-L1", "CC-L2", "CC-L3", "CC-L4", "CC-L5", "CC-L6", "CC-L7", "CC-L8", "CC-L9", "CC-L10", "CC-L11", "CC-L12", "H-L2", "OP-L1", "OP-L2", "OP-L3", "OP-L4", "OP-L5", "AN-L1", "AN-L2", "WAIT-claude", "WAIT-claude-a", "WAIT-claude-b", "WAIT-claude-c", "WAIT-claude-d", "WAIT-claude-e", "WAIT-claude-f", "WAIT-claude-g", "WAIT-claude-h-a", "WAIT-claude-h-e", "WAIT-claude-i-sleep", "WAIT-claude-i-allow", "WAIT-claude-j-a", "WAIT-claude-j-e", "WAIT-claude-k"},
	"codex":    {"CX-L1", "CX-L2", "CX-L3", "CX-L4", "CX-L5", "CX-L6", "H-L11", "H-L14", "OP-L1", "OP-L2", "OP-L3", "OP-L4", "AN-L1", "AN-L2", "WAIT-codex", "WAIT-codex-entry", "WAIT-codex-a", "WAIT-codex-skip", "WAIT-codex-b", "WAIT-codex-plan-a", "WAIT-codex-plan-b", "WAIT-codex-bypass", "WAIT-codex-c", "WAIT-codex-d", "WAIT-codex-e", "WAIT-codex-slow", "WAIT-codex-review"},
	"opencode": {"OC-L1", "OC-L2", "OC-L3", "OC-L4", "OC-L5", "OC-L6", "OC-L7", "OC-L8", "OC-L9", "OC-L10", "OC-L11", "H-L14", "OP-L1", "OP-L2", "OP-L3", "OP-L4", "OP-L5", "AN-L1", "AN-L2", "WAIT-opencode", "WAIT-opencode-a", "WAIT-opencode-b", "WAIT-opencode-c", "WAIT-opencode-all", "WAIT-opencode-d"},
	"agy":      {"AG-L1", "AG-L2", "AG-L3", "AG-L4", "AG-L5", "AG-L6", "AG-L7", "AG-L8", "AG-L9", "AG-L10", "AG-L11", "AG-L12", "AG-L13", "AG-L14", "AG-L15", "AG-L16", "AG-L17", "AG-L18", "AG-L19", "AG-L20", "AG-L21", "AG-L22", "P10", "AN-L1", "AN-L2", "WAIT-agy", "WAIT-agy-a", "WAIT-agy-b", "WAIT-agy-a-ask", "WAIT-agy-c", "WAIT-agy-a-default"},
	"pi":       {"PI-L1", "PI-L2", "PI-L3", "PI-L4", "PI-L5", "PI-L6", "PI-L7", "PI-L8", "PI-L9", "PI-L10", "PI-L11", "PI-L12", "PI-L13", "PI-L14", "PI-L15", "PI-L16", "PI-L17", "OP-L1", "OP-L2", "OP-L3", "OP-L4", "OP-L5", "WAIT-pi", "WAIT-pi-select", "WAIT-pi-esc", "WAIT-pi-confirm"},
}
