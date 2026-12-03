//go:build !windows

package buildslot

import "syscall"

func groupAndSession() (pgid, sid int) {
	pgid, _ = syscall.Getpgid(0)
	r, _, e := syscall.Syscall(syscall.SYS_GETSID, 0, 0, 0)
	if e == 0 {
		sid = int(r)
	}
	return pgid, sid
}

// pidExists is signal 0: EPERM still means the process exists.
func pidExists(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
