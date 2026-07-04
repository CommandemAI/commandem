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

## The Polaris quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go,
  never one mega-commit at the end.
- Pre-commit hooks from the start: formatter + linter + the test suite.
- A real test suite that runs locally with one command (document it in the
  README); "it renders" is not a test.
- A `.gitignore` covering build output, env files, and editor litter BEFORE
  the first commit; never commit a secret or an API key (use env vars and
  ship a `.env.example`).
- A README with: what this is, how to run it, how to test it, how to deploy
  it -- written for a stranger.
- Accessibility is a requirement: semantic HTML landmarks, WCAG AA contrast,
  full keyboard navigation, alt text, visible focus states, and honor
  prefers-reduced-motion.
- Both light and dark theme via CSS custom properties (design tokens for
  color/spacing/type -- no magic numbers sprinkled through components).
- Performance budget: Lighthouse >= 95 on performance and accessibility for
  content pages; optimize images (modern formats, explicit dimensions), no
  render-blocking third-party scripts.
- Prefer the platform: static-first, minimal JavaScript, no framework or
  dependency unless it earns its keep. Every dependency is a liability.
- If a `polaris.toml` exists, finish by making `polaris health` pass.
