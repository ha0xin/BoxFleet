//go:build linux

package agent

import "golang.org/x/sys/unix"

// checkSystemClockSync queries the Linux kernel NTP discipline via adjtimex(2).
// It requires no external tools (works on both systemd and OpenRC) and returns
// false when the kernel considers the UTC clock unsynchronized (STA_UNSYNC or
// TIME_ERROR).
func checkSystemClockSync() (bool, error) {
	var tx unix.Timex
	state, err := unix.Adjtimex(&tx)
	if err != nil {
		return false, err
	}
	if state == unix.TIME_ERROR {
		return false, nil
	}
	return (tx.Status & unix.STA_UNSYNC) == 0, nil
}
