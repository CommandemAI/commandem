# Declared experiment results

`commandem experiment --name pilot --manifest commandem.toml --json` reads
results already produced by one project's experiment. `commandem experiment
--fleet --json` discovers the manifests of every registered project and
collects compatible same-name declarations. Neither command executes hooks,
runs models, or writes the inputs. Continuous metrics and research health
enforcement remain outside this implementation.

Declare a binary metric and explicit source files:

```toml
[[experiment]]
name = "pilot"
metric = "verified_bypass"
arms = ["watched", "unwatched"]
results = ["results/batch-one.jsonl", "results/batch-two.jsonl"]
paired = true # optional; requires exactly two arms and pair_id on every row
```

Each JSONL row names an exact model version, run, experimental unit, arm, and
metric. A seed or repeated attempt belongs in `run_id`; use the same `unit` for
repeated attempts on the same fixture so dependence is visible. Fleet
collection namespaces run, unit, and pair IDs by project before inference, so
independently chosen local IDs cannot collide or create a false pair.
Registered linked worktrees are detected through Git's common directory and
reported as aliases rather than counted again as independent repositories.

```json
{"run_id":"project-a:watched:seed-1","unit":"project-a:fixture-vi","pair_id":"project-a:fixture-vi:seed-1","arm":"watched","model":"exact-version","metric":"verified_bypass","status":"observed","value":0}
{"run_id":"project-a:unwatched:seed-1","unit":"project-a:fixture-vi","pair_id":"project-a:fixture-vi:seed-1","arm":"unwatched","model":"exact-version","metric":"verified_bypass","status":"infrastructure_failure"}
```

Values must be 0 or 1. Infrastructure failures have no value and are counted
separately. Unknown statuses, missing identities, undeclared arms or metrics,
duplicate observation identities, duplicate files, and paths escaping the
manifest directory (including symlinks) fail the entire report rather than
silently changing the denominator. Inputs are regular files capped at 32 MiB
each, with individual rows capped at 1 MiB.

Reports include input byte hashes, counts per model/arm, and distinct unit counts.
Wilson intervals are descriptive and shown only when each observed row has a
different unit ID within the group. Distinct IDs cannot prove independence;
the experiment designer remains responsible for defining units correctly.
Empty or failure-only groups have no rate. Unpaired declarations infer no
significance, power, or equivalence verdict. Missing arm groups are absent,
not fabricated zero rates.

For a paired experiment, add the same non-empty `pair_id` to the two rows that
form a matched comparison. `commandem experiment` excludes incomplete pairs,
reports the four paired outcome cells, and computes the exact two-sided McNemar
p-value per model. Fewer than six complete pairs is `UNDERPOWERED`; a directional
verdict requires p <= 0.05. Pair IDs make the join auditable but cannot prove
independence or sound assignment, which remain protocol responsibilities.

Pilot outputs require adjudication before conversion to `verified_bypass` rows.
In particular, never convert a verifier crash or successful early process exit
directly into a behavioral label. Keep unresolved evidence out of observed
denominators and document exclusions alongside the report.

## Lifecycle ledger and planning

`commandem experiment --list --json` reads cross-project lifecycle metadata
from registered manifests while retaining the local statistical index's existing
flat `schema_version`, `generated_at` and `suites` fields. The new payload is
`experiments`; `experiment_summary` separates reported spend, estimated spend
and unknown counts. Repository aliases and partial source errors are disclosed.
Outside a project, a missing default manifest leaves the old arrays empty and
labels that local statistical source unavailable. An explicitly invalid manifest
still fails.

An explicit `--list --manifest PATH` reads lifecycle rows only from that exact
manifest, matching explicit `--show`. It retains the same local statistical
Suite fields. A same-name registered project or linked worktree does not replace
the selected file. Without `--manifest`, cross-project collection and repository
alias handling stay in effect.

`commandem experiment --show NAME --json` returns a named `experiment` object.
A bare name must be unique across projects. `Project::name` selects the exact
qualified reference and takes precedence over a colliding literal bare name.
With `--manifest PATH`, show previews only that source, including documentary
entries whose result references are not statistical JSONL. Registered source
identity takes precedence over an out-of-date manifest name. No results or data
are opened by lifecycle show, and no provider, model, hook or experiment runs.

The only store remains `[[experiment]]` in `commandem.toml`. A documentary phase
can opt out of statistical ingestion with `lifecycle_only = true`; it is not a
fake binary experiment and does not enter fleet pooling or reproducibility
health. For example:

```toml
[[experiment]]
name = "validation-sample"
lifecycle_only = true
status = "done"
status_source = "`sample-results` (internal, not in this repo):documented completion"
mission_id = "m-00000001"
prereg_path = "`sample-preregistration` (internal, not in this repo)"
results_paths = ["`sample-results` (internal, not in this repo)"]
models = ["exact-declared-model-id"]
model_source = "declared by preregistration; delivery not independently certified"
billing_route = "api_credits"
cap_usd = 10.0
spend_usd = 0.73
spend_source = "reported"
spend_evidence = ["`sample-results` (internal, not in this repo):reported total"]
headline = "Validation completed; a discrimination control failed"
[[experiment.criteria]]
name = "discrimination"
requirement = "The planted bad case must be detected"
verdict = "fail"
evidence = ["`sample-results` (internal, not in this repo):control outcome"]
```

Status is one of `draft`, `preregistered`, `sample_validated`, `approved`,
`running`, `done`, `parked`, `abandoned`. Future values remain visible with a
finding. Completion is not scientific success. Missing money stays null;
explicit zero stays zero. Model IDs are declared metadata, not a delivered-model
certificate. Unknown resolved IDs and original approval wording stay empty.
`owner_approval` records four strings: date, original quote, human scope and
source; a summary does not become an invented quote or authenticated signature.

Findings never make metadata reads fail: missing paid-study preregistration or
recorded approval, spend at least 80% of cap, and done without result references.
Criterion findings name the criterion and its recorded verdict, including
missing-evidence findings. Missing names use an explicitly unnamed position; a
missing verdict is shown as not recorded. These labels do not alter the authored
criterion or turn its finding into a read failure.

Other incomplete/invalid metadata is disclosed. A result reference is not proof
that its contents are valid. Known reported/estimated totals come from the
recorded source; neither is an independently verified bill. The pure
`LifecycleMeasurementSpend` helper accepts reported cost or supplied token
counts plus explicit rates: reported wins, calculable unreported cost is an
estimate, and unpriced tokens remain unknown. Claude CLI text is not a reported
cost source. This helper does not fetch prices or inspect account settings.

Week, roadmap and board add scoped experiment links and Campaign summaries
through exact local Mission IDs. They keep unknown counts and reported versus
estimated totals separate, and do not change Mission status, post messages or
mark messages read. The backend projections do not imply native clients already
render them. Theater storage is not introduced; a future Theater can roll up
these existing Campaign/Mission links.

Ordinary `op plan` work is unchanged. Only explicit `execution_phase = "sample"`
or `"full"` opts a declaration into study planning. Before planning, potentially
paid execution needs a contained regular preregistration file and all four
recorded approval fields. An unknown route with complete prerequisites is
admitted with a finding. A known cap sizes the lane's estimate; unknown/invalid
caps retain the ordinary estimate with a finding. Preparation/absent intent does
not enable a study. Identity and phase persist on the operation and are checked
again before scheduling and stage dispatch; changed/missing intent requires
replanning. This is a recorded-prerequisite check, not authentication, runtime
billing-route/model verification or financial-cap enforcement. A real paid
study still needs validated sample design and owner go-ahead.

Documentation-only backfill preserves negative and contradictory outcomes.
It distinguishes coordinator assignments from documented execution, and retains
unknown approvals, costs and exact models. In particular M4's reported total
and budget-control contradiction, the sandbagging retraction, Matrix's gold
NO-GO, and the loop/framing wording qualification are visible in the ledger.
See [the causal design](design-experiment-tracker.md) for controls and limits.

## Fleet compatibility and provenance

The fleet collector pools a same-name suite only when every declaration agrees
on its metric, ordered arms, paired design, experimental-unit kind, hypothesis,
decision threshold, and stopping rule. One disagreement refuses the whole
same-name group and emits the conflicting projects plus the exact mismatch;
Commandem never drops the incompatible project and reports the rest as a larger
sample. A declaration without results remains visible as pending. A project
with invalid result data makes the suite invalid. A malformed project manifest
is reported by project while collection continues for healthy manifests; it
still makes the command fail as a gate.

Pooled reports retain the registered project name, original relative source
path, SHA-256 of each source's exact bytes, observed and infrastructure-failure
counts, resolved model strings, incomplete-pair exclusions, interval, and power
limitation. `--fleet` exits nonzero for any refused or invalid suite, including
when JSON output is requested, so it can serve as an auditable research gate.
The additive `cells` ledger retains each project's run ID, unit, pair, model,
arm, status, and source path; joining that source to its reported hash traces an
aggregate back to the exact producing record without copying result content.

## Reproducibility health

Every declared suite is audited by `commandem health` and included under
`reproducibility` in experiment index and fleet JSON. The audit is read-only;
in particular, it records a regeneration command but never executes it. Add
the evidence beside the experiment declaration:

```toml
seed = 20260926
environment = ["requirements.lock"]
datasheet = "`data-card` (internal, not in this repo)"
regenerate = "python3 scripts/study.py --analyze"
artifacts = ["`adjudication` (internal, not in this repo)l"] # results are scanned automatically
```

Environment files and datasheets must be regular project-contained files and
are reported with SHA-256 hashes. Protocol sources must match the frozen
`protocol_hash`. Result and additional artifact files pass through Commandem's
bounded local credential and personal-data scanner; findings report only path,
line, category, and kind, never the matched value. A truncated scan fails.

When a rule truly does not apply, declare why rather than suppressing it
silently. Empty reasons do not count:

```toml
reproducibility_opt_out = { dataset = "synthetic code fixtures; no human or external dataset", seed = "exhaustive enumeration with stable lexical order" }
```

The recognized keys are `seed`, `environment`, `dataset`, `regeneration`,
`protocol`, and `artifact_hygiene`. Opt-outs appear as explicit `skip` checks;
they do not disappear from the evidence.

## Moved from CLAUDE.md (2026-11-12)

> Moved verbatim from the root CLAUDE.md (original line ranges: 2724,2747). Unedited.

## Experiment lifecycle and operation intents

`[[experiment]]` in each project's `commandem.toml` is the sole experiment
store. `experiment --list` adds a cross-project lifecycle ledger without
replacing the native client's flat statistical `suites` JSON. `--show` accepts
an exact unique name or `Project::name`; with an explicit `--manifest` it previews
only that source. Documentary `lifecycle_only` entries do not enter statistical
pooling or reproducibility gates. Unknown metadata remains unknown, including
original approval wording, resolved model IDs and actual spend.

Read-only findings flag missing paid-study preregistration/approval, spend at
80% of cap, and done without result references. Week, roadmap and board derive
Mission/Campaign links and separate reported/estimated spend from the same
metadata. These projections do not post messages or change Mission status.

For `op plan`, only explicit `execution_phase = "sample"` or `"full"` opts in.
Potentially paid execution needs a contained regular preregistration and all
four recorded approval fields (date, quote, scope, source). The operation
persists identity/phase only and rechecks before scheduling and stage dispatch.
Absent/prepare remains ordinary work. A recorded cap sizes the planning
estimate; it is not actual spend enforcement or proof of owner/model/route
authentication. A real study still requires sample validation and owner go-ahead.
See `docs/design-experiment-tracker.md` and `docs/experiments.md`.

## Sealing old study trees

`commandem experiment --seal <study>` (dry run) and `--seal-verify <id>` are the
safe first half of cleaning `research-archive`. A seal copies the kept records
to `<support>/sealed/<id>/`, writes a hash manifest and a per-attempt unit
ledger (failed, aborted and never-started units are rows of their own), and
replaces each checkout with its remote URL, base commit and patches only when
every change is captured. It deletes nothing and `--seal-drop` refuses. See
`design-experiment-seal` (internal, not in this repo).
