package main

import (
	"context"
	"fmt"
	"strings"

	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/project"
)

// answerCmd is `obor answer <agent> <key>… [--text "<t>"]`, the owner's: a request to obor serve (wire.MethodAnswer,
// source cli) that answers the dialog the agent waits at: serve reads its pane once and, only when the agent is
// blocked at that read, sends the keys in order, then the text with Enter (a question's free-text choice; never a
// permission dialog, never to a lane worker). A text with no key before it goes only to a kind whose question takes it
// without a key: at a kind whose free-text choice needs its key first such as Claude, the owner types the answer in the
// agent's terminal instead (the web Terminal or the terminal app). Agents may not run it (the guard denies it). Serve's reply (ANSWERED
// <agent> (<keys>)), or FAIL with its refusal's prose (the agent at no dialog, a key outside the set, a text the dialog
// takes none of, …) or serve down (exit 1).
func answerCmd(args []string) int {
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
