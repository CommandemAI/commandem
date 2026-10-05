---
mission_id: m-bf5eb082
---

# Recoverable collaboration catalog reads

## Trigger and evidence

The adapter catalog already fails closed on command or contract errors: it
discards the snapshot instead of pretending failure means an empty catalog.
However, Refresh exists only inside the successful catalog view. The unavailable
view has no Retry action. A failed initial read or refresh therefore strands the
open panel until it is closed and reopened. An empty CLI path also returns
without explaining why there is no authoritative catalog.

The asynchronous load method has no in-flight guard. Because its actor yields
during the runner call, another Refresh can start a second request; either
completion can clear loading while the other is still outstanding. Controls
must reproduce this before any claim that the guard fixes it.

## Bounded change

Add a read-only Retry action to the unavailable state, explain a disconnected
CLI, and suppress overlapping loads. Preserve the exact existing
`sync collaboration --json` read command and authoritative contract decoder.
Failed or malformed responses still clear the snapshot. Retrying must not
create a binding, run a provider operation, or enable recovery from stale data.
Do not add an independent queue or generic asynchronous framework.

This advances Mission 615's setup surface, not provider certification, live
authentication or the full catalog acceptance task. The authoring guide and
existing reference/test-only boundaries remain authoritative.

## Acceptance

Before the source change, the injected runner control
`testOverlappingRefreshDoesNotStartAnotherCommandOrEndLoadingEarly` issued two
exact catalog reads and cleared loading while the held first read remained
outstanding. `testDisconnectedReadExplainsWhyRetryCannotRunAndDoesNotExecute`
also failed because the empty-CLI path had no explanation. Two of the four
pre-change tests failed with three assertions; the other two passed. This is
behavioral RED evidence, not a missing-file or compiler failure. The fixtures
use local contract data and no installed CLI or provider calls.

Independent review caught a regression in our initial duplicate-read draft
before landing: its simple guard also discarded the existing reload after a
successful recovery.
The held pre-write read could then publish old evidence. The added recovery
invalidation control failed with one read and the original gap instead of two
serialized reads and the newer fixture. Two assertions failed. The corrected
model coalesces an explicitly confirmed recovery into one serialized follow-up,
keeps loading true, and refuses to publish the invalidated older response.
Ordinary overlapping Refresh calls remain suppressed.

A further negative control temporarily removed only the stale-publication
guard while retaining coalescing. The final snapshot was correct, but synchronous
observation caught both old and new publications and failed two assertions.
After restoration, only the new fixture publishes and the full loading sequence
is exactly false, true, false. The negative logs are retained, not rewritten as
successful observations.

The final 35 focused native tests passed with no skips. Three shared-view
fixtures were rendered and inspected: actionable Retry, disabled disconnected
Retry with explanation, and read-only loading. Full native commit and installed
artifact acceptance remain separate.

## Integrated acceptance, October 4

The mandatory full Swift test/snapshot commit gate and secret, roadmap and
workbench guards passed. Independent review approved the corrected model, and
the coherent slice landed as `3ee23665`. The three rendered recovery states are
legible; this is not live provider, private-repository or account certification.

Commandem 1.1.0 build 3086 was then installed from that clean source. Installed
executable and plist match the package. Persistent deep/strict signing and the
previous designated requirement match; six app/CLI/helper Mach-O components
support arm64. The existing app process stayed alive and no relaunch was invoked.
The research CLI retained SHA256
`8aa19b54fee751512dc3dc4ed451abc1b56f8aa5da1ab8310a63bea6be3bc94c`.
This intentionally verifies an app-only update, not combined CLI/tree version
parity. The owner must relaunch to use the installed UI. Broad Mission 615 setup,
provider coverage and live/device acceptance remain pending.

- Injected failure then Retry then valid response recovers the existing model.
- Overlapping loads issue one read; loading remains true until it completes.
- A disconnected CLI produces an explanation and no runner call.
- Malformed/future contracts stay unavailable, never become an empty success.
- Every runner invocation remains exactly the existing read command.
- Scripted unavailable/loading/catalog renders show legible recovery states.
- Focused and mandatory full native gates pass before landing.

No provider calls, credentials, model usage, experiment edits or session restarts
are required. Installation remains a separate recorded decision; source tests
do not imply that the owner's running app has updated.
