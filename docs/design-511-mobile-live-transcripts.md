---
mission_id: m-2a511f07
---
# Foreground-live mobile transcripts

## Trigger and evidence

The first physical iPhone session showed that opening an existing Codex chat is
a snapshot. A turn initiated on the phone streams over `/api/chat`, but turns
written by the desktop do not appear until the transcript is closed and opened
again. The UI gave no indication of that distinction, so it looked broken when
used as a remote companion to an active desktop agent.

## Mechanism

`ChatSessionView` calls `/api/session` once from its initial task. The server has
no subscription endpoint for provider-owned transcript files. Polling the full
response naively is unsafe: resumed sessions can be hundreds of megabytes on
disk, and the Claude reader currently scans the file to build the display
response.

## Change

1. Give `/api/session` a standard file-revision contract using `ETag` and
   `If-None-Match`. For unchanged transcripts it returns `304` before parsing or
   transferring messages.
2. Resolve and validate the exact provider/session/project path before reading
   metadata. Codex exposes the same verified path lookup its history reader now
   uses, so a session ID can never cross projects.
3. While an existing transcript is foreground-active, check its revision every
   two seconds. Replace the displayed messages only after a changed `200`
   response; preserve the last good transcript through transient failures.
4. Pause checks during a phone-originated stream or approval, because that turn
   already has a lower-latency NDJSON channel and two writers would race the UI.
5. Show a small **Live** indicator on an existing transcript so the behavior
   explains itself. Stop the task automatically when the view backgrounds or
   disappears.

## Verification

- Provider path tests reject a Codex session from the wrong project.
- Revision tests prove stable metadata for an unchanged file and a different
  revision after append.
- Mobile transport tests prove the initial `ETag`, conditional request header,
  and `304` no-content path.
- Complete Go, SwiftPM, and iPhone simulator suites pass before installation.
- Physical check: keep the same Codex transcript open on the phone, add a turn
  from the Mac, and confirm it appears within one refresh interval.

## Claim boundary

This is near-live synchronization of durable provider messages, bounded to two
seconds while foregrounded. It does not reproduce provider-native token or
thinking deltas from a desktop-owned process; those are not written as the same
durable message stream. A turn initiated from the phone continues to use the
existing token-level NDJSON stream.
