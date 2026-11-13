//go:build unix

package agents

import (
	"os"
	"syscall"
)

// fileInode returns the file's inode; the archive is replaced by rename on
// every rewrite, so a changed inode proves a rewrite the summary did not see.
func fileInode(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}
