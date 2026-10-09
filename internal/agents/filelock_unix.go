//go:build !windows

package agents

import (
	"os"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// withFileLock runs fn while holding an exclusive advisory lock on a
// sibling <path>.lck, making the lock-file read-modify-write atomic
// across processes (and goroutines - each call opens its own fd, so
// flock serializes them too). Best-effort: if the lock fd can't be
// opened we still run fn (degrades to the prior unsynchronized
// behavior rather than wedging agents).
//
// <path>.lck is a deliberate permanent sentinel: it is the lock
// identity itself, never removed (the release path may unlink the
// holder file <path>, but NOT <path>.lck). Removing it would let two
// processes flock two different inodes at the same name and lose
// mutual exclusion. An empty zero-byte .lck left on disk is correct
// and intended.
func withFileLock(path string, fn func()) error {
	lf, err := os.OpenFile(path+".lck", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		fn()
		return nil
	}
	defer lf.Close()
	if err := filelock.Lock(lf); err != nil {
		fn()
		return nil
	}
	defer filelock.Unlock(lf)
	fn()
	return nil
}
