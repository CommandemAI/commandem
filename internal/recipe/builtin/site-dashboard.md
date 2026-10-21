+++
title   = "SaaS Dashboard"
tags  = ["web", "app", "dashboard", "auth"]
stack = "nextjs"
level = "advanced"
+++
<!-- Starter: an authenticated SaaS-style dashboard with honest states. -->
Build a production-quality APP DASHBOARD for **{{project}}** (`{{cwd}}`).

The brief from the user (the domain, key entities, primary workflows): {{input}}

## Opinions that apply to this project type
- Next.js (App Router) + TypeScript strict; a typed API layer (route
  handlers or tRPC) -- NO untyped fetch soup.
- Auth scaffold from day one (Auth.js or equivalent) with a dev-mode
  credentials bypass clearly marked DEV ONLY.
- Every data view designs its four states UP FRONT: loading (skeletons, not
  spinners), empty (with a call-to-action), error (with retry), and data.
  The empty state is a first-class design, not an afterthought.
- Design tokens (color/spacing/type) as CSS custom properties; components
  consume tokens, never raw values -- light + dark from the same tokens.
- Tables: sortable, keyboard-navigable, paginated server-side past 100 rows.
- Optimistic updates ONLY where reversal is trivial; otherwise honest
  pending states.
- Seed script with realistic demo data so the app demos meaningfully on
  first run.

## The Commandem quality bar (non-negotiable, set this up FIRST)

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
- Performance and responsiveness are the budget here (this is an
  authenticated app, not a content page -- a marketing Lighthouse score is
  the wrong target): a stated bundle budget (code-split routes, do not ship
  the whole app up front), fast time-to-interactive, the server-side
  pagination required above, and no unbounded client queries.
- Prefer the platform, honestly: a dashboard IS a framework app (the Next.js
  opinion above), so "static-first" does not apply -- push data fetching and
  rendering server-side to cut client JS, but keep it typed and interactive.
  Still: no dependency unless it earns its keep; every dependency is a
  liability.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
