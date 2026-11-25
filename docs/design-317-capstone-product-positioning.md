---
mission_id: m-2225ed80
---
# Phase 317 design: product positioning and final deliverables

Status: Draft

## Ownership boundary

Commandem owns product behavior and the evidence artifacts it produces.
`research-deliverables` owns presentation slides, speaker notes, reports, website copy,
and other course deliverables. When product work changes a claim or creates a
new artifact, a Commandem session posts a `commandem tell research-deliverables --kind
handoff` message with the requirement and evidence. The research-deliverables project
decides and applies the deliverable edit. Do not edit capstone deliverables from
a Commandem work session.

## Audience

Commandem serves developers and other "vibe workers" who use agents to move
several projects forward but do not want their working life trapped inside one
model vendor's chat window. They need help deciding what to do this week,
resuming the right thread, moving work between agents, and knowing whether an
unattended result is trustworthy.

## Positioning

Commandem is the free, local-first command center above the coding agents a
person already uses. It connects projects, providers, accounts, local models,
and API models through one planning, attention, and evidence layer.

"Free" describes Commandem itself. Provider subscriptions, API calls, and
hosted models may still cost money, and public copy must say so plainly.

## Product story

The presentation should show three connected layers.

1. **Plan the work.** Weekly planning, missions, roadmaps, reminders, and the
   cross-project attention view turn many repositories into one workable week.
2. **Keep continuity without lock-in.** Graph-based chats, branches, resumable
   sessions, account profiles, and provider/model switching let a user keep the
   work while changing the engine.
3. **Trust the result.** Policy gates, verification, attention reasons, and
   receipts show what ran, what changed, what was checked, and why a person is
   needed.

The short proof remains **Fleet -> Gate -> Receipt**, but the surrounding story
must establish why someone would live in the product every day rather than use
it only as a security console.

## Differentiation claims

### Supported by shipped product evidence

- A provider-neutral surface spans Claude, Codex, Gemini/Antigravity, local
  models, and named API profiles at different levels of capability.
- The session graph and chat-branching surfaces preserve relationships between
  conversations instead of presenting a flat recent-chat list.
- Cross-project roadmaps, attention, missions, notifications, usage, and
  receipts exist in the product.
- The core is local-first and does not require a Commandem subscription.

Each public claim still needs a live-build check for the exact surface and a
scope qualifier where provider parity is incomplete.

### Hypotheses to research before public comparison

- A model vendor has weak incentives to make competing providers first-class.
- A repository-centric coding tool has weak incentives to own a provider-neutral
  weekly planning and review layer across unrelated projects.
- A vendor chat product may expose branches or sessions without building a
  durable cross-provider conversation graph.

These are strategic hypotheses, not claims that competitors "will never" ship
the features. The differentiation one-pager must check current official docs
and state only observed gaps.

### Cursor comparison, verified 2026-09-19

Cursor is now officially owned by SpaceX. Its free Hobby tier has limited Agent
requests; Cloud Agents require a paid tier starting at $20/month and consume
usage at model API prices. Cursor's own guidance estimates $60-$100/month total
usage for daily Agent users and $200+/month for multi-agent or automation power
users. The sourced comparison and its limits are recorded in
`cursor-competitive-note-2026-09-19` (internal, not in this repo).

Commandem's defensible contrast is free, independent coordination over hardware
and model access the user controls. Do not claim hosted parity: Cursor manages
cloud VMs today, while Commandem's remote-node path remains field-unvalidated.
The product opportunity is to make the existing Outpost path a polished,
self-hosted remote-agent experience without a Commandem subscription fee.

## Deliverables

- Website and program summary with one stable positioning sentence.
- A sourced comparison that separates shipped facts from incentive hypotheses.
- A 45-60 second product proof plus still-image fallback.
- A feature inventory that verifies weekly planning and graph workflows against
  the release build before they enter public copy.
- Research figures and caveats regenerated from the evidence archive.

## Hold

Recording and final website assembly remain scheduled for Tuesday/Wednesday so
they show the final product state. Planning, verification, and copy structure
may advance before then.
