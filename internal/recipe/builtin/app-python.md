+++
title   = "Python Backend Service"
tags  = ["python", "api", "service"]
stack = "python"
level = "intermediate"
+++
<!-- Starter: a Python backend service (typed, tested, deployable). -->
Build a production-quality PYTHON SERVICE for **{{project}}** (`{{cwd}}`).

The brief from the user (what it serves, primary endpoints/jobs): {{input}}

## Opinions that apply to this project type
- FastAPI + Pydantic v2 for anything HTTP: the schema IS the validation and
  the docs. Type hints everywhere, checked by mypy in CI -- untyped Python
  at scale becomes archaeology.
- uv for dependency + venv management (fast, lockfile-backed); pin
  everything. ruff for lint AND format -- one tool, no black/isort debate.
- Structure by feature, not by layer: `users/` containing its router,
  schema, and service beats `routers/`+`schemas/`+`services/` split three
  ways once past a handful of endpoints.
- Async only where it buys something (I/O concurrency). An async def that
  awaits nothing is slower and harder to debug than the sync version.
- Configuration via environment with a typed Settings object and a
  committed `.env.example`; the app must fail LOUDLY at startup on missing
  config, never silently at first request.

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
- pytest from the first endpoint, with a real client fixture; test the
  error paths, not just 200s.
- Structured JSON logging with a request id, plus a `/health` endpoint
  that actually checks dependencies (not `return {"ok": true}`).
- Migrations from day one if there is a database (alembic); never let the
  schema live only in someone's local Postgres.
- Performance budget: know your p95, keep N+1 queries out, and paginate
  every list endpoint by default.
- A Dockerfile that builds a slim, non-root image, and a README saying how
  to run it locally in one command.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
