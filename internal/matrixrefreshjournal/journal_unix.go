//go:build darwin || linux

package matrixrefreshjournal

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func supported() bool { return true }
func privateRegular(info os.FileInfo) bool {
	s, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.Mode().IsRegular() && info.Mode().Perm() == 0600 && s.Uid == uint32(os.Geteuid()) && s.Nlink == 1
}
func privateDirectory(info os.FileInfo) bool {
	s, ok := info.Sys().(*syscall.Stat_t)
	return ok && info.IsDir() && info.Mode().Perm() == 0700 && s.Uid == uint32(os.Geteuid())
}
func openAt(dir *os.File, name string, flags int, mode os.FileMode) (*os.File, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, uint32(mode))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "Matrix refresh journal leaf"), nil
}
func openRoot(root string, create bool) (result *os.File, resultErr error) {
	parentPath := filepath.Dir(root)
	before, err := os.Lstat(parentPath)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, errUnavailable
	}
	fd, err := unix.Open(parentPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	parent := os.NewFile(uintptr(fd), "Matrix refresh journal parent")
	defer func() {
		if parent.Close() != nil && resultErr == nil {
			resultErr = errUnavailable
		}
		if resultErr != nil && result != nil {
			_ = result.Close()
			result = nil
		}
	}()
	opened, err := parent.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, errUnavailable
	}
	if create {
		err := unix.Mkdirat(int(parent.Fd()), filepath.Base(root), 0700)
		if err != nil && err != unix.EEXIST {
			return nil, err
		}
	}
	result, err = openAt(parent, filepath.Base(root), os.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, err
	}
	info, err := result.Stat()
	if err != nil || !privateDirectory(info) || !rootUnchanged(root, result) {
		return result, errUnavailable
	}
	return result, nil
}
func tryLock(f *os.File, shared bool) error {
	mode := unix.LOCK_EX | unix.LOCK_NB
	if shared {
		mode = unix.LOCK_SH | unix.LOCK_NB
	}
	err := unix.Flock(int(f.Fd()), mode)
	if err == unix.EWOULDBLOCK || err == unix.EAGAIN {
		return errBusy
	}
	return err
}
func unlock(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_UN) }
func renameAt(dir *os.File, from, to string) error {
	return unix.Renameat(int(dir.Fd()), from, int(dir.Fd()), to)
}
