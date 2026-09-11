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
// LOCAL_PEERPID), or 0. Used with peerProcessTable to bind a caller to the run
// by lineage (design attack #12); best-effort -- 0 means the lineage check is
// skipped, which is acceptable since the token + the whole-argv match + the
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

// peerProcessTable snapshots pid->ppid for EVERY process in ONE `ps` call, so
// the lineage walk reads a consistent view. This replaced a per-hop `ps -p`
// walk that a re-audit (2026-09-11) showed was fail-open to a reap race: an
// attacker forked the caller and let the parent exit between two lookups, so
// the mid-walk error skipped the check (measured 100% at <=8ms). One snapshot
// removes the race -- a pid missing from the table is decided (deny), not skipped.
func peerProcessTable() (map[int]int, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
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
