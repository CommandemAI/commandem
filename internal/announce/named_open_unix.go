//go:build darwin || linux

package announce

import (
	"os"
	"syscall"
)

func namedReadFlags() (int, bool) { return os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK, true }

func namedDataFileSafe(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 ||
		info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && stat.Nlink == 1
}

func namedDirectorySafe(info os.FileInfo) bool {
	if info == nil || !info.IsDir() || info.Mode().Perm() != 0o700 ||
		info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid())
}

func namedLockFileSafe(info os.FileInfo) bool {
	if info == nil || !info.Mode().IsRegular() || info.Size() != 0 ||
		(info.Mode().Perm() != 0o600 && info.Mode().Perm() != 0o644) ||
		info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && stat.Nlink == 1
}
