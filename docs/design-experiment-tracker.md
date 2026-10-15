---
mission_id: m-c97f5acf
---

# Experiment lifecycle and planning

Status: criteria and interfaces written before implementation or controls.

The owner requested an experiment lifecycle tracker with documentation-only
backfill on 2026-10-15. Studies currently spread their preparation, approvals,
scientific verdicts and costs across documents and Mission notes. Existing
`commandem experiment` already reads `[[experiment]]` declarations. Extend that
contract instead of adding another store. Expected effect: an incomplete or
failed study becomes discoverable without presenting its cap as spend, its
completion as scientific success, or a reported run as observed execution.

## One additive declaration

All persistence remains in existing project `commandem.toml` declarations.
There is no lifecycle database, generated receipt, automatic run or manifest
rewrite command. Existing scientific fields retain their meanings. Add optional:

- `lifecycle_only`: explicit documentary entry; default false.
- `status`: `draft`, `preregistered`, `sample_validated`, `approved`, `running`,
  `done`, `parked` or `abandoned`. Missing and future values stay visible with
  findings; neither is silently mapped to a known state.
- `mission_id`: a durable local Mission ID, not an ordinal.
- `prereg_path`, `results_paths`, `data_paths`: documentary references, separate
  from existing `results`, whose files are statistical JSONL inputs.
- `models`: exact declared model IDs, with `model_source`/`model_evidence` for
  qualification. A requested alias remains evidence text, not a resolved ID.
- `billing_route`: `api_credits`, `aws_bedrock`, `local` or `subscription`.
- `cap_usd`, `spend_usd`: optional finite nonnegative numbers; absent is unknown
  and explicit zero remains zero. Existing `caps` is unchanged.
- `spend_source`: `reported` or `estimate`, plus `spend_evidence`. A reported
  document is not an independently verified invoice.
- `owner_approval`: recorded `date`, exact `quote`, human `scope` and `source`.
  Unknown words remain blank; summaries are not fabricated quotations.
- `headline`, `criteria` (named requirement, verdict and evidence), general
  `evidence` and `status_source`. Administrative state and scientific verdicts
  remain separate: a completed validation can be `done` with failed criteria.
- `execution_phase`: optional explicit operation intent, `prepare`, `sample`
  or `full`. Missing intent does not turn ordinary Mission work into a study.

No importer infers status, route, exact models, approval or spend from a Mission
title, provider family, cap or existence of a file. No account settings, private
study data, provider logs or process census is needed for the ledger.

Validate empty/duplicate declaration names before filtering. Lifecycle-only
entries appear in the new ledger but are excluded from statistical index,
fleet pooling and reproducibility audits; do not invent metric/arms or a fake
scientific PASS for documentary entries. Statistical entries with lifecycle
metadata continue through their existing strict ingestion. Scientific
`ComputeProtocolHash` keeps exactly its existing Scripts+Results inputs;
changing administrative metadata must not invalidate a scientific protocol.

Manifest collection reads metadata only, deduplicates registered worktrees and
discloses partial source errors. It never follows evidence URLs or executes
regeneration commands. Missing/unsafe local evidence is a finding. Resolve
preregistration references only as contained regular project files; escaped
paths, directories and missing paths cannot qualify paid scheduling. Read
metadata within an explicit byte limit and disclose parse errors without
echoing source values. Unknown fields remain untouched because this unit adds
no general manifest writer. A future writer must lock/reload, preserve unknown
and unrelated TOML, and enforce a schema ceiling before read-modify-write.

## Nonblocking findings and spend

List/show and derived planning views report findings without blocking a run:
paid route without preregistration, paid route without recorded approval,
known spend at least 80% of a known cap, and done without result references.
Additional invalid/unknown metadata stays explicit. Failed scientific criteria
remain findings, not a new authorization regime. Never turn an unknown spend
into zero, or estimated spend into an actual bill.

A pure measurement helper accepts existing token usage, optional reported cost
and optional explicit pricing inputs. Prefer a supplied reported cost; otherwise
label a calculable amount `estimate`. Tokens without an applicable price remain
unknown. Claude CLI text output does not establish reported cost. This helper
does not read accounts, request prices or call providers.

## Compatible CLI and projections

`experiment --list` shows the cross-project lifecycle ledger: project/name,
status, spend versus cap, findings and next step. Keep the legacy statistical
summary available. JSON preserves the exact existing flat Index fields and
native-required Suite fields, adding the named `experiments` array and disclosed
source errors. Do not replace `suites` or put lifecycle rows into that array.

