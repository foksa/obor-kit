//go:build darwin

package kind

import (
	"syscall"
	"time"
)

// statChangeTime is st's change time (what a rename sets).
func statChangeTime(st *syscall.Stat_t) time.Time {
	return time.Unix(st.Ctimespec.Sec, st.Ctimespec.Nsec)
}
