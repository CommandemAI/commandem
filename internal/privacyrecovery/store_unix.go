//go:build darwin || linux

package privacyrecovery

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func storeSupported() bool { return true }
func storeOpenRoot(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "privacy recovery parent"), nil
}
func storeOpenAt(dir *os.File, name string, flags int, mode os.FileMode) (*os.File, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, uint32(mode))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "privacy recovery entry"), nil
}
func storeOpenDirAt(dir *os.File, name string) (*os.File, error) {
	return storeOpenAt(dir, name, unix.O_RDONLY|unix.O_DIRECTORY, 0)
}
func storeMkdirAt(dir *os.File, name string) error  { return unix.Mkdirat(int(dir.Fd()), name, 0o700) }
func storeUnlinkAt(dir *os.File, name string) error { return unix.Unlinkat(int(dir.Fd()), name, 0) }
func storeRenameAt(dir *os.File, from, to string) error {
	return unix.Renameat(int(dir.Fd()), from, int(dir.Fd()), to)
}
func storeTryLock(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EAGAIN || err == unix.EWOULDBLOCK {
		return ErrStoreBusy
	}
	if err != nil {
		return ErrStoreIO
	}
	return nil
}
func storeUnlock(file *os.File) error { return unix.Flock(int(file.Fd()), unix.LOCK_UN) }
func storePrivateRegular(info os.FileInfo) bool {
	if info == nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && info.Mode().Perm() == 0o600 && info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0 && stat.Uid == uint32(os.Geteuid()) && stat.Nlink == 1
}
func storePrivateDirectory(info os.FileInfo) bool {
	if info == nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.IsDir() && info.Mode().Perm() == 0o700 && info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0 && stat.Uid == uint32(os.Geteuid())
}

// The shared support root may be readable by others (ordinary installs use
// 0755), but only its owner may write it. StoreDirectory remains private.
func storeSupportDirectory(info os.FileInfo) bool {
	if info == nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.IsDir() && info.Mode().Perm()&0o022 == 0 && stat.Uid == uint32(os.Geteuid())
}
