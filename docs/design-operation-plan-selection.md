---
mission_id: m-1d558e10
---

# Exact Mission selection before the Operation preview

The owner asked for multi-Mission delegation from Plan. The approved direction
is a thin native shell around existing Operation JSON and verbs. Source review
on `eea1116c` found that `op plan` currently plans the eligible fleet, rather
than an exact selection. Its output also omits the actual quota inputs, and
its lane agent/model fields do not establish the route used at dispatch.
Filtering an already-built preview in Swift would hide work without narrowing
the saved draft. That is the mechanism this prerequisite must prevent.

This note specifies the approved **A0 Go-only prerequisite**. It is a design,
not a claim that the selector or native interface has shipped.

## Selection and authority

Add repeatable `op plan --mission Project@m-id`. Refs are exact registered
project names and durable Mission IDs; no fuzzy project match, ordinal refs,
implicit dependency expansion or wildcard. Reject empty, malformed, duplicate,
unknown and stale refs before a draft can be written. Reject a requested
Mission excluded by existing status, tag, theater or `[op].missions` rules;
selection intersects opt-in and never grants eligibility.

When no `--mission` is supplied, keep the existing fleet planner behavior.
With an explicit selection, resolve requested projects before loading their
gate catalogs, then narrow eligible Missions before per-Mission gate and
study resolution. Unselected projects must not fail a selected preview because
of their gate/study files. A malformed catalog in a selected project remains
an error; selection is not permission to ignore that project's contract.

The source boundaries are `opCandidates` in `cmd/commandem/opsource.go`,
`opMissionGate` in `op_gate.go`, and `opPrepareExperimentCandidates` after
candidate collection in `op.go`. Only selected candidates reach study
preparation. Errors name the rejected ref and reason, return failure, and
leave the Operation store unchanged.

The existing pure planner warns about an out-of-batch dependency and still
admits the dependent lane (`internal/operation/planner.go`). For the explicit
selection path, an unresolved dependency outside the selected batch instead
produces a named **deferred** lane. Never add the dependency automatically.
Propagate the deferral to selected dependents, alongside the existing quota
cascade. Do not infer that an absent dependency completed successfully. The
legacy no-selector behavior remains unchanged; the new conservative deferral
belongs to exact-selection planning only.

## Honest sizing and routing

Expose the actual resolved budget inputs additively in preview JSON, including
provider/account key, `MaxRuns`/`MaxCostUSD` when present, headroom percentage
and its source, and the sizing inputs. `opBudgets` currently supplies one
provider's weekly sizing through exact cached harvest, traffic-light estimate
or a disclosed assumption. Other providers have no supplied cap: show unknown
or unconstrained by this planner, never verified spare capacity or zero cost.

`--avg-cost` is an estimate, not measured spend. The current `--budget` sets
the Operation total cap after planning; it does not determine which lanes fit
the weekly quota calculation. Expose both facts without changing their
semantics. A quota bar must not claim precision or admission evidence that the
backend does not have.

Expose a route projection that distinguishes configured hints from actual
resolution. `opCandidates` copies the project's configured agent and leaves
model/account blank. At dispatch, existing project/task role and account resolvers choose the
actual route; `op_dispatch.go` carries the Mission reference as run metadata. Blank or unresolved fields therefore
read **resolved at dispatch**. Do not fill them with guessed provider defaults
or offer editable lane routing in A0. The native picker needs separate runtime
route support and approval before it can promise those edits will be honored.

## Preview, draft and later native work

Preview remains read-only. `--stage` repeats the same selected planning request
and saves only the actual returned draft; it does not freeze a prior preview.
If source or quota changes, show the new result. A0 changes no authorization: existing `op start` can authorize and schedule
without executing; dispatch requires `op start --execute`. Neither is invoked
by preview or Save draft. Neither preview nor Save draft may dispatch, send a
provider request or start a scheduler.

A later A1 can add Plan selection, preview and Save draft around this contract.
A2 Start/Running and A3 integration/sidebar/inspector follow separately. Native
work, per-lane routing edits, Swarms S16/S15 and changes to permission, research
or policy gates are outside A0. The broader approved sequence is recorded in
the coordinator's `plan-op-swarm-ui-20261023/SPEC.md` evidence packet.

## Failing-first acceptance for A0

- Exact A/B selection from eligible A/B/C contains only A/B in preview and
  staged draft. The absent-selector healthy opposite still plans A/B/C.
- Empty, malformed, ordinal, duplicate, stale, unknown, opted-out and
  status/tag/theater-excluded refs fail with a named reason and no draft.
- An unselected project's failing gate/study does not run or block selection;
  the selected project's invalid contract or study still refuses it.
