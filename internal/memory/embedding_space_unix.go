//go:build darwin || linux

package memory

import (
	"golang.org/x/sys/unix"
	"os"
)

func embeddingHelperSupported() bool { return true }

func openEmbeddingHelper(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrEmbeddingSpaceUnavailable
	}
	return os.NewFile(uintptr(fd), "embedding helper identity"), nil
}
