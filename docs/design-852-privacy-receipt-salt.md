---
mission_id: m-9a41596e
---
# Mission 852: one persisted salt for first privacy-receipt writers

## Trigger, inherited contract, and current hypothesis

Bounded task `t-71713f11` qualifies the installation-stable digest contract from
legacy Mission 545 (`m-3724e00d`). `DigestFindings` currently holds a process-local
mutex, reads `privacy_receipt_salt`, generates 32 bytes when absent, then uses
`store.WriteAtomic` to replace the path. Two CLI processes have separate mutexes.
The hypothesized lost update is that both observe missing state, generate
separate salts, and return identifiers derived from different salts for one
installation. Source inspection alone is not a race conviction.

## Frozen criteria before execution

1. Invoke the real public `DigestFindings` API in two actual child test
   processes sharing one owned temporary receipt directory. No owner support
   state, real receipt, provider, native API, loopback or network is involved.
2. Each child overrides the standard `crypto/rand.Reader` only inside that
   process. Go 1.27.2's `crypto/rand.Read` dispatches to an overridden Reader.
   The reader signals a pipe only when the genuine API requests salt entropy,
   which occurs after its ordinary file read observes absence. The two children
   receive different fixed synthetic entropy; no raw salt is printed.
3. Require both entropy-ready messages before releasing either child. Release
   child one and join it, then release child two and join it. This separates the
   lost update from the shared atomic-writer temporary-file collision. A third
   fresh child reads the persisted state. All three successful calls must
   return the same content-free digest. Hashes/equality may be recorded, never
   raw salt or finding text. Missing entropy delivery, helper startup failure,
   deadline or broken protocol is INVALID, not the intended RED.
4. The identical controller must work after treatment. A prospective minimal
   implementation may keep entropy before a required cross-process lock, then
   re-read under that lock and either use the already published salt or publish
   its own. No production hook, environment-controlled bypass, best-effort lock
   or different test oracle may hide lock blocking. Product treatment waits
   for the actual RED and root review.
5. Healthy controls retain an existing salt byte-for-byte across a fresh
   process, prove empty findings do not create a salt or request entropy, and
   show two separate installations produce distinct identifiers. The existing
   receipt tests remain unchanged. Child terminal deadlines are harness cleanup
   bounds, never latency requirements or evidence of scheduler causes.
6. Keep `Append` and its existing `store.AppendLineCapped` locking untouched.
   Any salt-initialization lock is distinct; add no duplicate receipt-log lock.
   Do not redesign accepted existing malformed/empty/symlink state, salt format,
   permissions policy, retention or receipt schema in this unit. Such contracts
   remain separate from the two missing-state first writers.
7. Only `internal/privacyreceipt/receipt.go`, new
   `salt_initialization_test.go` and this causal document are proposed. The
   source stays unchanged until the instrument's real baseline convicts it.
   Focused normal/race and relevant CLI/E2E qualification come later under a
   separate bounded execution grant, followed by normal hooks and root review.

## Additional defensive coordination criterion (before treatment)

A separate owned `.lck` directory makes the proposed required salt lock
unavailable. The current API must be exercised first: its publication despite
that fixture is a **new-requirement instrument control**, not the historical
race RED. The candidate must return an error and leave the salt unpublished.
This checks that a coordination failure cannot silently forfeit the new
first-writer guarantee. It adds no policy for malformed existing salt bytes or
for symlink state.

## Observed mechanism, treatment and grade

The frozen two-child public-API control actually failed on the original source:
both entropy barriers were reached, child one was released and joined, then
child two was released and joined. The first two returned digests differed;
only the second matched a third fresh process's persisted digest. All existing,
empty-input and distinct-installation healthy controls passed. This convicts
the cross-process first-publication lost update, without relying on scheduler
latency, stress counts or a shared `.tmp` write collision.

The separate unavailable-lock requirement control also failed on the original
source: the call succeeded and published a salt despite the owned `.lck`
directory. This is a defensive new-requirement instrument result, not another
historical race observation.

The narrow change keeps entropy generation in its original position, then
acquires the required `store.Lock(saltPath)`, re-reads under that lock and uses
the winner's existing bytes or publishes with the original atomic 0600 writer.
Lock, re-read and write errors propagate; no best-effort coordination is used.
`Append`, its capped-log locking, `store`, existing salt-format acceptance and
receipt schema are unchanged.

The identical two-barrier control then passed: both first-writer digests and
the third process's persisted digest agreed. Existing/empty/separate-installation
opposites stayed healthy. The unavailable-lock control now returned an error
and published no salt. Complete `privacyreceipt` plus `store` normal and race
runs each passed 55 test IDs, zero failures or skips. Focused privacy CLI and
public privacy/design-ID E2E tests each passed 3 IDs, zero failures or skips.
All owned children were waited/reaped and parent groups absent; every stage
terminated naturally, without timeout or signals.

Confidence is high for two cooperating test-helper processes invoking the real
production API to initialize missing state on the tested Darwin filesystem. This does not promise coordination with a
non-cooperating external writer, adversarial lock-file replacement, or new
malformed/symlink-state enforcement. The deterministic synthetic entropy exists
only in owned child test processes; no production entropy hook or raw salt is
emitted. No owner receipt or other real support state was read or written.
