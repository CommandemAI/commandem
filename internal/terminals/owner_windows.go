//go:build windows

package terminals

import (
	"errors"
	"os"
)

func owned(st os.FileInfo) bool { return false }
func Exec(argv, env []string) error {
	return errors.New("persistent screen terminals are available on macOS only")
}
