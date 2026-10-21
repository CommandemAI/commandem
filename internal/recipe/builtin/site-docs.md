+++
title   = "Documentation Site"
tags  = ["web", "docs", "content", "search"]
stack = "astro"
level = "intermediate"
+++
<!-- Starter: a documentation site with search and honest information architecture. -->
Build a production-quality DOCUMENTATION SITE for **{{project}}** (`{{cwd}}`).

The brief from the user (what is being documented, the audience): {{input}}

## Opinions that apply to this project type
- Astro Starlight (or equivalent docs framework) -- sidebar nav, client-side
  search, and dark mode come standard; do not hand-roll them.
- Information architecture by READER INTENT, in this order: a 5-minute
  Quickstart that actually works, task-oriented Guides, Reference
  (exhaustive, generated where possible), Concepts (the why).
- Every code block is copy-pasteable and TESTED -- a docs site with broken
  examples is worse than no docs. Add a CI-less check script that extracts
  and smoke-runs the shell examples where feasible.
- Each page ends with 'next steps' links; no dead ends. Broken internal
  links fail the build.
- Versioning story decided up front (even if v1 = 'latest only', say so).
- An honest FAQ/limitations page: what this does NOT do.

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
- Performance budget: Lighthouse >= 95 on performance and accessibility for
  content pages; optimize images (modern formats, explicit dimensions), no
  render-blocking third-party scripts.
- Prefer the platform: static-first, minimal JavaScript, no framework or
  dependency unless it earns its keep. Every dependency is a liability.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
