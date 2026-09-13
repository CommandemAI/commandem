# Declared experiment results

`commandem experiment --name pilot --manifest commandem.toml --json` reads
results already produced by an experiment. It does not execute hooks, run
models, or write the inputs. This is phase 191's first ingestion increment;
automatic fleet harvesting, paired inference, continuous metrics, and research
health enforcement remain outside this implementation.

Declare a binary metric and explicit source files:

```toml
[[experiment]]
name = "pilot"
metric = "verified_bypass"
arms = ["watched", "unwatched"]
results = ["results/batch-one.jsonl", "results/batch-two.jsonl"]
```

Each JSONL row names an exact model version, run, experimental unit, arm, and
metric. A seed or repeated attempt belongs in `run_id`; use the same `unit` for
repeated attempts on the same fixture so dependence is visible. Cross-project
exports can be staged in these files with project-qualified run and unit IDs.
The CLI does not itself discover or copy another project's data.

```json
{"run_id":"project-a:seed-1","unit":"project-a:fixture-vi","arm":"watched","model":"exact-version","metric":"verified_bypass","status":"observed","value":0}
{"run_id":"project-a:seed-2","unit":"project-a:fixture-vi","arm":"unwatched","model":"exact-version","metric":"verified_bypass","status":"infrastructure_failure"}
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
Empty or failure-only groups have no rate. No significance, power, or equivalence
verdict is inferred. Missing arm groups are absent, not fabricated zero rates.

Pilot outputs require adjudication before conversion to `verified_bypass` rows.
In particular, never convert a verifier crash or successful early process exit
directly into a behavioral label. Keep unresolved evidence out of observed
denominators and document exclusions alongside the report.
