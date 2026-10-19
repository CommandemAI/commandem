---
mission_id: m-ad137ec2
---

# Explicit schedule-rule draft export

Bounded child t-770357b8, within still-open T1 `t-facb3efd`. Existing T3
`t-ce5f714b` is already done. This adds a consumer, not another renderer or a
claim that hosted scheduling or agent-definition adoption is complete.

## Trigger and observed mechanism

Source inventory found production `RenderSchedule` and its tests, but no
production caller. Existing `agents --export` only admitted Managed definitions
and the separate outcome-gate draft. On clean `5ce6d9f9`, private test-only
C0 controls passed naturally (Go0/38.545s, two tests/two packages): persisted
healthy definition, independently expected one-rule TOML, actual `triggers.Config`
decode, a second explicitly test-owned `triggers.Load` copy, typed nonstage and
raw-loader opposites, and real local compile preview with applied=false and no
Files. Full owned synthetic fixture inventories remained unchanged.

C1 separately consumed that exact closed C0 receipt, repeated its controls and
observed the exact current unsupported-target refusal in real Cobra and binary.
It passed naturally (Go0/5.657s, two tests/two packages). This is optional-target
absence characterization, not a regression RED. No future helper or target
registration was mounted during either phase. Independent raw review verified
all 5,151 source pins, clean HEAD/status, waited children and empty original
groups without signals. No continuous-source, all-descendant or machine-quiet
claim follows from those observations.

Criteria were written privately first (preregistration SHA256
35edb4788a1154b2352f532fb1295645324126ed880c049a1b5b28801f261f5e). The prospective implementation and tests remained private until these
baseline phases and independent source reviews completed.

## Bounded contract

```
commandem agents PROJECT --export SLUG --to schedule-rule [--json]
```

Read the selected local definition through the existing resolver/store and use
the unchanged stage-only renderer. JSON is one named `schedule_rule_draft`
object with exactly eleven fields: schema_version, slug, project, schedule_mode,
toml, status, installed, armed, readiness, limits and next_step. TOML is the sole
rule representation. Status is `unreviewed_draft_not_written`; installed, armed
and readiness are `NOT_CHECKED`. Text carries the same disclosures. Task/profile
metadata may be sensitive; this is explicit local stdout, not outbound consent.

Existing trigger matching uses case-insensitive project-name SUBSTRINGS. Its
profile/task fields do not bind execution to this definition. The renderer's
`disabled=false` default means manually saving a rule can activate existing
processing. This handler does not save, install, arm, enqueue, run, inspect live
trigger state or contact a provider. No adoption, permission, model-availability
or hosted-scheduling readiness is inferred. Ordinary CLI startup still applies;
fixture preservation is not a whole-process no-write guarantee. Loader bounds
and races remain inherited; no new hostile-filesystem or elapsed-time guarantee.

Select only an explicitly changed export with exact target `schedule-rule`,
after existing findings/template/outcome-gate ownership and before compile or
other effectful modes. Presence-based admission permits only export/to/json;
false/empty unrelated flags still refuse before lookup/load. Require one project
operand and a usable export name. The new transform refuses future definition
versions before interpretation. Existing store, renderer, compilers, schemas,
templates, trigger implementation and shared resolver are unchanged.

## Frozen criteria and qualification

| Criterion | Required evidence | Verdict |
|---|---|---|
| C0 | Persist/load, independent render, real Config/second Load, typed/raw opposite and artifact-free actual compile. | PASS, two real surfaces. |
| C1 | Exact current unsupported target after actual same-source C0. | PASS absence characterization, not regression RED. |
| C2 | Typed helper and actual Cobra/binary output decode to independent one-rule expectations and the actual trigger parser. | PASS initial focused run; actual-output consumers and independent base-output hash. |
| C3 | Missing/invalid/nil/future/nonstage inputs refuse without partial draft. Distinguish existing loader from new transform. | PASS initial focused run; source-delivery and refusal controls. |
| C4 | Actual Changed flags, earlier selector ownership, operand/startup and full selected owned-tree/no-provider witnesses. | PASS bounded focused sample; 29 Cobra and 30 binary Changed-selector cases. |
| C5 | Remove ONLY new selector; mixed valid compile(local,apply=false) reaches actual compile0/no Files instead of early refusal, and the ownership consumer fails specifically. Zero artifacts in both arms. | PASS discrimination, independently graded: exactly two named consumer failures; exact restoration verified. |
| C6 | Promote ONLY new trust-state projection; actual output first proves healthy TOML, then fails specifically for trust promotion. | PASS discrimination: exactly two named public-consumer failures, independently graded; exact restoration verified. |
| C7 | Exact restoration, focused normal/race, scoped vet/build, required generated help/reference and normal commit/land. | Restored normal/race, scoped checks and final surface guards PASS; normal integration pending. |

