+++
tags  = ["research", "data-engineering", "reproducibility"]
stack = "python"
level = "intermediate"
+++
<!-- Starter: a data pipeline repo (a correct re-runnable DAG with validated data boundaries). -->
Build a DATA PIPELINE repository for **{{project}}** (`{{cwd}}`).

The brief from the user (the sources, the transforms, the outputs it feeds): {{input}}

The bar here is a CORRECT, RE-RUNNABLE DAG: every output declares its inputs,
so a partial rebuild is always correct, and every stage is idempotent -- run
it twice, get the same result. Data quality is validated at the boundaries,
not hoped for.

## Opinions that apply to this project type

- **A real DAG, not a script that runs top to bottom.** Use a build tool that
  tracks input->output dependencies (Snakemake / DVC stages / a Makefile with
  honest prerequisites / Prefect / dagster), so changing one raw input
  rebuilds exactly what depends on it and nothing more.
- **Idempotent, re-runnable stages.** Re-running a stage with the same inputs
  produces the same output (no appends-on-rerun, no "it only works on a clean
  checkout"). A stage that isn't idempotent is a bug.
- **Immutable raw, derived everything-else.** `data/raw/` is READ-ONLY and
  never written by the pipeline; `interim/` and `processed/` are fully
  regenerable and safe to delete. No data file is hand-edited in place.
- **Validate at every boundary.** Assert the schema/types/ranges/nullability
  of data entering and leaving each stage (pandera / Great Expectations / an
  explicit check), and FAIL LOUD on drift -- a silent schema change corrupting
  downstream results is the failure mode this whole repo exists to prevent.
- **Cacheable + incremental.** Don't recompute an unchanged stage; the DAG
  tool's up-to-date check is the point. A full rebuild must still be one
  command and must reproduce the same outputs.
- **Provenance + lineage documented.** Each source dataset's origin, license,
  access date, and owner in `DATA.md`; the transform graph is legible (the DAG
  tool renders it, or a diagram in the README).
- **Config-driven, no absolute paths.** Paths, credentials (via env), and
  parameters live in config; `/Users/you/...` never appears in a stage.
- **Partial failure is recoverable.** A stage that dies mid-run leaves no
  half-written output the next run mistakes for complete (write to a temp path
  then atomic-rename, or let the DAG tool own atomicity).

## The Commandem quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go.
- Pre-commit hooks from day one: formatter + linter + `nbstripout` + the tests.
- A real test suite: unit tests on each transform with tiny fixtures, plus a
  tiny end-to-end run of the whole DAG on sample data in CI, so a broken stage
  fails loudly before it touches real data.
- A pinned environment (lockfile + interpreter version); a stranger recreates
  it exactly.
- A `.gitignore` covering `data/` payloads, cache/, build output, and env
  files -- commit the pipeline + configs, track data with DVC / git-annex / a
  documented fetch, never the gigabytes.
- **Never commit a secret, a credential, or raw human-subjects / PII data**;
  use env vars + `.env.example`, and scan the tree + git history before the
  first push.
- A README written for a stranger: the sources, the DAG (what feeds what), how
  to run the whole pipeline (the one command), how to run one stage, and how
  the data-quality checks work.
- Prefer the platform: stdlib + the established data stack; pin and justify
  every extra dependency.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
