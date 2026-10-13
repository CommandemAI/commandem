//go:build darwin

package chattransport

import (
	"errors"
	"net"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// DefaultPeerIdentity uses kernel credentials. A wire PID is never trusted.
func DefaultPeerIdentity(conn *net.UnixConn) (Peer, error) {
	var peer Peer
	raw, err := conn.SyscallConn()
	if err != nil {
		return peer, err
	}
	var inner error
	err = raw.Control(func(fd uintptr) {
		credential, e := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		if e != nil {
			inner = e
			return
		}
		pid, e := unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
		if e != nil || pid <= 0 {
			inner = problem(ErrAuth)
			return
		}
		peer = Peer{UID: credential.Uid, PID: pid}
	})
	if err != nil {
		return peer, err
	}
	if inner != nil {
		return peer, inner
	}
	return peer, nil
}

func processPresence(pid int) ProcessState {
	err := unix.Kill(pid, 0)
	if err == nil || errors.Is(err, unix.EPERM) {
		return ProcessAlive
	}
	if errors.Is(err, unix.ESRCH) {
		return ProcessDead
	}
	return ProcessUnknown
}

func fileIdentity(info os.FileInfo) (FileIdentity, error) {
	value, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return FileIdentity{}, problem(ErrAuth)
	}
	return FileIdentity{Device: uint64(value.Dev), Inode: value.Ino, UID: value.Uid}, nil
}

func openCredential(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}
