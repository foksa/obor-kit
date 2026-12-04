package agents

import "sync"

// CheckKindEffort is checkEffort, for a test kind no registry holds.
var CheckKindEffort = checkEffort

// ResetEffortWarnings forgets the effort warnings this process logged, so a test starts with none.
var ResetEffortWarnings = func() { effortWarnings = sync.Map{} }
