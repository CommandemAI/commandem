//go:build darwin || linux

package privacyreceipt

import (
	"os"
	"syscall"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func defaultOverrideAuditOps() overrideAuditOps {
	return overrideAuditOps{
		supported: true, lstat: os.Lstat,
		openDir: func(path string) (overrideAuditFile, error) {
			return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		},
		openFile: func(path string) (overrideAuditFile, error) {
			return os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
		},
		lock: func(f overrideAuditFile) (bool, error) { return filelock.TryLock(f.(*os.File)) },
		private: func(info os.FileInfo) bool {
			st, ok := info.Sys().(*syscall.Stat_t)
			return ok && info.Mode().Perm() == 0o600 && st.Nlink == 1 && st.Uid == uint32(os.Geteuid())
		},
	}
}
