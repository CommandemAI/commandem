---
mission_id: m-5f610447
status: implementation
---

# Mission 642: recovered Codex diagnostics in chat

## Trigger and evidence

The owner's 2026-10-04 screenshot shows a transcript row labelled `error`
followed by normal thinking and responses after a model switch. This is a tool
row, distinct from the `lastError` banner already cleared by session start.

`codexAgent.MapEvent` recognizes top-level `error` and `turn.failed`, but its
`item.completed` fallback converts any other item type into a tool. An item
whose type is `error` therefore becomes a permanent tool named `error`.
Its diagnostic lives in `item.message`, a field the mapper did not decode,
which explains the empty preview in this event shape.

A synthetic fixture through the actual subprocess drain reproduces both
failures before the change: successful completion emits a fake tool row, and
an unsuccessful exit without stderr loses the item diagnostic.

## Change and effect

Decode `item.message` and route an `error` item through the existing error
event path, with text fallback and a self-describing empty-message fallback.
The existing turn drain defers errors until process exit. Later success
supersedes a recoverable diagnostic; failure retains it for the normal error
surface. No new restart, retry, quota, or transcript lifecycle is introduced.

Actual tool items, assistant messages, and reasoning retain their current
mapping. This prevents new false tool rows. It does not delete already
retained rows from a running app's in-memory transcript.

## Verification and confidence

The focused tests first failed on unchanged main and then passed with the
mapper change. Fixtures cover diagnostic message, text fallback, absent
description, recovered completion, and failed exit. Existing mapper controls
cover real command activity and assistant output.

The full Go suite, including e2e, passed with bounded concurrency. Focused
Codex race checks, repository vet, and a non-installing Go build passed. No
Swift source changed; no native app build or model call was started.

Confidence is high for the reproduced mapper defect and subprocess behavior.
The screenshot is consistent with this mechanism; the exact original stdout
item was not retained, so its diagnostic wording is not claimed recovered.
No live provider turn or experiment was used for these tests.

Installation remains deferred while the other lane's experiment uses the
installed CLI. Existing rows require a transcript reload after a coordinated
installation; source verification alone is not an installed UI repair.
