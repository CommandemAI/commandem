//go:build !windows

package store

import "syscall"

// openNoFollow makes a lock open fail rather than follow a symlink at the
// final path component. O_CREATE still creates a missing lock file.
const openNoFollow = syscall.O_NOFOLLOW
