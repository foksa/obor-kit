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

// idleCmd is `obor idle [--owner] ["<why>"]`, the lead's or the owner's: with a text, it acknowledges the idle state
// obor serve announced ("[obor] idle: nothing in flight …") and records why nothing is in flight; with none, it shows
// the state (IDLE …, or NOT IDLE: <what is in flight>). --owner "<why>" records an owner-wait, idle or not: while it is
// in force a new idle state needs no acknowledgement and the owner is notified once; the owner's typed prompt to the
// lead, a plain obor idle "<why>" (also when the owner answered you some other way) or 12 hours end it, and the
// lead's own dispatch, brief or review request keeps it in force. A dispatch, a waiting dispatch or a review request
// ends the idle state as well. Serve's reply is printed; FAIL: serve down, its refusal (not the lead or the owner) or
// a usage error.
func idleCmd(args []string) int {
	owner := len(args) > 0 && args[0] == "--owner"
	if owner {
		args = args[1:]
	}
	if len(args) > 1 || len(args) == 1 && strings.TrimSpace(args[0]) == "" || owner && len(args) == 0 {
		fmt.Fprintln(out, "FAIL "+help.Usage("idle"))
		return 1
	}
	why := ""
	if len(args) == 1 {
		why = args[0]
	}
	return request(context.Background(), project.OSEnv, func(_ *config.Config, id wire.Envelope) (wire.Req, error) {
		return &wire.IdleReq{Envelope: id, Why: why, Owner: owner}, nil
	})
}
