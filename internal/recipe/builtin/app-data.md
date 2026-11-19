+++
title   = "Data / ML Pipeline"
tags  = ["data", "ml", "pipeline"]
stack = "python"
level = "intermediate"
+++
<!-- Starter: a data / ML pipeline (reproducible, inspectable, honest). -->
Build a DATA or ML PIPELINE for **{{project}}** (`{{cwd}}`).

The brief from the user (the question, the data, the output): {{input}}

## Opinions that apply to this project type
- REPRODUCIBILITY is the quality bar here, not accuracy. A result nobody
  can regenerate is not a result. Pin the environment, set and record every
  seed, and make the whole pipeline runnable with one command from raw
  input to final artifact.
- Raw data is immutable and never edited in place. Every transform is code
  that runs from raw to derived, so the derived data can always be thrown
  away and rebuilt.
- Notebooks are for exploration, not for pipelines. Anything load-bearing
  moves into a module with tests; a notebook that must be run top-to-bottom
  in the right order is a bug waiting for a deadline.
- Write a datasheet for each dataset: where it came from, license, consent,
  known biases, and what it must NOT be used for. Do this before modeling,
  while the answers are still cheap to find.
- Guard PII and leakage explicitly: split before you fit anything, never
  fit a scaler on the full set, and check that no identifier or
  target-derived feature has crossed the split.

## The Commandem quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go,
  never one mega-commit at the end.
- Pre-commit hooks from the start: formatter + linter + the test suite.
- A real test suite that runs locally with one command (document it in the
  README); "it compiles" is not a test.
- A `.gitignore` covering build output, env files, and editor litter BEFORE
  the first commit; never commit a secret or an API key (use env vars and
  ship a `.env.example`).
- A README with: what this is, how to run it, how to test it, how to deploy
  it -- written for a stranger.

## Quality bar for this project type
- A baseline first, however dumb (majority class, last value, linear).
  A model that cannot beat it is not ready to be discussed.
- Report uncertainty, not a single number: intervals or variance across
  seeds. One accuracy figure from one run says almost nothing.
- Tests for the data layer -- schema, ranges, null rates, split integrity.
  Silent data corruption outlasts every model you will train on it.
- Deterministic checks over eyeballing: assert the metric, do not print it
  and squint at it.
- README documenting: how to fetch the data, how to run the pipeline, how
  long it takes, and what the current numbers are with the commit that
  produced them.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
