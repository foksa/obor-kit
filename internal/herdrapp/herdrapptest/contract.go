package herdrapptest

import (
	_ "embed"
	"slices"
)

//go:embed testdata/herdr-app-0.1.16.commands.json
var contract []byte

// Contract is the committed copy of herdr-app MinVersion's `herdr-app commands`: what herdrapp.Commands is checked
// against and what herdrapp.Drift compares an installed app with.
func Contract() []byte { return slices.Clone(contract) }
