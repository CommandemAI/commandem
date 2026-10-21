package binwatch

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeClock is an injectable, manually-advanced clock so the throttle
// (minGap) behavior is deterministic instead of racing a real timer.
type fakeClock struct {
	t time.Time
}

func (c *fakeClock) Now() time.Time          { return c.t }
func (c *fakeClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

// atomicReplace simulates the install shape this package exists to
// detect: `go build`/`go install` write a new file then rename it over
// the destination path. That unlinks the old inode and leaves a NEW one
// at the same path -- exactly what os.SameFile is built to tell apart,
// unlike an mtime/size comparison which a same-length rebuild could
// collide on.
func atomicReplace(t *testing.T, path, content string) {
	t.Helper()
	tmp := path + ".tmp"
	writeFile(t, tmp, content)
	if err := os.Rename(tmp, path); err != nil {
		t.Fatalf("Rename: %v", err)
	}
}

func TestNewFailsWhenPathCannotBeStated(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "does-not-exist")
	clock := &fakeClock{t: time.Now()}

	w, ok := newWatcher(missing, os.Stat, clock.Now, DefaultMinGap)
	if ok {
		t.Fatalf("expected ok=false for an unstatable path, got watcher %+v", w)
	}
	if w != nil {
		t.Fatalf("expected nil watcher on failure, got %+v", w)
	}
}

func TestChangedFalseWhenBinaryUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commandem")
	writeFile(t, path, "v1")
	clock := &fakeClock{t: time.Now()}

	w, ok := newWatcher(path, os.Stat, clock.Now, time.Second)
	if !ok {
		t.Fatal("expected ok=true")
	}
	clock.Advance(10 * time.Second) // well past minGap
	if w.Changed() {
		t.Fatal("Changed() reported true for an untouched binary")
	}
}

func TestChangedDetectsAtomicReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commandem")
	writeFile(t, path, "v1")
	clock := &fakeClock{t: time.Now()}

	w, ok := newWatcher(path, os.Stat, clock.Now, time.Second)
	if !ok {
		t.Fatal("expected ok=true")
	}

	// Simulate the real install shape: `make install-native` replaces
	// the binary at the SAME path while this process keeps running.
	atomicReplace(t, path, "v2 -- same size as v1, deliberately")

	clock.Advance(2 * time.Second) // past minGap
	if !w.Changed() {
		t.Fatal("Changed() did not detect an atomic replace at the same path")
	}
}

func TestChangedIsThrottledByMinGap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commandem")
	writeFile(t, path, "v1")
	clock := &fakeClock{t: time.Now()}

	statCalls := 0
	statFn := func(p string) (os.FileInfo, error) {
		statCalls++
		return os.Stat(p)
	}

	w, ok := newWatcher(path, statFn, clock.Now, 20*time.Second)
	if !ok {
		t.Fatal("expected ok=true")
	}
	callsAfterNew := statCalls // newWatcher itself stats once to seed `initial`

	// Swap the binary immediately, but ask before minGap has elapsed.
	atomicReplace(t, path, "v2")
	clock.Advance(5 * time.Second) // under the 20s minGap
	if w.Changed() {
		t.Fatal("Changed() should not have detected the swap before minGap elapsed")
	}
	if statCalls != callsAfterNew {
		t.Fatalf("expected no additional stat() call before minGap elapsed, got %d extra", statCalls-callsAfterNew)
	}

	clock.Advance(16 * time.Second) // now 21s since construction, past the 20s gap
	if !w.Changed() {
		t.Fatal("Changed() should detect the swap once minGap has elapsed")
	}
	if statCalls != callsAfterNew+1 {
		t.Fatalf("expected exactly one additional stat() call, got %d extra", statCalls-callsAfterNew)
	}
}

func TestChangedIsStickyOnceTrue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commandem")
	writeFile(t, path, "v1")
	clock := &fakeClock{t: time.Now()}

	w, ok := newWatcher(path, os.Stat, clock.Now, time.Second)
	if !ok {
		t.Fatal("expected ok=true")
	}
	atomicReplace(t, path, "v2")
	clock.Advance(2 * time.Second)
	if !w.Changed() {
		t.Fatal("expected first post-swap Changed() call to be true")
	}

	// Remove the path entirely (stat will now fail); a sticky verdict
	// must survive a subsequent failed re-stat rather than flip back.
	if err := os.Remove(path); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	clock.Advance(5 * time.Second)
	if !w.Changed() {
		t.Fatal("Changed() must stay true (sticky) even once the path can no longer be stat'd")
	}
}

func TestChangedFalseWhenRestatTransientlyFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commandem")
	writeFile(t, path, "v1")
	clock := &fakeClock{t: time.Now()}

	fail := false
	statFn := func(p string) (os.FileInfo, error) {
		if fail {
			fail = false // fail exactly once, on the first post-construction check
			return nil, errors.New("injected transient stat failure")
		}
		return os.Stat(p)
	}

	w, ok := newWatcher(path, statFn, clock.Now, time.Second)
	if !ok {
		t.Fatal("expected ok=true (newWatcher's own seed stat must still succeed)")
	}
	fail = true // arm the failure for the NEXT (post-construction) stat only
	clock.Advance(2 * time.Second)
	if w.Changed() {
		t.Fatal("a transient stat error must not itself be reported as a swap")
	}
	// The binary was never actually replaced, so a later successful
	// re-stat must still report false.
	clock.Advance(2 * time.Second)
	if w.Changed() {
		t.Fatal("expected false once the transient stat error clears and the binary is unchanged")
	}
}

func TestNewResolvesRealExecutable(t *testing.T) {
	// The exported constructor against the REAL running process (the
	// `go test` binary for this package) -- proves the os.Executable()
	// wiring, not just the injectable core.
	w, ok := New(DefaultMinGap)
	if !ok {
		t.Fatal("expected New() to resolve and stat the test binary's own executable")
	}
	if w.Changed() {
		t.Fatal("a freshly constructed watcher must never report changed immediately")
	}
}
