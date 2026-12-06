package sandbox

import (
	"context"
	"slices"
)

type approvedSpawnRootsKey struct{}

// WithApprovedSpawnRoots attaches roots that the caller already resolved and
// authorized for a non-exempt role. It is an in-process handoff and does not
// read environment variables or agent-writable settings.
//
// Status (2026-12-06 audit): no production caller sets these roots yet, so
// no Claude chat is confined through this path today. Commit 5fac62112's
// subject ("honor approved chat write confinement") describes the receiving
// side only; do not cite it as confinement in effect until a caller lands
// with an effect test.
func WithApprovedSpawnRoots(ctx context.Context, roots []string) context.Context {
	return context.WithValue(ctx, approvedSpawnRootsKey{}, slices.Clone(roots))
}

// ApprovedSpawnRoots returns a copy of the explicit handoff. The boolean
// distinguishes an empty approved list from a context with no policy handoff.
func ApprovedSpawnRoots(ctx context.Context) ([]string, bool) {
	roots, ok := ctx.Value(approvedSpawnRootsKey{}).([]string)
	return slices.Clone(roots), ok
}
