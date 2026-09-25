---
mission_id: m-0c3e5d2f
---
# Phase 513 — Explain the mobile New Chat provider

## Trigger and evidence

After completing a physical Codex turn, the owner returned to the all-agent
history and found a row labeled “New Claude chat.” The route was behaving as
implemented: a specific history filter seeds that provider, while All agents
seeds the project default. The row omitted both facts and therefore made the
initial provider look fixed even though the new-chat screen exposes an agent
picker before the first send.

## Change

Keep the established routing contract and make it visible. The action is named
“New chat.” Its supporting line identifies either “project default · choose
before sending” under All agents or “selected agent” under a provider filter.

## Acceptance

The all-agent fixture visibly explains Claude as the project default, the Codex
filter identifies Codex as the selected agent, and both routes retain their
provider/model/effort initialization.
