//go:build darwin

package capbroker

import (
	"errors"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// socketPeerPID returns the pid on the other end of a Unix socket (Darwin
// LOCAL_PEERPID) and a non-nil error when it cannot be determined. A re-audit
// (2026-09-11) found that returning 0-on-any-failure let a caller SKIP the
// lineage check by closing the socket after writing (LOCAL_PEERPID then returns
// ENOTCONN): the caller keeps the side effect, loses only the output. So the
// error is now surfaced and the broker treats a darwin failure as DENY (the
// non-darwin errNoPeer stub is refused too). Read it right after Accept, before the
// peer can close.
func socketPeerPID(conn net.Conn) (int, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errors.New("capbroker: not a unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var pid int
	var gerr error
	_ = raw.Control(func(fd uintptr) {
		p, e := syscall.GetsockoptInt(int(fd), 0, 0x002 /* LOCAL_PEERPID */)
		if e != nil {
			gerr = e
			return
		}
		pid = p
	})
	if gerr != nil {
		return 0, gerr
	}
	if pid <= 0 {
		return 0, errors.New("capbroker: peer pid unavailable")
	}
	return pid, nil
}

// peerProcessTable snapshots pid->ppid for EVERY process in ONE `ps` call, so
// the lineage walk reads a consistent view. This replaced a per-hop `ps -p`
// walk that a re-audit (2026-09-11) showed was fail-open to a reap race: an
// attacker forked the caller and let the parent exit between two lookups, so
// the mid-walk error skipped the check (measured 100% at <=8ms). One snapshot
// removes the race -- a pid missing from the table is decided (deny), not skipped.
func peerProcessTable() (map[int]int, error) {
	out, err := exec.Command("/bin/ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return nil, err
	}
	tbl := make(map[int]int, 512)
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) != 2 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil {
			tbl[pid] = ppid
		}
	}
	return tbl, nil
}
