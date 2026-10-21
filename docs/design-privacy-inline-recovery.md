---
mission_id: m-cbf4e861
---

# Actionable privacy failures without changing authorization

The owner reported that privacy-gate errors were abrupt and asked for a
preference override. These are separate changes: this slice explains a refused
request and preserves editable content. The owner subsequently chose default-off
project overrides with separate Confidential/Restricted authority; that follow-up
begins after this UI slice lands (see `design-privacy-refusal-recovery.md`).

## Evidence and mechanism

The preceding audit-order correction shipped as `17802bb5`. Required audit
failures still fail closed, while a known refusal remains available through the
error chain. Before this slice, the chat startup path returned that error before
creating its NDJSON emitter. Per-turn paths emitted an unstructured error, so
the client could not distinguish privacy admission from provider failure.

The unchanged-source fake baseline observed five missing startup events and
three missing privacy payloads across actual classifier and adapter paths.
Both healthy startup and ordinary provider-error opposites passed. The baseline
had eight intended failing leaves, two passing leaves and no invalid controls.
The fixture witnessed the gate inputs, provider non-launch and unread input on
refusal. These are fake-only protocol observations, not live-provider claims.

## Additive transport

The existing error event gains an optional `privacy` object with three required
fields: `kind` (`blocked`, `review_required`, `check_failed`), `phase` (`startup`,
`turn`, `steer`) and `audit_failed` (boolean). Wire messages use fixed safe prose.
No prompt, match, filename, policy text, account or raw diagnostic is included.
Only an error originating at the actual privacy preflight can produce it.
Ordinary provider failures retain their existing treatment.

Startup emits one error without a synthetic hello or readiness event. Identified
corrections retain their existing `steer_failed` disposition and IDs. Codex
steering carries this metadata through its existing result; it does not change
RPC ordering, backlog limits, permissions or correction delivery semantics.
The contract mirror and generated clients describe the additive wire shape.

The HTTP wrapper previously appended a raw returned error after the inner
startup event. Three actual handler controls reproduced that duplicate and
context reflection; an ordinary returned-error opposite passed. A separate
error-chain marker now records successful encoding of the typed event. Only
that marker suppresses the outer fallback. Failed encoding does not create the
marker; the original refusal chain and ordinary fallback remain available.
Successful encoding is a writer observation, not proof of remote delivery.

## Occurrence-bound presentation

The native pane presents a fixed contextual privacy decision with Privacy
settings and Dismiss. Dismiss affects only the displayed occurrence. It grants
no authority, changes no policy and never resends a request. Malformed or
unknown optional metadata falls back to the legacy error path. A steering
refusal leaves an unrelated active reply and its legitimate status intact.

Only the immediate terminal queue advancement and the ready-time in-memory
pending resend/held-image paths are suppressed for the refused occurrence.
Existing explicit manual controls remain unchanged. Retained draft means the
existing text remains visible and editable, not a new recovery queue. New
identity-bound queues, start/send latches and first-request admission remain
outside this slice (`t-ab45a914`, HOLD). Persisted-unsent restoration keeps its
existing admission and manual behavior; this slice does not claim to redesign
every automatic chat lifecycle path.

Current send bubbles carry display-only original manual text and image
provenance. Unknown legacy origins remain manual: image labels are never parsed
into drafts, and hidden wire text is never restored. Explicitly marked automatic
sends retain no draft provenance. Existing manual continuation controls keep
their existing manual-origin classification; this is not a redesign of every
continuation caller. Image bytes are neither restored nor newly persisted; a
known image send gets a fixed reattachment warning.

## Verification and limits

The same assertions must pass after treatment, including ordinary-error
opposites, exact steering disposition, startup non-launch/non-consumption,
queue/ready suppression, editable draft and mounted inline actions. Swift runs
use the machine-wide FIFO lock and private state. An invalid fixture, compile
failure or timeout is not a product failure. Host snapshots and integration
acceptance remain separate from focused source qualification.

Current state: focused treatment qualification is complete; host integration and visual acceptance remain pending. No override
preference, automatic retry, provider call, install or release is authorized by
this document. Runtime categories are closed at construction and native decode;
the existing schema generator describes shapes rather than enum semantics.

The initial native state baseline qualified five failing methods (18
assertions) and two healthy methods. Its two mounted-banner controls were
invalid: their post-event observation and legacy positive witness failed, with
a teardown exception. That result is retained and is not UI defect evidence.
The corrected fixture uses bounded native run-loop turns and dynamic
accessibility observations; its rerun is graded separately.

The third observer attempt still failed its calibration. The fourth used the
established object-valued accessibility getter from the existing interruption
tests: its legacy positive control passed and its privacy surface failed all
five intended assertions. Together with state/draft controls, 13 methods had
nine intended failures, four healthy passes, 26 assertions and no unexpected
or invalid outcomes. This qualifies the missing surface; it does not claim
every earlier observer change was necessary. The first fixture failure and
the separate ambiguous-AppKit-overload compile failure remain recorded.

The final focused candidate run passed all 26 new privacy methods, including real-send provenance, exact correction identity, retained editable composer content and unrelated reconnect-status preservation. A broader first run exposed seven pre-existing preview-header expectation failures (11 assertions), reproduced identically in the coordinator full unfiltered main `fdec066f` run, with five relevant source files byte-exact to `17802bb5`; our own anchored-filter baseline compiled but ran zero tests (INVALID), and queued r2 was cancelled before tests once that independent evidence was admitted. The coordinator confirmed the d895330c visible-label redesign. A separate test-only commit preserves state/permission assertions while checking short visible mode/Blocked titles and full native accessibility labels. After that repair, the combined 109-method selection had 108 passes and one intentional inert owned-child helper skip, zero failures/unexpected results. The prior matching reconnect-status failure and all invalid fixture attempts remain retained.

The final Go affected race run passed 221 distinct cases without skips or race warnings; affected vet, CLI build, contract package race and offline 36-artifact client drift checks passed. These are local synthetic/focused checks. Full native integration and host captures remain separate, and no preference authority is enabled by this unit. Normal hook outcomes and the exact commit are retained in the support evidence READY packet.
