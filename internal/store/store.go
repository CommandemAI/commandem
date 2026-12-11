// Package store collects the small, repeated state-persistence
// primitives commandem uses across its files (state.json, agents.json,
// check_state.json, ratelimit.jsonl, history.jsonl, the gh cache,
// per-project registry tomls). Until now each call site reimplemented
// the same two patterns -- atomic write via tmp+rename, append-line
// for JSONL telemetry -- with slight drift between them. Centralizing
// here:
//
//   - the durability invariant (rename is the only point at which a
//     half-written file is observable) is preserved in one place,
//   - the parent-directory mkdir convention is uniform,
//   - error messages carry the path so callers don't have to wrap
//     for context,
//   - the future Linux XDG / Windows AppData port has one home for
//     the cross-platform path resolver to slot in alongside.
//
// Deliberate non-goal: a Store interface or a JSON marshal/unmarshal
// wrapper. Each call site owns its own schema, mutex, and read/modify
// flow; trying to abstract those produced a worse coupling than the
// repetition it replaced. The two primitives below are the lowest
// useful denominator -- everything richer stays at the call site.
package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/support"
)

// WithLock runs fn while holding an exclusive cross-process advisory
// lock on path+".lck" (created if absent). Use it to wrap a
// read-modify-write of `path` -- load, mutate, WriteAtomic -- so two
// processes doing the same RMW can't interleave into last-writer-wins
// (e.g. concurrent `commandem ack` and `commandem snooze` on state.json,
// each losing the other's change). The atomic write alone prevents a
// torn file but not a lost update; this closes that gap.
//
// Best-effort, matching the rest of the package: if the lock file can't
// be opened or the flock can't be taken, fn still runs -- a single-user
// CLI action must not be blocked just because locking is unavailable; it
// only forfeits the cross-process guarantee in that rare case. The
// degradation is LOGGED loudly (not silent): a forfeited lock means a
// concurrent writer could lose this update, so it must be diagnosable in
// the log rather than vanishing. LOCK_EX blocks until acquired, so this
// path fires only on a genuine flock/open error, never on contention.
// TryLock takes a NON-blocking exclusive lock on path+".lck" and returns
// a release func to drop it. ok is false when another process already
// holds the lock -- the single-instance guard use (a second `commandem
// daemon` declines instead of running a duplicate scheduler). Unlike
// WithLock, the lock is HELD until release() is called (or the process
// exits), not just for the duration of a callback. err is only a real
// failure to open the lock file; callers may proceed best-effort on err.
func TryLock(path string) (release func(), ok bool, err error) {
	noop := func() {}
	lf, err := os.OpenFile(path+".lck", os.O_CREATE|os.O_RDWR|openNoFollow, 0o644)
	if err != nil {
		return noop, false, err
	}
	if ok, err := filelock.TryLock(lf); err != nil || !ok {
		lf.Close()
		return noop, false, nil // EWOULDBLOCK: another process holds it
	}
	return func() {
		_ = filelock.Unlock(lf)
		_ = lf.Close()
	}, true, nil
}

// Lock takes a blocking exclusive cross-process lock on path+".lck" and
// returns a release function. Unlike WithLock's best-effort compatibility
// behavior, callers using Lock are declaring that proceeding without the
// serialization guarantee would be unsafe, so open/flock failures are
// returned. The parent directory is created for support-state lock families.
func Lock(path string) (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store: mkdir parent of lock %s: %w", path, err)
	}
	lf, err := os.OpenFile(path+".lck", os.O_CREATE|os.O_RDWR|openNoFollow, 0o644)
	if err != nil {
		return nil, fmt.Errorf("store: open lock %s.lck: %w", path, err)
	}
	if err := filelock.Lock(lf); err != nil {
		_ = lf.Close()
		return nil, fmt.Errorf("store: lock %s.lck: %w", path, err)
	}
	return func() {
		_ = filelock.Unlock(lf)
		_ = lf.Close()
	}, nil
}

