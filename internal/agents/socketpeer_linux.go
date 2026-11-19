//go:build linux

package agents

import (
	"net"
	"syscall"

	"golang.org/x/sys/unix"
)

func socketPeerPID(conn net.Conn) int {
	uc, ok := conn.(syscall.Conn)
	if !ok {
		return 0
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0
	}
	var pid int
	if err := raw.Control(func(fd uintptr) {
		if cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED); err == nil {
			pid = int(cred.Pid)
		}
	}); err != nil {
		return 0
	}
	return pid
}
