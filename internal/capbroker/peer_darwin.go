//go:build darwin

package capbroker

import (
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// socketPeerPID returns the pid on the other end of a Unix socket (Darwin
// LOCAL_PEERPID), or 0. Used with peerPgid to bind a caller to the run's
// process group (design attack #12); best-effort -- 0 means the group check
// is skipped, which is acceptable since the token + the whole-argv match + the
// hardened exec are the load-bearing controls.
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
		if p, e := syscall.GetsockoptInt(int(fd), 0, 0x002 /* LOCAL_PEERPID */); e == nil {
			pid = p
		}
	})
	return pid
}

// peerPPID returns the parent pid of pid via `ps` (no cgo), for the lineage
// walk that binds a caller to its run supervisor (design attack #12). `ps -o
// ppid=` is the portable proc read the rest of the codebase already uses.
func peerPPID(pid int) (int, error) {
	out, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}
