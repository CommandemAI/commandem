---
mission_id: m-36272b0a
---

# iOS review inbox

## Trigger

The iPhone can answer a live tool approval, but the Approvals tab does not show
the rest of `commandem inbox`: plans waiting for approval, blocked or failed
runs, completed worktree runs, and pull requests. An owner away from the Mac can
therefore answer one gate while remaining blind to the review queue around it.

## Evidence and mechanism

The Go core already produces the canonical urgency-ranked, secret-redacted
inbox through `gatherInbox`. The mobile server exposes only the lower-level
approval registry, and the iOS tab calls only that endpoint. Plan execution and
targeted cancellation already have guarded CLI paths (`approve --run` and
`kill --run`), but neither is reachable through a plan-specific mobile API.

## Design

- Add authenticated `GET /api/inbox`, returning the existing canonical inbox
  order and vocabulary. This is a projection of existing state, not a second
  inbox implementation.
- Add `POST /api/inbox/decision` for plan items only. It accepts an exact run
  id and `approve` or `deny`, requires `--allow-dispatch`, validates the id,
  then invokes the existing guarded CLI action without a shell.
- Keep rich live tool approvals on their nonce-protected endpoint. The Review
  screen combines those rows with non-approval inbox items and removes the
  duplicate summary row.
- Poll at 10 seconds and support pull-to-refresh. A decision removes a row only
  after the Mac accepts it; a stale/racing decision remains visibly failed and
  reloads authoritative state.
- Pull requests open their canonical URL. Run outcomes are review-only on the
  phone. This mission does not add merge, arbitrary command, or free-form exec.

## Acceptance

- [x] Paired clients can read the same urgency-ranked inbox as the CLI.
- [x] Tool approvals retain Allow/Deny and duration controls.
- [x] Local plans have explicit Approve and Deny actions.
- [x] Mutations require `--allow-dispatch` and exact validated run ids.
- [x] Other inbox kinds explain why they need review; PR rows can open the PR.
- [x] Empty, loading, unreachable, stale-decision, and demo states remain
      explicit.
- [x] Go route/validation tests and Swift wire-contract tests cover the seam.

