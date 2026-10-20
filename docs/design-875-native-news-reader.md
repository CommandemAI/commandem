---
mission_id: m-5289c6cc
---

# Native project-news reader prerequisite

Status: prerequisite source and actual menubar focused tests are qualified;
normal commit, whole-trunk integration and visible UI remain separate gates.
The compact Roadmap/Glance card and stable mounted reading-position task
`t-b2f8ea24` remain open. This unit adds no visible UI.

## Trigger, existing evidence and mechanism

The owner requested recorded live project news above Roadmap. Exact-project
aggregation, the versioned API, selected Swift generation and the additive
`activity ExactName --news-json` CLI are already shipped. The former handoff's
news CLI is accepted on trunk as a931a63a; it must not be implemented again.
The native application still reads only the legacy cross-project activity
shape, and the generated Swift contract has no Swift package binding.

A native consumer needs two separate boundaries: an actual receiving-process
lease and a publication ticket. A watchdog returning an error does not prove
that subprocess/drains finished; a cancelled project view does not authorize
an old response to publish into another project. The current generic
CommandemExec timeout may resume before its drain/wait finishes. This additive
reader does not alter that shared helper or assert an observed owner incident.

## Proposed change

`contract/Package.swift` exposes only the two existing generated Swift files as
Foundation-only ProjectNewsContract; menubar references that product. No wire
model is copied or handwritten. Go, API, CLI and generation stay unchanged.

`ProjectNewsTransport` invokes the exact app-selected absolute executable with
fixed argv `[activity, exactProject, --news-json, --limit, 5]`, no shell. Its
serial operation owns concurrent nonblocking stdout/stderr drains and the
launched direct Process. Stdout is bounded at1,048,577 bytes, stderr at16KiB;
only at most one excess byte is read to detect each overflow. The transport
allows the compact-body/framing allowance explicitly; this is not a total
memory/RSS or kernel-buffer bound. Diagnostics are counted but never retained.
Ordinary nonzero exit can retain complete bounded stdout for the generated
unavailable envelope; overflow/read/deadline/cancellation never publishes
partial output. Cancellation and deadline act only on the owned direct child.

The10-second watchdog bounds failure detection, not OS cleanup time. A call
resolves and releases one of two app-wide news leases only after actual direct
child termination and actual closure of both read descriptors. DispatchSource
cancellation alone is not a descriptor-close receipt. Failed termination or
unresolved descriptor close retains the lease rather than claiming cleanup.
Descendant process groups are not supervised: an inherited writer can prevent
EOF and cause a deadline; fixtures independently own/join their writer child.
This bound does not replace the Go CLI's separate per-process admission guard.

`ProjectNewsReader` is an independent main-actor state machine. One active
request plus a one-bit pending refresh intent coalesces repeated demand; hidden
views schedule no new work. An old project can remain physically cleaning up
while its publication generation is already retired. The next project waits
for cleanup and cannot accept stale success or stale failure.

First valid success becomes displayed. A changed snapshot stages an update
without changing displayed rows. Only explicit apply changes the displayed
snapshot. Equal snapshot digests update checked freshness without rebuilding
rows; the freshest unchanged observation clears an obsolete staged alternative.
Failure preserves last-good displayed and staged snapshots with a safe typed
reason. Refresh cadence is clamped to15–60seconds and stops while hidden.
There is no source checkpoint, history cursor, older-page request or end-of-
history assertion.

The generated wire types preserve required nullable events and optional-field
semantics. Current successful Go output always emits arrays including empty;
the native renderer explicitly refuses null events rather than fabricating
empty success. Older contract prose calls events nonnull; the schema and
selected Swift generator document nullable decoding. This unit changes neither
wire shape nor generator. Project/count/limit/coverage/older consistency is
validated at the native boundary. Duplicate legacy IDs remain separate ordered
rows keyed by frozen snapshot digest and array index.

## Prospective controls and limits of confidence

Criteria are written before any native execution in orchestration evidence
`codex-project-news-native-20261020/PREREGISTRATION.md`. Receiving-process
controls distinguish exact cap from one excess byte, mixed-stream healthy drains and an observed stderr-overflow-before-stdout arm,
complete output from actual child termination, inherited writer EOF, refused
termination, cancellation before/after launch and admission held through a
cleanup gate. Actual fixture PID+kernel birth precedes barrier release; every
fixture-owned child is joined. Scripted controller controls cover project
fences, duplicate order, last-good/staged/error states, hidden demand, bounded
coalescing and controlled-clock cadence. Wrong-new omission variants must fail
the same observers; missing symbols or compiler errors are not semantic RED.

The finite controls below have run. Passing controller tests does not prove a visual
anchor, draft/mission selection continuity, correct Roadmap height allocation
or themed pixels. The later visible leaf must qualify both full Roadmap and
Glance composition with real mounted synthetic fixtures and reviewed images.
No provider, network service, installed app, owner data or browser grant is
required or claimed by this prerequisite.

## New candidate exact-name defect caught before integration

The first matching private source-unit sample passed26 named tests,18 real
receiving fixtures and31 joined-controller cleanup receipts with0warnings;
all six separately pinned wrong-new omission controls failed only their named
assertions and closed resources. Their raw records remain unchanged. The
initial zero-test compile failure was a fixture continuation-inference issue,
retained INVALID; its type annotation/Sendable wrapper repair was test-only.

A later source audit questioned String equality as an exact Go registry-name
boundary. Four separately preregistered fake-runner controls delivered composed
and decomposed Unicode names with different actual UTF8 bytes. Exact ASCII and
exact decomposed requests both passed, but the new candidate accepted the wrong
byte-spelled response and skipped a distinct-byte activation. Only the four
promised semantic assertions failed; all request/envelope/event delivery checks
and four controller joins passed. This is a caught defect in the NEW unshipped
candidate, not an owner-data incident or a regression on existing main.

The narrow repair compares only PROJECT identities by UTF8 elements in
activation, publication fencing, successful envelope/events and nonzero-error
project matching. It does not normalize or ban Unicode, rewrite generated
models, change snapshot equality or alter CLI behavior. Those four tests and
the original26 are retained for matching qualification in the actual package.
No UI or parent-task completion follows from this boundary repair.


## Measured qualification and remaining gate

The same four UTF8 controls passed after the narrow repair, followed by all30
finite methods. The actual menubar package then passed the exact same30 named
methods with0failures and0skips, naturally terminating without signals. Its18
receiving fixtures confirmed direct-child joins and both descriptor closes;35
controller receipts confirmed joined tasks and zero pending continuations. A
post-exit census found no owned compiler/test process in the workbench or
evidence roots. Raw source pins, initial INVALID and all omission records are
preserved under the preregistered evidence root.

The cold actual package build emitted existing warning diagnostics. No warning
location names either new source, either new test or the generated contract;
all75 tracked warning-source locations retain their indexed source preimages.
This establishes unchanged source locations, not a globally warning-free build
or the environmental cause of those warnings.

The next gate is the normal coherent commit hook, then whole-trunk integration
and its affected/full native acceptance. No Roadmap/Glance UI, visual reading
anchor, installed-app validation or parent Mission completion is claimed.
