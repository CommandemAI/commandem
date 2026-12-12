//go:build darwin || linux

package brief

import (
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func readVisibilityCache(path string) (string, time.Duration) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", 0
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil || info.Mode != unix.S_IFREG|0600 ||
		info.Uid != uint32(os.Geteuid()) || info.Nlink != 1 {
		return "", 0
	}
	st, err := f.Stat()
	if err != nil {
		return "", 0
	}
	data, err := io.ReadAll(io.LimitReader(f, 16))
	if err != nil {
		return "", 0
	}
	return string(data), time.Since(st.ModTime())
}