- Selected B depending on unselected A is deferred, with its reason shown;
  A is not silently added. Selected descendants defer too. Selected admitted
  dependencies retain order; selected quota-deferred dependencies still cascade.
- Fake quota sources prove exact, estimated, assumed and absent capacity remain
  distinguishable. Zero headroom is distinct from absent capacity. The JSON
  reflects actual sizing and cap inputs; it invents no measured cost.
- Configured hints and unresolved agent/model/account are distinguished. Blank
  routing is never presented as a resolved agent choice.
- Existing `TestOpPlanDispatchesNothing` remains green. Exact-selection preview
  and stage each use a fake dispatch marker plus empty run-store checks.
- Additive JSON/help changes update reviewed goldens in the same source unit;
  existing gate, study and operation planner controls remain green.

Record criteria before running the sample, retain the actual unchanged-source
failures and healthy opposites, and report focused race, vet and contract
checks. Synthetic controls establish scope and non-dispatch behavior; they do
not validate live quota accuracy or authorize an Operation run.


## A0 candidate implementation record (2026-10-23)

The approved Go slice adds repeatable `--mission` only to the Operation command;
other actions reject it instead of silently ignoring a selection. The selected
path validates every ref against current canonical manifests and existing
eligibility before any selected-project gate catalog or Mission study
preparation. Duplicate exact registered project names refuse before catalog
work. The legacy no-selector candidate path is unchanged. A default-false pure
planner option makes unresolved dependencies defer only in exact-selection
mode, including selected descendants, without adding lanes.

Preview JSON adds `sizing` and `routing`. Sizing reports actual supplied budget
entries with nullable caps, headroom/source, the configured runs-per-week base,
`assumed_cost_per_lane_usd` and the actual Operation-wide cap. The cost field
is deliberately named an assumption: a study declaration can override an
individual lane's estimate. Route rows retain configured agent/model/account
hints, including empty strings, and explicitly say `resolved_at_dispatch`; no
role resolver or provider is called to guess a route. Deferred candidates also
retain their route projection.

The first baseline instrument incorrectly prepended an agent key even though
the TOML encoder already emitted its empty default. Registry parsing rejected
those fixtures; that run remains INVALID for selection qualification. The
repaired fixture upserts the key and requires real registry readback. Cobra
parser errors are inspected directly rather than inferred from an empty
captured error stream. On unchanged product source, the qualified baseline
contained three healthy leaves and 39 semantic feature-gap leaves: 29 missing
selector, six missing sizing and four missing routing. Unsupported-flag
failures did not certify invalid-ref refusal behavior.

The first treatment passed 48 of the original 50 terminal identities but its
empty-selection refusal omitted a named cause. Fixing that copy preserved all
assertions. Matching then passed 60 identities: the same original 50, eight
pure-planner controls and the existing flag/non-dispatch controls. The unit was
then composed onto current accepted main to preserve the separate recall-help
and embedding namespace changes before final generated-help and regression
checks. Actual final counts, source pins and normal-hook closure live in the
A0 READY packet; no host integration or installed behavior is claimed here.


## Per-lane routing addendum (2026-10-23, proposed implementation scope)

The owner approved the native Operation screen and per-lane agent/model editing,
recorded in `3cc04d08`. A0 and its reviewed documentation are on main as
`a314c80a` and `63012572`. This addendum specifies the next Go unit; it does not
claim that saved route choices are honored yet. Native implementation follows
only after the Go contract is accepted and landed.

### Observed mechanism and authority boundary

`operation.Lane` already stores Agent, Model and Account. `opDispatchStage`
currently forwards only MissionRef. `runAcrossProjects` then resolves task roles,
model, Profile and failover from current settings. Copying the three strings
into that path would still be insufficient: empty fields inherit, a same-agent
selection can retain live role effort/fallback, and the default Profile can
follow the invoking environment. A saved hint is therefore not frozen consent.

Keep draft route choices separate from an authorized route snapshot. Plan and
status JSON show both their resolution state and the exact selected agent,
model and Profile. No guessed provider default or provider-attested model
revision is implied. At draft `op start`, validate every planned lane and resolve each editable
Claude/Codex route, then persist its snapshot (or an explicit non-editable
`resolved_at_dispatch` mode for other agents) with scheduled status and the authorization
event in the existing store transaction. One invalid lane prevents the whole
authorization; no partial snapshots, run records or provider calls. Resume and
stage dispatch consume editable-route snapshots, never recapture their defaults.
Other agents retain their existing late-resolution path, explicitly labeled as
not editable and not frozen; the JSON must never imply the same route guarantee.

