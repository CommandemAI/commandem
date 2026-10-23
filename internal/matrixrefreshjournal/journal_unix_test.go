//go:build darwin || linux

package matrixrefreshjournal

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

func TestJournalPlatformUnsafeLeaves(t *testing.T) {
	if root := os.Getenv("COMMANDEM_MATRIX_JOURNAL_FIFO_CHILD"); root != "" {
		if err := (Store{Root: root}).Append(context.Background(), journalTestRecord()); err == nil {
			t.Fatal("FIFO append admitted")
		}
		got := Inspect(root)
		if got.ReadState != "refused" && got.ReadState != "incomplete" {
			t.Fatalf("FIFO inspection = %+v", got)
		}
		return
	}
	for _, leaf := range []string{".lock", "current.jsonl", "previous.jsonl"} {
		for _, kind := range []string{"symlink", "fifo", "directory", "hardlink", "public_mode"} {
			t.Run(leaf+"/"+kind, func(t *testing.T) {
				root := journalTestRoot(t)
				r := journalTestRecord()
				journalTestAppend(t, root, r)
				path := filepath.Join(root, leaf)
				if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				target := filepath.Join(t.TempDir(), "target")
				if err := os.WriteFile(target, []byte("synthetic-safe-target\n"), 0600); err != nil {
					t.Fatal(err)
				}
				switch kind {
				case "symlink":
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
					if err := os.Link(target, path); err != nil {
						t.Fatal(err)
					}
				case "public_mode":
					if err := os.WriteFile(path, []byte("{}\n"), 0644); err != nil {
						t.Fatal(err)
					}
					if err := os.Chmod(path, 0644); err != nil {
						t.Fatal(err)
					}
					info, err := os.Stat(path)
					if err != nil || info.Mode().Perm() != 0644 {
						t.Fatalf("public mode fixture not delivered: %v", err)
					}
				}
				before, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				if kind == "fifo" {
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestJournalPlatformUnsafeLeaves$")
					cmd.Env = append(os.Environ(), "COMMANDEM_MATRIX_JOURNAL_FIFO_CHILD="+root)
					output, err := cmd.CombinedOutput()
					if err != nil {
						t.Fatalf("bounded FIFO child: %v (%s)", err, output)
					}
				} else {
					if err := (Store{Root: root}).Append(context.Background(), r); err == nil {
						t.Fatal("unsafe append admitted")
					}
					got := Inspect(root)
					if got.ReadState != "refused" && got.ReadState != "incomplete" {
						t.Fatalf("unsafe inspection = %+v", got)
					}
				}
				after, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(before, after) {
					t.Fatal("unsafe target mutated")
				}
			})
		}
	}
}
func TestJournalPlatformRootSymlink(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(parent, "link")
	if err := os.Symlink(target, root); err != nil {
		t.Fatal(err)
	}
	if err := (Store{Root: root}).Append(context.Background(), journalTestRecord()); err == nil {
		t.Fatal("root symlink admitted")
	}
	if got := Inspect(root); got.ReadState != "refused" {
		t.Fatalf("root symlink = %+v", got)
	}
	names, err := os.ReadDir(target)
	if err != nil || len(names) != 0 {
		t.Fatalf("symlink target changed: %v", err)
	}
}
func TestJournalPlatformNonblockingLock(t *testing.T) {
	root := journalTestRoot(t)
	r := journalTestRecord()
	journalTestAppend(t, root, r)
	lock, err := os.OpenFile(filepath.Join(root, ".lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	before := journalTestSnapshot(t, root)
	if err := (Store{Root: root}).Append(context.Background(), r); err == nil {
		t.Fatal("writer did not refuse contention")
	}
	if got := Inspect(root); got.ReadState != "busy" || got.Complete {
		t.Fatalf("busy = %+v", got)
	}
	if !reflect.DeepEqual(before, journalTestSnapshot(t, root)) {
		t.Fatal("busy call mutated journal")
	}
}
func TestJournalPlatformSharedReaderLock(t *testing.T) {
	root := journalTestRoot(t)
	journalTestAppend(t, root, journalTestRecord())
	lock, err := os.Open(filepath.Join(root, ".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	if got := Inspect(root); got.ReadState != "available" || !got.Complete || got.ValidRecords != 1 {
		t.Fatalf("shared reader = %+v", got)
	}
	if err := (Store{Root: root}).Append(context.Background(), journalTestRecord()); err == nil {
		t.Fatal("writer bypassed shared reader lock")
	}
}
func TestJournalPlatformOversizedSegment(t *testing.T) {
	root := journalTestRoot(t)
	journalTestAppend(t, root, journalTestRecord())
	path := filepath.Join(root, "current.jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxSegmentBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	before := journalTestSnapshot(t, root)
	if err := (Store{Root: root}).Append(context.Background(), journalTestRecord()); err == nil {
		t.Fatal("oversized segment admitted")
	}
	if got := Inspect(root); got.Complete || got.ReadState == "available" {
		t.Fatalf("oversized = %+v", got)
	}
	if !reflect.DeepEqual(before, journalTestSnapshot(t, root)) {
		t.Fatal("oversized segment repaired")
	}
}