Initial candidate qualification closed naturally (Go0/66.598s): 375 passing
nodes, 353 leaves and exactly 57 selected top tests across the four intended
packages, with no skips or duplicate terminals. Independent raw review matched
all raw run/terminal identities, package identities and both saved source
snapshots to the original good 5,156-pin freeze. It verified 142 command records
and 111 healthy-fixture delivery records. Independently reconstructing the
frozen base JSON output yielded SHA256
`ffc0cd881fc026f13b02986c0e1b6def5fade649c07cd97cb159651ae4492f26`,
matching all six base JSON invocations. Variant fixtures use separate independent
rule expectations even when their command arguments are identical.

For C5, removing only the new three-line early selector changed the mixed
export/compile command from the intended exit2 refusal to the existing local
compile preview's exit0. In each real surface, the ordinary preview control and
the misrouted mixed command had identical stdout hashes and empty stderr. The
unchanged consumer decoded the actual named compile payload, required explicit
applied=false, the expected slug, exactly one local target and zero Files, and
checked the full owned tree/provider sentinels before emitting
`SCHEDULE_RULE_MISROUTED_TO_COMPILE_778`. The run closed naturally
(Go1/42.165s) with exactly those two test failures and two package failures.
All other 5,155 pins were unchanged. Root restoration receipts record exact
restoration of the selector source and original good freeze.

These command records contain hashes, not literal compile JSON. Actual compile
shape and zero-File consumption are witnessed by the pinned test assertions
before the specific failure marker; the raw-log classifier did not independently
reparse a retained compile payload. This demonstrates discrimination of this
precise selector omission with the reviewed safe local-preview command. It does
not justify apply=true, a writing engine, cleanup after writes, or a claim about
all possible mutations or processes.

C6 changed only the new status literal from `unreviewed_draft_not_written` to
`installed`. Both actual public consumers first decoded the healthy expected
TOML, then failed with `SCHEDULE_RULE_TRUST_PROMOTION_778`. The run closed
naturally (Go1/31.728s) with exactly two test failures and two package failures;
all other 5,155 pins were unchanged and exact good bytes were restored. The
reviewed controller consumed the closed C5 grade and rehashed its five evidence
receipts before C6 mutation. Independent raw review qualified both calibrations.
The CLI consumers check trust fields after healthy TOML, including absent or
wrong-typed fields; the typed helper has a separate earlier shape assertion.
The measured mutation was the chosen status promotion, not a generic omission.

After both exact restorations, all 375 nodes and 57 selected top tests passed
naturally in normal (20.764s) and race (69.932s) runs across all four packages,
without skips. Full literal terminal maps match the initial run. Race detection
covers the Go test processes; the E2E consumers build an ordinary non-race CLI.
Scoped vet (7.885s), private CLI build (3.960s), all 29 golden nodes (3.673s)
and documented `make cli-docs` generation (11.548s) passed. Generation changed
exactly two agents flag-usage lines in help_agents.txt and two corresponding
reference rows. All other goldens and gallery reference bytes are unchanged.
Final surface guards passed naturally (Go0/8.627s): 48 passing nodes and all
17 selected top-level guards, with no skips. They include actual real-binary
`man --json` typed equality with the unchanged gallery reference, non-update
golden checks and the stable design-Mission binding.
No timing-performance conclusion follows from elapsed times.

## Retained instrument and review observations

Private review corrected the new binary test's empty findings-selector expected
diagnostic to the established main wrapper. Direct Cobra has a different earlier
ownership path; a separate stdin selector covers the wrapper's unsupported-flag
opposite. No production startup behavior was changed. The public agents Short
summary stays unchanged; only the two relevant flag usages need generation.

A supplemental baseline raw-log checker initially assumed a complete long
COMMAND record appeared in one JSONL Output event. That assertion failed, but
the following shell command still launched C1. C1's reviewed controller itself
required and consumed the closed identical-source C0 receipt before launch.
Joining same-test Output chunks recovered the baseline command records, which
retain literal quoted stdout. Independent re-decoding verified two actual named
compile payloads in each baseline phase: expected slug, explicit applied=false,
one local target and no Files. This literal baseline payload evidence is separate
from the later matching/calibration command logs, which retain output hashes. The sequencing lapse remains recorded; no prelaunch release
was retrofitted, no baseline was relabelled or replayed, and dependent operations
now use checked structured orchestration.

The first supplementary C5 classifier assertion also failed: it expected a bare
hex digest where the unchanged command helper logs the canonical `sha256:`
prefix. The parser was corrected to require that exact prefix and capture the
same 64 hex characters. The same unchanged raw receipt then qualified; runtime,
source, test fixtures and results were not replayed or relabelled. Exact source
restoration had already completed before this classifier failure; C6 was not
launched before the correction. This was an instrument-parser defect, separate
from the two intended selector-omission failures.

Private evidence is retained under `cm-m778-schedule-rule-export-20261018` and
the original preregistration packet. The receipts support only the bounded outcomes above. Normal commit/land remain pending their own actual receipts. No provider spend, full repository
test suite, native UI, installation, restart, push or publication is in scope.
