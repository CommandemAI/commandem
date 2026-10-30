//go:build darwin || linux

package cliupdate

import (
	"errors"
	"syscall"
)

func maintenanceOriginalGroupAbsent(pgid int) bool {
	return pgid > 1 && errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
}
