//go:build !linux

package agent

func checkSystemClockSync() (bool, error) {
	return true, nil
}
