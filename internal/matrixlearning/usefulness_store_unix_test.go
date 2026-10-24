//go:build darwin || linux

package matrixlearning

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
)

func TestUsefulnessStoreUnsafeDescriptorOpposites(t *testing.T) {
	for _, kind := range []string{"record_symlink", "record_fifo", "record_hardlink", "record_permissions", "root_symlink", "root_permissions", "lock_symlink", "lock_fifo", "lock_permissions"} {
		t.Run(kind, func(t *testing.T) {
			s, in := usefulnessFixture(t)
			r := usefulnessRequireRecord(t, in)
			if s.Put(context.Background(), r) != nil {
				t.Fatal("healthy store admission failed")
			}
			outside := filepath.Join(t.TempDir(), "outside-owned")
			if os.WriteFile(outside, []byte("unchanged"), 0o600) != nil {
				t.Fatal("outside fixture failed")
			}
			path := filepath.Join(s.Root, usefulnessFilename(r))
			if kind == "lock_symlink" || kind == "lock_fifo" || kind == "lock_permissions" {
				path = filepath.Join(s.Root, ".lock")
			}
			switch kind {
			case "record_symlink", "lock_symlink":
				if os.Remove(path) != nil || os.Symlink(outside, path) != nil {
					t.Fatal("symlink fixture failed")
				}
			case "record_fifo", "lock_fifo":
				if os.Remove(path) != nil || syscall.Mkfifo(path, 0o600) != nil {
					t.Fatal("FIFO fixture failed")
				}
			case "record_hardlink":
				if os.Remove(path) != nil || os.Link(outside, path) != nil {
					t.Fatal("hardlink fixture failed")
				}
			case "record_permissions", "lock_permissions":
				info, err := os.Lstat(path)
				if err != nil || !info.Mode().IsRegular() {
					t.Fatal("regular-file mode fixture admission failed")
				}
				if os.Chmod(path, 0o644) != nil {
					t.Fatal("owned regular-file mode fixture failed")
				}
			case "root_symlink":
				// Use a fresh path: never rename/remove another fixture's directory.
				s.Root = s.Root + "-link"
				if os.Symlink(filepath.Dir(outside), s.Root) != nil {
					t.Fatal("root symlink fixture failed")
				}
			case "root_permissions":
				info, err := os.Lstat(s.Root)
				if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
					t.Fatal("owned directory mode fixture admission failed")
				}
				if os.Chmod(s.Root, 0o755) != nil {
					t.Fatal("owned root mode fixture failed")
				}
			}
			before, _ := os.ReadFile(outside)
			if err := s.Put(context.Background(), r); err == nil {
				t.Error("unsafe writer input admitted")
			}
			// Inspect may count unsafe entries, but must not turn them into observations.
			prior := inspectionSnapshot(t, s.Root)
			report := s.Inspect(context.Background())
			if report.Counts != nil && report.Counts.RetainedObservations != 0 {
				t.Error("unsafe record became observation")
			}
			if !reflect.DeepEqual(prior, inspectionSnapshot(t, s.Root)) {
				t.Error("unsafe inspection changed state")
			}
			after, _ := os.ReadFile(outside)
			if string(before) != string(after) {
				t.Error("external owned fixture changed through unsafe path")
			}
		})
	}
}

