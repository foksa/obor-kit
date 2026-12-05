package main

import (
	"context"
	"fmt"

	"obor/internal/app/wire"
	"obor/internal/config"
	"obor/internal/help"
	"obor/internal/project"
)

// interruptCmd is `obor interrupt <agent>`, the owner's: a request to obor serve (wire.MethodInterrupt) that ends the
// agent's turn with its kind's interrupt keys and quits nothing. The agent keeps running and takes the next prompt; what
// its input holds after the keys is the kind's (Claude puts the interrupted prompt back). Serve's reply (INTERRUPTED …),
// or FAIL: serve down or its refusal (exit 1).
func interruptCmd(args []string) int {
	if len(args) != 1 || args[0] == "" {
		fmt.Fprintln(out, "FAIL "+help.Usage("interrupt"))
		return 1
	}
	target := args[0]
	return request(context.Background(), project.OSEnv, func(_ *config.Config, id wire.Envelope) (wire.Req, error) {
		// The envelope's agent is the request's target, not the caller (the owner has no agent name; the web is not an
		// agent): serve's interrupt request documents the exception.
		id.Agent = target
		return &wire.InterruptReq{Envelope: id, Source: "cli"}, nil
	})
}
