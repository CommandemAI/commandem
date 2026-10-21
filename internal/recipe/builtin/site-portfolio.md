+++
title   = "Personal Portfolio"
tags  = ["web", "portfolio", "static"]
stack = "html-css"
level = "beginner"
+++
<!-- Starter: a personal portfolio that loads instantly and shows real work. -->
Build a production-quality PORTFOLIO SITE for **{{project}}** (`{{cwd}}`).

The brief from the user (who they are, the work to showcase, tone): {{input}}

## Opinions that apply to this project type
- Static-first (plain HTML/CSS or Astro). A portfolio that takes 3 seconds to
  load has already failed the interview.
- Structure: a one-line identity statement, selected work (3-6 pieces max,
  each with outcome + role + a crisp visual), about, contact. No walls of
  everything-I-ever-did.
- Project cards link to case-study pages with a consistent template:
  problem, approach, result, artifacts.
- Images are the heavy part: modern formats, explicit dimensions, lazy-load
  below the fold, and a build step that generates responsive sizes.
- A print-friendly /resume route (CSS print styles, no PDF embed).
- Email obfuscation for the contact link; no tracking scripts.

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
