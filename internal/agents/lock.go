package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Quota-contention guard. Agents draw on the same Claude subscription
// quota the user spends interactively, so concurrent agent runs both
// multiply the draw and risk rate-limiting that degrades the user's
// live session. The constraint is "serialize to N": at most
// MaxConcurrent() agents run at once (default 1 — the single-user
// shared-quota safe default; raise via POLARIS_MAX_AGENTS once an
// unattended loop genuinely needs parallelism).
//
// The lock file holds the live holders list. Holders whose pid is no
// longer alive are stale and silently pruned, so a crashed run never
// permanently consumes a slot.

// MaxConcurrent is how many agents may run simultaneously. Default 1.
// POLARIS_MAX_AGENTS overrides it (floored at 1 — 0/negative/garbage
// fall back to 1 so the guard can't be accidentally disabled).
func MaxConcurrent() int {
	if v := os.Getenv("POLARIS_MAX_AGENTS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			return n
		}
	}
	return 1
}

// ErrBusy is returned by Acquire when a live agent already holds the
// lock. It carries the holder so the caller can show a useful message.
type ErrBusy struct {
	Project string
	Task    string
	PID     int
	Since   time.Time
}

func (e *ErrBusy) Error() string {
	return fmt.Sprintf("an agent is already running for %q (pid %d, %s ago) — wait for it or stop it",
		e.Project, e.PID, time.Since(e.Since).Round(time.Second))
}

type holder struct {
	PID       int       `json:"pid"`
	Project   string    `json:"project"`
	Task      string    `json:"task"`
	StartedAt time.Time `json:"started_at"`
}

type lockFile struct {
	Holders []holder `json:"holders"`
}

// LockPath is the canonical agent-lock location.
func LockPath() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "polaris", "agents.lock")
	}
	return ""
}

// Acquire takes the global agent lock for (project, task). Returns a
// release func on success; an *ErrBusy if a live holder exists. A
// stale lock (holder pid dead) is reclaimed. Path-injectable for tests.
func Acquire(project, task string) (release func(), err error) {
	return AcquireAt(LockPath(), project, task)
}

func AcquireAt(path, project, task string) (func(), error) {
	if path == "" {
		return nil, errors.New("could not determine agent lock path")
	}

	live := readLiveHolders(path) // dead pids already pruned
	if len(live) >= MaxConcurrent() {
		// Report the oldest live holder — the one most likely to be
		// the long-pole the user should wait on or stop.
		oldest := live[0]
		for _, h := range live[1:] {
			if h.StartedAt.Before(oldest.StartedAt) {
				oldest = h
			}
		}
		return nil, &ErrBusy{
			Project: oldest.Project, Task: oldest.Task,
			PID: oldest.PID, Since: oldest.StartedAt,
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create lock dir: %w", err)
	}
	me := holder{PID: os.Getpid(), Project: project, Task: task, StartedAt: time.Now().UTC()}
	if err := writeHolders(path, append(live, me)); err != nil {
		return nil, err
	}
	released := false
	return func() {
		if released {
			return
		}
		released = true
		// Re-read, drop only our own entry, write back. Re-reading
		// (rather than caching) means we compose correctly with other
		// holders acquiring/releasing concurrently.
		kept := readLiveHolders(path)[:0:0]
		for _, h := range readLiveHolders(path) {
			if h.PID != os.Getpid() {
				kept = append(kept, h)
			}
		}
		if len(kept) == 0 {
			_ = os.Remove(path)
			return
		}
		_ = writeHolders(path, kept)
	}, nil
}

// readLiveHolders returns the lock file's holders with dead pids
// pruned. A missing/garbage file yields an empty slice (treated as
// "no holders") so a corrupt lock never permanently wedges agents.
func readLiveHolders(path string) []holder {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var lf lockFile
	if json.Unmarshal(raw, &lf) != nil {
		return nil
	}
	live := make([]holder, 0, len(lf.Holders))
	for _, h := range lf.Holders {
		if h.PID > 0 && pidAlive(h.PID) {
			live = append(live, h)
		}
	}
	return live
}

func writeHolders(path string, hs []holder) error {
	data, err := json.Marshal(lockFile{Holders: hs})
	if err != nil {
		return fmt.Errorf("marshal lock: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write lock: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("install lock: %w", err)
	}
	return nil
}

// pidAlive reports whether a process with pid is currently running.
// signal 0 performs error-checking without delivering a signal: nil
// means alive, ESRCH means gone, EPERM means alive-but-not-ours.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
