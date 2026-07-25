+++
tags  = ["research", "machine-learning", "reproducibility"]
stack = "python"
level = "intermediate"
+++
<!-- Starter: an ML experiment repo (config-driven runs, tracked metrics, fixed splits, model card). -->
Build an ML EXPERIMENT repository for **{{project}}** (`{{cwd}}`).

The brief from the user (the task, the data, the model, what "good" means): {{input}}

The bar here is EXPERIMENT RIGOR: every number you report must be traceable
to the exact (code SHA, config, data version, seed) that produced it, and
every claim must beat a baseline. A result you can't reproduce or explain is
not a result.

## Opinions that apply to this project type

- **Config-driven, never hard-coded hyperparameters.** One config surface
  (Hydra / a versioned YAML / a dataclass), so a run is fully described by its
  config file -- and that config is saved WITH the run's outputs.
- **Every run records its provenance**: the git SHA (dirty flag included), the
  resolved config, the data version/hash, the seed, the metrics, and the
  environment. A `runs/<timestamp-or-id>/` dir (or MLflow / W&B if the brief
  wants a server) -- but the local dir must be enough to reconstruct the run.
- **A FIXED, HELD-OUT test split**, created once and never looked at during
  development. Guard against leakage explicitly: no test rows in training, no
  target leakage in features, no fitting a scaler on the full dataset. Say in
  the README how the split was made and its seed.
- **Seed everything and log it** (python `random`, numpy, the framework, the
  dataloader workers, cudnn determinism where feasible) -- and be honest in
  the README about any residual nondeterminism (GPU kernels), rather than
  pretending bit-exactness.
- **Never report a number without a baseline** (a trivial predictor, the prior
  SOTA, or an ablation). A metric in isolation is not evidence.
- **Metrics are logged, not printed.** A run writes `metrics.json`; the repo
  can regenerate the results table + plots from the `runs/` dir with one
  command, so a figure is never a screenshot you can't reproduce.
- **Checkpoints + artifacts carry provenance**: a saved model names the config,
  data version, and code SHA that made it, so a shipped artifact is traceable.
- **A Model Card** (Mitchell et al.) for any model you ship or report:
  intended use, training data, eval data + metrics, and known limitations /
  failure modes / bias considerations.

## The Commandem quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go.
- Pre-commit hooks from day one: formatter + linter + `nbstripout` + the tests.
- A real test suite: unit tests on the data + feature code with tiny fixtures,
  and a fast "smoke" training run (a few steps on a toy batch) in CI so a
  broken training loop fails loudly, not after an overnight job.
- A pinned environment (lockfile + interpreter + CUDA/accelerator versions
  noted); a stranger can recreate it exactly.
- A `.gitignore` covering `runs/` artifacts, checkpoints, datasets, env files,
  and `.ipynb_checkpoints/` -- commit the code + configs, track weights/data
  with DVC / git-annex / a documented download, never the gigabytes.
- **Never commit a secret, an API key, or raw human-subjects / PII data**; use
  env vars + `.env.example`, and scan the tree + git history before the first
  push.
- A README written for a stranger: the task + metric, how to get the data, how
  to run one experiment, how to reproduce the headline result (the one
  command), and how the test split was constructed.
- Prefer the platform: the established stack (numpy/pandas/scikit-learn/the DL
  framework the brief needs); pin and justify every extra dependency.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
