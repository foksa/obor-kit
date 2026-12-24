package project

import "fmt"

// NoTypeError is a role agent whose roles.<Role> is not set: a placement is refused before a pane is placed. Its text
// is the refusal without the `obor setup role` hint (PlaceAgent adds that), so the owner's Start can recognise it and
// answer no_type with the start wording.
type NoTypeError struct {
	Role, Agent string
}

func (e NoTypeError) Error() string {
	return fmt.Sprintf("roles.%s is not set (a model ref, e.g. <model>[:<effort>]): a new pane for %s needs it", e.Role, e.Agent)
}
