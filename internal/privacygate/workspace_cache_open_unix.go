//go:build darwin || linux

package privacygate

import (
	"os"
	"syscall"
)

func workspaceCacheOpenFlags() (int, bool) {
	// A final-leaf symlink refuses; a FIFO swapped in after Lstat cannot block
	// open while the reader waits to inspect the descriptor's actual type.
	return os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK, true
}
