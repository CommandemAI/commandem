package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// quietTempDir is t.TempDir for a test whose cancelled child process can still
// be writing into the directory when the test ends. t.TempDir fails the test
// the first time RemoveAll races such a write ("directory not empty",
// 2026-12-02, TestWebChatDisconnectCancelsAgent/steering-false). This one
// retries the removal for a bounded time and, when a file keeps appearing,
// logs which files they were, so the writer is named instead of guessed.
func quietTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "commandem-quiet-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := removeAllQuiet(t, dir, os.RemoveAll, 10*time.Second); err != nil {
			t.Errorf("temp dir %s could not be removed after retries: %v", dir, err)
		}
	})
	return dir
}

// removeAllQuiet calls remove until it succeeds or wait passes. Every failed
// attempt logs the entries still present, once per distinct set.
func removeAllQuiet(t testing.TB, dir string, remove func(string) error, wait time.Duration) error {
	t.Helper()
	deadline := time.Now().Add(wait)
	lastSeen := ""
	for {
		err := remove(dir)
		if err == nil {
			return nil
		}
		names := ""
		_ = filepath.Walk(dir, func(p string, _ os.FileInfo, werr error) error {
			if werr == nil {
				names += p + "\n"
			}
			return nil
		})
		if names != lastSeen {
			t.Logf("temp dir removal raced a writer (%v); still present:\n%s", err, names)
			lastSeen = names
		}
		if !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRemoveAllQuietRetriesThroughALateWriter(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	racy := func(p string) error {
		calls++
		if calls < 3 {
			return errors.New("directory not empty")
		}
		return os.RemoveAll(p)
	}
	if err := removeAllQuiet(t, dir, racy, 5*time.Second); err != nil || calls != 3 {
		t.Fatalf("err=%v calls=%d, want success on the third attempt", err, calls)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("dir still exists: %v", err)
	}
}

func TestRemoveAllQuietGivesUpWhenRemovalNeverWorks(t *testing.T) {
	never := func(string) error { return errors.New("directory not empty") }
	if err := removeAllQuiet(t, t.TempDir(), never, 200*time.Millisecond); err == nil {
		t.Fatal("a removal that never succeeds must return its error")
	}
}
