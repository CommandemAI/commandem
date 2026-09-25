---
mission_id: m-629fa4cf
---
# Phase 157 remainder: agent-to-agent interop (design audit, 2026-09-17)

Status of the phase note's four items, graded against what shipped. Author:
the fable auditor agent, on the owner's ask to design 157; read-only audit,
written in by the calling session.

## Trigger

Phase 157 was written before handoff (f6052da7), the A2A bus (phase 388), the
MCP server, and mention routing (phase 477) shipped. The caller asked whether
item (b), "MCP CLIENT as the outbound door", still describes real value.

## Evidence (read, not recalled)

- (a) MCP server: done. cmd/commandem/mcp.go serves tools/prompts/resources.
- (c) shared substrate: done. internal/board, internal/memory, receipts.
- (d) handoff verb: done. cmd/commandem/handoff.go:15-29 stages a Kind=handoff
  run plus a board note, pull-based, never executes.
- The messaging NON-GOAL was reversed with rails by phase 388 (cmd/commandem/
  a2a.go:19-27: Tier-1 advisory, Tier-2 read-only ask, Tier-3 refused).
- (b) MCP client: NOT done, and the premise has drifted:
  - internal/agents/agents.go:561-580 (claudeArgs) passes no MCP config. The
    spawn seam is a plain argv; claude resolves MCP servers itself from user
    scope (~/.claude.json) and project scope (.mcp.json, approval-gated).
  - claude 2.1.269 accepts --mcp-config <files...> and --strict-mcp-config
    (claude --help), so a fleet config could be injected at spawn with no
    per-repo file write and no worktree carry-over problem.
  - cmd/commandem/mcpattach.go:34-60 writes .mcp.json per project. That is a
    file write, not an active capability: this repo's .mcp.json names
    claude-design, and ~/.claude.json shows enabledMcpjsonServers=[] for it,
    so headless runs here load nothing. Across 2157 known claude projects the
    owner has 0 user-scope servers and 0 approved project-scope servers.
  - internal/policy/policy.go:86,213-222: the floor vocabulary is Bash
    prefixes plus WebFetch. No mcp__<server>__<tool> matching anywhere.

## Mechanism

Power-user test on (b): "can plain claude do this?" For claude, YES:
`claude mcp add --scope user` already makes a server available to every claude
session on the machine without per-repo wiring. So the claude half of (b) is
a convenience plain claude ships. The non-derivable remainder is (1) rendering
one fleet registry into codex (~/.codex/config.toml), gemini
(~/.gemini/settings.json) and goose (config.yaml) formats at dispatch, and
(2) putting inherited MCP tools UNDER the unattended floor. (1) has no demand
signal (zero servers configured anywhere). (2) is a real hole in principle:
an MCP tool name never passes through the denylist or policy tiers, so an
inherited server is an ungoverned capability in bypassPermissions runs. But
with no server active on this machine it is an unconvicted hypothesis, and
the causal doctrine says ship the instrument, not the guess.

## Proposed change

Refuse to build fleet-level MCP inheritance now. Instead:

1. Close phase 157: (a)(c)(d) shipped, the messaging non-goal was superseded
   by 388 with a published gate, (b)'s claude half fails the power-user test.
2. Open ONE small evidence-specific phase, "MCP tools under the floor:
   instrument first". Change: in the claude stream-json reader that feeds
   receipts (internal/agents/agents.go RunTurn path), record every tool_use
   name with the mcp__ prefix; add an additive `mcp_tools []string` to the
   receipt and print it in `queue --receipts`. Zero behavior change.
3. Unpark trigger for a governance design: any receipt with a non-empty
   mcp_tools, OR the owner configures a user-scope server. The design then
   is: policy tiers accept `mcp:<server>` entries; unattended claudeArgs adds
   `--disallowedTools mcp__<server>` for every server not in an allow entry
   (deny-by-default under the floor), and `--strict-mcp-config` with the
   allowed set. Cross-agent rendering stays out until an agent other than
   claude is dispatched unattended with a server configured.

## Verify gate (fails on the unchanged repo)

- `go test ./internal/agents -run TestReceiptRecordsMCPToolNames`: a stream
  fixture containing tool_use name mcp__figma__get_file yields
  receipt.MCPTools == ["figma"]. The field does not exist today, so the test
  cannot compile against main.
- `grep -q '"mcp_tools"' internal/agents/receipt*.go` exits 0.

## Confidence

PROVEN: items (a)(c)(d) shipped (files cited); no MCP config at the spawn
seam; no mcp__ vocabulary in policy; zero configured servers on this machine.
SUGGESTIVE: an MCP tool would bypass the floor (by construction of the
matcher; not exercised by a test). UNKNOWN: whether --disallowedTools accepts
an mcp__<server> wildcard (must be probed against claude 2.1.269 before any
governance design claims coverage).

## Verdict

CLOSE AS DONE, with (b) refiled as an instrument-only phase. Do not build
fleet MCP inheritance: the claude half is derivable by plain claude, and the
governance half has no convicting evidence yet.
