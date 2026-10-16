# Windows pairing and devices

Mission `m-eced4d8a`, task `t-8704cddf`. The owner queued pairing/device
management after the qualified assistant-reply unit, then delegated integration
to the Codex lanes while the coordinator was offline. Replies and the queue
landed at `52569220`; later parity tasks remain separate units.

## Connection flow

**Connection and devices** is a visible navigation destination. Enter the server
URL, the one-time code created on the Mac and a device name, then choose Pair.
The code stays a string, including leading zeroes, and is hidden in the form.
A collapsed manual-token section supports existing tokens. HTTPS is the default;
HTTP requires explicit consent. The client never chooses or elevates its scope.

Code exchange uses a separate unauthenticated HTTP client, fixed `api/pair`
path, JSON string fields `code` and `name`, and no saved bearer, cookies or
redirect following. One user action makes one attempt. The server consumes a
successful code before minting a token, so a timeout, malformed success or local
save failure cannot justify an automatic retry. Create a fresh code when the
outcome is uncertain. The existing server code lasts five minutes and three
wrong attempts invalidate it.

The shared generated `PairResponse`, `PairDevicesResponse`, `PairedDevice` and
`HealthResponse` records own response payloads. The unnamed exchange request is
written from primitives with `Utf8JsonWriter`; self-revoke checks the server's
JSON acknowledgement without inventing duplicate payload records. Root required
members come from embedded canonical schemas. Known scalar types and roster rows
are checked; additive fields and legal null rosters remain supported. This is
not a general recursive JSON Schema validator.

## Credentials and lifecycle

Only Windows Credential Locker receives the bearer. Local connection metadata
contains the normalized address and explicit HTTP choice. The generated pairing
record is never public presentation state: its synthesized diagnostic string
would include the token. Local results/snapshots redact diagnostics; exact code
and bearer echoes in metadata/errors are removed before public state.

One connection controller owns code pairing, manual replacement, local Forget
and self-revoke. Each async completion rechecks its expected connection, epoch
and operation inside the UI delivery boundary before persistence. Cancellation
or navigation must not let an old response save a connection, clear a newer
form or restart a retired screen. Client leases detach before their HTTP
lifetime is disposed. Screen refresh is bounded and active only while visible.

Saving a vault entry and replacing a settings file are separate operations.
If replacement saving fails, the old clients are retired and the app remains
disconnected: a protected credential may already have changed and a server
device may already exist. The client does not claim atomic rollback or delete
unidentified vault entries. Local Forget retains a known configuration for retry
if local credential removal fails; it never claims server revocation.

## Devices and self-revoke

The roster loads on navigation and shows names, scope and common relative/absolute
timestamps. Current health determines authority; roster names are not identity,
and duplicate names do not identify this computer. There is no other-device
revoke button. Unknown scope grants no action permission. Ordinary chat,
approval and run actions retain their fresh health checks and server refusals.

**Unpair this device** requires explicit confirmation with Cancel as the default.
The fixed `DELETE api/pair/current` endpoint selects the current bearer, so read
scope can revoke itself without a dispatch pre-check. Success is HTTP 200 with
an affirmative `ok` and a name, not an empty 204. Static server tokens cannot
be revoked here; use local Forget or manage the token on the server. A timeout,
401 or server failure is not reported as successful unpairing.

Confirmed revocation retires the exact old connection before local cleanup,
including when its queued delivery was locally canceled. A newer connection
must remain untouched. If local removal fails, the app stays disconnected and
reports server revocation confirmed, local removal unresolved; retrying local
cleanup does not resend DELETE with a revoked bearer.

## Qualification status

This source checkpoint is a draft until native qualification completes. The
focused HTTP tests include real fake-transport request/body/cancellation controls
and unshipped-draft RED/GREEN privacy boundaries. Controller lifecycle and native
navigation controls, all Windows tests, zero-warning ARM64 Debug build, synthetic
UI screenshots and strict cleanup remain required before READY. Code-absence or
compile failures are not labelled as reproduced shipped bugs.

The focused portable HTTP run passes 126 cases: 40 pairing, 48 device-management
and 38 retained API cases, with zero failures or skips. Actual draft counterexamples
covered secret-bearing metadata, oversized ambiguous success and network-error
disclosure; matching corrections pass. The connection run passes 37 cases,
including 12 new owner-lifecycle cases and all 25 connection cases. Its draft
failed three controls for canceled delivery of confirmed revocation and missing
static-token guidance; the matching 32-case run and final 37-case run pass.
Both groups have independent raw-result and source reviews. These are portable
managed tests, not Windows, Credential Locker or UI results.

The unchanged draft's product and linked synthetic fixture each build Debug
ARM64 with zero warnings or errors. The first native-control attempt failed in
the private launcher's wrapper binding before app launch. A diagnostic attempt
passed the exact process binding, then failed while compiling the external UI
observer, before the semantic controls. Both failures and cleanup receipts are
retained. The first binding failure's cause remains unknown; neither attempt
is a product RED or evidence that the UI passed. The observer's local-name
collision was reproduced with the same compiler references and corrected.
Subsequent input-readiness and owner-state-publication corrections are retained
as private fixture changes, with their own failures and source bindings.

The qualified guardless native run then reproduced all three declared
counterexamples: leaving setup allowed one late save and client activation;
canceling and navigating away let the old completed handler erase newly entered
code/token fields; canceling without navigation erased them too. Both canceled
attempts saved nothing, and the healthy opposite paired, saved and activated
exactly once. Actual handler completion was observed before field comparison.
The product guards now cancel pairing on leaving setup and version display
actions so retired completions cannot clear or restart a newer form. Matching
native GREEN and 435 Windows cases passed, with zero failures or skips and
zero-warning ARM64 app/fixture builds. A three-image sample passed separate
original-image reviews and decoded-PNG/native-buffer checks before Full.

That first Full run found a further draft defect: an unsuccessful self-revoke
published its uncertainty, then automatic device refresh cleared the error and
replaced it with a refresh notice. The app stayed connected and did not claim
revocation succeeded, but hid the failed action's outcome. Five partial images
are retained as diagnostic evidence and excluded from the accepted gallery.

Direct controller controls reproduced both lost error and canceled-action notice
on the unchanged candidate: 39 passed and two failed. The correction retains
failed/canceled explicit action messages across background reads. Transient read
errors still clear after a healthy read, and a fresh explicit connection action
clears the old outcome. Matching and final focused runs pass all 41 cases,
including the original 37. The corrected native gate is 439 cases; its fresh
build, matching UI controls, sample and full gallery remain pending.

A separate initial local Forget failed when its fixture-owned settings parent
had never been created. A direct filesystem control reproduces the absent-parent
failure and created-parent success; the original exception was not captured.
Creating the fixture's owned parent establishes the healthy scenario prerequisite.
It does not repair or certify user-facing Forget on a never-created settings
directory. That narrow follow-up remains open as `t-73fe5146`.

Durable protocol and receipts:
`orchestration/evidence/codex-windows-pairing-20261016/` in the support directory.
No live server/provider, real credential, install or physical-x64 result is
claimed. The physical x64 release gate remains open.
