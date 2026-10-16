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

Implementation draft; native tests, zero-warning ARM64 product/fixture builds,
sample-before-full screenshots, independent review and strict closure are still
pending. Source absence of the new picker is a feature baseline, not a semantic
regression RED. Any behavioral defect found during qualification needs its actual
unchanged-source counterexample and matching correction.

Preregistered criteria and durable receipts are in
`orchestration/evidence/codex-windows-projects-20261016/` in the support directory.
No live service/provider or physical x64 result is claimed.
