//go:build darwin || linux

package announce

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Bind directory permissions and the append to the opened objects. Path-based
// chmod and AppendLine followed an owned sentinel symlink in the receiver.
func appendArchiveLine(directory, name string, line []byte) error {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	dirFD, err := unix.Open(directory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("archive directory refused: cannot open without following links: %w", err)
	}
	defer unix.Close(dirFD)
	var dirStat unix.Stat_t
	if err := unix.Fstat(dirFD, &dirStat); err != nil {
		return err
	}
	if dirStat.Uid != uint32(os.Geteuid()) {
		return errors.New("archive directory refused: not owned by this user")
	}
	if err := unix.Fchmod(dirFD, 0o700); err != nil {
		return err
	}
	fd, err := unix.Openat(dirFD, name, unix.O_RDWR|unix.O_APPEND|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return fmt.Errorf("archive file refused: cannot open without following links: %w", err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var fileStat unix.Stat_t
	if err := unix.Fstat(fd, &fileStat); err != nil {
		return err
	}
	if fileStat.Mode&unix.S_IFMT != unix.S_IFREG || fileStat.Uid != uint32(os.Geteuid()) || fileStat.Nlink != 1 {
		return errors.New("archive file refused: not a single-link regular file owned by this user")
	}
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	// Preserve AppendLine's existing record-boundary and terminal-newline bytes.
	prefix := 0
	if len(line) > 0 && line[0] != '\n' && fileStat.Size > 0 {
		var tail [1]byte
		if _, err := f.ReadAt(tail[:], fileStat.Size-1); err != nil {
			return err
		}
		if tail[0] != '\n' {
			prefix = 1
		}
	}
	data := make([]byte, prefix+len(line)+1)
	if prefix > 0 {
		data[0] = '\n'
	}
	copy(data[prefix:], line)
	data[len(data)-1] = '\n'
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}
