//go:build !windows

package agents

import (
	"os"
	"syscall"
)

// ownedByCurrentUser reports whether info's owner is the current user. When
// the platform gives no owner record it returns true, as before.
func ownedByCurrentUser(info os.FileInfo) bool {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return false
	}
	return true
}
