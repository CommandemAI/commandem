package collabsync

import (
	"context"
	"errors"
)

const GenericGitProvider = "generic_git"

// GitAdapterSkeleton is a deliberately non-functional type produced by the
// Mission 610 capability/auth/conflict spike (see
// docs/design-collabsync-adapter-spike.md). It exists only to prove that a
// Generic Git adapter's natural constructor shape (a repository root, local
// branch, and managed namespace, mirroring GitWorkspaceRequest) fits the
// real Adapter interface at compile time. It is not registered in surface.go,
// has no CLI entry point, resolves no credential, runs no Git command, and
// is exercised by no conformance fixture. A real adapter needs its own
// design, capability descriptor, and tests; this type proves none of that.
type GitAdapterSkeleton struct {
	Repository string
	Branch     string
	Namespace  string
}

var _ Adapter = (*GitAdapterSkeleton)(nil)

var errGitAdapterSkeletonNotImplemented = errors.New("generic Git adapter is a spike skeleton: not implemented")

func (a *GitAdapterSkeleton) Describe(context.Context, ConnectionRef) (Capabilities, error) {
	return Capabilities{}, errGitAdapterSkeletonNotImplemented
}

func (a *GitAdapterSkeleton) Pull(context.Context, PullRequest) (PullPage, error) {
	return PullPage{}, errGitAdapterSkeletonNotImplemented
}

func (a *GitAdapterSkeleton) Push(context.Context, Preview) (PushResult, error) {
	return PushResult{}, errGitAdapterSkeletonNotImplemented
}
