//go:build !windows

package privatedemo

import (
	"io/fs"
	"os"
	"syscall"
)

// owned reports whether fi is owned by the current process's UID and, for a
// regular file, has no other hard links pointing at its inode (a hard-linked
// file could be written through a path this package never checked). Both
// facts come from the POSIX syscall.Stat_t that fs.FileInfo.Sys() exposes on
// unix platforms; see ownership_windows.go for why there is no equivalent
// check there.
func owned(fi fs.FileInfo) bool {
	s, ok := fi.Sys().(*syscall.Stat_t)
	return ok && s.Uid == uint32(os.Getuid()) && (!fi.Mode().IsRegular() || s.Nlink == 1)
}
