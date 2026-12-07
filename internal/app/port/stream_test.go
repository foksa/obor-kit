package port

import (
	"errors"
	"testing"
)

// The rule a scroll's branch needs: the wheel is view (web.control alone), the PageUp/PageDown keys are input (the
// role's permission too).
func TestScrollRule(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		rule ScrollRule
		want [2]bool // Wheel, Keys may go
	}{
		{"web.control off", ScrollRule{}, [2]bool{false, false}},
		{"a view-only role", ScrollRule{Control: true}, [2]bool{true, false}},
		{"a prompted agent", ScrollRule{Control: true, Input: true}, [2]bool{true, true}},
		{"input without control", ScrollRule{Input: true}, [2]bool{false, false}},
	} {
		for i, branch := range []struct {
			name string
			err  error
		}{{"wheel", c.rule.Wheel()}, {"keys", c.rule.Keys()}} {
			if (branch.err == nil) != c.want[i] {
				t.Errorf("%s: %s = %v, want may go %v", c.name, branch.name, branch.err, c.want[i])
			}
			if branch.err != nil && !errors.Is(branch.err, InputRefused) {
				t.Errorf("%s: %s = %v, want InputRefused", c.name, branch.name, branch.err)
			}
		}
	}
}
