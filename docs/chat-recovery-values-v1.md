---
mission_id: m-60289f3a
source_commit: 516d20128f46d9bde0b3ab20e02a74eec9b2f867
---

# Inactive recovery value schema

The checkpoint consumer needs its retained values before it can attest an ACK. The legacy desktop transcript, saved offset and live reducer are separate state; saving a cursor alone cannot reconstruct them. This prerequisite supplies pure versioned value types alongside the [Go checkpoint consumer](chat-transport-checkpoint-v1.md). It does not enable recovery, capture a live CommandemChat, write a checkpoint, send a frame or restore published application state.

Schema version 1 binds all seven Scope strings and the transport epoch by exact decoded UTF-8 bytes. Revision, offset, generation, batch ID and command ordinal use full unsigned 64-bit JSON integers. The shared strict JSON scanner adds an explicit unsigned profile; all existing callers retain signed Int64 by default. Duplicate decoded keys, unknown or missing fields, invalid UTF-8, wrong types and invalid numeric spellings refuse.

Message values explicitly preserve all 31 current stored ChatMessage fields, including supplied UUID/date, privacy override metadata and manual-versus-automatic provenance. Optional message values require explicit null when absent. Nonempty transient tool-image references refuse the entire message pending a retention policy; hadImages remains a separate value. Finite Double and Date values use fixed 16-character lowercase IEEE754 bit strings, with Foundation's reference epoch for dates. No wall clock or replacement UUID is consulted.

The top-level type covers only its declared subset: three ordered message groups, stream/thought buffers, touched-file list and original count, provider logical phase, session identity, historical ACK tuples and prepared outbox values. It is not a complete application capture. A future mapper must classify every live source field; a caller-supplied empty unsupported-state list is not evidence that a live application is safe to capture. Declared unsupported state refuses the whole value.

Historical prepared bytes, digest, ordinal, request ID and preparation generation remain unchanged. Receipt identity and epoch must match their stored intent and binding; admitted state requires a receipt. This validation grants no authority to replay a command. Only the actual Go prepare/submit codec can certify fixed-point bytes, wire fit and current admission. Likewise, an original ACK digest is retained independently of any later same-offset local snapshot digest; this codec sends no ACK and infers no final kernel acknowledgement.

The retention-facing encoded/decode APIs refuse Incognito, Strict Privacy and effective incognito before encoding or parsing. A generic Encodable primitive has no external privacy context; callers must use the admission APIs and a trusted future capture mapper before any storage operation. Successful values are bounded by 4 MiB budgeted retained content, 32 MiB encoded bytes, 4096 combined message values and 128 intents. Limits refuse rather than truncate. The retention writer and reader both enforce the scanner's existing depth/node limits; generic Encodable alone is not the retention API.

## Verification and remaining work

The initial candidate was compiled from input bytes subsequently committed in `e56c890a` (parent `8ef0d8e`). It has the following recorded evidence:

- The focused sample passed all 50 methods without skips. It includes existing signed-scanner consumers, unsigned boundaries, exact message round trips, privacy refusals and snapshot limits. The genuine focused-hook discriminator also passed its healthy/intentional-failure/recovery sequence.
- A real boundary control first demonstrated that the writer could return approximately 3.36 MB of JSON that the reader rejected at its existing node limit. The writer now runs the same strict scanner before returning bytes; the unchanged boundary control refuses the oversized structure. No limit was raised. The original expected assertion failure and its separate summary-reader refusal remain recorded.
- The pre-rebase unfiltered suite exited 1: 5,270 passed, 134 skipped and one DocMemo call-site count failed (three actual versus four expected). All 50 affected methods and all three privacy-canary methods passed. The strict result wrapper remained unaccepted because telemetry prefixed 14 terminal records; supplemental raw review does not convert that refusal into a successful full gate.
- Release compilation and six artifact checks exited 0, including DEBUG-driver/seam absence, ARM64 and coherent signature verification. The candidate used ad-hoc signing. Its report reader rejected the commented implicit requirement on stdout; the original failed wrapper result is retained separately from the independently reviewed artifact map. This is build-only evidence, not persistent installed-signature or delivery proof.

Local receipts are under the Commandem orchestration evidence root, `codex-chat-recovery-consumer-20261029/swift-inactive-schema-implementation-r1`. Independent reviews include matching sample `dd2aca47`, genuine discriminator `3babaa2b`, failed full run `5b804bbd`, candidate-only artifacts `8acfe75e`, and normal private commit `a99e2eeb`. Ordinary commit hooks passed; their successful child output did not expose a separate method count.

The implementing commit rebased onto corrected base `c6b9e3000` as `e8c1b9ba`; all nine Swift source/test files retained their exact reviewed bytes. The later metadata-only union `a7e780f0` retained those same nine files and produced implementing commit `516d2012`. The final updated-base full suite, Release build and canonical delivery are still pending. Live capture effects and runtime-effect counters were not measured by these pure value controls.

These value controls do not measure live capture effects, durable CAS or lease fencing. Complete capture/reducer mapping, same-offset/zero checkpoint commits, all six command writers, restore-before-adoption and a discriminating private Swift-to-Go continuity sample remain required. The parent recovery tasks stay open and adoption stays off. No owner application restart or paid provider canary is part of this unit.
