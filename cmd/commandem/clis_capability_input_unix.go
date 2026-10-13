//go:build darwin || linux

package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Open only the selected final regular file. NONBLOCK avoids waiting on a FIFO
// before its type can be checked; NOFOLLOW refuses a final symlink. Parent path
// ownership and evidence authenticity are not inferred from this observation.
func readClisCapabilityFile(path string, limit int) ([]byte, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "selected capability input")
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, errors.New("selected input is not a bounded regular file")
	}
	return readClisCapabilityBytes(file, limit)
}
