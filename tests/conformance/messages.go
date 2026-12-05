package main

// MSG-L1's verdict: what a kind's Messages read of the row's turn. This file carries no build tag, so its tests run in
// `go test ./...`; the live row that feeds it (live_messages.go) is behind the conformance tag.

import (
	"fmt"
	"regexp"
	"strings"

	"obor/internal/agents"
)

// The row's marks: the prompt carries msgAsk, the file the agent reads holds msgFileMark, and the reply is msgAnswer
// (MSGR21). Neither the prompt nor the file carries the reply, and the prompt does not carry the file's mark, so a
// result row with msgFileMark is the read's and an assistant row with MSGR21 is the agent's.
const (
	msgAsk      = "MSGQ"
	msgFile     = "msg-probe.txt"
	msgFileMark = "MSGF-7Q3K"
)

var msgAnswer = regexp.MustCompile(`MSGR[\s*]*21`)

// msgVerdict is what rows (a kind's Messages over the turn's transcript) lack of the turn: the user's prompt (a user
// row with msgAsk), the reply (an assistant row with msgAnswer) and the tool call paired with its result (a tool row
// whose ID is a result row's that carries msgFileMark). Empty: all three are there. fact says what each was.
func msgVerdict(rows []agents.Message) (missing []string, fact string) {
	var user, reply, tool, result *agents.Message
	for i := range rows {
		r := &rows[i]
		switch {
		case user == nil && r.Role == agents.RoleUser && strings.Contains(r.Text, msgAsk):
			user = r
		case reply == nil && r.Role == agents.RoleAssistant && msgAnswer.MatchString(r.Text):
			reply = r
		case result == nil && r.Role == agents.RoleResult && r.ID != "" && strings.Contains(r.Text, msgFileMark):
			result = r
		}
	}
	if result != nil {
		for i := range rows {
			if rows[i].Role == agents.RoleTool && rows[i].ID == result.ID {
				tool = &rows[i]
				break
			}
		}
	}
	var parts []string
	if user == nil {
		missing = append(missing, "no user row with "+msgAsk)
	} else {
		parts = append(parts, fmt.Sprintf("user %q", clip(user.Text, 60)))
	}
	if reply == nil {
		missing = append(missing, "no assistant row with MSGR21")
	} else {
		parts = append(parts, fmt.Sprintf("assistant %q", clip(reply.Text, 40)))
	}
	switch {
	case result == nil:
		missing = append(missing, "no result row with the file's "+msgFileMark)
	case tool == nil:
		missing = append(missing, "the result (id "+result.ID+") pairs with no tool row")
	default:
		parts = append(parts, fmt.Sprintf("tool %q %q paired by id %s with its result", tool.Name,
			clip(tool.Text, 60), tool.ID))
	}
	return missing, strings.Join(parts, ", ") + "; rows: " + msgRoles(rows)
}

// msgRoles is how many rows of each role rows holds, in a fixed order ("none" for no rows).
func msgRoles(rows []agents.Message) string {
	n := map[string]int{}
	for _, r := range rows {
		n[r.Role]++
	}
	var out []string
	for _, role := range []string{agents.RoleUser, agents.RoleAssistant, agents.RoleTool, agents.RoleResult} {
		if n[role] > 0 {
			out = append(out, fmt.Sprintf("%s %d", role, n[role]))
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

// clip is s as one line of at most n runes ("…" where it was cut).
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
