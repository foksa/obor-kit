package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"obor/internal/agents"
	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/project"
)

// answerCmd is `obor answer <agent> <key>… [--text "<t>"]`, the owner's: a request to obor serve (wire.MethodAnswer,
// source cli) that answers the dialog the agent waits at: serve reads its pane once and, only when the agent is
// blocked at that read, sends the keys in order, then the text with Enter (a question's free-text choice; never a
// permission dialog, never to a lane worker). Agents may not run it (the guard denies it). Serve's reply (ANSWERED
// <agent> (<keys>)), or FAIL with its refusal's prose (the agent at no dialog, a key outside the set, a text the dialog
// takes none of, …) or serve down (exit 1).
//
// `obor answer <agent> choose <digit> | text "<t>" | next | back | submit [--step <n>] | go <step>` is each keys-face
// action's twin (the web's {action}; go walks back or next until that step, 1-based, shows; --step names the step the
// action is meant for, and serve refuses it, mismatch, when its first read shows another): serve walks the action into
// the question dialog the agent's screen shows, by its kind's keys, until the action's own end. Serve's reply (ANSWERED <agent> (<action>: <n> keys), or PARTIAL <agent> (<action>): <why>), or
// FAIL with its refusal (busy, gone, no_text, mismatch, …).
func answerCmd(args []string) int {
	if len(args) >= 2 && isAction(args[1]) {
		return actionCmd(args)
	}
	var keys []string
	text, hasText := "", false
	for i := 0; i < len(args); i++ {
		if args[i] == "--text" && i+1 < len(args) && !hasText {
			text, hasText = args[i+1], true
			i++
			continue
		}
		keys = append(keys, args[i])
	}
	usage := len(keys) == 0 || strings.TrimSpace(keys[0]) == "" || hasText && strings.TrimSpace(text) == "" ||
		len(keys) == 1 && !hasText
	for _, k := range keys {
		if strings.HasPrefix(k, "-") || k == "" {
			usage = true
		}
	}
	if usage {
		fmt.Fprintln(out, "FAIL "+help.Usage("answer"))
		return 1
	}
	target := keys[0]
	return request(context.Background(), project.OSEnv, func(_ *config.Config, id wire.Envelope) (wire.Req, error) {
		// The envelope's agent is the request's target, not the caller (the owner has no agent name; the web is not an
		// agent), as for obor interrupt.
		id.Agent = target
		return &wire.AnswerReq{Envelope: id, Keys: keys[1:], Text: text, Source: wire.PromptCLI}, nil
	})
}

// isAction: word is a keys-face action's name (no key of the answer's set is one).
func isAction(word string) bool {
	switch word {
	case agents.ActionChoose, agents.ActionText, agents.ActionNext, agents.ActionBack, agents.ActionSubmit, agents.ActionGo:
		return true
	}
	return false
}

// actionCmd is answerCmd's action form, args <agent> <action> [<digit>|"<text>"|<step>] [--step <n>]: choose takes a
// digit 1-9, text one non-empty text, go a step 1 or more, next, back and submit nothing more; each but go may end in
// --step and the step it is meant for, 1 or more (FAIL with the usage otherwise).
func actionCmd(args []string) int {
	target, action := args[0], args[1]
	req := wire.AnswerReq{Action: action, Source: wire.PromptCLI}
	usage := strings.TrimSpace(target) == "" || strings.HasPrefix(target, "-")
	if n := len(args); action != agents.ActionGo && n >= 4 && args[n-2] == "--step" {
		step, err := strconv.Atoi(args[n-1])
		usage = usage || err != nil || step < 1
		req.Step, args = step, args[:n-2]
	}
	switch action {
	case agents.ActionChoose:
		d, err := strconv.Atoi(argAt(args, 2))
		usage = usage || len(args) != 3 || err != nil || d < 1 || d > 9
		req.Digit = d
	case agents.ActionGo:
		n, err := strconv.Atoi(argAt(args, 2))
		usage = usage || len(args) != 3 || err != nil || n < 1
		req.Step = n
	case agents.ActionText:
		usage = usage || len(args) != 3 || strings.TrimSpace(args[2]) == ""
		req.Text = argAt(args, 2)
	default:
		usage = usage || len(args) != 2
	}
	if usage {
		fmt.Fprintln(out, "FAIL "+help.Usage("answer"))
		return 1
	}
	return request(context.Background(), project.OSEnv, func(_ *config.Config, id wire.Envelope) (wire.Req, error) {
		id.Agent = target // the request's target, not the caller (answerCmd's)
		req.Envelope = id
		return &req, nil
	})
}

// argAt is args[i], "" past its end.
func argAt(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}
