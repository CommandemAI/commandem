package e2e

// Mission m-8edbf066 "Local over Outpost and mobile". Decision, from reading
// the code: the Mac does not start a chat or choose a provider on an Outpost
// node. `enqueue <node>:<project>` only STAGES a task, and the node's own
// runner picks the agent, so a provider cannot be carried and is refused rather
// than dropped (cmd/commandem/agentq.go); `--agent local` is refused even
// earlier, because unattended local turns have no tools. Local chat is supported from
// phone and web through the host's own `commandem web` (see
// TestWebChatLocalTurnStreamsLikeAnyProvider).

import (
	"strings"
	"testing"
)

func TestEnqueueOnAnOutpostRefusesALocalAgent(t *testing.T) {
	c := newCLI(t)
	// The refusals happen before any network call, so the node need not answer.
	if out, stderr, code := c.run("fleet", "add", "box", "http://127.0.0.1:1", "--token", strings.Repeat("t", 40)); code != 0 {
		t.Fatalf("fleet add: %d\n%s\n%s", code, out, stderr)
	}
	// Local is refused up front (unattended local turns have no tools), so it
	// never reaches a node.
	out, stderr, code := c.run("enqueue", "--agent", "local", "box:acme", "tidy the readme")
	if code == 0 {
		t.Fatalf("a local-agent enqueue on a node must be refused, exit 0:\n%s\n%s", out, stderr)
	}
	if !strings.Contains(stderr, "--agent local") || !strings.Contains(stderr, "unattended local turns") {
		t.Fatalf("the local refusal must say why:\n%s", stderr)
	}
	// Control: any other provider is refused at the node boundary, because the
	// node dispatch contract does not carry a provider. The refusal differs, so
	// this test can tell the two causes apart.
	_, stderr, code = c.run("enqueue", "--agent", "codex", "box:acme", "tidy the readme")
	if code == 0 || !strings.Contains(stderr, "--agent for fleet-node enqueue is not supported") {
		t.Fatalf("a provider on a node must be refused by the node contract (exit %d):\n%s", code, stderr)
	}
}
