package execsurface

import (
	"context"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// maxSwarmWorkerLen bounds a node-supplied worker label (local ids are "w<N>").
const maxSwarmWorkerLen = 64

// boundLabel cuts s to at most n bytes on a rune boundary.
func boundLabel(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// NodeSurface is the ExecutionSurface for a remote Outpost node (a `commandem
// node` on a box you own). It wraps a fleet.Node and pulls that node's runs +
// receipts over its `GET /api/queue` API, then namespaces + sanitizes them --
// the exact adaptation the cmd-layer `remoteRunsForQueue` / `remoteReceiptEvents`
// helpers did inline, now behind the uniform Surface seam.
type NodeSurface struct {
	node fleet.Node
}

// FromNode wraps a fleet.Node as an execution surface.
func FromNode(n fleet.Node) NodeSurface { return NodeSurface{node: n} }

// FromNodes wraps each registered node as a Surface (the common "all my nodes"
// case). Returned as []Surface so callers can append it to a local surface and
// iterate one uniform slice.
func FromNodes(nodes []fleet.Node) []Surface {
	out := make([]Surface, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, FromNode(n))
	}
	return out
}

// Name is the node's registered name (the namespace prefix its runs carry).
func (s NodeSurface) Name() string { return s.node.Name }

// Kind classifies this as a remote node surface.
func (NodeSurface) Kind() string { return KindNode }

// Runs pulls the node's runs and converts each to a namespaced, sanitized
// in-memory AgentRun -- byte-identical to the old remoteRunsForQueue mapping:
// the id is namespaced <node>:<run_id>; strings are control-stripped; the node's
// reduced /api/queue carries started_at but not enqueued_at, so StartedAt is
// reused as EnqueuedAt (a still-queued remote run has a zero StartedAt, which
// the queue's sort orders last). The live line travels on the Run.
func (s NodeSurface) Runs(ctx context.Context) ([]Run, error) {
	remote, errs := fleet.FetchRuns(ctx, []fleet.Node{s.node})
	if e, bad := errs[s.node.Name]; bad {
		return nil, e
	}
	out := make([]Run, 0, len(remote))
	for _, r := range remote {
		id := fleet.NamespaceRunID(r.Node, r.RunID)
		ar := &agents.AgentRun{
			RunID:   id,
			Node:    r.Node,
			Account: stripControl(r.Account),
			Project: stripControl(r.Project),
			Task:    stripControl(r.Task),
			Phase:   agents.Phase(r.Phase),
			Kind:    stripControl(r.Kind),
			Err:     stripControl(r.Err),

			OutTokens:  r.OutTokens,
			StartedAt:  r.StartedAt,
			EnqueuedAt: r.StartedAt,
		}
		// The swarm stamp is copied explicitly (S11): this mapping is field by
		// field, so an omitted field silently detaches a remote worker from its
		// swarm. A node's payload is untrusted, so the id must have the swarm
		// id shape, and the worker label travels only alongside a valid id.
		if swarm.IsID(r.SwarmID) {
			ar.SwarmID = r.SwarmID
			ar.SwarmWorker = boundLabel(stripControl(r.SwarmWorker), maxSwarmWorkerLen)
		}
		out = append(out, Run{AgentRun: ar, Live: stripControl(r.Live)})
	}
	return out, nil
}

// Receipts pulls the node's FINISHED-run receipts, node-stamped and sanitized
// (control-stripping is applied by the activity fold-in at event construction,
// as before; here the wire values pass through unmodified so the existing
// behavior is preserved exactly). An undated receipt is already dropped by
// fleet.FetchReceipts.
func (s NodeSurface) Receipts(ctx context.Context) ([]Receipt, error) {
	remote, errs := fleet.FetchReceipts(ctx, []fleet.Node{s.node})
	if e, bad := errs[s.node.Name]; bad {
		return nil, e
	}
	out := make([]Receipt, 0, len(remote))
	for _, rc := range remote {
		out = append(out, Receipt{
			Node: rc.Node, Account: rc.Account, Project: rc.Project, Task: rc.Task, Kind: rc.Kind,
			Reason: rc.Reason, CostUSD: rc.CostUSD, Branch: rc.Branch,
			DiffStat: rc.DiffStat, FinishedAt: rc.FinishedAt,
		})
	}
	return out, nil
}