For editable routes, the snapshot includes the selected provider/agent, exact model selector,
canonical Profile name, resolved effort and any approved fallback bindings that
could change those fields. It also carries a route revision and a content-free
Profile binding digest over provider, canonical name and canonical runtime-home
identity. Raw home paths and credentials remain runtime-only. This is namespace
continuity, not proof of which person or credential a provider authenticates.
Before dispatch, resolve the named Profile and compare its binding; a removed,
moved or rebound Profile refuses with a named stale-route cause. A changed
project/task role must not replace the authorized route.

### Draft editing and validation

Proposed CLI: `op adjust ID --lane LANE --agent AGENT --model MODEL
--account PROFILE --if-route-revision REV`. Changed flags distinguish omission
from an explicit reset; the result returns the actual saved draft plus its new
revision. The exact lane must still be planned in a pending stage, and the
Operation must still be draft. The expected revision is checked under the
store lock. Route edits are mutually exclusive with add/drop. Unknown lane,
stale revision or authorized Operation refuses without changing bytes. Editing
an authorized route needs a fresh draft and explicit authorization; resume is
not that authorization. Legacy add/drop behavior is outside this change.

Use existing unattended adapter validation, not the broader interactive-agent
list. Use passive Profile inspection for preview and existing dispatch-account
policies for binding. An explicit unknown agent/Profile/model never substitutes
another value. Case-insensitive Profile lookup returns its canonical name;
ambiguous registry identity refuses. No generic `model` subprocess may run
inside planning or authorization: Local and Antigravity discovery can contact a
server or launch a CLI.

There is no shared authoritative offline model validator today. The coordinator
approved Claude/Codex selectors only for editable v1, present in the selected
Profile's existing local catalog, with the actual local evidence identified.
Missing, malformed or insufficient model evidence refuses and directs the owner
to refresh that provider's catalog and select a known model. An unresolved
blank/default model is not frozen by silently consulting later settings: resolve
a known selector before authorization or refuse. Aliases freeze the requested
selector, not a vendor's immutable underlying model version. Other agents remain `resolved_at_dispatch` and not editable in plan/status,
rather than being refused merely because their model validation is unavailable.
Their existing dispatch support and independent guardrails still apply. The UI
must disclose this distinction rather than offer an inert route editor.

Model evidence carries a versioned digest of the selected provider/Profile,
selector and its admitted effort vocabulary, plus the catalog source and vendor
freshness stamp when supplied. Recheck membership and that selected-entry digest
before dispatch; missing/unreadable evidence, removal or changed admitted effort
refuses rather than choosing a neighbor. An unrelated catalog entry or a new
fetch timestamp with the same selected contract does not invalidate the route.
There is no invented wall-clock freshness guarantee or provider availability
claim: the freeze binds local selector evidence, not immutable vendor weights.

### Guardrails, failover and compatibility

The Claude tool floor, non-Claude verifier requirement, Mission gate/study
bindings, caps, kill checks and integration policy remain unchanged. In
particular, Operation dispatch intentionally does not run Lane.Verify as a
mid-turn self-check, while `validateAgentFlags` requires a verifier for
non-Claude. The coordinator approved the existing frozen-gate seam for this unit: the
lane's frozen, reviewed Mission outcome gate can satisfy the non-Claude verifier
floor. A non-Claude lane without such a reviewed gate refuses at authorization.
Carry that real gate binding through the existing run verification-floor seam;
never pass force, synthesize a verifier, or reinterpret an integration-only
command as a runtime verifier. Gate validation and actual outcome evaluation
remain authoritative and unchanged.

Failover must not restore mutable routing through a side door. Freeze and
validate the existing authorized fallback chain with the primary route, or
refuse authorization when the requested policy requires a chain this unit
cannot represent. Never silently drop a declared fallback or add a newer one
on resume. Waiting, quotas and stopping retain their existing semantics.

Bump the Operation schema for frozen-route authorization so an older binary
refuses execution/write rather than ignoring the binding. Older records remain
readable. Legacy already-authorized records have no frozen route evidence:
report that explicitly and require a newly reviewed draft before dispatching
through the new route contract; do not manufacture a snapshot on resume.
Existing unrelated orchestration callers keep the nil-binding path unchanged.

### Proposed source scope and red controls

Go scope: `internal/operation/operation.go` plus a new route value/validation
file; new `cmd/commandem/op_route.go`; narrow authorization/adjust changes in
`op.go`; consumption in `op_dispatch.go`; an optional frozen-binding branch in
`initialWorkerRoute`/`runAcrossProjects` in `orchestrate.go`. Reuse existing role,
Profile, adapter and guardrail helpers without changing their shared policy.
Any missing validation helper expansion comes back for review. New CLI flags
require help_op, flag inventories and generated CLI references in the same unit.
Native files, preference writers and provider adapters are outside this scope.

Write criteria before the unchanged-source fake run. Controls must show:

- Saved lane choices currently fail to reach actual fake provider argv/Profile;
  the treatment delivers two independently selected lane routes and receipts.
