package app

import (
	"context"
	"errors"
	"fmt"
)

// callClaim is a call in flight (proj.calling): the request that took its key runs the call, and a request with the
// same key meanwhile waits on done and answers with the first one's reply or refusal.
type callClaim struct {
	done  chan struct{}
	reply string
	err   error
}

// joinCall answers method's call callID in p once: with the stored reply when the log records the call, else with the
// answer of the request that holds the key's claim now (waited for; ctx bounds the wait), else with do run under the
// key's claim. The claim is released when do returns, with its reply or its refusal: a retry after a refusal is decided
// afresh, and one after a reply finds it stored (do records its fact before it returns). No lock is held while do
// runs: a request with another key, of this method or another, waits for nothing. A request with no call id runs do
// with no claim.
func (a *App) joinCall(ctx context.Context, p *proj, method, callID string, do func() (string, error)) (string, error) {
	if callID == "" {
		return do()
	}
	key := verdictStep(method, callID)
	a.mu.Lock()
	if reply, stored := p.folded.calls[key]; stored {
		a.mu.Unlock()
		return reply, nil
	}
	if c := p.calling[key]; c != nil {
		a.mu.Unlock()
		select {
		case <-c.done:
			return c.reply, c.err
		case <-ctx.Done():
			return "", fmt.Errorf("%s: call %s is still in flight: %w", method, callID, ctx.Err())
		}
	}
	c := &callClaim{done: make(chan struct{}), err: errors.New(method + ": call " + callID + " ended with no answer")}
	p.calling[key] = c
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(p.calling, key)
		a.mu.Unlock()
		close(c.done)
	}()
	c.reply, c.err = do()
	return c.reply, c.err
}
