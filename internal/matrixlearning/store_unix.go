//go:build darwin || linux

package matrixlearning

import (
	"golang.org/x/sys/unix"
	"os"
	"syscall"
)

func storeSupported() bool { return true }
func storeOpenRoot(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "matrix learning directory"), nil
}
func storeOpenAt(dir *os.File, name string, flags int, mode os.FileMode) (*os.File, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, uint32(mode))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "matrix learning record"), nil
}
func storeOpenDirAt(dir *os.File, name string) (*os.File, error) {
	return storeOpenAt(dir, name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
}
func storeMkdirAt(dir *os.File, name string) error { return unix.Mkdirat(int(dir.Fd()), name, 0o700) }
func storeLinkAt(from *os.File, name string, to *os.File, target string) error {
	return unix.Linkat(int(from.Fd()), name, int(to.Fd()), target, 0)
}
func storeUnlinkAt(dir *os.File, name string) error { return unix.Unlinkat(int(dir.Fd()), name, 0) }
func storeTryLock(file *os.File) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if err == unix.EWOULDBLOCK || err == unix.EAGAIN {
			return ErrStoreBusy
		}
		return ErrStoreRefused
	}
	return nil
}
func storeTryReadLock(file *os.File) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
		if err == unix.EWOULDBLOCK || err == unix.EAGAIN {
			return ErrStoreBusy
		}
		return ErrStoreRefused
	}
	return nil
}
func storeUnlock(file *os.File) error { return unix.Flock(int(file.Fd()), unix.LOCK_UN) }

func storePrivateRegular(info os.FileInfo) bool {
	raw, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && info.Mode().Perm() == 0o600 && raw.Uid == uint32(os.Geteuid()) && raw.Nlink == 1
}
func storePrivateDirectory(info os.FileInfo) bool {
	raw, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.IsDir() && info.Mode().Perm() == 0o700 && raw.Uid == uint32(os.Geteuid())
}