- Unknown agent/Profile/model, missing catalog and mixed valid/invalid lanes
  refuse atomically before authorization, run records or spawn.
- For editable routes, role/default/environment edits after authorization cannot
  reroute. Removed or
  rebound Profile and stale model evidence refuse with closed causes; unchanged
  bindings remain usable. No credentials or raw home path enter saved JSON.
- For editable routes, empty/inherited selections resolve once or refuse; resume
  never recaptures.
  Stale revisions, unauthorized edits and terminal lanes leave stored bytes exact.
- Missing non-Claude verifier and incompatible floor options still refuse;
  approved Claude floor, gates, studies, caps, kill and integration controls hold.
- Fallback cannot introduce a new agent/model/Profile after authorization.
  New-schema records fail closed in the older execution-ceiling control.
- Preview, adjust and authorization invoke no provider/network, and the nil-route
  orchestration path preserves existing dispatch tests and behavior.

This is source-backed design, not runtime validation. Coordinator review approved
the exact scope and the bounded model, frozen-gate, legacy-record and fallback
decisions above before product code. The addendum lands as its own docs unit;
implementation remains failing-first. Host native snapshots and live capture
remain required for the later Plan screen.


### Captured-route escalation boundary (approved after the addendum)

The existing super escalation callback resolves a live super role at call time,
which could replace a frozen route. For captured routes only, v1 returns fixed
normal guidance to continue with the authorized route and review a new draft
for a different route. This is not a fatal turn error: the worker receives it
through the existing guidance path and continues within the same caps. Actual
refusals are counted in the lane status and persisted receipt through additive
`route_escalation_refusals`. Ordinary nil-route orchestration keeps its existing
escalation behavior. The Operation help discloses this v1 limitation; a frozen
escalation binding needs a separately reviewed unit.

### Go routing implementation and measured limits

The v1 runtime binds Claude/Codex selectors, canonical Profile names, effort,
local selected-model evidence, limits and representable fallback chains at
owner authorization. Catalog timestamps and unrelated model entries may change;
a removed Profile or changed selected entry refuses before the next turn.
Ambient provider homes are inspected through one inert registry snapshot; a
unique registered Profile is named canonically. Ambiguous homes refuse and an
environment switch is rechecked rather than recaptured. This is local namespace
continuity, not authenticated credential identity or vendor model-weight attestation.

Other supported agents remain non-editable. Their reviewed agent is honored and
its local registration is rechecked, while model and Profile resolve at dispatch.
The plan projection names editable Claude/Codex configured targets without
resolving blank hints. Dropped lanes, non-pending stages and authorized Operations
are never advertised as draft-editable.

Profile-only fallback may change only the Profile. Ordered account/model links
must match their cumulative declared transitions. An `agent:` policy resets the
model under the existing runtime semantics and therefore cannot name an admitted
selector in this v1 snapshot; authorization refuses it as unrepresentable.
No default model is invented. A reviewed Mission outcome gate supplies the
existing non-Claude verification floor; integration still executes the gate,
never a synthesized mid-turn command. Frozen routes return normal continuation
guidance instead of invoking the live super role, and count each refusal in
status and receipts. Late and ordinary callers retain existing escalation.

Frozen routing and limit policy avoid rereading current role preferences, but
the existing memory/resource guard still loads its settings. The authorization
path also retains existing settings loading; only Profile inspection itself is
inert. This Go unit supplies no native Operation screen or routing editor.

### Registry-only compatibility decision

The coordinator explicitly superseded the old unregistered ordinary-work
scheduling exception: an unregistered project now refuses at authorization,
naming re-registration or replanning, with exact Operation bytes unchanged.
Bound and unbound Mission-gate refusal controls remain separate.
Registered projects without a manifest remain supported. Only an actual
root-scoped open returning not-exist, with no leaf present, permits registry-only
configuration. Malformed, unreadable, directory, dangling-link and escaping-link
inputs never become missing-file defaults. Snapshots and status name
`configuration_source` as `manifest` or `registry_only_no_manifest`; results and
receipts carry the additive `route_configuration_source`. The value describes
the authorization observation and is not recaptured after later manifest edits.
Existing missing-study advisories remain visible, and frozen routes still bind
the selected local Profile/catalog and resolved registry policy. This checked
local file observation does not claim arbitrary concurrent-writer protection.

The actual FIFO control exposed a blocking open before file-type admission.
Configuration inspection now checks the root-scoped target is a regular file
before opening it. The baseline was released through only its own FIFO peer
and joined naturally; the matching guard must deny without that release. The
known-blocking opposite still waits for the peer. This is a safety-control
observation with a finite bound, not a throughput or UI-performance measurement.
Human status and JSON show the same exact historical configuration source.
