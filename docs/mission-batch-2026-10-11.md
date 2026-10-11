# Coordinated mission queue — 2026-10-11

## Trigger and current evidence

The owner requested a new batch and coordination with the other Codex lane.
This is a queue/ownership record, not implementation or acceptance evidence.
The base is main `5997e18c`: mobile steering is landed, and Mission 742's
exact-window/pane Find foundation is landed. The other lane's durable
`codex-742-pane-find` workbench has pending pane integration work. The initial
coordination note `1791695446-5c9d891fbaf7` was delivered to one other live
Codex lane; acknowledgement and its exact current address are not yet observed.

## Ownership and order

| Lane | Ordered units | Initial file boundary |
| --- | --- | --- |
| Existing pane-find lane | Mission 742: Files, Diff, Log, Activity, History, Board, Notes, Links; one pane per unit | Desktop `menubar/` pane routing, views and tests; existing design-742 and selected 742 record |
| This lane, first | Mission 435: correct iOS development-Team discovery | `scripts/ios_device.py`, `scripts/test_ios_device.py`, a new scoped causal ledger and selected 435 record |
| This lane, second | Mission 743: saved Gemini archive evidence investigation | Existing Gemini reader/providertrace/Trace/Replay boundaries, synthetic fixtures and design-capability-archive-trace; exact implementation partition only after schema/control review |
| This lane, third | Mission 615: read-only native-mobile recovery inbox | New iOS inbox model/view/contract tests and the narrow authenticated Go read handler if absent; no desktop pane-find edits |

These three new jobs are staged as **plan-only** queue entries. No runner is
started. Queue order and this table are advisory ownership constraints, not
an enforced dependency or resource lock. Before implementation, confirm the
peer's current scope, inspect fresh main and queue, and publish any narrowed
file partition. Do not take over Mission 742 or enqueue its existing work again.
No automatic provider execution, external service access or native capture is
authorized by staging these plans.

## Unit criteria and acceptance limits

### 435 — signing discovery

The observed deployment failure was a false Team selection: the helper treats
a ten-character certificate Common Name suffix as the Team identifier. The
actual certificate's organizational-unit Team matched the prior app/profile,
while its suffix did not. Explicit configuration and a retained Xcode project
selection currently avoid that fallback.

Write criteria before a synthetic differing-CN/OU control. It must be RED
against the current fallback, then GREEN only when an exact supported
certificate source supplies the Team. Cover missing, malformed, multiple and
ambiguous identities, explicit/project precedence, and content-free failures.
Inventory the existing tests first rather than duplicating device selection.
No live keychain dump, certificate renewal, signing/account change, device
query/install/launch, trust operation or Apple network call is part of this
unit. A fixture pass cannot establish that the phone now launches.

### 743 — Gemini saved evidence

Existing Gemini history projects messages; the separate Gemini tool/result
gap remains explicitly pending as task `t-9dc4d2dc`. Inventory existing saved
schema, reader fixtures and bounded Trace/Replay code before proposing an
implementation. Use saved source/schema and synthetic archives, never a new
provider conversation or copied private message body.

Preregister known-green and known-red controls for exact call/result pairing,
duplicates, missing/unsupported records, ordering, truncation and exact
project/Profile/session ownership. A result body cannot manufacture execution
success. Unknown or unsupported evidence stays unknown. If no supported schema
can be established, land the investigation and precise blocker, not a guessed
reader or capability promotion. Do not alter Codex/Claude semantics or certify
live Gemini, Incognito, continuity, or whole archives.

### 615 — mobile read-only recovery

Desktop/CLI recovery-inbox inspection is shipped; no recovery-inbox surface
was found in the native iOS client during this inventory. Inspect the existing
route/store contract first. Reuse its versioned saved-evidence model rather
than duplicating reconciliation or adding a second outbox.

Criteria must cover retained retries/conflicts, exact revisions and causal
fields, explicit unknowns, empty/loading/error states and **Retry load**.
Distinguish a reload from retrying a synchronization operation. Wrong/missing
authentication and incompatible/malformed responses must refuse; inspection
must not mutate store bytes, sync state or provider resources. Prove the actual
client request through an injected transport and view the off-screen/simulator
UI artifact. Preserve bounds and privacy; no remote mutation, bulk action,
catalog badge change, live provider call or installed-phone acceptance claim.
If a missing contract requires a materially different scope, stop and report
that boundary before expansion.

## Execution discipline

Use a fresh durable workbench from current main per coherent unit. Preserve
every foreign source/roadmap edit. Write causal criteria before controls, retain
valid RED and INVALID attempts distinctly, and accept only the restored final
source. Complete normal applicable CLI/e2e/Go or Swift gates and normal hooks;
serialize heavy gates across both lanes. Use `COMMANDEM_HOOK_DRYRUN=1`, then
land immediately and record only the bounded completed task in the same unit.
One short scoped Commandem LANDED post per unit is sufficient; no stale ACK
loops or fleet-wide board messages.

Research missions 160/479/486/592 remain outside this batch. No new model/vendor
calls, labels, full experiments, study scaling, TCC/enrollment changes, app
restart/install, push or publication. The owner's manual phone trust step
remains pending; the persistent authenticated phone-access service and existing
paired state must not be reset or stopped by these queued jobs.

## Queue verification

Staged run IDs, in the order above:

- 435 / `t-10ac83c5`: `1791695557-0034d7a866b5`.
- 743 / `t-9dc4d2dc`: `1791695557-3acd24814e54`.
- 615 / `t-e910ae57`: `1791695557-1ccba3e9f78a`.

Readback must confirm exact project, provider, plan mode and unstarted queued
state. Selected Mission comments and the scoped project board retain the same
IDs. Delivery of the coordination note proves routing only, not peer agreement
or task completion.
