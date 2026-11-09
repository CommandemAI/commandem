//go:build !windows

package terminals

import (
	"os"
	"syscall"
)

func owned(st os.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && s.Uid == uint32(os.Getuid())
}
func Exec(argv, env []string) error { return syscall.Exec(argv[0], argv, env) }
