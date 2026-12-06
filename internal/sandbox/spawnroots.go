package sandbox

import (
	"context"
	"slices"
)

type approvedSpawnRootsKey struct{}

// WithApprovedSpawnRoots attaches roots that the caller already resolved and
// authorized for a non-exempt role. It is an in-process handoff and does not
// read environment variables or agent-writable settings.
func WithApprovedSpawnRoots(ctx context.Context, roots []string) context.Context {
	return context.WithValue(ctx, approvedSpawnRootsKey{}, slices.Clone(roots))
}

// ApprovedSpawnRoots returns a copy of the explicit handoff. The boolean
// distinguishes an empty approved list from a context with no policy handoff.
func ApprovedSpawnRoots(ctx context.Context) ([]string, bool) {
	roots, ok := ctx.Value(approvedSpawnRootsKey{}).([]string)
	return slices.Clone(roots), ok
}
