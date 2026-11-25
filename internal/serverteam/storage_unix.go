//go:build !windows

package serverteam

import (
	"os"
	"syscall"
)

// CheckStorageSupport lets server startup refuse before preparing its data directory.
func CheckStorageSupport() error { return nil }

func prepareTeamStorage(dir string) error {
	return os.MkdirAll(dir, 0o700)
}

func openTeamFile(path string, flags int) (*os.File, error) {
	return os.OpenFile(path, flags|syscall.O_NOFOLLOW, 0o600)
}
