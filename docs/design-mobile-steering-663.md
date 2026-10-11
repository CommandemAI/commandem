---
mission_id: m-1755da93
---

# Mobile correction delivery (Mission 663)

## Preregistration

Trigger: the owner asks for Claude and Codex steering on the phone after the
desktop Codex implementation. Evidence: ChatView disables the composer while
streaming; the HTTP API has only a tool-decision channel and closes on the
first result. No correction can reach the running proxy from mobile.

Criteria written before tests or implementation:

1. An authenticated correction reaches the existing running input channel with
   exact message identity/text, never a second provider spawn. An absent route
   must fail the same HTTP oracle before treatment.
2. Unsupported mode/provider, unknown/finished channel, foreign credential,
   blank/oversized/command input and duplicate-ID/different-text inputs refuse.
   Identical retries submit at most once. HTTP acceptance is not model uptake.
3. Codex matching acknowledgement identifies the exact correction; rejection
   queues once, uncertain delivery stays held. Claude reports actual stdin
   write-through, NOT proven active-model incorporation. IDs never reach the
   Claude provider envelope. Write failure and privacy refusal remain explicit.
4. The stream remains open for queued follow-ups, including a Claude batch,
   and closes after all owned work finishes. Late corrections refuse; Stop or
   disconnect cancels the owned request. Approvals remain independent.
5. Mobile enables correction entry only with a server-advertised capability.
   Stop stays separately available. Exact-ID receipts update only their bubble;
   missing receipts/transport loss preserve the correction without auto-retry.
6. Foundation/API tests, hermetic server/proxy controls, complete Go CLI/e2e
   gates, race/vet/build and an iOS compile/scripted UI check must pass before
   source acceptance. No real provider call, owner app restart or permission
   change is used. Device networking and actual model uptake stay unmeasured.

