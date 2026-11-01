//go:build darwin || linux

package main

import (
	"os"
	"syscall"
)

func doctorAttributionProjectOpenFlags(directory bool) (int, bool) {
	flags := os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if directory {
		flags |= syscall.O_DIRECTORY
	}
	return flags, true
}

func doctorAttributionProjectSingleLink(info os.FileInfo) bool {
	s, ok := info.Sys().(*syscall.Stat_t)
	return ok && s.Nlink == 1
}