// LockTimeout is Lock with a bound: it polls a non-blocking lock until the
// deadline and then returns an error naming the lock, so a stuck holder (a
// hook that waits on the caller) cannot stall every other writer forever.
func LockTimeout(path string, timeout time.Duration) (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store: mkdir parent of lock %s: %w", path, err)
	}
	lf, err := os.OpenFile(path+".lck", os.O_CREATE|os.O_RDWR|openNoFollow, 0o644)
	if err != nil {
		return nil, fmt.Errorf("store: open lock %s.lck: %w", path, err)
	}
	deadline := time.Now().Add(timeout)
	for {
		ok, terr := filelock.TryLock(lf)
		if terr != nil {
			_ = lf.Close()
			return nil, fmt.Errorf("store: lock %s.lck: %w", path, terr)
		}
		if ok {
			return func() {
				_ = filelock.Unlock(lf)
				_ = lf.Close()
			}, nil
		}
		if time.Now().After(deadline) {
			_ = lf.Close()
			return nil, fmt.Errorf("store: lock %s.lck still held after %s", path, timeout)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func WithLock(path string, fn func() error) error {
	lf, err := os.OpenFile(path+".lck", os.O_CREATE|os.O_RDWR|openNoFollow, 0o644)
	if err != nil {
		log.Warnf("store: cannot open lock %s.lck (%v); proceeding UNLOCKED -- a concurrent writer could lose this update", path, err)
		return fn()
	}
	defer lf.Close()
	if err := filelock.Lock(lf); err != nil {
		log.Warnf("store: cannot lock %s.lck (%v); proceeding UNLOCKED -- a concurrent writer could lose this update", path, err)
		return fn()
	}
	defer filelock.Unlock(lf)
	return fn()
}

var atomicTmpSeq atomic.Uint64

// WriteAtomic writes data to path via a tmp file + rename. The parent
// directory is created (0o755) if missing. The rename is the only
// point at which the file's content changes from a reader's view --
// readers either see the prior content or the new content, never a
// partially-written intermediate.
//
// perm applies to the new file; it does NOT change the permission of
// an existing file at path (POSIX rename semantics: the existing
// inode is replaced wholesale).
//
// Crash-durable: the tmp file is fsync'd before the rename (so a crash
// can't leave the renamed file pointing at unflushed/zero blocks), and
// the parent directory is fsync'd after (so the rename itself survives
// power loss). Without these, rename is only atomic against concurrent
// READERS, not against a crash. The cost is one fsync per write; the
// state files here are small and written infrequently, so it's paid
// where durability matters and is negligible in the hot path.
//
// COMMANDEM_TEST_FAIL_ATOMIC_WRITE is a TEST-ONLY fault seam (like
// COMMANDEM_CLAUDE_BIN): when set to a basename, a write whose target
// has exactly that basename fails before touching disk. It must never be
// set in normal use.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	if fail := os.Getenv("COMMANDEM_TEST_FAIL_ATOMIC_WRITE"); fail != "" && filepath.Base(path) == fail {
		return fmt.Errorf("store: write %s: injected test fault (COMMANDEM_TEST_FAIL_ATOMIC_WRITE)", path)
	}
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	resolved, err := support.AtomicStateWritePath(path)
	if err != nil {
		return err
	}
	if resolved != path {
		if err := support.GuardTestWrite(resolved); err != nil {
			return err
		}
		path = resolved
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("store: mkdir parent of %s: %w", path, err)
	}
	// A shared .tmp name lets concurrent writers truncate/rename each other's
	// bytes. Exclusive private names also refuse pre-existing symlinks, and
	// OpenFile keeps the caller's permission mode subject to its usual umask.
	// The name deliberately avoids crypto/rand: callers (and tests) may swap
	// rand.Reader for a bounded entropy source that this path must not consume.
	// pid + process counter + clock is unique across and within processes, and
	// O_EXCL turns any residual collision into a retry.
	var tmp string
	var f *os.File
	for attempt := 0; attempt < 100; attempt++ {
		tmp = fmt.Sprintf("%s.tmp-%d-%d-%d", path, os.Getpid(), atomicTmpSeq.Add(1), time.Now().UnixNano())
		f, err = os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if !os.IsExist(err) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("store: write tmp for %s: %w", path, err)
	}
	defer os.Remove(tmp) // only this writer owns this exclusive temporary file
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("store: write tmp for %s: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("store: fsync tmp for %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("store: close tmp for %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("store: rename to %s: %w", path, err)
	}
	// fsync the parent directory so the rename (a directory-entry
	// change) is durable across power loss. Best-effort: some
	// filesystems don't require it and the open can harmlessly fail.
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// QuarantineCorrupt renames a state file that failed to parse to a
// sibling `<name>.corrupt` so its bytes survive for recovery instead of
// being silently overwritten by the next read-modify-write. A reader
// that swallows a decode error into an empty state and then re-saves
// would otherwise destroy a corrupt-but-recoverable file within seconds.
// Returns the quarantine path on success. Best-effort: a second
// corruption overwrites the prior quarantine (latest wins).
func QuarantineCorrupt(path string) (string, error) {
	dst := path + ".corrupt"
	if err := os.Rename(path, dst); err != nil {
		return "", fmt.Errorf("store: quarantine %s: %w", path, err)
	}
	return dst, nil
}

// SplitLines returns the non-empty newline-delimited byte slices in b.
// Useful for parsing JSONL files where each line is one JSON record.
// Empty lines (consecutive newlines) are skipped; a trailing line
// without a final newline is included.
func SplitLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				out = append(out, b[start:i])
			}
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

// AppendLine appends b followed by a single '\n' to path. Creates
// path (and its parent dir) if missing. Used for the JSONL telemetry
// files -- ratelimit.jsonl, history.jsonl, quota_samples.jsonl --
// where each line is one observation and the file is read by streaming
// over it. A readable unterminated tail is separated before the new record,
// never erased. An unreadable tail retains write-only capability with a warning.
//
// The append + write are NOT atomic against concurrent appenders
// (two writers could interleave bytes within a line). commandem's
// telemetry writers are single-process and the cross-process quota
// lock serializes the meaningful contenders, so this is fine in
// practice; if a multi-writer scenario appears, switch to O_APPEND
// + per-write fcntl locking here, not at the call sites.
func AppendLine(path string, b []byte, perm os.FileMode) error {
	return appendLine(path, b, perm, false)
}

// AppendLineSync appends a line and flushes it before returning. Use it for
// decisions whose effects must wait until their evidence is durable.
func AppendLineSync(path string, b []byte, perm os.FileMode) error {
	return appendLine(path, b, perm, true)
}

func appendLine(path string, b []byte, perm os.FileMode, durable bool) error {
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("store: mkdir parent of %s: %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, perm)
	if err != nil {
		return fmt.Errorf("store: open append %s: %w", path, err)
	}
	defer f.Close()
	// Preserve an unterminated prior fragment as evidence, but prevent it from
	// swallowing this record. Empty/explicit separator appends keep their bytes.
	prefix := 0
	if len(b) > 0 && b[0] != '\n' {
		info, statErr := f.Stat()
		if statErr == nil && info.Size() > 0 {
			reader, readErr := os.Open(path)
			if readErr == nil {
				var tail [1]byte
				_, readErr = reader.ReadAt(tail[:], info.Size()-1)
				_ = reader.Close()
				if readErr == nil && tail[0] != '\n' {
					prefix = 1
				}
			}
			if readErr != nil {
				log.Warnf("store: append boundary unavailable for %s; preserving write-only append behavior: %v", path, readErr)
			}
		} else if statErr != nil {
			log.Warnf("store: append boundary unavailable for %s: %v", path, statErr)
		}
	}

	line := make([]byte, prefix+len(b)+1)
	if prefix > 0 {
		line[0] = '\n'
	}
	copy(line[prefix:], b)
	line[len(line)-1] = '\n'
	if _, err := f.Write(line); err != nil {
		return fmt.Errorf("store: write %s: %w", path, err)
	}
	if durable {
		if err := f.Sync(); err != nil {
			return fmt.Errorf("store: sync append %s: %w", path, err)
		}
	}
	return nil
}

// AppendLineCapped appends a line, then trims the file to its last
// maxLines if it grew past that. For append-only telemetry whose readers
// only ever want the most recent records (ratelimit.jsonl,
// quota_samples.jsonl): without a cap the file grows forever and every
// reader's full-file scan gets slower over a long-uptime process. The
// trim cost is paid by the (infrequent) writer, not the (frequent)
// reader. Best-effort trim: an append that succeeded is not undone if the
// trim fails. maxLines <= 0 disables the cap (plain append).
func AppendLineCapped(path string, b []byte, perm os.FileMode, maxLines int) error {
	// The whole append + (over-cap) read-modify-rewrite runs under the file's
	// flock: the trim is a truncate+atomic-replace, so two concurrent capped
	// writers (e.g. an MCP server + a runner both touching ratelimit.jsonl, or
	// two runners on different projects whose per-project quota lock does NOT
	// serialize them) could last-writer-wins-clobber each other's lines.
	// Serializing here makes the append+trim a single critical section. (Audit
	// M1.) A plain uncapped AppendLine on the same path stays lock-free by
	// design; only capped files (ratelimit/quota/receipts) take this path.
	return WithLock(path, func() error {
		if err := AppendLine(path, b, perm); err != nil {
			return err
		}
		if maxLines <= 0 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil // best-effort: the append already landed
		}
		lines := SplitLines(data)
		if len(lines) <= maxLines {
			return nil
		}
		keep := lines[len(lines)-maxLines:]
		out := make([]byte, 0, len(data))
		for _, l := range keep {
			out = append(out, l...)
			out = append(out, '\n')
		}
		return WriteAtomic(path, out, perm)
	})
}
