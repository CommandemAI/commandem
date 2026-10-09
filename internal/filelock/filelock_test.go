package filelock

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIndependentHandlesContendAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.lock")
	first, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := Lock(first); err != nil {
		t.Fatal(err)
	}
	defer Unlock(first)
	if ok, err := TryLock(second); err != nil || ok {
		t.Fatalf("contending TryLock = %v, %v", ok, err)
	}
	if err := Unlock(first); err != nil {
		t.Fatal(err)
	}
	if ok, err := TryLock(second); err != nil || !ok {
		t.Fatalf("released TryLock = %v, %v", ok, err)
	}
	if err := Unlock(second); err != nil {
		t.Fatal(err)
	}
}

func TestBlockingLockWaitsForRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.lock")
	first, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := Lock(first); err != nil {
		t.Fatal(err)
	}
	defer Unlock(first)
	acquired := make(chan error, 1)
	go func() { acquired <- Lock(second) }()
	select {
	case err := <-acquired:
		t.Fatalf("blocking lock returned before release: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := Unlock(first); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-acquired:
		if err != nil {
			t.Fatal(err)
		}
		if err := Unlock(second); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocking lock did not acquire after release")
	}
}

func TestClosedHandleReturnsError(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "closed")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Lock(f); err == nil {
		t.Fatal("Lock on a closed handle succeeded")
	}
	if ok, err := TryLock(f); err == nil || ok {
		t.Fatalf("TryLock on a closed handle = %v, %v", ok, err)
	}
	if err := Unlock(f); err == nil {
		t.Fatal("Unlock on a closed handle succeeded")
	}
}
