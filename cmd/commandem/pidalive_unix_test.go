//go:build !windows

package main

import (
	"errors"
	"syscall"
)

// pidGone reports whether pid has definitely exited (ESRCH). Mirrors the
// pidAlive/pidGone split already duplicated per-package in internal/agents,
// internal/approvals, and internal/incognito (each with its own
// alive_unix.go/alive_windows.go pair) -- same idiom, test-only here since
// TestWebChatDisconnectCancelsAgent is the only caller.
func pidGone(pid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
