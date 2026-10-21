+++
title   = "Backend API Service"
tags  = ["backend", "api", "service"]
stack = "go"
level = "intermediate"
+++
<!-- Starter: a backend API service (typed, observable, boring on purpose). -->
Build a production-quality API SERVICE for **{{project}}** (`{{cwd}}`).

The brief from the user (domain, consumers, expected load): {{input}}

## Opinions that apply to this project type
- Match the repo's existing language; default Go with stdlib net/http (no
  framework until routing genuinely outgrows it -- middleware and mux are
  not reasons).
- Contract-first: an OpenAPI spec committed next to the code; handlers stay
  in sync with it (generate or verify in tests).
- Non-negotiable endpoints: /healthz (liveness, no auth) and /readyz
  (dependencies checked).
- Structured logs (one line per request: method, path, status, duration,
  request id) and graceful shutdown on SIGTERM from day one.
- Errors: one envelope shape everywhere; never leak internals; 4xx vs 5xx
  used honestly.
- Table-driven handler tests against a real in-process server (httptest);
  integration paths covered, not just happy paths.
- Config via env vars only, validated at startup with a clear failure
  message listing what is missing.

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
- Prefer the platform: stdlib-first, no framework or dependency unless it
  earns its keep. Every dependency is a liability.
- Performance and robustness are the budget here (this is a service, not a
  web page -- no Lighthouse): a fast cold start, graceful shutdown on
  SIGTERM, bounded memory, and a latency target you can state; no N+1s or
  unbounded queries.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
