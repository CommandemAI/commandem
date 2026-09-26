// Package approvals is the cross-process registry of pending tool
// approvals: when a live chat proxy gates a consequential tool, it
// writes an Entry here so any process (the `commandem approvals` listing,
// the `commandem stream` inbox feed, the menubar) can see and answer it,
// not just the chat pane that spawned it.
//
// It is a DIRECTORY of one-file-per-approval (approvals/<id>.json), not
// a single shared file: each approval is created and removed by exactly
// one owner, so concurrent chat proxies never contend on a shared file
// and no lock is needed. Crash-safety comes from a pid-liveness
// reconcile in List (an entry whose owning proxy is gone is pruned).
// This mirrors the per-file projects/ registry pattern.
package approvals

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Entry is one pending tool approval. Socket is the proxy's permission
// rendezvous socket: `commandem approve-tool` dials it to deliver the
// decision. OwnerPID + ProcStarted identify the owning proxy so a stale
// entry (proxy crashed) can be reconciled away (pid-reuse defended by
// the process start time).
type Entry struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Tool    string `json:"tool"`
	Preview string `json:"preview"`
	Diff    string `json:"diff,omitempty"` // bounded -/+ preview for Edit/Write
	Socket  string `json:"socket"`
	// Nonce authenticates a decision written to the owning socket (audit
	// H1): the socket accepted any {"decision":"allow"} from any process
	// on the box. The nonce lives ONLY in this 0600 registry entry and in
	// the gate's memory, so answering requires the same read privilege the
	// human surfaces already have. For kind=cap it is routing only: Allow
	// still requires a fresh Touch ID ceremony in the run supervisor. Not a
	// defense against root or the
	// user's own agent reading the file -- it closes the "any process can
	// approve" hole, which is the one the audit found.
	Nonce       string    `json:"nonce,omitempty"`
	OwnerPID    int       `json:"owner_pid"`
	ProcStarted string    `json:"proc_started,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	// Pattern is the exact always-allow pattern an "Always" action would
	// write for this call, derived by the gate (suggestAllowPattern). The
	// UI must show it VERBATIM before writing it -- the floor doctrine's
	// disclosure invariant; a surface deriving its own (broader) pattern
	// was the home-review C1 hole. Additive; empty from an older core.
	Pattern string `json:"pattern,omitempty"`
	// Kind is the gate's classification of the call (gate | ask |
	// elevated | override), so a surface can suppress standing grants on
	// per-call-only cards (floor/elevated) the way the chat card does.
	Kind string `json:"kind,omitempty"`
	// ArgsHash replaces Preview/Diff for an incognito session: the pending
	// approval must still be answerable and auditable, but its arguments are
	// conversational content that Incognito promises not to retain on disk.
	ArgsHash  string `json:"args_hash,omitempty"`
	Incognito bool   `json:"incognito,omitempty"`
	// CapBroker pause-and-page cards persist only routing/display metadata.
	// ArgvHash binds the card to the exact in-memory argv without writing that
	// argv or any reusable authority to disk. ExpiresAt lets every reader prune
	// the card even while its owning supervisor remains alive.
	RunID     string    `json:"run_id,omitempty"`
	ArgvHash  string    `json:"argv_hash,omitempty"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

// Dir is the registry directory: ~/Library/Application Support/commandem/approvals/.
func Dir() string { return support.Path("approvals") }

func entryPath(id string) string {
	d := Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, sanitize(id)+".json")
}

// Write records (or overwrites) a pending approval. OwnerPID/ProcStarted
// default to the calling process when unset. The file is owner-only
// (0600) since it carries the rendezvous socket path.
func Write(e Entry) error {
	p := entryPath(e.ID)
	if p == "" {
		return errors.New("approvals: could not resolve support dir")
	}
	if e.OwnerPID == 0 {
		e.OwnerPID = os.Getpid()
	}
	if e.ProcStarted == "" {
		e.ProcStarted = procStarted(e.OwnerPID)
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o600)
}

// Remove unlinks a pending approval by id. Missing is not an error.
func Remove(id string) {
	if p := entryPath(id); p != "" {
		_ = os.Remove(p)
	}
}

// Get reads one entry by id (no reconcile). ok=false when absent.
func Get(id string) (Entry, bool, error) {
	p := entryPath(id)
	if p == "" {
		return Entry{}, false, errors.New("approvals: could not resolve support dir")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Entry{}, false, nil
		}
		return Entry{}, false, err
	}
	var e Entry
	if err := json.Unmarshal(b, &e); err != nil {
		return Entry{}, false, err
	}
	return e, true, nil
}

// List returns all live pending approvals, newest-first. Entries whose
// owning proxy is gone (crash/kill) are reconciled away — pruned from
// the result AND unlinked from disk — so a wedged proxy never leaves a
// permanent ghost in the inbox.
func List() ([]Entry, error) {
	d := Dir()
	if d == "" {
		return nil, errors.New("approvals: could not resolve support dir")
	}
	des, err := os.ReadDir(d)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []Entry
	for _, de := range des {
		if de.IsDir() || filepath.Ext(de.Name()) != ".json" {
			continue
		}
		p := filepath.Join(d, de.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var e Entry
		if json.Unmarshal(b, &e) != nil || e.ID == "" {
			continue // malformed; leave it rather than unlink blindly
		}
		if !e.ExpiresAt.IsZero() && !time.Now().Before(e.ExpiresAt) {
			_ = os.Remove(p)
			continue
		}
		if !alive(e) {
			_ = os.Remove(p)
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// startMemo caches the `ps` lstart per pid. A process's start time is
// immutable while it lives, so the always-on stream's per-tick approvals
// reconciliation needn't re-spawn `ps` for every pending approval -- the
// cheap pidAlive (signal 0) check suffices once the start is known. A
// dead pid is evicted (below), so the only residual gap is a pid dying +
// being reused within one tick, which is tolerable here: the proxy's own
// fail-closed approval timeout is the real guard, this is inbox hygiene.
var (
	startMemoMu sync.Mutex
	startMemo   = map[int]string{}
)

// alive reports whether the entry's owning proxy is still running. A
// non-matching process start time means the pid was reused -> stale.
func alive(e Entry) bool {
	if !pidAlive(e.OwnerPID) {
		startMemoMu.Lock()
		delete(startMemo, e.OwnerPID)
		startMemoMu.Unlock()
		return false
	}
	if e.ProcStarted == "" {
		return true
	}
	startMemoMu.Lock()
	st, ok := startMemo[e.OwnerPID]
	if !ok {
		st = procStarted(e.OwnerPID) // first sighting: pay the spawn once
		startMemo[e.OwnerPID] = st
	}
	startMemoMu.Unlock()
	return st == e.ProcStarted
}

// pidAlive reports whether pid is a running process. signal 0 checks
// without delivering: nil = alive, ESRCH = gone, EPERM = alive-not-ours.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// procStarted returns `ps -p PID -o lstart=` (trimmed) or "" on failure.
// Opaque equality compare only (a pid-reuse guard), never parsed. A
// local copy so this package does not import internal/agents (which
// imports this package).
func procStarted(pid int) string {
	if pid <= 0 {
		return ""
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// sanitize maps an id to a filename-safe slug (ids are already alnum +
// underscore in practice; this is a defensive net against a stray char).
func sanitize(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	s := b.String()
	if s == "" {
		return "x"
	}
	return s
}
