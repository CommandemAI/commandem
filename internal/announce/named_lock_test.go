package announce

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func lockTargetUnchanged(t *testing.T, target string) {
	t.Helper()
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte("synthetic outside lock target")) || info.Mode().Perm() != 0o640 {
		t.Errorf("NAMED_LOCK_OUTSIDE_TARGET_CHANGED: bytes_equal=%t mode=%#o", bytes.Equal(data, []byte("synthetic outside lock target")), info.Mode().Perm())
	}
}

func TestNamedNamesLockSymlinkRefusedWithoutOutsideMutation(t *testing.T) {
	dir := namedFixture(t)
	target := filepath.Join(dir, "outside-lock-target")
	if err := os.WriteFile(target, []byte("synthetic outside lock target"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "announce_names.json.lck")); err != nil {
		t.Fatal(err)
	}
	_, err := SetName(NameBinding{Name: "planner", Project: "Fixture", PreferenceKey: "Fixture", CreatedAt: namedNow()})
	if err == nil {
		t.Error("NAMED_NAMES_LOCK_SYMLINK_ADMITTED")
	}
	lockTargetUnchanged(t, target)
}

func TestNamedMailboxLockSymlinkRefusedWithoutOutsideMutation(t *testing.T) {
	dir := namedFixture(t)
	bindFixture(t, "planner")
	target := filepath.Join(dir, "outside-lock-target")
	if err := os.WriteFile(target, []byte("synthetic outside lock target"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(NamedDir(), ".mailbox.lck")); err != nil {
		t.Fatal(err)
	}
	_, err := StageNamed("planner", Record{ID: "blocked", Message: "synthetic private note"}, namedNow())
	if err == nil {
		t.Error("NAMED_MAILBOX_LOCK_SYMLINK_ADMITTED")
	}
	if _, err := os.Lstat(filepath.Join(NamedDir(), "blocked.json")); !os.IsNotExist(err) {
		t.Error("NAMED_MAILBOX_STAGE_CREATED_THROUGH_SYMLINK_LOCK")
	}
	lockTargetUnchanged(t, target)
}

func TestNamedRegularLockHealthyOpposite(t *testing.T) {
	dir := namedFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "announce_names.json.lck"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	bindFixture(t, "planner")
	if err := os.Mkdir(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(NamedDir(), ".mailbox.lck"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stageFixture(t, "healthy")
	records, err := ListNamed()
	if err != nil || len(records) != 1 || records[0].ID != "healthy" {
		t.Fatalf("healthy existing regular lock refused: %+v/%v", records, err)
	}
}

// TestNamedMailboxLockBriefHolderIsWaitedOut reproduces the real-world
// "named store is busy" report: the macOS app's drain watcher holds
// .mailbox.lck only BRIEFLY and on its own 3s poll cadence (mailbox.go's
// StageNamed comment: "it is never held while sending a turn"), so a human
// re-running `commandem announce --to @name ...` should see at most a
// transient miss, never a sustained failure. Before the fix, namedLock made
// exactly one non-blocking flock attempt and gave up immediately, so ANY
// overlap with that brief, perfectly well-behaved hold - a window that
// stretches further under real machine load, since the holder can be
// scheduled off-CPU mid-critical-section while still holding the lock -
// turned into a hard user-facing failure with no recourse but to retry by
// hand and hope for better luck next time.
func TestNamedMailboxLockBriefHolderIsWaitedOut(t *testing.T) {
	_ = namedFixture(t)
	bindFixture(t, "planner")

	// Shrink the retry budget so this test stays fast and deterministic
	// while still exercising the same wait-then-succeed path production
	// uses with its real (2s) default.
	originalBudget, originalInterval := namedLockRetryBudget, namedLockRetryInterval
	namedLockRetryBudget, namedLockRetryInterval = 300*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { namedLockRetryBudget, namedLockRetryInterval = originalBudget, originalInterval })

	if err := os.Mkdir(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(NamedDir(), ".mailbox.lck")
	holder, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := filelock.Lock(holder); err != nil {
		t.Fatal(err)
	}
	holdFor := namedLockRetryBudget / 3 // comfortably inside the (shrunk) budget
	released := make(chan struct{})
	go func() {
		defer close(released)
		time.Sleep(holdFor) // simulate the app's brief, periodic drain hold
		_ = filelock.Unlock(holder)
		_ = holder.Close()
	}()
	t.Cleanup(func() { <-released })

	start := time.Now()
	_, err = StageNamed("planner", Record{ID: "waited", Message: "synthetic private note"}, namedNow())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("StageNamed refused while the real holder (held only %v) was still brief and cooperating: %v (waited %v)", holdFor, err, elapsed)
	}
	if elapsed < holdFor/2 {
		t.Fatalf("StageNamed returned in %v without ever observing the %v-held lock; the holder window was not actually exercised", elapsed, holdFor)
	}
}
