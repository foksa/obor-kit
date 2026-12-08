package wire

import (
	"testing"
)

// OwnAnswer by table: a lead's own answer goes to a question; never a lane worker's.
func TestOwnAnswer(t *testing.T) {
	for class, own := range map[string]bool{RoleLead: true, RoleWorker: false} {
		if got := OwnAnswer(class); got != own {
			t.Errorf("OwnAnswer(%s) = %v, want %v", class, got, own)
		}
	}
}
