// Package execsurface is the ONE seam through which agent work -- wherever it
// runs -- folds into commandem's unified queue, attention, and activity views.
//
// Commandem's thesis is "route, never rebuild": absorb the vendor/execution
// surfaces instead of reimplementing them. Historically the two surfaces that
// produce agent runs were folded in with SEPARATE ad-hoc adapters -- LOCAL runs
// (internal/agents Store.ListRuns) and REMOTE Outpost nodes (internal/fleet
// FetchRuns/FetchReceipts, namespaced <node>:<id> at the cmd layer). Each new
// surface meant a new special-case at every fold-in site (queueOnce, the web
// /api/queue, the MCP queue tool, fleetAttention, the activity feed).
//
// An ExecutionSurface expresses both -- and any future one -- through a single
// interface: a surface enumerates its Runs and its finished Receipts, already
// namespaced + sanitized for display, and reports its own reachability error
// (offline-tolerant: one surface's failure never blocks the others). A THIRD
// surface (a Cowork / Claude Design task API, whenever one exists) plugs in by
// implementing Surface -- no new fold-in logic at any call site.
//
// Design invariants carried over verbatim from the node fold-in, so the unified
// output stays byte-identical:
//   - Runs carry NAMESPACED ids (<name>:<run_id>) for any non-local surface, so
//     a surface-local id can't collide across surfaces (the queue keys by id).
//   - Remote-sourced strings are attacker-influenceable (a compromised node
//     still holds a valid token), so a surface control-strips them before they
//     reach a terminal render (OSC/CSI injection defense).
//   - Offline-tolerance is per-surface: Runs/Receipts return an error the caller
//     folds into a non-fatal "unreachable" note, never a hard failure.
package execsurface

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Surface kinds (Kind()). Stable identifiers a consumer can branch on; today
// only "node" needs distinguishing (its live line comes over the wire, a local
// run's is derived at render time).
const (
	KindLocal   = "local"
	KindNode    = "node"
	KindManaged = "managed" // Anthropic's hosted Managed Agents API (design-agent-builder.md section 5.2)
)

// Run is one agent run from a surface, ready to fold into the queue/attention
// views. It wraps the durable *agents.AgentRun (already namespaced + sanitized
// by the surface) and carries the per-run Live activity line alongside it, so
// live travels WITH the run instead of in a side map keyed by id -- the one
// piece a fold-in consumer previously had to thread separately per surface.
//
// Live is populated only where the surface has it cheaply: a node carries its
// live line over the wire; a local run leaves it empty (the cmd layer derives a
// local run's live line lazily from the registry working-dir, unchanged).
type Run struct {
	*agents.AgentRun
	Live string
}

// Receipt is one FINISHED-run receipt from a surface, ready to fold into the
// activity feed. It mirrors fleet.RemoteReceipt (the node shape) but is the
// surface-neutral form every implementer returns; Node names the surface.
type Receipt struct {
	Node       string
	Account    string
	Project    string
	Task       string
	Kind       string
	Reason     string
	CostUSD    float64
	Branch     string
	DiffStat   string
	FinishedAt time.Time
}

// Surface is one place agent work runs -- the local host, a remote Outpost node,
// or (the intended next implementer) a Cowork / Claude Design task API. The
// method set is deliberately only as wide as the two real fold-in consumers
// need: Runs feeds queue + attention + web/MCP; Receipts feeds the activity
// feed; Name/Kind label and disambiguate. No speculative methods.
type Surface interface {
	// Name is the surface's identity (the empty-namespace "local", or a node
	// name). Runs from a non-local surface are namespaced with it.
	Name() string
	// Kind is a stable classifier (KindLocal / KindNode / a future "cowork") so
	// a consumer can branch on surface CLASS without string-matching Name.
	Kind() string
	// Runs enumerates the surface's current runs, namespaced + sanitized. A
	// reachability error is returned (never a partial panic); the caller folds
	// it into an offline note.
	Runs(ctx context.Context) ([]Run, error)
	// Receipts enumerates the surface's FINISHED-run receipts, node-stamped.
	// Same offline-tolerant error contract as Runs.
	Receipts(ctx context.Context) ([]Receipt, error)
}

// stripControl removes control runes from a surface-sourced string (tab becomes
// a space) so an attacker-influenceable payload (a compromised node still holds
// a valid token) can't inject terminal escape sequences (OSC/CSI) into rendered
// output. Kept here so a NodeSurface (and any future networked surface) shares
// one sanitizer; mirrors the cmd-layer helper it replaces byte-for-byte.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
