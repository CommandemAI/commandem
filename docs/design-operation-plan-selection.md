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
