//go:build !windows

package tokens

import (
	"os"
	"syscall"
)

// fileInode is the file's inode: part of the cache identity so a file replaced
// by a same-size, same-mtime copy (a restore, an atomic rewrite) still misses.
func fileInode(info os.FileInfo) uint64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}