func TestUsefulnessStoreQuarantineBoundedRefusal(t *testing.T) {
	for _, count := range []int{MaxUsefulnessQuarantineRecords, MaxUsefulnessQuarantineRecords + 1} {
		t.Run(fmt.Sprintf("count_%d", count), func(t *testing.T) {
			s, in := usefulnessFixture(t)
			r := usefulnessRequireRecord(t, in)
			if s.Put(context.Background(), r) != nil {
				t.Fatal("healthy store admission failed")
			}
			q := filepath.Join(s.Root, "quarantine")
			if os.Mkdir(q, 0o700) != nil {
				t.Fatal("quarantine fixture failed")
			}
			for i := 0; i < count; i++ {
				if os.WriteFile(filepath.Join(q, fmt.Sprintf("owned-%d", i)), []byte("broken"), 0o600) != nil {
					t.Fatal("quarantine count fixture failed")
				}
			}
			path := filepath.Join(s.Root, usefulnessFilename(r))
			if os.WriteFile(path, []byte("{"), 0o600) != nil {
				t.Fatal("corrupt fixture failed")
			}
			before := inspectionSnapshot(t, s.Root)
			if err := s.Put(context.Background(), r); err == nil {
				t.Error("full quarantine admitted a corrupt-record replacement")
			}
			if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
				t.Error("quarantine-cap refusal changed owned state")
			}
			observed := s.Inspect(context.Background())
			if count > MaxUsefulnessQuarantineRecords && (observed.Complete || observed.Counts != nil) {
				t.Error("over-cap quarantine inspection claimed complete")
			}
		})
	}
}

// Draft-only new diagnostic contract: these are matching controls, not a
// claim that the previously executed production baseline found this omission.
func TestUsefulnessInspectionPreservesQuarantineUnsafeChildCounters(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "hardlink", "permissions", "unsafe_directory"} {
		t.Run(kind, func(t *testing.T) {
			s, in := usefulnessFixture(t)
			r := usefulnessRequireRecord(t, in)
			if s.Put(context.Background(), r) != nil {
				t.Fatal("healthy usefulness store failed")
			}
			outside := filepath.Join(t.TempDir(), "owned-quarantine-opposite")
			if os.WriteFile(outside, []byte("unchanged-external-fixture"), 0o600) != nil {
				t.Fatal("owned outside fixture failed")
			}
			q := filepath.Join(s.Root, "quarantine")
			if kind == "unsafe_directory" {
				if os.Symlink(filepath.Dir(outside), q) != nil {
					t.Fatal("unsafe quarantine directory fixture failed")
				}
			} else {
				if os.Mkdir(q, 0o700) != nil {
					t.Fatal("quarantine fixture failed")
				}
				child := filepath.Join(q, "owned-unsafe-child")
				switch kind {
				case "symlink":
					if os.Symlink(outside, child) != nil {
						t.Fatal("quarantine symlink fixture failed")
					}
				case "fifo":
					if syscall.Mkfifo(child, 0o600) != nil {
						t.Fatal("quarantine FIFO fixture failed")
					}
				case "hardlink":
					if os.Link(outside, child) != nil {
						t.Fatal("quarantine hardlink fixture failed")
					}
				case "permissions":
					if os.WriteFile(child, []byte("owned-invalid-mode"), 0o600) != nil {
						t.Fatal("quarantine regular fixture failed")
					}
					info, err := os.Lstat(child)
					if err != nil || !info.Mode().IsRegular() {
						t.Fatal("owned quarantine regular witness failed")
					}
					if os.Chmod(child, 0o644) != nil {
						t.Fatal("owned quarantine mode fixture failed")
					}
				}
			}
			before := inspectionSnapshot(t, s.Root)
			report := s.Inspect(context.Background())
			if report.UnsafeEntries != 1 {
				t.Error("observed unsafe quarantine entry counter was lost")
			}
			if kind == "unsafe_directory" {
				if report.Complete || report.Counts != nil || report.Reason != "quarantine_unavailable" {
					t.Error("unsafe quarantine directory inspection overclaimed completeness")
				}
			} else if report.QuarantineEntries != 1 || report.Counts == nil || report.Counts.RetainedObservations != 1 {
				t.Error("quarantine quality counters or healthy retained observation lost")
			}
			if !reflect.DeepEqual(before, inspectionSnapshot(t, s.Root)) {
				t.Error("unsafe quarantine inspection changed owned state")
			}
			after, err := os.ReadFile(outside)
			if err != nil || string(after) != "unchanged-external-fixture" {
				t.Error("quarantine inspection touched external owned fixture")
			}
		})
	}
}
