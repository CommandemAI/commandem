//go:build darwin

package agents

import (
	"net"
	"syscall"
)

// socketPeerPID returns the pid of the process on the other end of a Unix
// socket (Darwin LOCAL_PEERPID), or 0 when it cannot be determined.
func socketPeerPID(conn net.Conn) int {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0
	}
	var pid int
	_ = raw.Control(func(fd uintptr) {
		// LOCAL_PEERPID = 0x002 on Darwin; SOL_LOCAL = 0.
		if p, e := syscall.GetsockoptInt(int(fd), 0, 0x002); e == nil {
			pid = p
		}
	})
	return pid
}
