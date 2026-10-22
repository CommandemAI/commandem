---
mission_id: m-cbf4e861
---

# Checked override audit prerequisite

This is safeguard 2 of the separately owner-approved implementation, on the
host-accepted settings reader `7ee2435c`. Capture, admission, preferences writing,
UI and permission lifting are not part of this unit. Both safeguards must land
and receive host acceptance before a separate coordinator approval can enable
any later send-decision work.

## Trigger, evidence and mechanism

The accepted design `e2607d31` requires durable authorization evidence before an
override-dependent send. Existing `privacyreceipt.Append` uses
`store.AppendLineCapped`: its compatibility append ignores Close errors, does
not sync the file and permits best-effort locking. Its successful return cannot
establish the stronger override contract. Those existing functions and all their
consumers remain unchanged.

The separate `privacyreceipt.AppendOverrideAuthorization` has no runtime
consumer. Its fixed schema contains opaque occurrence/binding/Profile/policy
identifiers, allowlisted provider and mode, original decision and typed cause,
override route and actual classification. Free-form prompt, matches, paths,
account names and errors have no field. Invalid enum/route/decision combinations
and non-64-hex identifiers are rejected before filesystem access. Callers must
eventually derive installation-separated binding digests and unique occurrence
IDs; this writer does not authenticate their derivation, registry identity,
eligibility, owner intent or the truth of a supplied assessment.

## Persistence contract

The writer uses the inert InspectionPath location
`privacy_override_authorizations.jsonl`. The existing support parent must already
exist. It never creates or migrates directories, rotates the journal, changes
existing permissions, repairs partial records or falls back to an unlocked write.
Parent directory creation/ancestor durability is therefore a provisioning
precondition, not a guarantee this API silently claims to supply.

On Darwin/Linux, final-component NOFOLLOW/NONBLOCK opens, observed parent/file
identity checks and an exclusive nonblocking descriptor lock precede the append.
The file must be regular, owned by the effective UID, mode 0600 and have one hard
link. A new journal is created with mode 0600. Concurrent cooperating callers may
receive a busy-lock error; this API never retries. Advisory locks cannot exclude
a hostile or noncooperating writer. Other platforms report unavailable without
creating state rather than substituting unqualified safe-open or directory-sync
semantics.

The admitted prior extent plus the complete new line must fit within 16 MiB.
The encoded record is capped at 4096 bytes. Only the prior final byte is read:
an unterminated prior tail is refused, never joined to a new record. This is not
validation or authentication of the whole prior journal. Reaching the cap
requires explicit operator-reviewed archival, not automatic history removal.

The ordered success boundary is a complete one-call line write, checked file
Sync, checked parent directory Sync (including new-file publication), observed
file/path extent and identity checks, checked file Close, then checked directory
Close. The descriptor lock remains held until file Close. Even an already
existing file takes the directory-sync boundary, so a previously uncertain
creation cannot bypass it on a later attempt. Only after all those operations
succeed may the API return nil. Every failure remains a content-free typed
error; any error after an attempted write carries `MayHaveAppended`, since
failure does not prove nothing reached disk. There is no truncation rollback or
automatic retry that could duplicate an uncertain record.

These are OS-acknowledged sync/close and observed-identity guarantees, not a
physical power-loss, filesystem/device honesty, whole-ancestry confinement or
hostile same-UID mutation proof. There is no arbitrary I/O deadline. No provider
send is wired here: future code must preserve the original refusal on every
error and independently prove disclosure, exact frozen authorization and all
remaining admission prerequisites before any send.

## Discriminating qualification

Main had no override-specific API. The failing-first baseline is an explicitly
unlanded functional prototype that writes real records but omits sync and
checked-close. It is not reported as a historical main incident. The same test
bytes and 27 identities gave 21 PASS and six FAIL nodes including the parent:
the healthy trace lacked both syncs, and injected file-sync, directory-sync,
file-close and directory-close failures incorrectly reached the fake send.
Healthy public append/reopen and invalid-record opposites passed. Restoring the
checked implementation passed all 27 without changing tests.

Expanded checks passed all 48 nodes. They include actual private files,
partial-write ragged-tail refusal with unchanged bytes on the next append,
cooperating lock contention followed by a released-lock healthy append, FIFO,
symlink, hardlink, file/parent directory, permission and exact-capacity/+1 arms.
Finite injected stat/read/write/sync/close and observed replacement/growth
controls verify denial and owned descriptor closure. The fake-send marker is
allowed only after nil and both closes. It validates the API return-order
contract and failure discrimination, not live application egress.

The affected privacyreceipt/privacygate/privacy/support normal and race runs
passed the same 434 identities: 433 PASS and the single existing Windows-only
support skip; all audit controls passed without a skip or race warning. Final
vet, contract, design-gate, cross-compile and unbypassed normal-hook results and
source pins are recorded after completion in support
`orchestration/evidence/codex-privacy-override-audit-20261022/READY.json`.
Cross-compilation is not native execution or platform durability acceptance.
No live owner state, provider, native UI, full-repository suite, install, restart,
capture/admission change or permission lift is exercised.
