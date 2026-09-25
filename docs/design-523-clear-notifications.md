---
mission_id: m-f426ab34
---
# Mission 523 design: clear board-message notifications

Status: complete after same-session scope refinement

## Trigger and evidence

The Home **Messages** card shows cross-project message-board notes and an unread
count. Opening one project's Board tab marks that project's inbound messages
read, but Home has no fleet-wide action for clearing the board unread badges.

The first implementation misread "board message notifications" as ordinary
rows in the unified Notifications center and added a private bulk-dismissal
ledger there. Field feedback caught the mechanism immediately: that action hid
regular attention/run notifications and did not touch board unread state. The
private ledger was removed to restore those notifications. The refined
requirement is to surface the actual unread board messages in both Home and
Notifications, backed by one durable board read state.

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

## Notification-center parity

The unified Notifications pane also polls the same workspace-scoped unread
board query and folds each unread message into its urgency-ranked stream. Its
**Clear messages** control calls the same `markAllRead` adapter as Home, rather
than maintaining a second dismissal store. This gives both expected entry
points identical durable behavior: a clear in either place updates the board's
read set, retains append-only history, and removes the unread rows on the next
observation everywhere.

A message row opens the relevant project's Board tab. Project-addressed notes
route to the recipient; broadcasts and owner-addressed notes route to the
sender. Ordinary approvals, runs, reviews, attention rows, and policy denials
are unaffected by **Clear messages**.

## Verification

- A pure test pins that only returned message identities become read.
- A command-shape test pins the workspace-aware unread/mark-read invocation.
- The complete Swift gate passes.
- Home snapshots show the Messages header with Clear all at laptop width.
- The Notifications snapshot shows unread message rows and Clear messages at
  620-point width without clipping.
- The hermetic CLI end-to-end fixture begins with an unread message, returns it
  from `--unread --mark-read --json`, and then observes no unread messages while
  the board history remains present.
