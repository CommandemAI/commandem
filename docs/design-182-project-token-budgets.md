---
mission_id: m-dae799d2
---

# Per-project weekly token budgets

## Trigger and evidence

Provider quota meters answer whether an account is near a provider limit. They
do not answer which project is consuming the allowance or let an owner set a
smaller project ceiling before an unattended loop reaches the provider limit.
Commandem already has cache-aware Claude transcript accounting by project and
provider-neutral token fields on run receipts, but no project budget joins them.

## Measurement boundary

The budget is named **tracked weekly tokens**. It includes every Claude
transcript token (fresh input, cache writes, cache reads, and output) plus
reported input/output tokens from non-Claude run receipts. A non-Claude run
with no provider token report increments `unreported_runs`; ad-hoc Codex,
Gemini, or local chats whose native archives expose no stable usage contract
remain outside the number. The UI and JSON expose this partial boundary. The
feature must never label the result as total provider usage.

## Design

- `budget_tokens_week` is an optional positive top-level manifest field,
  editable in the structured project Settings form. Zero removes the budget.
- Snapshot assembly computes the rolling seven-day observation only when at
  least one project configures a budget. A support-dir cache avoids rescanning
  transcripts on every stream tick and is invalidated by age or configuration.
- Project JSON carries one additive `token_budget` object: limit, tracked use,
  percent, measurement time, scope, partial flag, and unreported run count.
- 80% and 100% both enter Needs You with a specific explanation; 100% ranks
  above the warning. The budget observation participates in the attention hash
  so dismissing one episode does not hide a later threshold change.
- The project header shows a bounded progress bar, exact tracked/limit values,
  and the partial-measurement disclosure when needed.

## Acceptance

- [x] Manifest read/write preserves comments and unrelated roadmap content.
- [x] Seven-day aggregation is deterministic and avoids Claude receipt double
      counting.
- [x] Unreported non-Claude runs remain visible as unknown coverage.
- [x] Snapshot JSON is additive and cached outside the hot stream tick.
- [x] 80%/100% attention, suggestion, urgency, and acknowledgement invalidation
      are pinned.
- [x] Settings and project status render the configured budget and scope.
- [x] Full Go/Swift gates and a visual fixture pass.

## Verification

- `go test ./... -count=1` and `go vet ./...` passed, including end-to-end
  tests.
- The complete Swift suite passed 1,713 tests (32 skipped) after the one new
  Claude-specific measurement sentence was documented in the provider-copy
  guard.
- The visual harness rendered all 175 fixtures. Manual inspection of
  `03-detail.png` proved the 85% state, bounded bar, compact values, and two
  unreported runs fit the project header; `28-privacy-project-config.png`
  proved the Settings field and explanation fit without clipping.

The configured ceiling and its alerts are proven. The value remains explicitly
partial: ad-hoc non-Claude chats without stable token telemetry are not counted,
and the UI names that boundary rather than presenting it as provider-total use.
