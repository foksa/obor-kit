package main

import (
	"os"

	"obor/internal/help"
	"obor/internal/selfexec"
)

// fromCmd is `obor from <kit> <args…>`: launchd's entry, not a command people type. The signed binary at
// ~/.obor/bin/obor runs it with a project's kit and serve (or web) as the arguments, and it replaces this process
// with the kit's shim, <kit>/bin/obor <args…>, which picks the kit's binary. A kit with no executable shim: one
// line naming its path, exit 1.
func fromCmd(args []string) int {
	if len(args) == 0 {
		errf("%s", help.Usage("from"))
		return 2
	}
	kit, rest := args[0], args[1:]
	shim := selfexec.Shim(kit)
	if fi, err := os.Stat(shim); err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0 {
		errf("obor: no executable %s to exec", shim)
		return 1
	}
	if err := selfexec.Exec(kit, rest); err != nil {
		errf("obor: exec %s: %v", shim, err)
		return 1
	}
	return 1 // selfexec.Exec returns only on failure
}
