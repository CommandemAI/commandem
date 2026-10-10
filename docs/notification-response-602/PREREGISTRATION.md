# Mission 602 Task 4: native notification response control

Scope: the native response callback and its existing content-free notification
journal. No OS notification, authorization, app activation, install, restart,
provider call, or recorder action is permitted. Swift gates wait for the
coordinator's Mission 600 gate release.

Trigger: the callback records `acted/dismiss`, then falls through to the same
approval routing and app activation used for an open. The registered category
requests custom dismiss callbacks, so this is a reachable product path.

Before changing behavior, expose the callback's current implementation through
one shared value-input handler with injected evidence, route, activation, and
completion effects. The native delegate must call that same handler. The first
control run must retain the original fall-through behavior.

Pass/fail criteria, written before controls:

- Dismiss control: an approval dismissal records exactly `acted/dismiss` for
  the original notification identity, kind, project and attempt; completes
  once; routes zero times; activates zero times. The original implementation
  must fail the last two checks. A green first run without a demonstrated red
  effect control does not convict or qualify a fix.
- Open control: a default approval click records exactly `opened/default`,
  routes the original reference/project once, activates once, and completes
  once. A non-approval click activates but never emits an approval route.
- Shared instrument: the actual native delegate forwards its response identity,
  action and metadata to the tested handler. Tests inject every external effect;
  no UserNotifications center or real app activation is called.
- Evidence: response rows use the existing shared record builder, hashed
  notification identity and schema. A private temporary journal retains
  dismiss and open as different stages/actions and excludes route metadata,
  title and body. Existing notification aggregation controls must pass through
  the real `metrics --family notification` report path.
- Verification: focused red then green controls and the full normal Swift
  commit gate pass after serialization. Any unrelated failure is recorded,
  never removed or reclassified as success. All commit/land hooks use
  `COMMANDEM_HOOK_DRYRUN=1`.

Confidence boundary: injected controls can establish callback effects and
journal/report compatibility. They cannot establish OS banner visibility,
physical notification clicks, background expiry, or the installed app's
behavior. Task 4's voice, suggestion and responsiveness work remains separate.

## Resumed original lane, before green verification

The original six-control RED baseline is retained with its hashes and actual
exit1. Recovery was stopped by its owner with exit130 before completing any
cases; it supplies no new verdict. The owner returned implementation, gate and
land custody to this original workbench. Do not repeat the qualified baseline.

- Both Strict and Incognito response controls must generate schema-valid
  dismissal and opening rows with the resolved privacy mode, complete each
  callback once, and leave the private temporary journal absent.
- Export only the Standard synthetic Swift-written journal for the compiled
  `metrics --family notification --json` check. Dismiss-only evidence must
  count one `acted/dismiss` and zero opens; open-only evidence must count one
  open and zero dismissals. Repeating identical rows must not inflate either.
  No submission or presentation is inferred from these response-only rows.
- Run green controls and the full normal Swift gate after producer035's gate
  and integration handoff. Preserve root464's manual-clear callback when
  bringing this isolated workbench to current main; no install/restart/push.
