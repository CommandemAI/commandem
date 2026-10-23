//go:build darwin || linux

package matrixlearning

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
)

func TestInspectionUnsafeEntriesNeverFollowOrRepair(t *testing.T) {
	for _, kind := range []string{"record_symlink", "record_fifo", "record_hardlink", "record_permissions", "root_symlink", "root_permissions", "lock_symlink", "lock_fifo", "lock_permissions", "quarantine_symlink"} {
		t.Run(kind, func(t *testing.T) {
			s, p, _, _ := validStoreFixture(t)
			if err := os.Mkdir(s.Root, 0o700); err != nil {
				t.Fatal(err)
			}
			outside := filepath.Join(t.TempDir(), "private-canary")
			if err := os.WriteFile(outside, []byte("outside-unchanged"), 0o600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(s.Root, eventFilename(p))
			if kind == "lock_symlink" || kind == "lock_fifo" || kind == "lock_permissions" {
				path = filepath.Join(s.Root, ".lock")
			}
			switch kind {
			case "record_symlink", "lock_symlink":
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			case "record_fifo", "lock_fifo":
				if err := syscall.Mkfifo(path, 0o600); err != nil {
					t.Fatal(err)
				}
			case "record_hardlink":
				if err := os.Link(outside, path); err != nil {
					t.Fatal(err)
				}
			case "record_permissions", "lock_permissions":
				if err := os.WriteFile(path, []byte("private-canary"), 0o644); err != nil {
					t.Fatal(err)
				}
			case "root_symlink":
				if err := os.Remove(s.Root); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), s.Root); err != nil {
					t.Fatal(err)
				}
			case "root_permissions":
				if err := os.Chmod(s.Root, 0o755); err != nil {
					t.Fatal(err)
				}
			case "quarantine_symlink":
				if err := os.Symlink(t.TempDir(), filepath.Join(s.Root, "quarantine")); err != nil {
					t.Fatal(err)
				}
			}
			before := inspectionSnapshot(t, s.Root)
			got := s.Inspect(context.Background())
			if got.PreparedEnvelopes != 0 || (got.UnsafeEntries == 0 && got.State != "refused") {
				t.Fatalf("unsafe accepted: %+v", got)
			}
			if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
				t.Fatal("unsafe inspection changed store")
			}
			raw, err := os.ReadFile(outside)
			if err != nil || string(raw) != "outside-unchanged" {
				t.Fatal("unsafe inspection touched target")
			}
		})
	}
}

func TestInspectionBusyAndSharedReaderOpposites(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	if err := s.Put(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	dir, err := storeOpenRoot(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	lock, err := storeOpenAt(dir, ".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := storeTryLock(lock); err != nil {
		t.Fatal(err)
	}
	before := inspectionSnapshot(t, s.Root)
	got := s.Inspect(context.Background())
	if got.State != "busy" || got.Complete || got.PreparedEnvelopes != 0 || got.Reason != "writer_active" {
		t.Fatalf("exclusive lock: %+v", got)
	}
	if err := storeUnlock(lock); err != nil {
		t.Fatal(err)
	}
	if err := storeTryReadLock(lock); err != nil {
		t.Fatal(err)
	}
	got = s.Inspect(context.Background())
	if err := storeUnlock(lock); err != nil {
		t.Fatal(err)
	}
	if got.State != "available" || !got.Complete || got.PreparedEnvelopes != 1 {
		t.Fatalf("shared lock: %+v", got)
	}
	if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
		t.Fatal("lock inspection changed store")
	}
}
