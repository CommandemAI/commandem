---
mission_id: m-a98ed928
---
# Phase 300: --agent goose, verification-first (design audit, 2026-09-17)

Author: the fable auditor agent, on the owner's ask; read-only audit written
in by the calling session.

## Trigger

The phase note's rationale ("app is private, OSS reason gone") is reversed:
public OSS release is the plan. autopilot --agent went agent-agnostic on
2026-09-17, and a goose adapter already exists, marked DOCS-GROUNDED +
UNVERIFIED. The question is what a verified goose path requires.

## Evidence

- `command -v goose` exits 1: goose is not installed.
- brew index (offline): `goose` = pressly/goose 3.28.0, a database migration
  tool; Block's agent is `block-goose-cli` 1.50.1 (cask `block-goose`). Both
  install a binary named `goose`.
- internal/agents/agentproxy.go:62-63 routes "goose" to gooseAgent with no
  LookPath and no identity check; :870 execs "goose" by bare name; :866-868
  passes --model on a guess ("goose may ignore"); :875-900 MapEvent tries JSON
  then treats every stdout line as assistant text.
- internal/agentcli/agentcli.go:31-34 lists codex/gemini/copilot/aider. No
  goose entry, so the note's "LookPath-detected in internal/agentcli" is
  not implemented; `open --agent goose` is not a thing.
- agentproxy.go:850-853 SAFETY NOTE claims the unattended floor is the
  RiskyToolDenylist plus the loopback egress sandbox. Both false for goose:
  --disallowedTools is claude argv only (agents.go:573), and --sandbox is
  refused for any non-claude agent (cmd/commandem/autopilot_agent.go:47-48).
  The real floor is --verify required (autopilot_agent.go:62-63) and a no-op
  capUnattendedMode (agentproxy.go:518-529). Goose has no seatbelt.
- Contract-derivation precedent: the codex contract was pinned live (memory
  project_multi_agent_proxy: exec/resume flags, event JSONL) and then frozen
  in TestCodexMapEvent / TestCodexCommandShape (agentproxy_test.go:74,125).
  TestGooseAgentRouting (:474) pins only our own argv, not goose's behavior.

## Mechanism

An adapter written from docs has three failure modes the codex derivation
caught by running the binary: flag drift (does `goose run` accept --model?
--resume without --name?), output shape (plain text vs a JSON stream; where
tool calls and errors land), and identity (the wrong `goose` on PATH). None
can be closed without executing goose, and executing goose needs a network
install plus provider credentials. A sandboxed codex worker cannot install
software or reach the network, so the live half is owner work by
construction; only the offline half (identity check, fixture test, doc
correction) is agent-buildable.

## Proposed change (verification-first, in order)

Owner steps (cannot be delegated to a sandboxed agent):
1. `brew install block-goose-cli` (NOT `goose`). Confirm `goose --version`
   prints Block's version string; record the exact output.
2. Configure a provider (GOOSE_PROVIDER / GOOSE_MODEL or `goose configure`).
   Check whether 1.50 offers a claude-code or subscription provider; if only
   API keys, note that goose spends the key, not the Max subscription.
3. Live smoke in a throwaway repo, captured to internal/agents/testdata/
   goose_run_1.50.1.txt: (a) `goose run --text "<prompt>"` fresh; (b) a
   second `goose run --resume --text` and prove context carried; (c) probe
   `--model`, `--no-session`, `--max-turns`, and any `--output-format`; (d)
   record how GOOSE_MODE (auto/approve/chat/smart_approve) behaves headless,
   since that permission mode is the only native gate goose has.

Agent-buildable steps (offline, after the fixtures land):
4. Identity gate: `agentcli` gains a goose entry with Install =
   "brew install block-goose-cli" and a version probe that REJECTS a binary
   whose --version does not match Block's format; LookupTurnAgent("goose")
   fails closed with that message.
5. Fix agentproxy.go:850-853 to state the true floor: no tool floor, no OS
   sandbox, --verify required. Add the goose-specific spawn line ("goose:
   no native sandbox; the verifier gate is the only guardrail").
6. Replace the guessed --model / JSON-first MapEvent with the pinned contract
   and a TestGooseMapEvent over the captured fixture.
7. The interactive chat path (chat --agent goose) inherits the same fixes.

Sandbox parity answer: goose has NO native OS sandbox. autopilot --agent
goose therefore MUST require --verify (already enforced) and the spawn line
must say so explicitly, which it does not today.

## Verify gate (fails on the unchanged repo)

- `go test ./internal/agents -run 'TestGooseIdentityProbeRejectsPresslyGoose|TestGooseMapEventFixture'`
  (neither test exists; the fixture file does not exist).
- `test -f internal/agents/testdata/goose_run_1.50.1.txt`.
- `commandem autopilot <proj> "x" --agent goose --yes 2>&1 | grep -q 'no native sandbox'`.

## Confidence

PROVEN: goose absent; brew name collision; no identity check; SAFETY NOTE
overclaims; --verify is enforced. UNKNOWN: every `goose run` flag and the
output format (docs-recalled, nothing pinned). SUGGESTIVE: GOOSE_MODE as a
partial gate (must be probed).

## Verdict

PROCEED, re-scoped as verification-first. Steps 1-3 are owner-only (install,
credentials, network). A codex/claude worker can do steps 4-7 only after the
fixture lands; dispatching it before that would reproduce the docs-guess.
Before step 1, the one no-cost fix is step 5 (the overclaiming comment).
