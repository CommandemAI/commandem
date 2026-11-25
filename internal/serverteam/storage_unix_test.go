//go:build !windows

package serverteam

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestTeamStorageRefusesSymlinks(t *testing.T) {
	for _, name := range []string{"audit.jsonl", lockFile} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "real-file")
			if err := os.WriteFile(target, []byte("untouched"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			if name == lockFile {
				lock, err := LockDataDir(dir)
				if lock != nil {
					lock.Close()
				}
				if !errors.Is(err, syscall.ELOOP) {
					t.Fatalf("team lock followed a symlink or returned the wrong error: %v", err)
				}
			} else {
				audit, err := OpenAuditLog(dir)
				if audit != nil {
					audit.Close()
				}
				if !errors.Is(err, syscall.ELOOP) {
					t.Fatalf("team audit followed a symlink or returned the wrong error: %v", err)
				}
			}
		})
	}
}