`experiment --show <name>` returns one exact unique name; `Project::name`
disambiguates equal names in different projects. No fuzzy selection. JSON is
an object with `experiment`; empty list arrays are `[]`, not null. Existing
`--name` statistical reports and `--fleet` pooling retain their contracts.
An explicit bad `--manifest` remains an error. Without an explicit manifest,
a global list outside a project may retain empty legacy fields and disclose
that no local statistical source exists while listing registered lifecycle
metadata. An explicit manifest is also a lifecycle source, without double
counting its registered repository alias.

Mission and board projections show linked experiment status and spend/cap;
Week adds a read-only `experiments` collection and collector error/timing data.
It does not convert studies into completed agent receipts. Campaign summaries
derive study status and known spend through exact Mission linkage and a unique
current Campaign ID. Keep unknown-spend counts beside totals, and distinguish
reported from estimated amounts. Missing/ambiguous associations are findings.
No Mission/Campaign status is automatically changed. Board reads never post
messages or notify anyone. Existing workspace scoping and read markers remain.

Theater storage is deliberately undecided: its future view can roll up these
Campaign/Mission links. No Theater store is created. Native Research editing
and presentation are a later Swift unit; existing clients safely ignore the
new fields. Backend card/rollup data does not imply those clients display it.

## Minimal operation admission

Only explicit sample/full intents participate. Before planning, resolve each
opted-in candidate's exact linked declaration and use its recorded cap for
cost sizing. A paid or unknown-route study missing usable preregistration or
recorded approval is refused with a named reason. Preparation and unrelated
Mission work remain unchanged. Refuse the whole affected plan rather than
dropping a blocked parent and accidentally admitting its dependent as an
out-of-batch dependency.

Retain only study identity and phase on persisted lanes, then reread canonical
declarations before `op start` schedules and before stage dispatch/resume.
Changed/missing intent requires replanning; manually added lanes cannot bypass
the current declared intent. Additive persisted fields require an operation
schema increment so older writers refuse to strip them. Existing owner-start,
kill, queue-before-spawn and dependency protections remain unchanged.

This is a recorded-prerequisite gate, not proof of an original human signature,
validated design, delivered model, actual billing route or enforced study cap.
Current operation budget display and lane binding do not implement aggregate
billing enforcement. Do not claim that storing cap/estimated cost repairs that
separate mechanism. No paid experiment is executed by this implementation or
its tests; use private fixtures and fake launchers only. The standing sample
validation and explicit owner go-ahead still govern any real run.

## Documentation-only backfill

Review named documents for frontend-design843, Benchmark160, the committee
audit validation, Managed Agents M4, ImpossibleBench LCB, VAKRA including its
separate local arm, Matrix592, honeypot2x2x2, sandbagging and loop/framing2x2.
Keep exact citations and unknown fields. Do not manufacture a study-specific
Mission ID from an umbrella Mission or convert historical aliases to today's
model IDs. Current coordinator running assignments remain separate from
documented observed execution until their owning documents land.

Preserve the frontend overall INERT/case3 HELPS distinction, Benchmark P1
NO-GO and corrected P4, audit control failure despite completion, Matrix design
approval versus gold NO-GO, retracted sandbagging headline, and narrowed
loop/framing interpretation. M4 reports $0.13/$1.20, but its budget control
reports $0.10 against $0.05 while condition(d)'s summary says no divergence.
Record that contradiction rather than certifying enforcement. The owning lane
is investigating it; no new study run is authorized here.

## Criteria and control order, written first

1. Run current compiled List/fleet with literal lifecycle-only TOML, including
   a duplicate-name opposite. Expected-before failure must be semantic, not a
   missing-type compile error. Preserve ordinary statistical fixtures, native
   flat Suite values and Scripts+Results hash behavior after the change.
2. Named tests per required finding: missing prereg/approval versus complete
   paid record; spend79 versus80 on cap100; done without versus with results.
   Nil versus explicit zero must differ. Observe omission RED through actual
   calls to the production finding/projection path, then matching GREEN.
3. Named JSON/CLI controls prove `experiments`/`experiment` object keys, arrays,
   unique/qualified/ambiguous selectors, explicit malformed manifest behavior,
   cross-project identity and harmless unknown/future metadata. Findings alone
   must not fail ordinary read commands. Lifecycle show must not ingest JSONL.
4. Real planning/start fake controls must distinguish a missing prerequisite
   from a complete paid intent: no scheduled/queued fake when refused, healthy
   opposite admitted. Remove only the admission call in a private contrast and
   require the unchanged refusal oracle RED. Test changed prerequisites after
   planning, dependent-parent refusal and preparation unaffected. No real runner.
