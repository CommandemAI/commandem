# Windows project discovery

Mission `m-eced4d8a`, task `t-00c24cae`. The owner queued project discovery after
pairing, followed separately by run history and roadmap rollups. Windows Status
previously showed project cards without navigation, while Chat required a known
project name. Web has a searchable Chat picker; Android offers Status to project
to Chat. Existing generated status payloads supply the catalog for this unit.

## Using the picker

Open Chat to discover projects from the server's attention, active and idle
buckets. Filter the named choices, then select one. The selected canonical name
stays beside the provider; Change project opens the picker again. Status cards
offer Open chat through the same selection path. Discovery is available to read
devices and does not start a chat turn or queue work.

Filtering and background catalog reads do not reset the conversation, draft,
selected session or retry key. Choosing the same project keeps that state too.
Only an explicit different selection changes context. If a refreshed catalog
omits the selected project, the view says so and keeps the conversation rather
than silently choosing another name. Session history retains its server-provided
source project, including a workbench source.

The picker distinguishes not loaded, loading, no projects returned, no filter
matches and a failed refresh with a possibly stale previous list. Reads are
bounded and sequenced with the active page's session refresh. Leaving the page,
resetting the connection or closing retires pending catalog reads; old responses
cannot replace a new connection's choices. Catalog errors are separate from chat
history errors. Existing fresh permission checks and server refusals still own
Send and other mutations.

## Historical handoff qualification

At the sender's handoff, implementation remained an unlanded draft. At source `b38c452a`, all 460 native
tests passed with zero failures/skips, retaining the prior 439 identities and
adding 21 catalog cases. Product and linked fixture ARM64 Debug builds each have
zero warnings/errors. The focused controller tests reproduced a draft upstream
cancellation incorrectly described as our deadline; the narrow catch correction
passes the same 21 cases. Actual testhost CPU architecture was not captured.

Native UI qualification found a separate draft selection bug, resolved below. In
diagnostic `69e236af`, the named row's real UI Automation invocation delivered
one actual `ItemClick` event. Its `ClickedItem` was a
`Microsoft.UI.Xaml.Controls.StackPanel`; the product lambda accepts only
`ListViewItem`, so the project remains empty and chat generation stays 4. The
three current native row containers still have valid tags, generation, API
identity and membership. That diagnostic proved the event/type mismatch but did
not measure which container's content reference equalled the delivered object.
The receiver subsequently measured that identity. The fix must retain the existing
membership/generation/API guard, rather than select by display name or index.
No framework-wide or physical-pointer defect is claimed.

Earlier native attempts stopped in the private observer: a JSON array cast
assumed `object[]`, whereas the actual framework returned `ArrayList`; another
required a UI Automation peer for a layout Grid. The repaired observer retains
the same deadlines and actual native loaded-page capture checks. These are
instrument failures, not product regression REDs. Compiled and effective private
source maps remain separate; a later observation-only fixture is explicitly a
new assembly, with the tested product unchanged.

The owner requested a quota handoff after the decisive diagnostic. No product
selection fix, passing complete native control run, Sample2, Full5 or accepted
picker screenshots were claimed at that checkpoint. Task `t-00c24cae` remained open. A bounded handoff
closure passed: source 132, product 264, both original and diagnostic fixtures
264 each, 24 private-file checks and the actual diagnostic runtime map stable;
no remaining processes or tasks, real settings absent by existence-only check,
and no cleanup signals. The VM slot is released. The other Codex lane accepted
continuation in the same durable workbench; run history and roadmap rollups
remain queued after this unit.

Preregistered criteria and durable receipts are in
`orchestration/evidence/codex-windows-projects-20261016/` in the support directory.
No live service/provider or physical x64 result is claimed.


## Receiver continuation: exact clicked-content routing

The same durable bench adopted whole mainc5dcb457 after the sender's explicit
source/VM handoff, retaining all132 qualified Windows inputs. A transient Git
index-lock refusal changed no source; the lock disappeared naturally before
a normal retry. No lock was removed.

Before treatment, a newly bound observation-only fixture records the SAME
actual named-row ItemClick: StackPanel payload, exactly one current container
whose Content is reference-equal to it, no container-reference match, current
membership, generation2/current API, loaded/visible/enabled. The unchanged
product still leaves selection empty/chat generation4 and times out. Source
inspection identifies the ListViewItem-only type gate as the cause.

