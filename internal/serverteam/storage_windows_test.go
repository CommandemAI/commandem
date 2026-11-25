package serverteam

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsRefusesTeamStorageWithoutCreatingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "team")
	if audit, err := OpenAuditLog(dir); audit != nil || !errors.Is(err, errTeamStorageUnsupported) {
		t.Fatalf("OpenAuditLog = %v, %v; want unsupported storage", audit, err)
	}
	if lock, err := LockDataDir(dir); lock != nil || !errors.Is(err, errTeamStorageUnsupported) {
		t.Fatalf("LockDataDir = %v, %v; want unsupported storage", lock, err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("storage directory was touched: %v", err)
	}
}
