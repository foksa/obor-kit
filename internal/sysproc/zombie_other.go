//go:build unix && !linux

package sysproc

// zombie: no /proc to read, so no pid counts as a zombie; Alive goes by signal 0 alone.
func zombie(pid int) bool { return false }