Mechanism: a bounded, credential-bound HTTP control channel feeds the existing
proxy, and an event-aware stream lifetime tracks accepted inputs rather than
blindly closing on the first result. The thin client renders categorical
delivery state. Codex uses the existing watched `turn/steer` owner, per the
[official contract](https://learn.chatgpt.com/docs/app-server#steer-an-active-turn).
Claude's stream-json write-through may be processed as a subsequent turn.

### Observed build blocker (before correction)

The first simulator invocation stopped before any UI case: CommandemTests
could not link StrokePoint/StrokeSample/StrokeDirection symbols from the
transitive GestureSupport package. The target declared GestureContract but
not the package whose public types its existing tests instantiate; the app's
link does not retain those unused symbols for the test bundle. The app source
compiled. Proposed bounded correction: declare GestureSupport directly on
CommandemTests, retaining every test and application dependency. Acceptance
requires the same generated test graph to link. The attempted direct dependency
instead exposes an existing duplicate GestureSupportTests target name between
the two packages. That proposed correction is refuted and was removed; no
GestureSupport/menubar package change is shipped. Both failures are retained.

The unchanged full Foundation logic suite passes via its documented SwiftPM
runner. A separate CommandemUI scheme builds the same actual app and unchanged
UI target without the broken hosted-unit graph. The original Commandem scheme
and every unit/UI test remain intact. This verifies the selected mobile UI
controls, not a green full combined simulator suite. Repairing that unrelated
hosted-unit/package composition remains open.

### UI reader negative and correction

The first executable three-case UI run passed the legacy disabled-composer/
Stop case, but both correction cases failed their child-identifier lookup.
Saved accessibility hierarchies contain the exact correction and exact refusal
label, each carrying the outer `chat.message.user` identifier. Failure pixels
also show the explicit preserved-text refusal banner; the bubble is below the
current transcript viewport. This convicts the test reader, not missing delivery
state. Before rerunning, the oracle is specified as the actual typed user-bubble
identifier plus exact refusal label, with at most four transcript scrolls and a
required hittable status. Both busy and stopped screenshots must be retained.
No production state, assertion meaning or delivery policy is weakened.

## Delivery and ownership

While a mobile-started conversation is responding, enter a plain-text correction
in the existing composer and tap Send correction. Stop is a separate button;
tool Allow/Deny remains a separate sheet. A server without `mobile_steer` keeps
the busy composer disabled rather than attempting unsupported delivery.

The new POST is authenticated and bound to the exact server instance, paired
credential and owning request key. It accepts at most 64 identified corrections
and 16 MiB of encoded input per stream, with a 256 KiB text limit per correction.
Equal ID/text resubmission does not write twice; changed text for an existing ID
refuses. Neither the app nor its API automatically retries an uncertain request.
Slash commands are excluded from this plain-text correction channel.

HTTP 202 means submitted to the existing input queue, not provider uptake. The
original stream supplies exact-ID dispositions. Codex's matching active-turn
acknowledgement renders accepted; rejection renders queued and subsequently
started as the next turn. Claude's label changes only after an actual stdin
write, and explicitly says it may run next. A lost/mismatched receipt remains
unknown, and refused/unknown local text survives transcript refresh. Initial
input is queued before exposing the correction channel. Result accounting keeps
the stream alive for rejected/queued follow-ups and merged Claude inputs.

Final source review found a receipt-ordering contradiction: the reducer kept a
confirmed stream receipt after a later POST error, but the view unconditionally
set an unknown-delivery banner. The banner now derives from that exact message's
settled state; confirmed delivery has no refusal notice, while the unconfirmed
negative must retain one. The deterministic contrast covers both cases. Starting
a new correction clears only the old banner, not any retained message/state.

This channel owns only the provider proxy created by that phone's `/api/chat`
request. It does **not** attach to a pre-existing desktop agent process. Old
clients retain the original single-turn lifecycle. Updated server and iOS builds
are both needed; this work does not install on a physical phone or restart an
existing server/app.

Criterion 1's no-second-spawn wording applies to correction submission: the
HTTP handler feeds the existing proxy instead of launching another independent
chat. It is not a claim that a queued correction never starts a subsequent
provider turn/process; the existing proxy's sequential next-turn behavior is
explicitly retained by criteria 3 and 4. No concurrent-spawn or real-provider
process-count certificate is inferred from the fake-provider controls.

## Observed validation

The absent-route control failed with HTTP 404 instead of the required validation
400 before implementation. The same HTTP test passes after treatment. Pinned
local executable fixtures deliver real requests to the existing proxy without
vendor/model calls: Claude receives exactly two envelopes and one identified
write receipt; Codex logs one exact `turn/steer` and distinguishes matching
acceptance, rejection/one queued turn, and a wrong acknowledgement held without
replay. The wrong-ack fixture initially expected one result despite the adapter's
fatal refusal; that expectation was corrected to zero results plus a held
receipt, not reclassified as a product failure.

| Criterion | Current verdict and evidence |
| --- | --- |
| 1: existing channel and exact input | PASS: absent-route RED, matching HTTP/proxy treatment, actual fake stdin/RPC logs. |
| 2: refusal and duplicate boundaries | PASS: dispatch/mode/provider, credential, text/body/ID and changed-ID controls; identical duplicate writes once. |
| 3: receipt semantics | PASS: Codex accept/reject/wrong-ack, Claude local-metadata stripping/batch/write-failure controls and exact-ID mobile reducers. Real model uptake is not measured. |
| 4: lifetime and cancellation | PASS: result/queued/batch accounting, both legacy and steering disconnect controls, race controls. |
| 5: mobile surface | PASS: 147 full logic/API tests and three simulator UI cases (Claude, Codex, legacy); exact retained refusal text and independent Stop verified, including the late-HTTP-error contrast. |
| 6: final acceptance gates | Full Go PASS: 9,059 test/subtest passes, 20 skips, zero failures, 135 passing packages; CLI 61.107s and e2e 71.037s. Final focused race, vet and build PASS. Applicable normal commit hooks and immediate workbench land gate source acceptance. The combined hosted-unit simulator graph remains separately blocked as recorded above. |

UI treatment: first corrected run 3/3 PASS in 41.748 seconds; final-source recheck
3/3 PASS in 50.064 seconds, each xcodebuild natural exit 0. Four actual
busy/stopped PNGs per run are retained; viewed Claude/Codex busy pixels
show the exact correction and refusal state, and stopped Codex pixels show the
retained text with Stop removed. UI fixtures deliberately refuse delivery in
demo mode: they certify bindings, not actual provider acceptance. Foundation
suite: final 147 tests, zero failures. Final focused Go race controls pass
(cmd 1.991s, agents 22.967s). Private local
logs and xcresult/PNG evidence are in `commandem-663-mobile.OoKpUP` under the
system temporary directory; no transcript, credential or real account label is
committed as evidence. The test simulator is Shutdown after Xcode's closure;
a redundant shutdown command refused that already-closed state, with no signal.

Status: bounded implementation locally verified and recorded in task t-189509b5;
normal-gated commit/land receipts are reported on the scoped project board.
Whole Mission 663 and real
uptake/comparative timing task t-ccb193e2 remain open.

## Owner-authorized installation and remaining phone launch gate

The owner requested installation and then explicitly approved signing renewal
and phone access. The universal CLI containing `bac3822c` is installed as
`v1.1.0-3515-gbac3822c2`. A real installed-binary smoke check returned health
204, unauthenticated steering 401, and authenticated invalid steering 400,
without starting a provider.

The initial no-renewal build refused a missing provisioning profile. Enabling
Xcode provisioning updates then exposed a team-selection error: the device
helper interpreted the development certificate's Common Name suffix as a team
identifier. The actual leaf certificate's organizational-unit team differs
from that suffix. Selecting the prior app's team, already present in Xcode's
account metadata, produced a successful physical build and in-place install.
The signed leaf is a valid local identity, matches a certificate in the renewed
profile, and its team matches the profile and prior signed app. This corrects
the earlier inference that the original signing identity was unavailable;
the original failure and roadmap note are retained. The helper's automatic
team-discovery implementation is not changed by this deployment record.

The installed development app is version 0.2.0, build 2. Strict/deep local
signature verification passed; the renewed profile covers the paired phone,
expires in seven days, and matches the signed application ID, team, and debug
entitlements. Developer Mode is enabled. No uninstall or data reset was used.
The actual phone launch nevertheless refused with CoreDevice's security error
listing signature, entitlement, or explicit developer trust. Manual trust is
the next prerequisite to check, not a proven sole cause. No successful phone
launch, screenshot, network conversation, or live steering uptake is claimed.

Phone access runs as a separate user login LaunchAgent,
`com.scarcrux.commandem.web`, with authenticated dispatch on port 7375. It reuses
the existing private token and paired-device registry; the same three installed
HTTP checks pass. This is the documented standalone Go web server, not the Mac
app's supervised child: the app's phone-server toggle does not own this job.
It survives closing the app and can be stopped/disabled through launchctl.
The original Mac app process was preserved, without restart. No new pairing,
provider/model call, TCC change, publication, or push occurred. Deployment does
not close the original real-uptake/comparative task.
