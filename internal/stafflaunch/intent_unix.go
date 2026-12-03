//go:build darwin || linux

package stafflaunch

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

type intentDirectory struct {
	fd int
}

func openIntentDirectory(root string, create bool) (intentDirectory, error) {
	const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	dir, err := unix.Open(root, flags, 0)
	if err != nil {
		return intentDirectory{}, intentOpenError(err)
	}
	for _, part := range []string{"orchestration", "staff", "launch-intents"} {
		if !ownedIntentDirectory(dir, false) {
			_ = unix.Close(dir)
			return intentDirectory{}, fmt.Errorf("staff launch intent parent is unsafe")
		}
		next, err := unix.Openat(dir, part, flags, 0)
		if create && errors.Is(err, unix.ENOENT) {
			if err = unix.Mkdirat(dir, part, 0o700); err == nil || errors.Is(err, unix.EEXIST) {
				next, err = unix.Openat(dir, part, flags, 0)
			}
		}
		_ = unix.Close(dir)
		if err != nil {
			return intentDirectory{}, intentOpenError(err)
		}
		dir = next
	}
	if !ownedIntentDirectory(dir, true) {
		_ = unix.Close(dir)
		return intentDirectory{}, fmt.Errorf("staff launch intent directory is not private")
	}
	return intentDirectory{fd: dir}, nil
}

func ownedIntentDirectory(fd int, private bool) bool {
	var info unix.Stat_t
	return unix.Fstat(fd, &info) == nil && info.Uid == uint32(unix.Geteuid()) &&
		info.Mode&0o022 == 0 && (!private || info.Mode&0o7777 == 0o700)
}

func (d intentDirectory) close() {
	_ = unix.Close(d.fd)
}

func (d intentDirectory) create(name string, data []byte) error {
	fd, err := unix.Openat(d.fd, name, unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		return intentOpenError(err)
	}
	f := os.NewFile(uintptr(fd), name)
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		_ = unix.Unlinkat(d.fd, name, 0)
		return err
	}
	return nil
}

func (d intentDirectory) open(name string) (*os.File, error) {
	fd, err := unix.Openat(d.fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, intentOpenError(err)
	}
	f := os.NewFile(uintptr(fd), name)
	if err := checkIntentFile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func checkIntentFile(f *os.File) error {
	var info unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &info); err != nil {
		return fmt.Errorf("staff launch intent is unreadable")
	}
	if info.Nlink == 0 {
		return ErrUnavailable
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Mode&0o7777 != 0o600 ||
		info.Uid != uint32(unix.Geteuid()) || info.Nlink != 1 {
		return fmt.Errorf("staff launch intent must be a private regular file")
	}
	return nil
}

func lockIntentFile(f *os.File) error {
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return ErrBusy
		}
		return fmt.Errorf("staff launch intent lock is unavailable")
	}
	// A competing consumer may have unlinked the file after open.
	return checkIntentFile(f)
}

func (d intentDirectory) remove(name string, f *os.File) error {
	var held, found unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &held); err != nil {
		return fmt.Errorf("staff launch intent is unreadable")
	}
	if err := unix.Fstatat(d.fd, name, &found, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return intentOpenError(err)
	}
	if held.Dev != found.Dev || held.Ino != found.Ino || found.Nlink != 1 {
		return fmt.Errorf("staff launch intent changed before consumption")
	}
	if err := unix.Unlinkat(d.fd, name, 0); err != nil {
		return intentOpenError(err)
	}
	return nil
}

func intentOpenError(err error) error {
	if errors.Is(err, unix.ENOENT) {
		return ErrUnavailable
	}
	return fmt.Errorf("staff launch intent path is unavailable or unsafe")
}
