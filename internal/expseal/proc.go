package expseal

import (
	"os"
	"syscall"
)

// processAlive reports whether pid names a live process. Unsupported
// platforms report false (unknown is treated as not alive; the recent-edit
// guard still applies).
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || err == syscall.EPERM
}
