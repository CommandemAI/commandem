package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Concurrency policy for agent/chat runs. Two tunable caps, safe
// defaults - NOT a rigid lock (claude already isolates each run's
// session by its own id; the only genuine same-dir risks are two
// chats both --resume-ing the same latest session, and overlapping
// git edits in a deliberate fan-out, which the orchestrator owns):
//
//   - Per project (same working dir): default 1. This protects unattended
//     work from overlapping another writer. The one exception is watched
//     interactive chats: any number may coexist, because a human supervises
//     each one. Any chat/unattended mixture still fails closed. An explicit
//     COMMANDEM_MAX_AGENTS_PER_PROJECT is authoritative for every task
//     (0 = unlimited).
//   - Global (all projects): default unlimited. Serializing projects
//     against each other would defeat commandem's whole purpose (a
//     command center across MANY projects). The quota-conscious set
//     COMMANDEM_MAX_AGENTS=N to bound total concurrent runs.
//
// The lock file holds the live holders. Holders whose pid is gone are
// stale and silently pruned, so a crashed run never wedges a project.

// perProjectCap is the max concurrent runs allowed for ONE working
// dir. Default 1; COMMANDEM_MAX_AGENTS_PER_PROJECT overrides (>=1, or 0
// for unlimited so a fan-out workflow is unconstrained per project).
func perProjectCap() (limit int, unlimited bool) {
	if v := os.Getenv("COMMANDEM_MAX_AGENTS_PER_PROJECT"); v != "" {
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

func isInteractiveChatTask(task string) bool {
	return task == "chat" || strings.HasPrefix(task, "chat:")
}

// globalCap returns an optional ceiling on TOTAL concurrent agents
// across all projects, from COMMANDEM_MAX_AGENTS. Unset/invalid -> no
// global cap. Opt-in by design: commandem coordinates many projects, so
// it must not serialize them against one another out of the box.
func globalCap() (limit int, has bool) {
	if v := os.Getenv("COMMANDEM_MAX_AGENTS"); v != "" {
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
	Limit   int  // the cap that refused the run
	Active  []BusyRun
}

// BusyRun is the non-secret identity of one live holder reported with an
// ErrBusy. Keeping every same-project holder lets the UI explain a full
// two-pane chat allocation instead of blaming only the oldest process and
// making it look like the selected provider already owns a phantom session.
type BusyRun struct {
	Task  string
	PID   int
	Since time.Time
}

// ConcurrencySnapshot is the non-secret, read-only capacity view used by
// planning surfaces. Active is derived from the same live-holder ledger that
// Acquire enforces, so dead processes are pruned before they can look like
// occupied capacity. Limit is nil when the fleet-wide ceiling is intentionally
// unbounded; callers must not turn that unknown ceiling into a fake total.
type ConcurrencySnapshot struct {
	Active int  `json:"active"`
	Limit  *int `json:"limit,omitempty"`
}

// ReadConcurrencySnapshot returns current global agent occupancy without
// acquiring a run slot. The file lock keeps this diagnostic read from racing a
// concurrent Acquire/Release read-modify-write.
func ReadConcurrencySnapshot() ConcurrencySnapshot {
	var snapshot ConcurrencySnapshot
	_ = withFileLock(LockPath(), func() {
		snapshot.Active = len(readLiveHolders(LockPath()))
	})
	if limit, configured := globalCap(); configured {
		snapshot.Limit = &limit
	}
	return snapshot
}

func (e *ErrBusy) Error() string {
	ago := time.Since(e.Since).Round(time.Second)
	if e.Global {
		return fmt.Sprintf(
			"global agent limit (%d) reached; oldest is %q (pid %d, %s ago) - stop one or raise COMMANDEM_MAX_AGENTS",
			e.Limit, e.Project, e.PID, ago)
	}
	if len(e.Active) > 1 {
		kind := "agent"
		collection := "runs"
		allChats := true
		active := make([]string, 0, len(e.Active))
		for _, run := range e.Active {
			if !isInteractiveChatTask(run.Task) {
				allChats = false
			}
			active = append(active, fmt.Sprintf("%s (%s)", busyTaskLabel(run.Task),
				time.Since(run.Since).Round(time.Second)))
		}
		if allChats {
			// "chat", never "chat session": every quota classifier (Go
			// quotaMarkers, Swift ChatCapacityError) matches a bare
			// "session limit" as Claude's five-hour window, so the old
			// wording turned this local refusal into a phantom usage-limit
			// hold that stored the user's messages (2026-10-05).
			kind = "chat"
			collection = "sessions"
		}
		return fmt.Sprintf(
			"project %s limit (%d) reached for %q; active %s: %s - finish or stop one, then retry",
			kind, e.Limit, e.Project, collection, strings.Join(active, ", "))
	}
	return fmt.Sprintf(
		"an agent (%s) is already running for %q (pid %d, %s ago) - wait for it or stop it",
		e.Task, e.Project, e.PID, ago)
}

func busyTaskLabel(task string) string {
	if task == "chat" {
		return "Claude chat"
	}
	if provider, ok := strings.CutPrefix(task, "chat:"); ok {
		if provider == "" {
			return "chat"
		}
		return strings.ToUpper(provider[:1]) + provider[1:] + " chat"
	}
	return task
}

type holder struct {
	PID       int       `json:"pid"`
	Key       string    `json:"key"` // working dir - the dedup identity
	Project   string    `json:"project"`
	Task      string    `json:"task"`
	StartedAt time.Time `json:"started_at"`
	// ProcStarted is `ps -p PID -o lstart=` at acquire time - an
	// opaque per-process identity beacon. pidAlive alone is unsafe:
	// across a reboot, or even within a session, the OS can reassign
	// a pid to an unrelated process and the holder false-positives
	// as live. Comparing this string defends against pid reuse.
	// Empty (legacy holders) is treated as stale, so old locks
	// self-heal on first read.
	ProcStarted string `json:"proc_started,omitempty"`
}

type lockFile struct {
	Holders []holder `json:"holders"`
}

// LockPath is the canonical agent-lock location.
func LockPath() string { return support.Path("agents.lock") }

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
	// A real project working dir is ALWAYS absolute. An empty or relative key
	// (e.g. a project misconfigured with working_dir = ".") would dedup under
	// "." and collide with EVERY other such project -- wedging the per-project
	// lock and surfacing a phantom "an agent is already running for <X>" for an
	// unrelated project. Refuse it with a clear, actionable error instead of
	// acquiring under a bogus key. (`commandem doctor` flags the bad entry.)
	if !filepath.IsAbs(key) {
		return nil, fmt.Errorf(
			"agent lock: project %q has an invalid working dir %q (must be absolute; run `commandem doctor`)",
			label, key)
	}

	var busy *ErrBusy
	var acquired holder
	// The whole read-modify-write runs under an exclusive cross-
	// process file lock, so two processes (or goroutines) acquiring/
	// releasing concurrently can't lose or resurrect a holder - the
	// previous "re-read composes correctly" claim was false without
	// this serialization.
	lerr := withFileLock(path, func() {
		live := readLiveHolders(path) // dead/stale pruned

		if ppc, unlimited := perProjectCap(); !unlimited {
			var same []holder
			for _, h := range live {
				if h.Key == key {
					same = append(same, h)
				}
			}
			// Watched interactive chats coexist without a count. This was once
			// a cap of 2 ("the app exposes exactly two visible project panes"),
			// but the app keeps chats alive in the background per agent and
			// per account, so the cap counted hidden sessions: two background
			// codex chats refused the claude pane the user was looking at
			// (2026-10-05). A human supervises each chat; the commit-time
			// workbench gate covers shared-checkout collisions. An unattended
			// task in either direction keeps single-flight, and an explicit
			// environment cap remains authoritative.
			chatsOnly := os.Getenv("COMMANDEM_MAX_AGENTS_PER_PROJECT") == "" &&
				isInteractiveChatTask(task)
			for _, h := range same {
				if !isInteractiveChatTask(h.Task) {
					chatsOnly = false
					break
				}
			}
			if !chatsOnly && len(same) >= ppc {
				busy = busiest(same, false, ppc)
				return
			}
		}
		if cap, has := globalCap(); has && len(live) >= cap {
			busy = busiest(live, true, cap)
			return
		}
		acquired = holder{
			PID: os.Getpid(), Key: key, Project: label,
			Task: task, StartedAt: time.Now().UTC(),
			ProcStarted: ProcLstart(os.Getpid()),
		}
		_ = writeHolders(path, append(live, acquired)) // best-effort; flock held so partial write won't corrupt
	})
	if lerr != nil {
		return nil, lerr
	}
	if busy != nil {
		return nil, busy
	}

	var releaseOnce sync.Once
	return func() {
		releaseOnce.Do(func() {
			// Retire only this acquisition, not every same-process sibling
			// on its directory. Keep the existing schema and match the saved
			// instant with Equal after its JSON round trip. First-match avoids
			// collectively retiring indistinguishable duplicate entries.
			_ = withFileLock(path, func() { // best-effort release; process exiting cleans up anyway
				var kept []holder
				removed := false
				for _, h := range readLiveHolders(path) {
					if !removed && h.PID == acquired.PID && h.Key == acquired.Key &&
						h.Project == acquired.Project && h.Task == acquired.Task &&
						h.ProcStarted == acquired.ProcStarted && h.StartedAt.Equal(acquired.StartedAt) {
						removed = true
						continue
					}
					kept = append(kept, h)
				}
				if len(kept) == 0 {
					_ = os.Remove(path) // last holder gone; clean up lock file
					return
				}
				_ = writeHolders(path, kept) // best-effort; stale entry self-heals on next Acquire
			})
		})
	}, nil
}

// busiest returns an *ErrBusy for the oldest holder in hs (the
// long-pole to wait on / stop), tagged global when the global cap hit.
func busiest(hs []holder, global bool, limit int) *ErrBusy {
	oldest := hs[0]
	for _, h := range hs[1:] {
		if h.StartedAt.Before(oldest.StartedAt) {
			oldest = h
		}
	}
	active := make([]BusyRun, 0, len(hs))
	for _, h := range hs {
		active = append(active, BusyRun{Task: h.Task, PID: h.PID, Since: h.StartedAt})
	}
	slices.SortFunc(active, func(a, b BusyRun) int { return a.Since.Compare(b.Since) })
	return &ErrBusy{
		Project: oldest.Project, Task: oldest.Task,
		PID: oldest.PID, Since: oldest.StartedAt,
		Global: global, Limit: limit, Active: active,
	}
}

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
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		fn()
		return nil
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	fn()
	return nil
}

// maxHolderAge is an absolute staleness backstop: a holder older than
// this is pruned even if its pid still looks alive. pidAlive treats
// EPERM (a pid owned by another user) as alive, so after a crash +
// pid reuse by an unrelated process a project could otherwise be
// wedged forever. No agent/chat legitimately runs this long.
const maxHolderAge = 24 * time.Hour

// readLiveHolders returns the lock file's holders with dead pids AND
// over-age holders pruned. A missing/garbage file yields an empty
// slice (treated as "no holders") so a corrupt lock never wedges
// agents.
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
	now := time.Now()
	for _, h := range lf.Holders {
		if holderStillValid(h, now, pidAlive, ProcLstart) {
			live = append(live, h)
		}
	}
	return live
}

