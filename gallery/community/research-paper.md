+++
tags  = ["research", "reproducibility", "reproduction"]
stack = "python"
level = "advanced"
+++
<!-- Starter: reproduce a published paper claim-by-claim, honestly reporting what matches and what doesn't. -->
Build a PAPER-REPRODUCTION repository for **{{project}}** (`{{cwd}}`).

The brief from the user (the paper, its code/data if any, which results to reproduce): {{input}}

The bar here is CLAIM-BY-CLAIM VERIFICATION against the published record. The
goal is NOT to make the numbers match -- it is to find out, honestly, which
ones do. A faithful "we could not reproduce Table 3, here is exactly what we
tried and got" is a successful reproduction; a suspiciously perfect match you
can't explain is a failed one.

## Opinions that apply to this project type

- **Start from the claims, not the code.** Enumerate the specific
  tables/figures/numbers you intend to reproduce in a `CLAIMS.md`: for each,
  the paper's reported value, the script that regenerates your value, the
  value you got, and a match / mismatch / partial verdict with tolerance.
  This table IS the deliverable.
- **Name the terminology honestly** (ACM sense): REPRODUCE = the authors' own
  artifact (their code, their data) yields their result; REPLICATE = your
  independent implementation / new data yields it. Say which you are doing per
  claim -- they are different evidentiary strengths.
- **Pin the paper's stated environment** and record every deviation you were
  forced to make (a version they didn't specify, a dependency that no longer
  installs). Undocumented environment drift is the #1 silent reproduction
  failure.
- **Where the paper is silent, document your assumption at the decision
  point** -- a comment + a line in `CLAIMS.md`, not a buried default. Most
  reproduction gaps live in the unstated hyperparameter, the preprocessing
  step, or the eval detail the paper omitted.
- **Compare with an explicit tolerance and report the drift**, don't
  hand-wave "close enough". A number within noise is a match; a number 3x off
  is a finding, not an embarrassment -- surface it.
- **Keep their artifact and yours separate**: vendor the paper's released code
  under a clearly-marked dir (with its LICENSE intact), and keep your
  reproduction harness distinct, so it's obvious what is theirs vs yours.
- **One command reproduces your reported numbers** from raw inputs, so a
  reviewer can re-run your reproduction, not just read your conclusion.

## The Commandem quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go,
  each tied to a claim you're reproducing where possible.
- Pre-commit hooks from day one: formatter + linter + `nbstripout` + tests.
- A real test suite: tests on your reproduction harness (the metric
  computation, the data loading) with tiny fixtures, so a bug in YOUR code
  can't masquerade as a failed reproduction of THEIR result.
- A pinned environment (lockfile + interpreter + accelerator versions);
  preserve the paper's stated versions and note where you deviated.
- A `.gitignore` covering downloaded datasets, checkpoints, build output, and
  env files -- track large data with DVC / git-annex / a documented download
  step, and respect the paper's data license (some datasets can't be
  redistributed -- ship the fetch script, not the data).
- **Never commit a secret or redistribute data you're not licensed to.**
- A README written for a stranger: which paper (full citation + DOI/arXiv),
  what you reproduced, the headline of `CLAIMS.md` (what matched, what didn't,
  what you couldn't attempt), and the one command to reproduce your numbers.
- Cite the original paper (`CITATION.cff` referencing it) and pick a LICENSE
  compatible with any vendored artifact.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
