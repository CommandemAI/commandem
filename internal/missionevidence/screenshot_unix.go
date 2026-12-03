//go:build unix

package missionevidence

import (
	"os"
	"syscall"
)

func openScreenshot(path string) (*os.File, error) {
	// The source can change after Lstat. Do not follow a replacement link or
	// hang while opening a replacement FIFO.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
