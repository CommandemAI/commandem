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

// Concurrency policy for agent/chat runs. Two tunable caps, safe
// defaults — NOT a rigid lock (claude already isolates each run's
// session by its own id; the only genuine same-dir risks are two
// chats both --resume-ing the same latest session, and overlapping
// git edits in a deliberate fan-out, which the orchestrator owns):
//
//   - Per project (same working dir): default 1. This protects the
//     common footgun — clicking around the menubar and accidentally
//     double-spawning a session on one project — and keeps two chats
//     off the same resumed session. A deliberate parallel workflow
//     (e.g. a project fanning out N concurrent sonnet workers) raises
//     POLARIS_MAX_AGENTS_PER_PROJECT (0 = unlimited).
//   - Global (all projects): default unlimited. Serializing projects
//     against each other would defeat polaris's whole purpose (a
//     command center across MANY projects). The quota-conscious set
//     POLARIS_MAX_AGENTS=N to bound total concurrent runs.
//
// The lock file holds the live holders. Holders whose pid is gone are
// stale and silently pruned, so a crashed run never wedges a project.

// perProjectCap is the max concurrent runs allowed for ONE working
// dir. Default 1; POLARIS_MAX_AGENTS_PER_PROJECT overrides (>=1, or 0
// for unlimited so a fan-out workflow is unconstrained per project).
func perProjectCap() (limit int, unlimited bool) {
	if v := os.Getenv("POLARIS_MAX_AGENTS_PER_PROJECT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			if n == 0 {
				return 0, true
			}
			if n >= 1 {
				return n, false
			}
		}
	}
	return 1, false // safe default: one run per project
}

// globalCap returns an optional ceiling on TOTAL concurrent agents
// across all projects, from POLARIS_MAX_AGENTS. Unset/invalid -> no
// global cap. Opt-in by design: polaris coordinates many projects, so
// it must not serialize them against one another out of the box.
func globalCap() (limit int, has bool) {
	if v := os.Getenv("POLARIS_MAX_AGENTS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			return n, true
		}
	}
	return 0, false
}

// ErrBusy is returned by Acquire when a run is refused. It carries the
// blocking holder so the caller can show a useful message.
type ErrBusy struct {
	Project string
	Task    string
	PID     int
	Since   time.Time
	Global  bool // true: refused by the global cap, not same-project
	Limit   int  // the global cap, when Global
}

func (e *ErrBusy) Error() string {
	ago := time.Since(e.Since).Round(time.Second)
	if e.Global {
		return fmt.Sprintf(
			"global agent limit (%d) reached; oldest is %q (pid %d, %s ago) — stop one or raise POLARIS_MAX_AGENTS",
			e.Limit, e.Project, e.PID, ago)
	}
	return fmt.Sprintf(
		"an agent (%s) is already running for %q (pid %d, %s ago) — wait for it or stop it",
		e.Task, e.Project, e.PID, ago)
}

type holder struct {
	PID       int       `json:"pid"`
	Key       string    `json:"key"` // working dir — the dedup identity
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

// Acquire takes the agent lock. key is the project's working dir (the
// dedup identity: same dir == same git tree + claude session dir).
// label is the human project name shown in messages. Returns a
// release func on success; an *ErrBusy if the same project is already
// running, or (when configured) the global cap is reached. Stale
// holders (dead pids) are reclaimed. Path-injectable for tests.
func Acquire(key, label, task string) (release func(), err error) {
	return AcquireAt(LockPath(), key, label, task)
}

func AcquireAt(path, key, label, task string) (func(), error) {
	if path == "" {
		return nil, errors.New("could not determine agent lock path")
	}

	live := readLiveHolders(path) // dead pids already pruned

	// Per-project cap (default 1; raise for an intentional fan-out).
	if ppc, unlimited := perProjectCap(); !unlimited {
		var same []holder
		for _, h := range live {
			if h.Key == key {
				same = append(same, h)
			}
		}
		if len(same) >= ppc {
			oldest := same[0]
			for _, h := range same[1:] {
				if h.StartedAt.Before(oldest.StartedAt) {
					oldest = h
				}
			}
			return nil, &ErrBusy{
				Project: oldest.Project, Task: oldest.Task,
				PID: oldest.PID, Since: oldest.StartedAt,
			}
		}
	}

	// Optional global cap across all projects (opt-in).
	if cap, has := globalCap(); has && len(live) >= cap {
		oldest := live[0]
		for _, h := range live[1:] {
			if h.StartedAt.Before(oldest.StartedAt) {
				oldest = h
			}
		}
		return nil, &ErrBusy{
			Project: oldest.Project, Task: oldest.Task,
			PID: oldest.PID, Since: oldest.StartedAt,
			Global: true, Limit: cap,
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create lock dir: %w", err)
	}
	me := holder{
		PID: os.Getpid(), Key: key, Project: label,
		Task: task, StartedAt: time.Now().UTC(),
	}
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
		// (rather than caching) composes correctly with other holders
		// acquiring/releasing concurrently.
		var kept []holder
		for _, h := range readLiveHolders(path) {
			if !(h.PID == os.Getpid() && h.Key == key) {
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
