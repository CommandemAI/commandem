//go:build windows

package antigravitybin

import (
	"errors"
	"os"
)

var errUnsupported = errors.New("Antigravity account homes are not supported on Windows")

// Managed account homes rely on POSIX ownership, symlink overlays and flock.
// On Windows they fail closed with a clear error rather than pretending.
func platformSupported() error { return errUnsupported }

func ownedByCurrentUser(os.FileInfo) bool { return false }

func tryLock(*os.File) error { return errUnsupported }

func unlock(*os.File) {}
