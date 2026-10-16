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

## Qualification status

Implementation remains an unlanded draft. At source `b38c452a`, all 460 native
tests passed with zero failures/skips, retaining the prior 439 identities and
adding 21 catalog cases. Product and linked fixture ARM64 Debug builds each have
zero warnings/errors. The focused controller tests reproduced a draft upstream
cancellation incorrectly described as our deadline; the narrow catch correction
passes the same 21 cases. Actual testhost CPU architecture was not captured.

Native UI qualification found a separate, unresolved draft selection bug. In
diagnostic `69e236af`, the named row's real UI Automation invocation delivered
one actual `ItemClick` event. Its `ClickedItem` was a
`Microsoft.UI.Xaml.Controls.StackPanel`; the product lambda accepts only
`ListViewItem`, so the project remains empty and chat generation stays 4. The
three current native row containers still have valid tags, generation, API
identity and membership. The event/type mismatch is proven; which container's
content reference equals the delivered object has not yet been measured. The
fix must resolve the exact current object identity and retain the existing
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
picker screenshots are claimed. Task `t-00c24cae` stays open. A bounded handoff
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
names and indexes never resolve identities. This is a candidate, not accepted
UI behavior. The new private control will retain actual first-click Content,
let existing refreshes retire it, switch to a distinct Active project, invoke
the exact routing callback and require unchanged full conversation state.
The distinct-project baseline prevents same-name no-reset from hiding a bad
admission. Existing actual current-row and Status positives, stale-row and
old-API controls remain. Native460/builds, complete NativeGreen, Sample2,
Full5/original pixel review and normal integration remain pending for the
changed product. No task is closed or installed-app claim made here.
