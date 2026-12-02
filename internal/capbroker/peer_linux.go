//go:build linux

package capbroker

import (
	"errors"
	"net"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// Linux caller-binding (design attack #12) for the Outpost `commandem node`,
// which runs unattended agent work and is the platform most likely to be
// co-tenanted with other same-uid processes. This closes the gap a 2026-09-11
// audit named: without it, a same-uid process holding the routing token reached
// the broker regardless of lineage. socketPeerPID uses SO_PEERCRED (captured at
// connect, so -- unlike darwin's LOCAL_PEERPID -- it survives the peer closing);
// peerProcessTable snapshots pid->ppid from /proc. The broker's handle() treats
// any failure as DENY on Linux (the remaining-platform stub also refuses).

func socketPeerPID(conn net.Conn) (int, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, errors.New("capbroker: not a unix socket")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *unix.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if cerr != nil {
		return 0, cerr
	}
	if cred == nil || cred.Pid <= 0 {
		return 0, errors.New("capbroker: peer pid unavailable")
	}
	return int(cred.Pid), nil
}

// peerProcessTable snapshots pid->ppid from /proc/<pid>/stat in one pass (a
// consistent-enough view; the broker captures it atomically with the peer pid).
func peerProcessTable() (map[int]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	tbl := make(map[int]int, 512)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue // not a pid dir
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue // process gone; fine, absence -> deny at walk
		}
		if ppid, ok := parseProcPPID(string(data)); ok {
			tbl[pid] = ppid
		}
	}
	return tbl, nil
}
