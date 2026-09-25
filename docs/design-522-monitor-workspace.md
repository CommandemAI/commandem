---
mission_id: m-1ee753cb
---
# Mission 523 design: Monitor workspace

Status: first release shipped

## Trigger and evidence

Commandem already observes the system through several working surfaces:

- Agent Runs polls the queue and renders current work plus receipt-backed timelines;
- Monitor checks configured HTTP endpoints and preserves recent history;
- Health audits engineering hygiene across projects;
- Home summarizes fleet nodes, attention, usage, machine state, and monitors;
- Usage reads provider and account capacity; and
- notifications, approvals, receipts, git state, and stream snapshots expose more
  operational signals.

These sensors are split across sheets, widgets, and CLI verbs. A person responding
to a failed or stalled agent must correlate them manually. The same underlying
event can appear as several disconnected symptoms: an offline node, a timed-out
run, an exit-status notification, and an unfinished phase. Commandem therefore
has monitoring data, but no operational workspace.

## Product boundary

**Home says what deserves attention. Plan says what should happen. Monitor says
what is happening now, what changed, and what action is safe.**

Monitor is a computed view over existing run, fleet, provider, project, service,
approval, and receipt state. It must not introduce another canonical incident or
task database. A grouped incident is a local projection whose source identifiers
always open the original run, approval, project, phase, chat, receipt, account,
node, or endpoint.

Focused management surfaces remain available from the causal inspector, while
the former Agent Runs, HTTP Monitor, and Health launch points now open the
corresponding Monitor scope. There is one operational read model to patrol.

## Questions Monitor must answer

1. What is running, queued, waiting, failing, degraded, offline, or stale now?
2. Which symptoms share a likely cause?
3. What changed immediately before the problem?
4. Does the problem require the user, an agent, a provider, a machine, or a
   service to recover?
5. What can be retried, stopped, approved, rerouted, snoozed, or opened here?
6. Which log line, transition, test, receipt, or health sample supports the
   displayed conclusion?
7. How fresh is every claim, and which source failed to report?
8. Which completion claim was checked, what evidence supports it, and what
   remains unproven or inconclusive?

## Information architecture

Monitor is a full workspace reached from Home, the command palette, the app
menu, notifications, and contextual links from runs and projects. Opening it
preserves active project and chat panes.

### Scope rail

The left rail contains All systems, Needs action, Runs, Providers, Fleet nodes,
Services, Projects, and saved scopes. Counts distinguish failing, waiting,
unknown, and stale. A scope is a filter over one shared snapshot rather than a
separate data fetch or store.

### Operational strip

A compact strip reports running, queued, awaiting approval, failed, offline,
monitor-down, provider-limited, and stale-source counts. Each count filters the
main table. Green is reserved for a recent successful observation; missing or
expired data is unknown rather than healthy.

### Main canvas

The default **Signals** table is keyboard-driven, virtualized, sortable, and
filterable. One row represents either a source event or a correlated incident.
It shows severity, state, summary, project, agent/provider/node, age, freshness,
and available action.

The same snapshot later supports:

- **Live Runs**, a timeline or swimlane view across projects and agents;
- **Services**, an endpoint and engineering-health matrix;
- **Fleet**, a node/topology and reachability view;
- **Capacity**, provider accounts, quota windows, API spend, concurrency, and
  local compute; and
- **Events**, the raw ordered transition stream for diagnosis.

These are modes inside Monitor, not permanent toolbar buttons.

### Causal inspector

One right inspector opens for the selected signal and displays:

- trigger and first-observed time;
- evidence and source freshness;
- known mechanism, or an explicit "cause unknown" state;
- related symptoms collapsed under the same correlation key;
- recent transitions and bounded logs;
- linked phase, chat, branch, run, receipt, account, node, and endpoint; and
- guarded actions such as Approve, Stop, Retry, Open, Snooze, or Reroute.

The inspector must distinguish observation from inference. Correlation may say
"likely related" with its rule and confidence; it may not present an inferred
cause as proven.

For gate signals, the inspector uses the same vocabulary as the receipt: claim,
required evidence, observed evidence, result, protected-input integrity,
limitation, and safe next action. It always shows the frozen contract revision
and distinguishes a rejected claim from infrastructure failure, tampering,
vacuous verification, and an inconclusive result.

## Data contract

Add one versioned `commandem observe --json` snapshot assembled concurrently
from existing collectors. It includes source timings, collection errors, and a
captured-at timestamp. Arrays remain present when empty.

Each signal has a stable source identity, kind, state, severity, observed time,
freshness deadline, project and resource references, evidence summary, and
available action identifiers. Optional correlation keys group related signals
without erasing their source records.

Gate signals additionally carry the contract identifier and revision, claim
identifier, explicit `GateResult`, bounded receipt/evidence references, and
whether protected inputs still match preflight. They reference the structured
receipt contract rather than copying raw logs or inventing a second verdict.

For live updates, extend the existing `commandem stream` NDJSON protocol with
typed operational deltas and periodic complete snapshots. The app applies a
delta only when its schema and base generation match; otherwise it requests a
fresh snapshot. Polling remains a recovery path.

## Correlation and noise control

The first release uses deterministic rules rather than an opaque model:

- a node loss groups runs hosted by that node and their resulting timeouts;
- one provider-limit event groups affected queued or failed runs by account and
  quota window;
