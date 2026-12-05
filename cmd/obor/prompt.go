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

// promptCmd is `obor prompt <agent> "<text>" [--clear]`, the owner's own: a request to the project's serve
// (wire.MethodOwnerPrompt, source cli), which types the text untagged into the pane of the lead, a role agent or a
// drive agent as the agent's own user turn (a draft in its input stays, the text after it), records it, and ends the
// lead's wait on the owner. With --clear the agent's input line is replaced first (its kind's clear keys), not typed
// after. Agents may not run it (the guard denies it; serve refuses a caller with a role). Serve's reply (PROMPTED …),
// or FAIL with its refusal's prose (a lane worker, an agent not running or at a dialog, a text too long for the
// terminal, …) or serve down (exit 1).
func promptCmd(args []string) int {
	clear := false
	if n := len(args); n == 3 && args[2] == "--clear" {
		clear, args = true, args[:2]
	}
	if len(args) != 2 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" {
		fmt.Fprintln(out, "FAIL "+help.Usage("prompt"))
		return 1
	}
	return request(context.Background(), project.OSEnv, func(_ *config.Config, id wire.Envelope) (wire.Req, error) {
		return &wire.OwnerPromptReq{Envelope: id, To: args[0], Text: args[1], Source: wire.PromptCLI, Clear: clear}, nil
	})
}
