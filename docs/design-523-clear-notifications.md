# Phase 523 design: clear notification center

Status: implementation

## Trigger and evidence

The unified notification center has per-row actions and Refresh, but no bulk
clear control. The absence is visible in `NotificationCenterView.toolbar`, and
the merged feed repopulates subprocess-backed rows every 25 seconds. A local
removal without durable identity therefore appears to work and then reverses.

## Behavior

Add **Clear all** to the notification-center toolbar. It clears the currently
visible notification rows after a confirmation that says underlying work is
unchanged. Clearing a notification never approves a tool, approves a run,
merges a branch, stops a run, dismisses an update, or changes repository state.

Dismissals are local user state keyed by both stable source identity and the
displayed signal content. The exact observation stays hidden across refresh and
relaunch. A changed title or detail produces a new key and resurfaces, so a new
failure or changed request is not masked by an old dismissal. The bounded ledger
keeps at most 500 keys.

Existing row actions retain their source semantics: Allow/Deny decides an
approval; Dismiss on an attention row acknowledges that project through the CLI;
opening work can navigate without pretending the work itself is resolved.

## Verification

- Pure tests pin dismissal identity, changed-signal resurfacing, round-trip
  persistence, and the 500-entry bound.
- The notification-center tests and reset-key completeness test pass.
- A snapshot shows Clear all in the toolbar without clipping.
- The complete Swift gate passes before installation.
