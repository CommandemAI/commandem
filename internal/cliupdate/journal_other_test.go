//go:build !darwin && !linux

package cliupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMaintenanceJournalUnsupportedCreatesNothing(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	if err := WriteMaintenanceRecord(root, "grok", []byte(`{}`)); !errors.Is(err, ErrMaintenanceUnsupported) {
		t.Fatal("unsupported write admitted")
	}
	if data, err := ReadMaintenanceRecord(root, "grok"); !errors.Is(err, ErrMaintenanceUnsupported) || data != nil {
		t.Fatal("unsupported read admitted")
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unsupported journal changed root")
	}
}
