---
mission_id: m-f1b339e5
---
# Mission 415 design: local models as first-class app agents

Status: implemented and verified

## Trigger and evidence

Commandem already discovered OpenAI-compatible servers, ran local chat and a
bounded tool loop, stored local sessions, and exposed Local in the agent/model
pickers. The unified settings manager listed downloaded model IDs, but it threw
away the existing grade and adversarial conformance receipts. It also retained
the previous non-empty catalog when a refresh reported an unreachable or empty
server. The resulting UI could imply that a model was available and tool-ready
without current evidence.

## Product boundary

- Ollama, LM Studio, llama.cpp, vLLM, or another compatible server owns model
  downloads and serving. Commandem does not implement a downloader.
- The Go core owns discovery and joins model IDs to Commandem's existing grade
  and local-gate conformance receipts.
- Missing measurements remain `unmeasured`. They are never treated as a pass.
- A model is labeled tools verified only when it has both a tool-grade result
  and a complete conformance run with no matcher or executor escapes.
- Any other graded model is presented as chat only. The runtime guardrails
  remain authoritative regardless of the label.
- The app may select a discovered model globally or for one project and may
  show a selectable example pull command. Downloads still happen in the
  provider's own application or CLI.

## User surface

- Profiles, agents & models > Local reports reachable, reachable with no
  downloaded models, or unreachable.
- Every discovered model shows measured or inferred tier and one of tools
  verified, chat only, or not graded.
- One action makes a model the Local default for all projects or the current
  project.
- An empty reachable server shows a copyable Ollama example without executing
  it.

## Acceptance

- [x] Go emits an additive local catalog with reachability and evidence.
- [x] Unsafe, incomplete, and missing conformance never claim tool readiness.
- [x] An empty/unreachable refresh clears stale discovered models.
- [x] Settings renders evidence badges and one-click scope selection.
- [x] Download ownership remains outside Commandem.
- [x] Go contract tests, Swift decoder tests, full gates, and a settings
  snapshot verify the implementation.
