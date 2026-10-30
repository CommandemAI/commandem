//go:build darwin || linux

package cliupdate

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestMaintenanceJournalUnsafeEntriesRefuseWithoutRepair(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "directory", "hardlink", "mode"} {
		t.Run(kind, func(t *testing.T) {
			root := maintenanceTestRoot(t)
			path := filepath.Join(root, "agent-grok.json")
			switch kind {
			case "symlink":
				target := filepath.Join(root, "target")
				if err := os.WriteFile(target, []byte(`{}`), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := syscall.Mkfifo(path, 0600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				target := filepath.Join(root, "target")
				if err := os.WriteFile(target, []byte(`{}`), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(target, path); err != nil {
					t.Fatal(err)
				}
			case "mode":
				if err := os.WriteFile(path, []byte(`{}`), 0644); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if data, err := ReadMaintenanceRecord(root, "grok"); !errors.Is(err, ErrMaintenanceRecordUnknown) || data != nil {
				t.Fatal("unsafe journal read admitted")
			}
			if err := WriteMaintenanceRecord(root, "grok", []byte(`{"new":true}`)); !errors.Is(err, ErrMaintenanceRecordUnknown) {
				t.Fatal("unsafe journal replacement admitted")
			}
			after, err := os.Lstat(path)
			if err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() || after.Size() != before.Size() {
				t.Fatal("unsafe target repaired or removed")
			}
			entries, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if entry.Name() != "target" && entry.Name() != "agent-grok.json" {
					t.Fatal("unsafe refusal left temporary artifact")
				}
			}
		})
	}
}

func TestMaintenanceJournalRootAdmissionAndNoCreation(t *testing.T) {
	root := maintenanceTestRoot(t)
	wide := filepath.Join(root, "wide")
	if err := os.Mkdir(wide, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	absent := filepath.Join(root, "absent")
	for _, path := range []string{wide, link, absent, "relative"} {
		if err := WriteMaintenanceRecord(path, "grok", []byte(`{}`)); !errors.Is(err, ErrMaintenanceRecordUnknown) {
			t.Fatal("unsafe root write admitted")
		}
		if data, err := ReadMaintenanceRecord(path, "grok"); !errors.Is(err, ErrMaintenanceRecordUnknown) || data != nil {
			t.Fatal("unsafe root read admitted")
		}
	}
	if _, err := os.Lstat(absent); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("journal created missing root")
	}
}

func TestMaintenanceJournalReadIdentityAndUIDOpposites(t *testing.T) {
	root := maintenanceTestRoot(t)
	path := filepath.Join(root, "agent-grok.json")
	if err := WriteMaintenanceRecord(root, "grok", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !journalReadStable(before, before, before) {
		t.Fatal("healthy metadata refused")
	}
	identity := *before.Sys().(*syscall.Stat_t)
	identity.Uid++
	if journalFileSafe(maintenanceUIDInfo{before, &identity}) {
		t.Fatal("wrong UID admitted")
	}
	identity = *before.Sys().(*syscall.Stat_t)
	identity.Nlink++
	if journalFileSafe(maintenanceUIDInfo{before, &identity}) {
		t.Fatal("multiple links admitted")
	}
	if err := os.Rename(path, path+".retained"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if journalReadStable(before, before, after) {
		t.Fatal("changed inode admitted")
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte(" "), MaxMaintenanceRecordBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadMaintenanceRecord(root, "grok"); err == nil || data != nil {
		t.Fatal("oversized on-disk receipt admitted")
	}
}
