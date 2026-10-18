//go:build darwin || linux

package approvalexplain

import (
	"os"

	"golang.org/x/sys/unix"
)

// The root itself must be a real existing directory. Its admitted descriptor,
// rather than another pathname lookup, anchors the fixed flat journal leaf.
// O_NONBLOCK avoids waiting for a FIFO writer before descriptor type checking.
func openRegularAt(root, leaf string) (file *os.File, resultErr error) {
	directory, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		if err == unix.ELOOP || err == unix.ENOTDIR {
			return nil, errRefused
		}
		return nil, err
	}
	defer func() {
		if closeErr := unix.Close(directory); closeErr != nil && resultErr == nil {
			if file != nil {
				// If parent-descriptor teardown fails, do not hand the leaf to a
				// caller as a fully admitted read. Close once, never retry a PID/fd.
				if leafCloseErr := file.Close(); leafCloseErr != nil {
					resultErr = leafCloseErr
				}
				file = nil
			}
			if resultErr == nil {
				resultErr = closeErr
			}
		}
	}()
	fd, err := unix.Openat(directory, leaf, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		if err == unix.ELOOP || err == unix.ENXIO {
			return nil, errRefused
		}
		return nil, err
	}
	file = os.NewFile(uintptr(fd), "approval journal")
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		if closeErr := file.Close(); closeErr != nil {
			return nil, closeErr
		}
		return nil, errRefused
	}
	return file, nil
}
