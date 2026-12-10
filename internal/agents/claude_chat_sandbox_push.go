package agents

import (
	"context"

	"github.com/CommandemAI/commandem/internal/sandbox"
)

// ChatHookSandbox is a prepared Claude chat sandbox seen from the unconfined
// chat proxy: what `commandem push` needs to run a repository's pre-push hook
// under the SAME floor the chat's own agent has.
//
// Trigger: security review 2026-12-09 (BLOCK): the pre-push hook executes
// work-tree code and ran unsandboxed in the proxy. Mechanism: this reuses the
// chat's own profile (roots, files, protected paths, entries, patterns, read
// denials) through the same sandbox.WrapWithApprovedSockets call the spawn
// path uses; nothing is a second profile. The one difference is the network:
// a hook never gets more than loopback, whatever the chat's own network
// setting, and no gate socket. Only the final `git push` has network and ssh.
type ChatHookSandbox struct {
	// Scratch is the chat's private scratch directory (its TMPDIR).
	Scratch string
	// Lifted reports the owner turned the chat sandbox off: the chat itself is
	// unconfined, so the hook is not wrapped (disclosed at the chat's spawn).
	Lifted bool
	// Wrap returns the argv that runs name under the chat's floor.
	Wrap func(name string, args []string) (string, []string, error)
}

// ChatHookSandboxFrom returns the sandbox PrepareClaudeChatSandbox put in ctx.
func ChatHookSandboxFrom(ctx context.Context) (ChatHookSandbox, bool) {
	p, ok := ctx.Value(claudeChatSandboxKey{}).(claudeChatSandbox)
	if !ok {
		return ChatHookSandbox{}, false
	}
	if p.lifted {
		return ChatHookSandbox{Lifted: true, Wrap: func(n string, a []string) (string, []string, error) { return n, a, nil }}, true
	}
	protected, _ := protectedFiles(ctx)
	protected = append(protected, p.protected...)
	return ChatHookSandbox{
		Scratch: p.temp,
		Wrap: func(name string, args []string) (string, []string, error) {
			return sandbox.WrapWithApprovedSockets(name, args, nil, p.roots, p.files, protected, p.entries, p.patterns, nil, p.allows, true, p.readDenials...)
		},
	}, true
}
