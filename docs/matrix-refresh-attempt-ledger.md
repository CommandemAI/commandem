---
mission_id: m-2823edae
---
# Matrix refresh observations

## Trigger and observed gap

The later-knowledge audit found a historical global Matrix index with 28 materialized nodes whose indexed sources were missing. Its stored publication time and filesystem timestamps were about 25.6 days old. Bounded retained logs did not distinguish no refresh attempts from failed, locked or compatibility-refused refreshes. No retention/freshness policy fix was justified. This unit adds the content-free observation needed to distinguish future completed attempts.

The coordinator approved a bounded, best-effort terminal ledger. One record contains its refresh start/end times, monotonic duration, scope, a closed Go caller class, result, categorical reason/error class, independent inventory/projection publication facts, and already-computed counts. It contains no project/Profile/session identifiers, paths, comparison hashes, titles, prompts, model settings, raw errors or provider text.

## What an observation means

A global refresh can return a usable stale graph while publishing no inventory. A fresh inventory does not prove a projection was published: the projection writer can skip a locked or superseded inventory without failing graph generation. These outcomes must be separate fields, not inferred from a nil error or the existence of nodes.

Per-project graph refresh does not publish the global index or projection, so both global-publication fields are not_applicable. Its graph completion is independent from subsequent JSON encoding, stdout delivery and optional analysis. Existing provider readers hide some errors internally; observed counts and absence of a surfaced error do not certify complete inventory coverage.

Caller names describe trusted Go call sites: ordinary global/project graph loading and existing label queue/batch/review/identity operations. The native pane and terminal use identical graph arguments. Origin therefore remains unknown; process ancestry or arbitrary argv never invents app/user attribution. Cached-only reads, including graph reconstruction from existing inventory, create no refresh record. The new inspector does not refresh or call providers.

## Bounded journal and read-only status

The journal uses a private support subdirectory with fixed lock/current/previous leaves. Records are limited to 1KiB; each segment to 256KiB and 512 rows, with at most two retained segments. Darwin/Linux anchored nofollow opens, regular/private file admission and a stable separate nonblocking lock protect cooperating writers through rotation. Unsupported systems report unavailable instead of using a permissive generic fallback. This is bounded local observation, not a tamper-proof or power-loss-durable audit.

Only a terminal observation is offered after a refresh returns. A copied plain record, one in-flight worker and a 20ms caller wait bound best-effort overhead. A regular-file syscall can still stall the owned worker; it cannot be forcibly canceled by a Go context. Context checkpoints prevent later stages after cancellation, and no second worker or retry queue is started. A write already in progress can be partial. Store failure, contention, cancellation and process exit can lose observations; they never change the graph result or existing error precedence. No Matrix refresh lock is held for telemetry writing.

The existing `commandem sessions --learning-status --json` gains an additive `refresh_attempts` object. Its reader examines only fixed existing ledger leaves through bounded read-only descriptors. It creates no directory or lock, migrates/rotates nothing, and never repairs or quarantines data. Missing, busy, unsupported, unsafe, oversized, corrupt and partial observations remain categorical. Only validated metadata is exposed; existing corpus/model fields and command error behavior remain intact.

The status explicitly says it is not exhaustive: killed, hung, dropped or never-returned attempts can leave no record. Retained observations are not total refresh attempts. An absent or empty ledger is unknown, not proof that refresh never ran, that a graph is healthy, or that training is ready. Timestamp/count records cannot identify a project or prove arbitrary source freshness.

## Causal qualification

Preregistration and raw receipts are retained in `codex-matrix-refresh-attempt-ledger-20261023` in the local orchestration evidence store. On unchanged product source, a private real Codex transcript produced its exact expected node, fresh inventory and compatible projection. The actual learning-status command then failed only the new metadata expectation. The cached graph and empty status no-create controls both passed: one intended semantic failure, two healthy methods, no compilation or fixture failure. The same baseline test bytes are retained for matching qualification.

Frozen normal and race qualification each passed the same 778 test/subtest identities (including parent tests), with one existing opt-in synthetic topology benchmark skipped. The three unchanged baseline methods passed in both modes. Controls exercised actual global publication, locked inventory with and without compatible fallback, per-project success and preliminary read failure, cached reconstruction without append, disabled/busy/superseded/failed projection saves, preserved early status errors, and a real command returning its original graph while a recorder remained held. The released recorder observed cancellation and performed no late synthetic write. Private-file, poison, torn-row, no-write reader, capacity, rotation and lock controls passed. Invalid rows report incomplete observation while preserving sanitized valid observations. The maximum closed valid record fits the 1KiB writer cap; decoder controls distinguish exactly 1024 from 1025 bytes, without inventing a reachable oversized valid record.

Affected vet and a private CLI build passed. Windows ARM64 and Linux ARM64 package test binaries compiled; this is not runtime certification. Source pins remained unchanged through every final check, each command exited naturally, and its recorded process group was absent. The first targeted run passed but overlapped an unrelated package-test amendment, so it is retained separately and is not the final frozen acceptance. Earlier source-review corrections distinguished lock refusal from another refresh, lock-open error from save error, disabled publication from a successful save, and corrupt records from complete observations. No existing assertion or tolerance was relaxed. The selected bounded child is source-qualified; coordinator integration and the sessions-source freshness pin are separate steps.

No provider calls, owner graph refresh/reindex, fitting/activation, native build, install or push are part of the unit. The unmarked final-turn extractor remains a separate owner decision. This ledger changes observation only, not source scanning, similarity scoring, refresh policy, routing or permissions.
