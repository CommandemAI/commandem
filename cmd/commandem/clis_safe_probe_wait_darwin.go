//go:build darwin

package main

import "syscall"

// waitProbeLeaderExit blocks until pid has exited without reaping it. Darwin's
// wait4 ignores WNOWAIT (the child is reaped), so a kqueue NOTE_EXIT watch is
// used: it reports the exit and leaves the zombie in place.
func waitProbeLeaderExit(pid int) {
	kq, err := syscall.Kqueue()
	if err != nil {
		return
	}
	defer syscall.Close(kq)
	ev := syscall.Kevent_t{Ident: uint64(pid), Filter: syscall.EVFILT_PROC, Flags: syscall.EV_ADD | syscall.EV_ONESHOT, Fflags: syscall.NOTE_EXIT}
	out := make([]syscall.Kevent_t, 1)
	for {
		n, err := syscall.Kevent(kq, []syscall.Kevent_t{ev}, out, nil)
		if err == syscall.EINTR {
			continue
		}
		// An error here (ESRCH) means the leader already exited: it is our own
		// unreaped child, so it is a zombie and the pid is still ours.
		_ = n
		return
	}
}
