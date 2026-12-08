package agents

import (
	"context"

	"github.com/CommandemAI/commandem/internal/policy"
)

type chatSessionPolicyKey struct{}

type chatSessionPolicy struct {
	global  policy.GlobalSnapshot
	project policy.ProjectSnapshot
}

// WithRunSessionPolicy pins policy once before an unattended run opens a
// provider. Every turn in the run must receive the resulting context.
func WithRunSessionPolicy(ctx context.Context, root string) context.Context {
	return withChatSessionPolicy(ctx, root)
}

// Pin at chat entry, before opening a provider peer or taking a turn.
func withChatSessionPolicy(ctx context.Context, root string) context.Context {
	return context.WithValue(ctx, chatSessionPolicyKey{}, chatSessionPolicy{
		global:  policy.SnapshotGlobal(),
		project: policy.SnapshotProject(root),
	})
}

func effectiveChatSessionPolicy(ctx context.Context, root string) policy.Effective {
	if pins, ok := ctx.Value(chatSessionPolicyKey{}).(chatSessionPolicy); ok {
		return policy.EffectiveMerge(pins.global.Load(), pins.project.Load())
	}
	// Interactive ChatViaAgent always pins. Standalone unattended turns use
	// the existing process-level authorization pin.
	return policy.EffectiveFor(root)
}
