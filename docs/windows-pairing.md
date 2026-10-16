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

Durable protocol and receipts:
`orchestration/evidence/codex-windows-pairing-20261016/` in the support directory.
No live server/provider, real credential, install or physical-x64 result is
claimed. The physical x64 release gate remains open.
