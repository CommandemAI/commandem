//go:build darwin || linux

package cliupdate

import (
	"errors"
	"os"
	"syscall"
)

func activityFileInfoSafe(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm()&0400 == 0 {
		return false
	}
	identity, ok := info.Sys().(*syscall.Stat_t)
	return ok && identity.Uid == uint32(os.Geteuid()) && identity.Nlink == 1
}

// O_NONBLOCK prevents an untrusted regular-file-to-FIFO swap from blocking open;
// O_NOFOLLOW refuses the final symlink. No file is created, repaired or chmod'd.
func openActivityFile(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("activity input must be regular")
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "activity-input")
	info, err := f.Stat()
	if err == nil {
		if !activityFileInfoSafe(before) || !activityFileInfoSafe(info) || !os.SameFile(before, info) {
			err = errors.New("activity input identity unconfirmed")
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
