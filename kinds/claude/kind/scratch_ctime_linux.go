//go:build linux

package kind

import (
	"syscall"
	"time"
)

// statChangeTime is st's change time (what a rename sets).
func statChangeTime(st *syscall.Stat_t) time.Time {
	return time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
}
