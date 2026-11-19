package execsurface

import (
	"context"

	"github.com/CommandemAI/commandem/internal/agents"
)

// LocalSurface is the ExecutionSurface for THIS host's agent runs -- the ones
// commandem persists in agents.json. It wraps an *agents.Store. Its runs are
// NOT namespaced (a local run's id is already unique on this host and the queue
// has always keyed local runs by their bare id) and NOT control-stripped (they
// originate on this machine, not over an untrusted wire) -- so this adapter is a
// thin pass-through, matching the pre-refactor `agentStore.ListRuns()` fold-in
// byte-for-byte.
type LocalSurface struct {
	store *agents.Store
}

// Local wraps a store as the local execution surface.
func Local(store *agents.Store) LocalSurface { return LocalSurface{store: store} }

// Name is the empty-namespace surface identity.
func (LocalSurface) Name() string { return "local" }

// Kind classifies this as the local surface.
func (LocalSurface) Kind() string { return KindLocal }

// Runs returns this host's runs. Live is left empty: a local run's live line is
// derived lazily at the cmd render layer from the registry working-dir (an
// expensive, cached transcript scan), exactly as before -- the surface seam does
// not move that derivation.
func (s LocalSurface) Runs(_ context.Context) ([]Run, error) {
	list := s.store.ListRuns()
	out := make([]Run, 0, len(list))
	for _, r := range list {
		out = append(out, Run{AgentRun: r})
	}
	return out, nil
}

// Receipts: the local host's finished-run receipts fold into the activity feed
// through internal/activity's own store readers (a git+support-dir aggregation),
// NOT through this surface -- so a LocalSurface contributes none here. Returning
// (nil, nil) keeps the interface uniform without duplicating that aggregation.
func (LocalSurface) Receipts(_ context.Context) ([]Receipt, error) { return nil, nil }