- a service failure groups endpoint samples with deployments or runs explicitly
  linked to that project; and
- one approval groups every notification derived from that approval identity;
  and
- gate failures group only when they share the exact contract revision and
  causal resource, while preserving every claim result.

Correlation never suppresses the raw event stream. Repeated identical events
increment an occurrence count and update last-seen time. Recovery closes the
computed incident while preserving its evidence. A user can mute a rule or
snooze a resource through the existing preferences and attention semantics.
Repeated failures of one claim may suggest a contract or environment problem,
but Monitor does not label a code defect without supporting evidence.

## Actions and safety

Monitor calls the same guarded command paths as existing surfaces. It does not
create a second approval mechanism or silently widen permission scope. Every
action previews its target, reports completion or failure in place, and links to
the resulting run or receipt. Bulk actions state how many independent targets
succeeded and failed; they do not claim a fleet-wide atomic transaction.

Gate-safe actions are Open evidence, Open contract in Plan, Retry infrastructure,
Request review, or Dispatch a new frozen revision. Monitor never edits or
weakens a contract in place, reruns only the favorable subset of checks, or
converts an unknown or inconclusive result into success.

## First implementation slice

1. Add the concurrent `commandem observe --json` read model over queue/timeline,
   approvals, fleet nodes, provider capacity, HTTP monitors, project health,
   notifications, and receipts, with source timings and partial errors.
2. Add a full Monitor workspace with the operational strip, scope rail,
   virtualized Signals table, keyboard navigation, saved scopes, and one causal
   inspector.
3. Wire source links and existing guarded Stop, Approve, Retry, Snooze, and Open
   actions through a typed action layer with visible partial failures.
4. Fold the existing run, HTTP-monitor, and health sheets into Monitor launch
   scopes while retaining compatibility entry points.
5. Add stream deltas, freshness expiry, deterministic correlation, and raw-event
   drill-down.
6. Add gate lifecycle/result signals and the shared evidence-receipt inspector.
7. Verify high-event-volume rendering, stale/failed sources, event recovery,
   action routing, and laptop-size snapshots.

## Acceptance evidence

- A fixture with at least 10,000 events and 500 live signals stays responsive
  without mounting one editor or log view per row.
- A stopped fleet node, provider-limit event, pending approval, failed HTTP
  check, and failed health source remain distinguishable and open their exact
  source objects.
- Stale and failed collectors never render as healthy; every top-level count can
  be reconciled to visible rows and names its capture time.
- Correlation tests preserve every source event, explain the rule used, close on
  recovery, and avoid grouping unrelated projects or accounts.
- Actions traverse existing policy and approval paths and record honest
  per-target outcomes.
- Passed, rejected, tampered, vacuous, inconclusive, and infrastructure-error
  gate results remain distinct in counts, rows, alerts, and the inspector.
- Plan, Monitor, the run, and the receipt resolve to the same frozen gate
  revision and claim identifiers.
- The full Swift and Go gates pass, and Signals plus inspector snapshots are
  visually reviewed at laptop size before the first slice is marked done.

## First-release result

The shipped workspace consumes the versioned concurrent `observe` snapshot and
the app's existing long-lived stream. The stream sends a complete Monitor
snapshot at connection time, then bounded typed deltas carrying an exact base
generation; the app refuses mismatched deltas and retains its last successful
snapshot until the stream or polling recovery path replaces it. Raw upsert and
remove transitions remain visible in the selected signal's inspector.

Source-provided correlation keys are matched exactly and the inspector names
the deterministic rule while continuing to say “cause unknown.” Quota-exhausted
local runs expose an explicit Profile chooser for Reroute. That action validates
the named destination, creates a distinct queued retry, preserves the source's
dispatch, limit, verification, and gate contract, and never starts execution.

The command palette, app menus, Home, and compatibility commands route Agent
Runs, endpoint health, and project health into scoped Monitor views. The
Signals document remains bounded to 80 visible rows and 32 KiB per page; its
10,000-signal structural test proves it does not mount one SwiftUI row per
event. Laptop snapshots cover the general workspace, gate evidence, and the
quota/reroute plus raw-transition inspector states.

## Follow-on power views

Monitor and Plan should establish a consistent workspace pattern. The next
highest-value views are:

1. **Trace**: a local graph across chats, phases, runs, commits, branches,
   handoffs, approvals, and receipts that answers "how did we get here?".
2. **Changes**: an agent-workbench matrix showing branch drift, diff size,
   conflicts, checks, reviewer state, and readiness to land.
3. **Policy**: an effective-permissions inspector that explains which project,
   agent, account, and duration rule applies and can simulate whether an action
   would prompt.
4. **Release**: cross-project release readiness, version alignment, deployment
   gates, and post-release monitoring.

Capacity belongs inside Monitor first. Evidence belongs in the causal inspector
and Trace. Keeping them as modes avoids turning the top-level navigation into a
collection of dashboards.

## Decisions still editable

- Whether the workspace label should remain **Monitor** or use **Operations**;
  the verb and compact existing surface can remain `monitor` either way.
- Whether incidents live only in memory/local history or can be explicitly
  promoted into roadmap work.
- Which deterministic correlation rules justify a default-on posture after
  field measurements.
- Whether Events needs persistent local retention beyond existing history and
  receipts, and what bounded retention period is useful.
