//go:build !unix

package service

import (
	"context"
	"fmt"
)

// lockFile has no flock to take on this platform (no backend here locks).
func lockFile(_ context.Context, path string) (func(), error) {
	return nil, fmt.Errorf("lock %s: not supported on this platform", path)
}
