//go:build darwin || linux

package support

import (
	"os"
	"syscall"
)

func privacyOverrideOpenFlags() (int, bool) {
	return os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK, true
}