// holderStillValid is the pure-logic core of the staleness check
// (injectable liveness + lstart -> unit-testable without spawning ps).
// A holder is live only if its pid is alive, the lock isn't over the
// absolute age backstop, AND the process's ps lstart still matches
// what was recorded at acquire time - the pid-reuse defense. Empty
// ProcStarted (legacy holder format) fails this by construction so
// old locks self-heal on first read.
func holderStillValid(h holder, now time.Time, alive func(int) bool, lstart func(int) string) bool {
	if h.PID <= 0 || !alive(h.PID) {
		return false
	}
	if now.Sub(h.StartedAt) >= maxHolderAge {
		return false
	}
	if h.ProcStarted == "" || lstart(h.PID) != h.ProcStarted {
		return false
	}
	return true
}

// ProcLstart returns `ps -p PID -o lstart=` (trimmed) for pid, or ""
// on any failure. The opaque string is BSD ps's fixed-format start
// time ("Mon May 19 15:32:25 2026") - locale-stable on the same
// machine, sufficient for opaque equality compare. We don't parse it.
// Exported so cmd/commandem can populate AgentRun.ProcStarted at the
// sites that set PID (runner.go, agentq.go).
func ProcLstart(pid int) string {
	if pid <= 0 {
		return ""
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func writeHolders(path string, hs []holder) error {
	data, err := json.Marshal(lockFile{Holders: hs})
	if err != nil {
		return fmt.Errorf("marshal lock: %w", err)
	}
	return store.WriteAtomic(path, data, 0o644)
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
