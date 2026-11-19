//go:build windows

package instructions

import "os"

func inodeOf(fi os.FileInfo) uint64 { return 0 }
