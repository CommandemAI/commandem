---
mission_id: m-d2916bc2
---
# Automations workspace

Status: implemented (Mission 530; scheduled-work Mission 181 absorbed)

## Causal chain

Trigger: Commandem had a safe event-trigger engine, but its rules were only
visible as TOML and a terminal preview. Scheduled work, persistent arming,
configuration identity, and effect history were absent, so a user could not
reconstruct why work began or which authority produced it.

Evidence: `internal/triggers` accepted only attention and measured-state events;
`commandem triggers --watch` kept deduplication in memory; and the action path
logged prose without a rule revision, Profile, permission, downstream run, or
Replay link.

Mechanism: evaluation, effect execution, and presentation shared no versioned
automation identity. A schedule or app workspace could not be added honestly
until the existing closed authority was made explicit and receipt-bearing.

Change:

- `triggers.toml` rules accept `schedule` using `@hourly`, `@daily`, `@weekly`,
  `@monthly`, `@yearly`, or standard five-field cron. Schedule fields are
  mutually exclusive with event conditions.
- The same user-started watcher evaluates events and schedules. Arming can be
  persisted explicitly with `commandem triggers --install` and removed with
  `--uninstall`; unresolved dependencies, fallbacks, or loops refuse arming.
- Effects remain a closed set: local notification, Slack message, or enqueue a
  plan for review. A schedule never dispatches an agent. Plan staging checks
  the existing runner quota posture at the effect boundary.
- `commandem automations --json` exposes schema version, configuration and rule
  revisions, trigger/condition/scope/owner/Profile, arming state, next schedule,
  effect authority, dependencies, fallback, explicit no-retry posture, quota,
  and bounded exact-revision history.
- `commandem automations --run NAME` previews targets. `--apply` is required to
  perform the declared effect. Each attempted effect appends a private 0600
  history row with identity, permission, status, both revisions, downstream run,
  and Replay link.
- The macOS Automations workspace exposes the effect graph, warnings, contract,
  quota posture, exact-revision events, Replay, Edit Contract, preview/run-now,
  and confirmation-gated Arm/Pause controls.

Effect: event and time-based work now share one inspectable contract. Persistent
arming is a separate explicit act, plan staging remains visibly non-executing,
and every performed effect can be traced to the exact bytes of its rule set.

## Authority and failure semantics

| Effect | Permission | Authority | Retry |
| --- | --- | --- | --- |
| `notify` | `notification.local` | local notification | none |
| `slack` | `network.slack` | external message | none |
| `enqueue` | `queue.plan` | stage plan only | none |

There is no implicit retry because notification, webhook, and queue outcomes can
be ambiguous after a process failure; automatic retry could duplicate an effect.
A failure for one scoped project is recorded and does not prevent the remaining
project targets from being attempted. `fallback` is inspected and validated but
is not executed automatically in this slice. `disabled = true` pauses one rule;
uninstalling the watcher pauses persistent evaluation without deleting rules.

## Verification and limits

Pure tests pin cron macros/ranges/steps, Sunday aliases, invalid schedules,
schedule/event separation, stable revisions, dependency/loop warnings, effect
authority, quota posture, explicit no-retry semantics, and private history
round-trips. Swift tests pin decoding of authority, Profile, dependencies,
quota, and both history revisions. The 1040×700 snapshot exercises the real
workspace with a scheduled plan-only effect and Replay history.

Known limit: a foreground `triggers --watch` process cannot be discovered by a
separate CLI process, so the workspace reports persistent service arming exactly
and otherwise says `manual-arm`. Schedule evaluation uses the watcher process's
local timezone. No catch-up work predating arming is run.
