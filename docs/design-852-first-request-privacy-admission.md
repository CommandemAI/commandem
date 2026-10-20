---
mission_id: m-9a41596e
---

# First-request privacy admission: Go-owned decision proposal

Task t-ab45a914 is HOLD. This document proposes a boundary; no admission code,
wire type, permission path or native button is implemented by this unit.
Coordinator decision is required before building it. Scroll t-37a01800 is also
held for its other author and is not touched.

## Why a resend acknowledgement is insufficient

The retained startup receiving sample observed a reviewable refusal before
provider startup and before reading the first message. Current native sends
wait for real ready, so a resend card alone cannot open that path. The archive
also reconstructed a missing envelope from the latest bubble and used a bool
acknowledgement. Those are not sufficient to bind one reviewed request after
routing, account changes, restart, context preparation or queued input. The
shipped carried-context check is a prerequisite, not this admission protocol.

## Proposed decision

Go owns the immutable prepared envelope and the consent reference. Native
owns presentation and a request-correlated explicit decision only. Native never
manufactures acknowledgement from preview allow, changes a global/session ack,
resends reconstructed text, or infers a provider ready event.

| Phase | Allowed effect | Reference lifetime |
| --- | --- | --- |
| Initial gate | Existing authoritative Check; no provider launch on refusal | No consent reference |
| Await first request | Negotiated interactive client may submit one ordinary envelope; no fake hello/ready | No reference until bytes and route exist |
| Review pending | Go freezes the effective envelope and trusted resolved destination, emits content-free challenge | One opaque random reference in this process |
| Explicit decision | Verify request/reference and destination; re-evaluate policy and exact prepared context | Spend reference before attempted dispatch |
| Admitted | Initialize provider, emit real hello/ready only after initialization, write the admitted envelope once | Permit applies only to that envelope, never later turns |
| Changed/cancelled/EOF | Destroy pending envelope/reference if cancellation wins before admission | Old reference cannot be reused in another generation/process |

The proposed first slice is fresh, non-resumed Claude only, capability-negotiated.
Allowed legacy startup remains unchanged. Legacy refusal, hard block,
unattended operation and operational gate errors remain refusal paths.
A second request while review is pending gets a correlated non-delivery
outcome; it cannot replace the held request or borrow its future permission.
No automatic retry follows ambiguous delivery.

## What must be bound and revalidated

Retain final wire text, ordered image bytes, roadmap/control metadata and the
ordinary request ID after actual routing transformations. Bind provider,
project, actual cwd/workbench, mode/privacy and trusted account resolution.
Profile name and native generation are insufficient: Go must retain/revalidate
resolved profile root, export-versus-inherit namespace behavior, prepared spawn
environment and current non-secret policy/posture identity. Registry/root
replacement or retargeting invalidates the old review. Do not read credentials
or claim that authentication inside an unchanged root cannot change externally.

The final gate covers the exact effective context plus request, preserving the
existing reseed holder's atomic check/consume ordering. A policy/context/route
change that invalidates what was reviewed requires a new challenge, not silent
approval of different bytes. A scope involving future native workspace reads
must be disclosed honestly; no digest of the submitted envelope can attest to
all future files a provider might inspect.

The challenge DTO contains only categorical phase/reason, request ID, random
reference, counts and scope limits. No source path, matched text, image, prompt,
secret, raw error or stable content hash is returned or logged as the review.
One input owner must hand off framing without prefetch loss or double reads.
A decision has a testable admission linearization point. Before that boundary,
a winning cancel prevents startup/write. After a write starts, cancellation
is not retroactive rollback and delivery may remain unknown.

## Required decision and evidence before implementation

Approve or revise this Go-owned boundary and the negotiated capability framing
before changing runtime files. Then freeze a new current-main design and run
owned receiving controls with actual process-start and exact-envelope witnesses:
clean calibration; omitted action; wrong/duplicate/spent reference; unrelated
latest bubble/draft; display different from wire; route/root/policy/context
changes; EOF and pre-admission cancellation; hard-block and unattended opposites;
then a second restricted turn proving no session-wide grant. A candidate
without delivery cannot pass the positive witness, and a valid refusal cannot
be misgraded because a test unconditionally requires a leaked write.

Ready-session/queued/active reviews, resume/compaction admission, Matrix handoff
receipts and provider-specific steering remain separate later slices. No
inherited permission, commercial credential identity, live provider behavior
or broad parent-task closure follows from this proposal. Existing private
FIRST_REQUEST_ADMISSION_PLAN_a13.md and NORMAL_PANE_IDENTITY_AUDIT_a19.md are
historical design inputs, not accepted implementations or current-run evidence.
