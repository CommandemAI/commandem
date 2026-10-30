//go:build unix

package main

import (
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// Inherited blocking os.Stdin/Stdout are not necessarily runtime-pollable.
// Close cannot interrupt their blocked syscall. Wrap an exclusive CLOEXEC
// duplicate that is nonblocking BEFORE os.NewFile registers it with netpoll.
// SyscallConn avoids File.Fd, which can switch a pollable file back to blocking.
func newConsumerFilePort(original *os.File) (*consumerFilePort, error) {
	raw, err := original.SyscallConn()
	if err != nil {
		return nil, err
	}
	descriptor := -1
	var setupErr error
	if err = raw.Control(func(fd uintptr) {
		var stat unix.Stat_t
		if setupErr = unix.Fstat(int(fd), &stat); setupErr != nil {
			return
		}
		if kind := stat.Mode & unix.S_IFMT; kind != unix.S_IFIFO && kind != unix.S_IFSOCK {
			setupErr = consumerError("io")
			return
		}
		descriptor, setupErr = unix.FcntlInt(fd, unix.F_DUPFD_CLOEXEC, 0)
		if setupErr == nil {
			setupErr = unix.SetNonblock(descriptor, true)
		}
	}); err != nil || setupErr != nil {
		if descriptor >= 0 {
			unix.Close(descriptor)
		}
		return nil, consumerError("io")
	}
	file := os.NewFile(uintptr(descriptor), "owned-chat-consumer-port")
	if file == nil {
		unix.Close(descriptor)
		return nil, consumerError("io")
	}
	// Regular files and unsupported endpoints cannot satisfy the interruptible
	// I/O contract. Refuse before spawning workers, instead of losing a join.
	if err := file.SetDeadline(time.Time{}); err != nil {
		file.Close()
		return nil, consumerError("io")
	}
	return &consumerFilePort{File: file, original: original}, nil
}
