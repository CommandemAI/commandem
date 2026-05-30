package watch

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatcherDetectsChange(t *testing.T) {
	// Create a fake git repo with a .git/index file.
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(gitDir, "index")
	if err := os.WriteFile(indexPath, []byte("initial"), 0o644); err != nil {
		t.Fatal(err)
	}

	var fired atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := StartWatcher(ctx, []string{dir}, 50*time.Millisecond, func() {
		fired.Add(1)
	})
	defer w.Close()

	// Wait for the watcher to run at least one tick without changes.
	time.Sleep(100 * time.Millisecond)
	if w.Dirty() {
		t.Error("watcher should not be dirty before any change")
	}

	// Modify the index file. Ensure mtime differs (some FS have 1s
	// granularity, so we advance by a second).
	info, _ := os.Stat(indexPath)
	newTime := info.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(indexPath, newTime, newTime); err != nil {
		t.Fatal(err)
	}

	// Wait for detection.
	time.Sleep(200 * time.Millisecond)
	if fired.Load() == 0 {
		t.Error("onDirty callback should have fired after index change")
	}
}

func TestDirtyResetsAfterRead(t *testing.T) {
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(gitDir, "index")
	if err := os.WriteFile(indexPath, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := StartWatcher(ctx, []string{dir}, 50*time.Millisecond, nil)
	defer w.Close()

	// Trigger a change.
	info, _ := os.Stat(indexPath)
	newTime := info.ModTime().Add(2 * time.Second)
	_ = os.Chtimes(indexPath, newTime, newTime)
	time.Sleep(200 * time.Millisecond)

	// First read should return true (dirty).
	if !w.Dirty() {
		t.Fatal("expected dirty after change")
	}
	// Second read should return false (cleared by previous read).
	if w.Dirty() {
		t.Error("dirty flag should reset after read")
	}
}

func TestWatcherStopsOnCancel(t *testing.T) {
	dir := t.TempDir()
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "index"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	w := StartWatcher(ctx, []string{dir}, 50*time.Millisecond, nil)

	cancel()

	// Close should return promptly (goroutine exits on cancel).
	done := make(chan struct{})
	go func() {
		w.Close()
		close(done)
	}()
	select {
	case <-done:
		// OK
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return within 2s after cancel")
	}
}

func TestWatcherGitdirPointer(t *testing.T) {
	// Simulate the iCloud .nosync gitdir redirect:
	// .git is a file containing "gitdir: .git.nosync"
	dir := t.TempDir()
	nosyncDir := filepath.Join(dir, ".git.nosync")
	if err := os.MkdirAll(nosyncDir, 0o755); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(nosyncDir, "index")
	if err := os.WriteFile(indexPath, []byte("idx"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Write the gitdir pointer file.
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: .git.nosync\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var fired atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := StartWatcher(ctx, []string{dir}, 50*time.Millisecond, func() {
		fired.Add(1)
	})
	defer w.Close()

	// Wait for initial tick.
	time.Sleep(100 * time.Millisecond)

	// Modify the index in the nosync dir.
	info, _ := os.Stat(indexPath)
	newTime := info.ModTime().Add(2 * time.Second)
	_ = os.Chtimes(indexPath, newTime, newTime)

	time.Sleep(200 * time.Millisecond)
	if fired.Load() == 0 {
		t.Error("watcher should detect changes via gitdir pointer")
	}
}

func TestWatcherNoGitDir(t *testing.T) {
	// A non-git directory should be silently skipped.
	dir := t.TempDir()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	w := StartWatcher(ctx, []string{dir}, 50*time.Millisecond, nil)
	defer w.Close()

	time.Sleep(100 * time.Millisecond)
	if w.Dirty() {
		t.Error("non-git dir should not trigger dirty")
	}
}

func TestResolveGitIndex(t *testing.T) {
	t.Run("normal git dir", func(t *testing.T) {
		dir := t.TempDir()
		gitDir := filepath.Join(dir, ".git")
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		got := resolveGitIndex(dir)
		want := filepath.Join(gitDir, "index")
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("gitdir pointer (relative)", func(t *testing.T) {
		dir := t.TempDir()
		nosync := filepath.Join(dir, ".git.nosync")
		if err := os.MkdirAll(nosync, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: .git.nosync\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := resolveGitIndex(dir)
		want := filepath.Join(dir, ".git.nosync", "index")
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("gitdir pointer (absolute)", func(t *testing.T) {
		dir := t.TempDir()
		absTarget := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+absTarget+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := resolveGitIndex(dir)
		want := filepath.Join(absTarget, "index")
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("no git dir", func(t *testing.T) {
		dir := t.TempDir()
		got := resolveGitIndex(dir)
		if got != "" {
			t.Errorf("expected empty, got %q", got)
		}
	})
}
