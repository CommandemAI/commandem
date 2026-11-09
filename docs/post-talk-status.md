# Post-talk work status

Work stays private on `agent/codex-chatfix`. No landing, push, installation,
publication, owner App relaunch or paid provider turn is authorized.

## Audit review

Reviewed the merged audit's 85-commit inventory and 202-file change list,
then traced manifest transactions, receipt archiving/read gaps, policy pin
inheritance, queue cap preservation, operation base/stack gates, bounded HTTP
reads, usage pagination and cached snapshot availability. This is a focused
independent source review, not a claim to have exercised all 85 fixes end to end.

**Confirmed regression, fixed:** the partial-manifest patch now decodes into
current fields to preserve omissions. Go's JSON decoder merges existing maps,
so explicit empty or replacement role/task-role/window/threshold maps kept
removed bindings. Two actual command-handler cases failed on all four map
classes before treatment. Clearing only supplied maps before decoding restores
replacement semantics while preserving omitted fields. Both cases and adjacent
manifest/control tests pass. No policy capability was widened.

**Checked:** seven focused core packages passed selected receipt/archive,
atomic-writer, policy-pin, cap/quota, pagination and operation-gate controls.
`go vet ./cmd/commandem` passed, satisfying the unit's required gate.
Receipt history's original 500-entry eviction is already fixed by archive
rotation; it was not reintroduced here. Existing historical evictions cannot
be recovered.

**Still unverified/deferred:** full Go/native/browser suites, actual iCloud
concurrency, live providers, public endpoint/revocation policy decisions and
owner confirmation choices in the original audit report. No global security
clearance or release qualification is claimed. Evidence logs are private under
`/tmp/codex-post-talk.f9FvBu/unit1-*`.

## Missions done tile

**Mechanism:** the Missions preview card reads the successful dashboard
snapshot, but the completion tile waited for a separate detailed Roadmap
loader. Its loading state could therefore hide counts after Overview had
already loaded, until visiting Plan populated that other source.

**Change:** Go now emits complete status counts before applying the six-row
Mission preview limit. Overview uses that observation directly. Source state
travels with it: stale/unavailable/malformed/negative counts show Unknown;
missing counts from an older producer retain the existing measured Roadmap
fallback. No new polling, provider call or preference write was added.

**Evidence:** core RED reproduces absent counts. Display RED had two failed
methods/four assertions with two healthy controls. The projectdashboard
package and 55 focused Swift methods pass after treatment. A separately
checked native fixture render visibly shows `Missions done: 3 of 5` while
Plan remains unread. First two captures were rejected because the custom
bitmap/frame setup hid card text; the standard host-sized bitmap and fixed
root frame produced the inspected v3 image. The initial captures are retained.

The receipt-eviction issue was already repaired by the audit's archive writer;
its 1001-record retention/gap controls passed in Unit 1. No duplicate repair.
The required Unit 2 text gate passes. Installed/live-owner app behavior and
full suites remain unverified. Evidence: `/tmp/codex-post-talk.f9FvBu/unit2-*`
and `renders/unit2-first-open-overview-v3.png` under that same private root.

## Chat checks built

An explicit Mission-check action on a fresh chat creates a dedicated Git
workspace at a clean recorded base, with a frozen reviewed/preflighted Mission
gate. Successful proxy results bind the actual provider/Profile/session. The
owner can then request a local check or a read-only Debrief without sending a
provider prompt. Ordinary shared/old chats remain Unverified. Recorded chat
candidates appear separately from queued-job totals; there are no invented
AgentRun receipts, tokens or cost.

Real temporary-repository checker controls demonstrated bad-to-good candidate
rejection/pass without changing the chat index. Moving inputs, edited gate or
control fixtures, cross-account reuse, failed turns, changed registration,
incognito and self-authorization refuse certification. No-op/already-green work
stays Unverified. Later failed or missing attempts cannot restore an old pass;
unknown additive scope fields survive binding. These negative results were
observed before the corresponding fixes and retained.

All 86 selected native methods passed, including exact action routing, private
and busy guards, unknown-result labels, scoped summary counts and a panel
fixture render that was inspected. The initial parent-expression compiler
failure is retained; separating presentation fixed it before the successful
run. Final focused Go controls, help goldens and vet passed. Exact CLI
reference validation is recorded separately. The Unit 3 text gate is checked.

Live providers, owner-window interactions, app restoration and full suites
remain unverified. Same-user local evidence is not cryptographically
authenticated or an OS security boundary. A recorded candidate pass does not
certify subsequent edits. The implementation is private; no land/install/push.
Evidence: `/tmp/codex-post-talk.f9FvBu/unit3-*` and
`renders/unit3-mission-checks.png` in that private root.
