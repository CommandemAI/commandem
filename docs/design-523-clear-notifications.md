# Phase 523 design: clear board-message notifications

Status: corrected scope after same-session field feedback

## Trigger and evidence

The Home **Messages** card shows cross-project message-board notes and an unread
count. Opening one project's Board tab marks that project's inbound messages
read, but Home has no fleet-wide action for clearing the board unread badges.

The first implementation misread "board message notifications" as the unified
Notifications center and added a bulk dismissal there. Field feedback caught the
scope error immediately: that action hid regular attention/run notifications and
did not touch board unread state. The local dismissal ledger from that action was
removed to restore the hidden notifications, and the notification-center change
is reverted in this phase.

## Correct behavior

Add **Clear all** to Home's Messages header. Keeping the control visible makes
older unread messages clearable even when the recent ten-row preview happens to
contain only read messages. It invokes the canonical operation:

`commandem board --unread --mark-read --json`

That command scopes the unaddressed board read to the active workspace, marks the
returned message identities read, and preserves the append-only board history.
JSON mode persists the read state before emitting success. On success, Home
updates those exact rows immediately and refreshes project status so sidebar
unread badges clear without waiting for another stream event. On failure, no
optimistic state is retained and the error is disclosed.

The control does not delete board messages, clear ordinary notifications,
approve work, or change a project roadmap. Opening an individual Board thread
keeps its existing per-project mark-read behavior.

## Verification

- A pure test pins that only returned message identities become read.
- A command-shape test pins the workspace-aware unread/mark-read invocation.
- The complete Swift gate passes.
- Home snapshots show the Messages header with Clear all at laptop width.
- The hermetic CLI end-to-end fixture begins with an unread message, returns it
  from `--unread --mark-read --json`, and then observes no unread messages while
  the board history remains present.
