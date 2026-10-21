+++
title   = "Rust CLI / Systems Tool"
tags  = ["rust", "cli", "systems"]
stack = "rust"
level = "advanced"
+++
<!-- Starter: a Rust systems tool or CLI (fast, correct, single binary). -->
Build a production-quality RUST TOOL for **{{project}}** (`{{cwd}}`).

The brief from the user (what it does, primary workflows): {{input}}

## Opinions that apply to this project type
- Reach for Rust when the job needs predictable performance, real
  concurrency, or a dependency-free binary; otherwise a simpler language
  is the honest choice. Do not pick it for novelty.
- clap (derive) for the CLI surface, anyhow at the boundary, thiserror for
  library error types. Model errors as types -- `unwrap()` in shipped code
  is a latent panic, and a panic is a crash your user sees.
- Make illegal states unrepresentable: encode invariants in the type
  system rather than checking them at runtime. That is what the borrow
  checker is buying you.
- Reach for `unsafe` only with a written justification comment and a test
  that exercises the invariant; otherwise stay safe.
- Async (tokio) only when genuinely I/O-bound and concurrent. It colors
  every function it touches, so that cost must be earned.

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
- `cargo clippy -- -D warnings` and `cargo fmt --check` in pre-commit;
  clippy is a teacher, not a nag.
- Tests as you go: unit tests inline, integration tests in `tests/`, and
  property tests (proptest) for anything parsing or encoding.
- Scriptable by contract: `--json` on read surfaces, diagnostics to
  stderr, meaningful exit codes, and correct behavior when piped.
- Performance is the reason you are here: benchmark (criterion) before
  optimizing, and keep memory bounded on large inputs by streaming.
- `cargo build --release` produces the artifact; document the one command
  to build and the one to test in the README.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
