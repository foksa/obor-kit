package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"

	"obor/internal/agents"
)

// claudeQuiet are the two settings keys every Claude session the live tier starts sets false: the owner's
// ~/.claude/settings.json turns on Remote Control and push notifications, and a throwaway session that leaves these
// keys out loads it and pushes to the owner's phone. obor's own non-lead launches get them from the Claude kind's
// nonLead; every hand-built Claude start goes through claudeArgs.
var claudeQuiet = map[string]any{"agentPushNotifEnabled": false, "remoteControlAtStartup": false}

// claudeArgs is a Claude start's argv with claudeQuiet in its one --settings flag: an existing --settings value
// (inline JSON or a file's) is merged under claudeQuiet and its flag replaced, as Claude reads one --settings flag
// and drops the others. A start whose one --settings already sets both keys false is left as it is (a file stays a
// file); other keys the row sets stay. The merged flag goes first, before any prompt the row put at the end.
func claudeArgs(args []string) []string {
	var values []string
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if v, ok := strings.CutPrefix(args[i], "--settings="); ok {
			values = append(values, v)
			continue
		}
		if args[i] != "--settings" {
			rest = append(rest, args[i])
			continue
		}
		if i+1 >= len(args) {
			panic("conformance: Claude --settings names no value: " + strings.Join(args, " "))
		}
		i++
		values = append(values, args[i])
	}
	if len(values) == 1 && claudeQuietIn(claudeValue(values[0])) {
		return slices.Clone(args)
	}
	merged := map[string]any{}
	for _, v := range values {
		merged = agents.MergePatch(merged, claudeValue(v))
	}
	b, err := json.Marshal(agents.MergePatch(merged, claudeQuiet))
	if err != nil {
		panic("conformance: Claude settings: " + err.Error())
	}
	return append([]string{"--settings", string(b)}, rest...)
}

// claudeValue is a Claude --settings value as a settings object: inline JSON, or the JSON object of the file it names.
func claudeValue(v string) map[string]any {
	if strings.TrimSpace(v) == "" {
		panic("conformance: Claude --settings names no value")
	}
	b := []byte(v)
	if !strings.HasPrefix(strings.TrimSpace(v), "{") {
		var err error
		if b, err = os.ReadFile(v); err != nil {
			panic("conformance: Claude --settings " + v + ": " + err.Error())
		}
	}
	m, err := agents.JSONObject(b)
	if err != nil {
		panic("conformance: Claude --settings " + v + ": " + err.Error())
	}
	return m
}

// claudeQuietIn: m sets both claudeQuiet keys false.
func claudeQuietIn(m map[string]any) bool {
	for k := range claudeQuiet {
		if v, ok := m[k].(bool); !ok || v {
			return false
		}
	}
	return true
}
