//go:build unix

package account

import "golang.org/x/sys/unix"

func readWriteDir(path string) bool {
	return unix.Access(path, unix.R_OK|unix.W_OK|unix.X_OK) == nil
}
