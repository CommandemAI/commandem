package agents

import (
	"context"
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/policy"
)

type chatSessionPolicyKey struct{}

type chatSessionPolicy struct {
	global  policy.GlobalSnapshot
	project policy.ProjectSnapshot
}

// WithRunSessionPolicy pins policy once before an unattended run opens a
// provider. Every turn in the run must receive the resulting context.
// The project snapshot is also registered with the run pin, so in-process
// EffectiveFor readers share it from the start (Mission m-9f0d252a gap a).
func WithRunSessionPolicy(ctx context.Context, root string) context.Context {
	return context.WithValue(ctx, chatSessionPolicyKey{}, chatSessionPolicy{
		global:  policy.SnapshotGlobal(),
		project: policy.PinProject(root),
	})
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

// deferredFloorLiftNotice explains a matching stored global lift without
// changing this session's decision. Repository policy cannot lift the floor.
func deferredFloorLiftNotice(eff policy.Effective, tool, command string) string {
	if tool != "Bash" || len(eff.RefusedLifts) == 0 || eff.ApprovalSourceError() != nil {
		return ""
	}
	for _, candidate := range codexDenyCandidates(command) {
		if _, floor := MatchFloorTool(tool, candidate); !floor || floorDisclosedLift(eff, tool, candidate) {
			continue
		}
		cmd := strings.ToLower(policy.ExecForm(strings.Join(strings.Fields(candidate), " ")))
		for _, rule := range eff.RefusedLifts {
			if rule.Source != "global" {
				continue
			}
			name := policy.FriendlyName(rule.Entry)
			prefix := strings.ToLower(name)
			if prefix != "" && (cmd == prefix || strings.HasPrefix(cmd, prefix+" ")) {
				return fmt.Sprintf("Permission denied. Policy lift for %q saved; applies to new chats. This chat keeps its existing policy.", name)
			}
		}
	}
	return ""
}
