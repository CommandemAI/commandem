# Windows pairing and devices

Mission `m-eced4d8a`, task `t-8704cddf`. The owner queued pairing/device
management after the qualified assistant-reply unit, then delegated integration
to the Codex lanes while the coordinator was offline. Replies and the queue
landed at `52569220`; later parity tasks remain separate units.

## Connection flow

**Connection and devices** is a visible navigation destination. Enter the server
URL, the one-time code created on the Mac and a device name, then choose Pair.
The code stays a string, including leading zeroes, and is hidden in the form.
A collapsed manual-token section supports existing tokens. HTTPS is the default,
pinned to the Mac's certificate when the pairing link carries
`pin=sha256/<base64>`; HTTP requires explicit consent and a Tailscale or
loopback address. The whole `commandem://pair?...` link can be pasted into the
Server URL field. See the transport rules in [the Windows README](../windows/README.md).
The client never chooses or elevates its scope.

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

Source checkpoint `37ac0f6c` is qualified against the owned synthetic transport
and native Windows fixture. All 439 Windows tests passed, with zero failures or
skips. Product and fixture Debug win-arm64 builds each completed with zero
warnings and errors. The suite retains every case from the prior 435-case run
and adds four distinguishing action-outcome controls. Requested RID and ARM64
apphost identity do not establish testhost CPU architecture; that was not captured.
Code-absence and compile failures are not labelled as reproduced shipped bugs.

The focused portable HTTP run passes 126 cases: 40 pairing, 48 device-management
and 38 retained API cases, with zero failures or skips. Actual draft counterexamples
covered secret-bearing metadata, oversized ambiguous success and network-error
disclosure; matching corrections pass. The initial connection run passed 37 cases,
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
including the original 37. The corrected candidate then passed all 439 native
cases, matching native navigation/cancellation controls and a fresh three-image
sample. Only after root and independent original-image reviews and decoded PNG
checks passed was the fresh full eight-image run admitted. It passed 71 native
steps. Both reviewers viewed all eight originals; their PNG hashes and decoded
opaque BGRA match the final three equal native capture buffer hashes. The failed
revoke retains its error through revision 54, background refresh 55, refreshed
state 57 and the settled capture: one DELETE, no acknowledgement, still connected.
Confirmed revocation with failed local removal remains disconnected and visibly
offers local cleanup only. Actual Cancel sends no DELETE; each confirmed action
sends one. Default Cancel was measured; Enter-key behavior was not exercised.

Strict closure passed: source 130 files, product and compiled fixture 264 each,
32 private-file comparisons and three 267-file UI runtime maps all match their
qualified bindings. No fixture/compiler/testhost processes or owned scheduled
tasks remain. The VM slot is released. Real settings remained absent by
existence-only checks; no cleanup signals were needed.

The preregistered criteria are graded separately:

| Criterion | Verdict and evidence |
| --- | --- |
| 1. Fixed-origin bootstrap, one attempt | PASS: 40 pairing cases witness method, path, string fields, no bearer and cancellation; refusal never retries. |
| 2. Admission and redaction | PASS: canonical required-member/scalar checks and adversarial secret-echo/oversize controls, with actual draft RED then GREEN. |
| 3. Protected persistence | PASS within the owned graph: metadata/privacy controls, one unique synthetic native Credential Locker resource, and disconnected partial-save screenshot. |
| 4. Current-operation ownership | PASS: delayed real-controller controls and all three native navigation/cancellation RED/GREEN cases retain the healthy opposite. |
| 5. Automatic roster and authority | PASS: generated read/dispatch/unknown scope controls, bounded sequential reads and native roster captures; names confer no identity. |
| 6. Confirmed self-revoke only | PASS: 48 device API cases, read-scope route, actual safe-default Cancel and confirmed DELETE controls; uncertain outcome remains visible after refresh. |
| 7. Disconnect and local cleanup | PASS: confirmed receipt retires the exact old client; canceled/stale completion controls and cleanup-failure screenshot distinguish local retry from remote revocation. |
| 8. Native acceptance | PASS for the synthetic ARM64 client gate: 439 tests, zero-warning builds, sample before Full8, every original viewed, exact bindings and quiet closure. |

Portable counts are overlapping focused views of the native suite, not extra
native tests. Controller-author audits cover mechanical/raw comparisons; root
and the UI reviewer independently graded product semantics and original images.
The decoded-pixel algorithm is reused from the prior qualified gallery, with
separate executions, rather than independently authored implementations.

A separate initial local Forget failed when its fixture-owned settings parent
had never been created. A direct filesystem control reproduces the absent-parent
failure and created-parent success; the original exception was not captured.
Creating the fixture's owned parent establishes the healthy scenario prerequisite.
It does not repair or certify user-facing Forget on a never-created settings
directory. The follow-up `t-73fe5146` now has direct production qualification
below; the initial failure and its limited primitive control remain historical
evidence rather than being reclassified as a successful product run.


Durable protocol and receipts are under
`orchestration/evidence/codex-windows-pairing-20261016/` in the support directory.
`OUTCOME_SAMPLE_GATE.json` binds the admitted full run; final root and independent
`OUTCOME` grades retain the failed attempts and the grader's corrected scope
check. The accepted original PNG gallery and manifest are under
`orchestration/screens/windows/pairing-20261016-37ac0f6c/`.

The roster viewport shows the first complete row and part of the next, not all
three records or tooltips. Captures exclude OS title/nonce chrome; separate UIA
identity binding supplies that check. Zero network/provider/real-vault fields
are source-construction sentinels, not packet, kernel or vault measurements.
No live server/provider, real credential, install or physical-x64 result is
claimed. The physical x64 release gate remains open. Project discovery, run
history and roadmap rollups remain separate queued units in that order.

### Forget before settings have been saved

On current-source checkpoint `f34b7dc8`, actual Windows tests reproduce the
failure in `ConnectionStore.Forget`: `ReadAddress` recognizes absent metadata,
then the final `File.Delete` throws `DirectoryNotFoundException` because its
parent does not exist. The real `ConnectionController` consequently reports
unresolved local cleanup. These two assertions fail while 44 healthy checks
pass, including an existing-parent opposite, a directory at the settings path,
known-vault deletion failure and malformed-metadata credential retention.

The narrow correction catches only that final `DirectoryNotFoundException`
when metadata was already absent. It creates no settings directory and does
not select or delete an unidentified credential. Other filesystem failures
and known-credential deletion failures continue to propagate. Identical
tests then pass 46/46, including repeated Forget and real-controller outcomes
with zero vault operations and an unrelated synthetic credential preserved.

Checkpoint `b950b376` passes the complete Windows suite: 558 passing tests,
zero failures or skips, retaining all previous 553 test names, identities and
passing outcomes plus five new cases. The Debug `win-arm64` application build
terminates naturally with zero warnings and errors; its apphost is ARM64.
The test command requests ARM64, but testhost CPU identity was not separately
measured. This storage change adds no UI code and makes no new window or
installed-app observation claim. The focused sample uses a memory vault;
the complete suite retains its existing GUID-owned Credential Locker check.

Source pins, unchanged RED/GREEN assertions, native TRX files and closure
receipts are retained under support
`orchestration/evidence/codex-windows-forget-20261017/`. No application launch,
installation, real-server request, provider call or restart is part of this
qualification. The physical x64 release gate remains open.
