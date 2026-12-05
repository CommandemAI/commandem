//go:build !windows

package main

import "syscall"

// openNoFollow makes a restore open fail rather than follow a symlink at the
// final path component.
const openNoFollow = syscall.O_NOFOLLOW
