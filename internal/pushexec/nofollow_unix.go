//go:build !windows

package pushexec

import (
	"os"
	"syscall"
)

// openNoFollow opens path read-only and fails (ELOOP) if its last element is a
// symlink, so the file checked is the file read.
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
}
