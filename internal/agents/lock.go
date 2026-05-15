package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Quota-contention guard. Agents draw on the same Claude subscription
// quota the user spends interactively, so concurrent agent runs both
// multiply the draw and risk rate-limiting that degrades the user's
// live session. The constraint is therefore "serialize": a single
// global single-flight lock, default concurrency 1. (A >1 cap for an
// unattended loop is deliberately out of scope until such a loop
// exists — see ROADMAP 15b.)
//
// The lock is a file holding the holder's pid + project + start time.
// A lock whose pid is no longer alive is stale and silently reclaimed,
// so a crashed run never wedges all future runs.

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

type lockData struct {
	PID       int       `json:"pid"`
	Project   string    `json:"project"`
	Task      string    `json:"task"`
	StartedAt time.Time `json:"started_at"`
}

// LockPath is the canonical single-flight lock location.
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
	if raw, rerr := os.ReadFile(path); rerr == nil {
		var ld lockData
		if json.Unmarshal(raw, &ld) == nil && ld.PID > 0 && pidAlive(ld.PID) {
			return nil, &ErrBusy{
				Project: ld.Project, Task: ld.Task,
				PID: ld.PID, Since: ld.StartedAt,
			}
		}
		// else: no/garbage/stale lock — fall through and reclaim it.
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create lock dir: %w", err)
	}
	data, _ := json.Marshal(lockData{
		PID: os.Getpid(), Project: project, Task: task, StartedAt: time.Now().UTC(),
	})
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return nil, fmt.Errorf("write lock: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, fmt.Errorf("install lock: %w", err)
	}
	released := false
	return func() {
		if released {
			return
		}
		released = true
		// Only remove if it's still ours — defends against a reclaimed
		// stale lock having been overwritten by another run.
		if raw, rerr := os.ReadFile(path); rerr == nil {
			var ld lockData
			if json.Unmarshal(raw, &ld) == nil && ld.PID != os.Getpid() {
				return
			}
		}
		_ = os.Remove(path)
	}, nil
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
