//go:build windows

package pushexec

import (
	"errors"
	"os"
)

func openNoFollow(path string) (*os.File, error) {
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("refusing a symlink")
	}
	return os.Open(path)
}
