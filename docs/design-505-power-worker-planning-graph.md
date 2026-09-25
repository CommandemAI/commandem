---
mission_id: m-465bf549
---
# Phase 505 design: power-worker planning and portable graph workflows

Status: Weekly-flow inventory complete; implementation slices active

## Trigger

The roadmap emphasizes orchestration and governance, while the owner identified
a broader reason to use Commandem every day: it is free, works above competing
agent platforms, includes human-oriented tools such as weekly planning, and
represents chats as a graph rather than a flat vendor-owned list.

## Product principle

Build features that become more useful as a person uses more projects,
providers, and accounts. Prefer capabilities a single-provider product cannot
offer without weakening its own lock-in. Do not become a generic task manager.

## Candidate sequence

### 1. Verify and unify the weekly loop

Inventory the shipped planner, digest, roadmap, reminders, usage, missions, and
attention surfaces. Make one weekly flow that answers:

- What matters this week across all projects?
- What can agents do unattended?
- What requires the user's judgment?
- Which provider quotas, budgets, or local capacity are available?
- What finished, slipped, failed verification, or needs rescheduling?

If "weekly planner" currently names several disconnected features rather than
one working surface, close that gap before marketing it.

Audit result (2026-09-19): it currently names disconnected features. The
evidence table, live fixture counts, latency constraint, storage boundary, and
first build slice are recorded in `docs/weekly-flow-audit-2026-09-19.md`.
Product decisions: call the surface **Week**, call its retrospective action
**Weekly Review**, use a priority-shaped default with calendar placement only
for real dates, and open it from Home/command palette without another permanent
header icon. Week indexes existing roadmap phases rather than creating a second
task database.

### 2. Make plans graph-aware

Let a weekly item point to a roadmap phase, chat node, run, receipt, and branch.
Starting work from the plan creates or resumes the relevant node; completing a
run updates the plan with evidence rather than a manual checkbox alone.

Implementation decision (2026-09-19): the Week-generated composer draft carries
its canonical `Project#phase` as additive metadata on the user-turn protocol.
Commandem records a local session anchor only after that turn succeeds and the
provider has supplied a durable session ID. The conversation graph exposes the
anchor on its existing session node. This is preferable to scraping transcript
prose: the user may edit the draft, provider transcript formats differ, and a
failed/abandoned turn must not create a phantom association. Older app/CLI pairs
ignore the additive field safely. Multiple phases may anchor to one continuing
session; duplicate anchors collapse when the graph is built.

Run-evidence join decision (2026-09-19): Week joins verified receipts back to
roadmap phases through the receipt's durable `session_id` and the local session
anchor ledger. It does not infer identity from natural-language task text.
`commandem week --json` adds the matched canonical phase references while
retaining the receipt's existing `run_id` and `branch`; the app shows the phase
and branch beside the completion and opens the exact phase or receipt. Receipts
without a session ID or anchor remain valid, visibly unlinked completions. This
is an additive read-model change and creates no second relationship store.

### 3. Portable provider handoff

From a chat-graph node, fork the next turn to another agent, account, model, or
local/API profile. The handoff carries a bounded context capsule, project and
phase identity, relevant decisions, and source-node provenance. The original
thread remains intact.

Implementation status (2026-09-19): shipped for chat-agent handoffs. The Agent
selector offers **Continue this conversation with…** separately from an ordinary
provider switch. It opens a fresh target-provider session and places the last 10
user/assistant messages into a visible, editable draft capped at 12,000
characters. Tool traces and attachments are omitted. Commandem records a local
`handoff` edge, with source and destination providers, only after the target
finishes its first turn; abandoning the draft creates no phantom graph node.
Claude, Codex, Gemini, Antigravity, and local graph nodes now reopen through their
own provider lane. Account/model/local-API profile selection within the handoff
remains a later extension of this slice.

### 4. Neutral scheduling

Recommend a route using task needs, configured missions/roles, current provider
availability, subscription headroom, API budget, and local models. A free or
local path should be visible when it can do the work; the user retains the final
choice.

### 5. Weekly evidence review

Generate a review that joins planned versus completed work, human interventions,
verification outcomes, spend or subscription usage, provider mix, and unresolved
graph branches. Every summary item links back to its phase, chat, run, or receipt.

### 6. Free self-hosted remote runs

Turn the existing Outpost and mobile-control foundations into a field-verified
alternative to paid managed cloud agents: pair a user-owned Mac or Linux node,
stage and monitor work remotely, preserve the same policy/receipt contract, and
make network and secret boundaries visible. Commandem charges no service fee;
the user still bears machine and chosen model-provider costs.

Cursor is the concrete benchmark. As of 2026-09-19 its Cloud Agents require a
paid plan, consume usage at model API rates, and run in Cursor-managed VMs. The
full sourced comparison is `docs/cursor-competitive-note-2026-09-19.md`.

## Differentiation hypothesis

Provider neutrality creates a structural advantage: a vendor can copy an
individual planner, graph, or dashboard, but has less incentive to make rival
providers and user-owned local models equal participants. This must be tested
against current official product documentation and user interviews; it is not a
license to claim competitors cannot build the features.

## Release slices

1. Shipped-feature inventory and one coherent weekly-flow design.
2. Plan-to-phase/chat/run links using existing identifiers.
3. Graph-node provider handoff with a visible context capsule.
4. One real paired Outpost node exercised from remote dispatch through receipt.
5. Provider-neutral routing suggestions and weekly evidence review.

Each slice should be independently useful and preserve offline/local operation.

## Verification

- A scripted fixture begins with three projects and two providers, creates a
  weekly plan, resumes or forks the correct graph nodes, and links completed
  work to receipts.
- A user can tell which data remains local and which provider receives a handoff.
- No summary claims completion without a successful receipt or an explicit
  unverified label.
- Provider-specific capability gaps remain visible rather than being hidden by
  a generic control.

## Open decisions

- Whether context capsules need configurable size, additional redaction, or
  explicit attachment references beyond the shipped 10-message/text-only rule.
- Which routing suggestions may run locally at zero provider cost.
