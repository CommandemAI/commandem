//go:build !unix

package agents

import "os"

// fileInode is unavailable here; size+mtime still detect a rewrite.
func fileInode(os.FileInfo) uint64 { return 0 }