The initial diagnostic report remains INVALID: it additionally expected the
SSH/PowerShell carrier to return80. The actual inner wrapper reports80 and
host naturally exits0; marker controls deliver requested0 as0 but requested80
as carrier1. Direct/nested variants also return1, so no narrower layer cause
is claimed. Independent source/raw review confirms the exact-reference fact
and the written R1-R6 evidence; that does not promote the original report to
PASS or qualify the feature. Strict resource closure passes and explicitly
retains the semantic false report, zero owned census/tasks, source/runtime
pins and absent settings. No UI retry was used to rewrite that outcome.

The narrow candidate resolves only a unique current ListViewItem by exact
container or Content reference, then calls the byte-unchanged existing
membership/generation/API selector. Null/foreign/ambiguous objects refuse;
names and indexes never resolve identities. At candidate commit `6e4b4ac4`,
accepted UI behavior was still pending. The new private control retains actual
first-click Content, lets existing refreshes retire it, switches to a distinct
Active project, invokes the exact routing callback and requires unchanged full conversation state.
The distinct-project baseline prevents same-name no-reset from hiding a bad
admission. Existing actual current-row and Status positives, stale-row and
old-API controls remain. The following qualification used that frozen candidate;
no native result was inferred from source review alone.

## Receiver qualification

Candidate `6e4b4ac4` passes all 460 native tests with zero failures/skips, retaining
the prior identities. ARM64 product and both linked fixture builds exit naturally
0 with zero warnings/errors. The final private control assembly is new; its
fixture-only build does not repeat or relabel the native suite. Both apphosts
are PE ARM64; actual testhost CPU remains unknown.

The real named-row UI Automation Invoke now delivers ItemClick and selects the
exact canonical project. NativeGreen also passes filtering, same-project no-reset,
different-project single reset, draft/history preservation through reordered and
removed catalogs, Status Open chat, and actual old-operation settlement. The new
retired-content component invokes the exact production routing method after
switching to Active: catalog generation/API still match, current membership is
absent, the complete Chat snapshot stays identical, ItemClick stays 3 to 3, and
all retained APIs report zero mutations. This reflected component is separate
from the actual ItemClick positive.

| Preregistered criterion | Verdict and evidence |
| --- | --- |
| 1. Direct discovery and exact names | PASS: native catalog cases and actual named-row Invoke, including `Docs + notes/β?#`. |
| 2. Status navigation and read-only scope | PASS: actual Status Open chat through the shared selector; all retained API mutation counters zero. |
| 3. Context continuity | PASS: filter/reorder/removal/same-name preserve history and draft; distinct selection resets once; retired content refuses. |
| 4. Loading/empty/no-match/error states | PASS: native controls and individually viewed catalog, no-match, stale and authoritative-empty originals. |
| 5. Refresh ownership | PASS: held old operation actually settles after reset and cannot replace the healthy new API's catalog. |
| 6. Production model/view delivery | PASS: source-bound injected native shell, real UI events, populated Chat state and separately labelled reflected controls. |
| 7. Native tests and builds | PASS: 460/460, zero skips/failures, zero-warning ARM64 product/fixture builds, exact source/runtime pins and natural exits. |
| 8. Sample, gallery and closure | PASS: written Sample2 gate admitted Full5; all seven originals independently viewed and decoded to their final three native BGRA buffers; strict closure passed. |

NativeGreen `139cbf2f`, Sample `181a9010`, and Full `3e74b395` each have natural
controller/wrapper/host exit 0, no forced cleanup or timeout, and stable source
and runtime maps. Strict closure `60f8ff92` verifies source132/product264/
fixture264/private32 and three runtime267 maps, no remaining processes/tasks,
and real settings absent by existence-only check. The VM slot is released.
Root and independent source/raw/pixel reviews agree; the PNG decoder lineage
is shared and its separate executions are disclosed.

Gallery: `orchestration/screens/windows/projects-20261016-6e4b4ac4/` in the support
directory. Detailed immutable receipts and per-criterion reviews remain under
`orchestration/evidence/codex-windows-projects-20261016/`. The stale image's
expanded picker leaves a shallow transcript viewport with a partially clipped
message bubble; catalog controls/warning, selected identity and draft remain
readable. The collapsed history image separately shows the message and draft.
This qualifies project discovery, not simultaneous visibility of all transcript
content, a live service/provider, physical-pointer input, physical x64, or an
installed application. Later run history, roadmap rollups and absent-settings
Forget remain open; task `t-00c24cae` is the only task completed by this unit.
