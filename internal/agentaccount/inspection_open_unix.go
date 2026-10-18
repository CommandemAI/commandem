//go:build darwin || linux

package agentaccount

import (
	"os"
	"syscall"
)

func inspectionOpenFlags() (int, bool) {
	return os.O_RDONLY | syscall.O_NONBLOCK | syscall.O_NOFOLLOW, true
}