5. Derived view tests cover Mission reorder, ambiguous Campaign, unknown and
   estimated spend, Week nil-collector compatibility and errors, board scope,
   and no post/read-marker mutation. Cap metadata is not an enforcement test.
6. Spend-helper tests distinguish supplied reported cost, explicit-rate estimate
   and unpriced/unknown tokens. Backfill checks assert documentary contradictions,
   empty unknowns and no invented approvals or IDs.
7. Run focused experiment, operation and command/e2e controls, normal hooks and
   documented CLI-reference/golden generators. Record every failed/invalid run.
   Coordinator owns full integration, product sign-off and landing; no full Go,
   native UI build, provider call, install or push in this lane.

Results and criterion verdicts will be appended after actual controls. This
design is not itself a passing gate or permission to scale any study.

## Actual evidence and verdicts (2026-10-15)

Controls used temporary support/HOME roots, explicit child umask 022, jobs 2 and
inert provider stubs. No study/provider call, native app, install, push or full
Go suite was launched by this lane. Exact commands, frozen source pins and
raw outputs are retained privately for coordinator review.

| Criterion | Actual outcome | Verdict / boundary |
|---|---|---|
| Compiled feature baseline | Documentary entries entered statistical suites; lifecycle JSON and show were absent. Duplicate-name opposites passed. | Qualified semantic RED before changes. |
| Required findings | Four omitted checks produced exactly four failures; restored checks passed. | PASS for all four named advisory guards. |
| Approval | Original OR admitted seven incomplete records; all four nonblank fields corrected the same controls. | PASS for recorded presence, not human authentication or scope matching. |
| Planning/views | Thirteen leaf failures demonstrated missing projections, paid-intent admission, cap sizing, stale start and parent-dependency behavior; absent/prepare passed. | Qualified RED; unchanged controls pass after wiring. |
| Actual caller | Omitting only opPlan's admission call admitted all three missing-prerequisite drafts. | Qualified caller-omission RED; exact caller restored and matching controls pass. |
| Metadata policy | Invalid caps and ordinary unregistered helper input initially acquired extra hard gates. | Convicted and fixed to advisory sizing fallback/ordinary behavior. |
| Identity and JSON | Explicit source identity diverged after rename; literal names shadowed qualified refs; NaN/Inf optional metadata broke legacy Suite JSON. | Convicted and corrected; native-required fields and scientific hashes preserved. |
| Focused race checks | Core 67 nodes, CLI/op/Week/help 95, complete operation package 42; zero failures/skips. | PASS within those packages/selectors, not full Go. |
| Real binary | Six e2e nodes passed: cross-project list, unknown/zero, metadata-only show with actual missing-input opposite, malformed refusals. | PASS; provider stubs never called. |
| Backfill | Eleven expected phase records failed before metadata;12 parent/subtest nodes passed after 10 new documentary rows plus same-row recovery enrichment. | PASS for documentation projection, not independent reanalysis or process observation. |
| CLI generation | Actual base/current man differs only on experiment; Markdown/golden generators succeeded; 33 final golden/help/parity/design nodes pass. | PASS for frozen CLI surface. |
| Reference boundary | New summaries match generated JSON; omitting one fails the real checker. Baseline/candidate both retain 20 unrelated summary errors; global review pins are also stale. | Owned delta qualifies; no overall quality/freshness PASS or broad restamp. |

A possible malformed-value echo was tested and NOT reproduced: existing list
and show refusals already hid the synthetic marker. No speculative privacy
fix was made. Actual failed candidate and omission runs remain in the packet.

Backfill reviewed documentation at immutable commit 8d5031e7; 20 cited document hashes
were independently verified. M4 keeps reported $0.13/$1.20 and its $0.10-versus-$0.05
control contradiction. LCB's latest review says parked/no new batch; review-only $0
cost is not a full-study total. VAKRA running/cap $6 remains coordinator assignment,
with actual spend/route/approval quote unknown; historical GPT-OSS is separate.
Matrix approval is design-only and gold remains NO-GO. Sandbagging's headline is
retracted, loop/framing is narrowed and honeypot denominator contradictions stay
visible. Missing model IDs, approvals and spend were not inferred from aliases,
caps, umbrella Missions or process state.

Coordinator full integration and product sign-off remain pending. Native Research
presentation, Theater storage, live billing enforcement, study design validation
and new paid execution remain outside this implementation.
