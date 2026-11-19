package fleet

// Per-node reachability health, tracked ACROSS process invocations. Every
// `commandem queue` / `status` / web /api/queue pull of the fleet used to
// print "commandem: N fleet node(s) unreachable: <name>" on every single
// call once a node went dark (e.g. the owner's own "outpost-rehearsal" node,
// 2026-10-14) -- useful once, pure noise forever after. This file gives that
// noise a memory: ConsecutiveFailures/LastWarnedAt survive across
// invocations (a small JSON file under the support dir, the same durability
// pattern as nodes.json), so the stderr note demotes to once per window
// instead of once per call, and a persistently-dead node becomes a visible,
// actionable finding (`doctor` / the status banner) rather than an
// ever-repeating warning nobody reads.

import (
	"encoding/json"
	"os"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// NodeHealth is the durable, best-effort reachability record for one
// registered node. Every field is additive/omitempty so an older binary's
// read-modify-write never has a real field to lose (and a newer field added
// later needs no schema bump for the same reason nodes.json's Slots didn't).
type NodeHealth struct {
	LastOKAt            time.Time `json:"last_ok_at,omitempty"`
	LastFailAt          time.Time `json:"last_fail_at,omitempty"`
	ConsecutiveFailures int       `json:"consecutive_failures,omitempty"`
	LastWarnedAt        time.Time `json:"last_warned_at,omitempty"`
}

// StaleFailureFloor is the ConsecutiveFailures count at which a node is
// surfaced as a `doctor`/status finding ("this node has been down a while,
// consider `commandem fleet rm`") rather than treated as an ordinary
// transient blip. Three strikes: a single dropped request is noise (a
// restart, a flaky Wi-Fi hiccup), but three IN A ROW across separate pulls
// is a real pattern.
const StaleFailureFloor = 3

type healthStore struct {
	SchemaVersion int                   `json:"schema_version,omitempty"`
	Nodes         map[string]NodeHealth `json:"nodes"`
}

func healthPath() string { return support.Path("fleet_health.json") }

// healthMu serializes this process's own read-modify-write cycles. It does
// NOT replace cross-process safety (nodes.json's own save() has none
// either) -- a lost update here only costs one stale stderr note or one
// under-counted failure, never a correctness issue the way a lost run or
// grant would be.
var healthMu sync.Mutex

func loadHealth() (*healthStore, error) {
	var hs healthStore
	data, err := os.ReadFile(healthPath())
	if err != nil {
		if os.IsNotExist(err) {
			return &healthStore{Nodes: map[string]NodeHealth{}}, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &hs); err != nil {
		// Quarantine-and-continue, like every other state file (never wipe
		// recoverable bytes, never return a fatal error that would block the
		// disk-hot queue/status path over a corrupt health record).
		_, _ = store.QuarantineCorrupt(healthPath())
		return &healthStore{Nodes: map[string]NodeHealth{}}, nil
	}
	if hs.Nodes == nil {
		hs.Nodes = map[string]NodeHealth{}
	}
	return &hs, nil
}

func saveHealth(hs *healthStore) error {
	data, err := json.MarshalIndent(hs, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(healthPath(), append(data, '\n'), 0o644)
}

// RecordReachability updates node `name`'s persisted health given whether
// THIS pull reached it, and returns the updated record. Call once per node
// per pull (success or failure) so ConsecutiveFailures/LastOKAt/LastFailAt
// stay accurate across process invocations, not just within one. Best-
// effort: a write failure is swallowed (the in-memory zero value is simply
// never persisted), matching the rest of this package's offline-tolerant,
// never-block-the-real-work discipline.
func RecordReachability(name string, reachable bool) NodeHealth {
	healthMu.Lock()
	defer healthMu.Unlock()
	hs, err := loadHealth()
	if err != nil {
		hs = &healthStore{Nodes: map[string]NodeHealth{}}
	}
	h := hs.Nodes[name]
	now := time.Now()
	if reachable {
		h.LastOKAt = now
		h.ConsecutiveFailures = 0
	} else {
		h.LastFailAt = now
		h.ConsecutiveFailures++
	}
	hs.Nodes[name] = h
	_ = saveHealth(hs)
	return h
}

// ShouldWarnStderr decides whether THIS pull should print the "node
// unreachable" stderr note for `name` -- at most once per `window` -- and
// if so, stamps LastWarnedAt so the next calls within the window stay
// silent. This is what turns "a stderr line on every call" into "one
// notice, then silence until it's worth saying again." A node with no
// prior warning (LastWarnedAt zero) always warns once immediately.
func ShouldWarnStderr(name string, window time.Duration) bool {
	healthMu.Lock()
	defer healthMu.Unlock()
	hs, err := loadHealth()
	if err != nil {
		hs = &healthStore{Nodes: map[string]NodeHealth{}}
	}
	h := hs.Nodes[name]
	if !h.LastWarnedAt.IsZero() && time.Since(h.LastWarnedAt) < window {
		return false
	}
	h.LastWarnedAt = time.Now()
	hs.Nodes[name] = h
	_ = saveHealth(hs)
	return true
}

// Health returns the persisted health record for a registered node (the
// zero value when none has been recorded yet, e.g. right after `fleet
// add`). Read-only; used by `doctor`/the status banner to surface a
// persistently-unreachable node without re-pulling it themselves.
func Health(name string) NodeHealth {
	hs, err := loadHealth()
	if err != nil {
		return NodeHealth{}
	}
	return hs.Nodes[name]
}

// StaleNodes returns the names, in registration order, of every node in
// `nodes` whose persisted ConsecutiveFailures has reached StaleFailureFloor
// -- the doctor/status finding surface. A node never pulled (no health
// record yet) is never stale. Pure over its NodeHealth lookups, so it reads
// disk once per call and does no network itself.
func StaleNodes(nodes []Node) []string {
	hs, err := loadHealth()
	if err != nil {
		return nil
	}
	var stale []string
	for _, n := range nodes {
		if h, ok := hs.Nodes[n.Name]; ok && h.ConsecutiveFailures >= StaleFailureFloor {
			stale = append(stale, n.Name)
		}
	}
	return stale
}
