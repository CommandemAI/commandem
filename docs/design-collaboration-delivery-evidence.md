---
mission_id: m-bf5eb082
---

# Read-only delivery evidence inspection

Trigger: Sync Activity exposes operation and binding IDs, but cannot explain
which source revision and target an operation names or the recorded remote
identity. Evidence: the Go content-free catalog already emits source, action,
digest and remote fields; the Swift decoder drops them and reduces bindings
to counts. This is a consumer projection gap, not a provider-delivery defect.

Change: Inspect evidence captures one operation and its exact current binding
from the same presentation snapshot. A bounded native text document shows
source kind/ID/revision and stable target keys, visibility, action, state, update
time, stored digests, and recorded remote ID/revision. Current provider,
account, Profile, container, direction and authority are labeled current
settings, not an execution-account receipt. Missing, incompatible, orphaned,
duplicate or mismatched binding evidence remains unknown. No credential,
endpoint, body, display path or reviewed payload is decoded.
Unknown means unavailable in this catalog; it does not prove that a producer
never recorded metadata that this reader cannot understand.

The document is limited to 24 KiB and each metadata value to 2048 UTF-8 bytes;
scalar-safe clipping is disclosed. Metadata controls, Unicode separators and
bidi/format marks are escaped so values cannot manufacture or reverse another
field. The sheet starts no command, sync, retry,
provider request or external open. Its captured value cannot silently adopt
new binding settings behind an open inspection.

Acceptance: exact source/destination tuples; legacy and incompatible optional
metadata; wrong, missing, duplicate and cross-project bindings; captured
snapshot stability; adversarial combining sequences and field-spoofing controls;
normal/legacy/orphan rendered fixtures. Focused tests and mandatory native/
snapshot commit gates must pass, with actual pixels inspected before landing.

Negative-control evidence: synthesized optional-object decoding erased a
readable binding ID when an unrelated connection field had an incompatible
type. A standalone actual-decoder control reproduced that loss (exit 1) and
passed with tolerant field-by-field decoding (exit 0). The same mechanism can
erase a readable target project when source revision or target kind changes
type. Independent optional projection preserves those mismatch and duplicate
IDs so the inspector cannot choose a convenient current account. Tests cover
both source variants, the partly incompatible duplicate, U+2028/U+2029 and bidi
controls, and a whole-document overflow where every field individually fits.

Local verification: the supported `menubar/swiftpm.sh` wrapper passed 34 focused
collaboration tests with zero failures, including all nine inspector tests.
Actual off-screen PNGs were inspected for complete metadata, legacy unknowns,
orphan binding and the Sync Activity entry point; all visible metadata and
warnings fit without clipping. The mandatory full native/snapshot commit gate
remains required before this unit can be committed and offered for landing.
These results do not exercise a live provider or establish device acceptance.

Retained negatives: PATH Swift 6.1.2 was incompatible with the Xcode SDK before
source compilation; the supported repository wrapper fixes toolchain selection.
The first cold wrapper build was invalidated by review edits during compilation
and exited 1, so it supplies no test verdict. The unchanged rerun above is the
claimable focused result.

Confidence boundary: stored catalog bytes are inspectable. A stored digest is
not fresh review or authorization, and current settings do not prove which
account historically executed an operation. Mission 615 Task 3 and live,
private-provider, physical-device, migration and release gates remain open.

## Entry point and source integration

Open the Collaboration adapters view from a local comments thread or the
planning sync panel. Under Sync Activity, choose **Inspect evidence** beside
the operation. The sheet captures that catalog snapshot; refreshing later
does not silently replace its current-binding identity. Select/copy the native
document text or close the sheet without starting a command.

The reviewed source landed as `3f94b5f2` after 34 focused tests passed, all 221
scripted catalog renders completed, the complete/legacy/orphan and entry-point
pixels were inspected, and the mandatory full native/snapshot gate passed.
The later empty-ID concern was refuted by the existing snapshot validation
guard; no redundant production change was made. Runtime installation is still
a separate acceptance step. No live provider, credential, private permission
or historical execution-account claim is implied.

## Installed acceptance

App-only release 1.1.0 build 3091 was installed from clean `468f1d08`,
including the reviewed inspector and activity-word spacing correction.
Packaged and installed executable and plist match. Deep/strict signing passed
with the unchanged designated requirement; all six audited Mach-O components
support arm64. Existing app process 45352 remained alive; no restart was
invoked. Relaunch is required to load the new inspector.

The held research CLI retained SHA256
`8aa19b54fee751512dc3dc4ed451abc1b56f8aa5da1ab8310a63bea6be3bc94c`.
This verifies the installed app artifact, not combined CLI/source version
parity or live-provider delivery. Mission 615 remains open for its broader
acceptance gates. This record advances documentation beyond the installed
source; it does not imply another build or an automatic session restart.
