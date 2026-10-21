+++
title   = "Reproducible Research Repo"
tags    = ["research", "reproducibility", "data-science"]
stack   = "python"
level   = "intermediate"
version = "1.0.0"
+++
<!-- Starter: a reproducible research repo (pinned env, seeded, datasheet, regenerable results). -->
Build a REPRODUCIBLE RESEARCH repository for **{{project}}** (`{{cwd}}`).

The brief from the user (the research question, the data, the methods): {{input}}

The bar here is REPRODUCIBILITY, not a11y or Lighthouse: a stranger (a
reviewer, a future you, a co-author) should be able to clone this repo and
regenerate every figure and number in one command, from raw data, on a fresh
machine. Optimize for that.

## Opinions that apply to this project type

- **Pinned environment, no "works on my machine".** Ship an exact lockfile
  (`uv.lock` / `requirements.txt` with hashes / `environment.yml` with pins /
  `renv.lock`), plus the interpreter version. A bare `pip install pandas` is a
  future irreproducibility bug.
- **One command regenerates everything.** A `Makefile` (or `justfile`) with a
  `make all` (or `make reproduce`) target that runs the pipeline raw -> results
  end to end. Intermediate artifacts are derived, never hand-edited.
- **Seed every source of randomness**, wired through one config value
  (numpy / torch / python `random` / the framework), and record it. A result
  that changes run to run is not yet a result.
- **Immutable data layout**: `data/raw/` is READ-ONLY (never written by code),
  then `data/interim/` and `data/processed/` are regenerable. No data file is
  hand-edited in place.
- **No hard-coded absolute paths.** Paths come from a config or are relative to
  the repo root; `/Users/you/...` never appears in code or a notebook.
- **Notebooks are for exploration, scripts are the pipeline.** Either clear
  notebook outputs on commit (an `nbstripout` pre-commit hook) or pair each
  notebook with a plain `.py` (jupytext) that the pipeline actually calls. A
  committed notebook with stale outputs is a reproducibility trap.
- **Test the DATA TRANSFORMS, not just the model**: a unit test on the cleaning
  / feature / merge steps with a tiny fixture, so a silent schema drift fails
  loudly instead of skewing a result.
- **Provenance is documented, not implied**: a `DATA.md` (where each dataset
  came from, license, access date, any consent/IRB constraints) and, for a
  dataset you publish, a **Datasheet for Datasets** (Gebru et al.). For a model
  you ship, a **Model Card** (Mitchell et al.).
- **Cite yourself**: a `CITATION.cff` and a `LICENSE` chosen deliberately
  (data and code licenses can differ).

## The Commandem quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go,
  never one mega-commit at the end.
- Pre-commit hooks from the start: formatter + linter + `nbstripout` (so a
  notebook can't commit its outputs) + the test suite.
- A real test suite that runs locally with one command (document it in the
  README); "the notebook ran top to bottom" is not a test.
- A `.gitignore` covering `data/` payloads (commit the pipeline, not the
  gigabytes -- track raw data with DVC / git-annex / a documented download
  step), build output, env files, and `.ipynb_checkpoints/` BEFORE the first
  commit.
- **Never commit a secret, an API key, or raw human-subjects / PII data.**
  Use env vars + a `.env.example`; before the first push, scan the working
  tree AND git history for leaked credentials or PII (a `a private project`-style
  pass) -- a research repo that goes public is the classic leak vector.
- A README written for a stranger: what the question is, how to get the data,
  how to reproduce results from scratch (the one command), how to run the
  tests, and what each `data/` and `src/` directory holds.
- Prefer the platform: stdlib + the established scientific stack (numpy /
  pandas / scikit-learn / the framework the brief needs); every extra
  dependency is a reproducibility liability, so pin it and justify it.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
