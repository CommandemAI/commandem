# OpenCode qualification sample: results (v2.4.4, 2026-12-04)

Criteria: `docs/opencode-sample-criteria.md` (committed before any call). One model call
was made (cap 3, no retries). Model: `github-copilot/claude-haiku-5.5`.

| Id | Verdict | Evidence |
|---|---|---|
| P0 | PASS | `preflight ok: 1 integration row(s), all github-copilot`, exit 0 |
| C0 | PASS | `model must start with github-copilot/`, exit 2, zero model calls |
| S1 | FAIL | exit 1: `provider.no-route`, "Model unavailable: github-copilot/claude-haiku-5.5" |
| S2 | PASS (caveat) | `session export --sanitize` exit 0, JSON, contains the session id; session came from the failed call |
| S3 | NOT RUN | no S1 reply to resume |
| S4 | PASS | integration_id column still exactly one `github-copilot` row |

Findings: `opencode models` lists models that have no route on this subscription, so the list
does not prove a model is usable. The credential table column is `integration_id` (plus an
`active` flag); the brief called it `integration`. Native resume, ACP capabilities and a
successful run remain unproven. A follow-up needs an owner-approved model that routes.
