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
datasheet = "docs/data-card.md"
regenerate = "python3 scripts/study.py --analyze"
artifacts = ["docs/adjudication.jsonl"] # results are scanned automatically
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
