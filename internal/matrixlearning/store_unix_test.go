//go:build darwin || linux

package matrixlearning

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestStoreNonblockingLockNeverContinuesUnlocked(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	root, err := storeOpenRoot(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	lock, err := storeOpenAt(root, ".lock", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := storeTryLock(lock); err != nil {
		t.Fatal(err)
	}
	defer storeUnlock(lock)
	if err := s.Put(ctx, p); !errors.Is(err, ErrStoreBusy) {
		t.Fatalf("locked Put: %v", err)
	}
	if _, err := s.ReadPrepared(ctx, p.OpportunityID); !errors.Is(err, ErrStoreBusy) {
		t.Fatalf("locked read: %v", err)
	}
}
func TestStoreUnsafeRootLockAndRecordRefuseWithoutTouchingTargets(t *testing.T) {
	for _, kind := range []string{"root_symlink", "lock_symlink", "record_symlink", "record_fifo", "record_hardlink"} {
		t.Run(kind, func(t *testing.T) {
			s, p, _, _ := validStoreFixture(t)
			ctx := context.Background()
			outside := filepath.Join(t.TempDir(), "canary")
			if err := os.WriteFile(outside, []byte("outside-unchanged"), 0o600); err != nil {
				t.Fatal(err)
			}
			if kind == "root_symlink" {
				parent := t.TempDir()
				target := filepath.Join(parent, "target")
				if err := os.Mkdir(target, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, s.Root); err != nil {
					t.Fatal(err)
				}
				if err := s.Put(ctx, p); !errors.Is(err, ErrStoreRefused) {
					t.Fatalf("root link accepted: %v", err)
				}
				return
			}
			if err := os.Mkdir(s.Root, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(s.Root, eventFilename(p))
			switch kind {
			case "lock_symlink":
				if err := os.Symlink(outside, filepath.Join(s.Root, ".lock")); err != nil {
					t.Fatal(err)
				}
			case "record_symlink":
				if err := os.Symlink(outside, path); err != nil {
					t.Fatal(err)
				}
			case "record_hardlink":
				if err := os.Link(outside, path); err != nil {
					t.Fatal(err)
				}
			case "record_fifo":
				if err := syscall.Mkfifo(path, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Put(ctx, p); !errors.Is(err, ErrStoreRefused) {
				t.Fatalf("unsafe Put accepted: %v", err)
			}
			body, err := os.ReadFile(outside)
			if err != nil || string(body) != "outside-unchanged" {
				t.Fatal("unsafe capture touched target")
			}
			if _, err := os.Lstat(filepath.Join(s.Root, "quarantine")); !os.IsNotExist(err) {
				t.Fatal("unsafe special record was moved as owned corrupt evidence")
			}
		})
	}
}

func TestStoreQuarantineSymlinkRefusesWithoutFollowing(t *testing.T) {
	s, p, _, _ := validStoreFixture(t)
	ctx := context.Background()
	if err := s.Put(ctx, p); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(s.Root, "quarantine")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Root, eventFilename(p))
	if err := os.WriteFile(path, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadPrepared(ctx, p.OpportunityID); !errors.Is(err, ErrStoreRefused) {
		t.Fatalf("quarantine link followed: %v", err)
	}
	names, err := os.ReadDir(target)
	if err != nil || len(names) != 0 {
		t.Fatal("foreign quarantine target changed")
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "partial" {
		t.Fatal("refused quarantine lost source")
	}
}
