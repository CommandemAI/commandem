//go:build darwin || linux

package stafflaunch

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func readPrivateReceipt(supportDir, leaf string) ([]byte, error) {
	const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	const fileFlags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	dir, err := unix.Open(supportDir, dirFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("staff launch receipt directory is unavailable")
	}
	defer func() { _ = unix.Close(dir) }()
	for _, part := range []string{"orchestration", "staff", "launch-receipts"} {
		next, err := unix.Openat(dir, part, dirFlags, 0)
		if err != nil {
			return nil, fmt.Errorf("staff launch receipt directory is unavailable")
		}
		_ = unix.Close(dir)
		dir = next
	}
	var info unix.Stat_t
	if err := unix.Fstat(dir, &info); err != nil || info.Mode&0o7777 != 0o700 || info.Uid != uint32(unix.Geteuid()) {
		return nil, fmt.Errorf("staff launch receipt directory is not private")
	}
	fd, err := unix.Openat(dir, leaf, fileFlags, 0)
	if err != nil {
		return nil, fmt.Errorf("staff launch receipt is unavailable")
	}
	file := os.NewFile(uintptr(fd), "staff launch receipt")
	defer file.Close()
	if err := unix.Fstat(fd, &info); err != nil || info.Mode&unix.S_IFMT != unix.S_IFREG ||
		info.Mode&0o7777 != 0o600 || info.Uid != uint32(unix.Geteuid()) || info.Nlink != 1 {
		return nil, fmt.Errorf("staff launch receipt is not a private regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxReceiptBytes+1))
	if err != nil || len(raw) > maxReceiptBytes {
		return nil, fmt.Errorf("staff launch receipt exceeds its read limit or is unreadable")
	}
	return raw, nil
}
