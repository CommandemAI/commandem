//go:build !windows

package gitbin

import (
	"os"
	"syscall"
)

// untrustedOwner reports a binary owned by neither root nor the current user:
// one another user can swap is not trusted.
func untrustedOwner(st os.FileInfo) bool {
	sys, ok := st.Sys().(*syscall.Stat_t)
	return ok && sys.Uid != 0 && int(sys.Uid) != os.Getuid()
}
