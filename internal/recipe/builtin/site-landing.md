+++
title   = "Marketing Landing Page"
tags  = ["web", "marketing", "landing", "static"]
stack = "html-css"
level = "beginner"
+++
<!-- Starter: a fast, single-purpose marketing/landing page (static-first). -->
Build a production-quality LANDING PAGE for **{{project}}** (`{{cwd}}`).

The brief from the user (product, audience, tone, palette -- treat as the
source of truth): {{input}}

## Opinions that apply to this project type
- Static-first. Plain HTML/CSS (or Astro if there is a real reason for
  components); NO client framework for a landing page.
- One page, one job: a single primary call-to-action above the fold, restated
  once at the end. Everything that does not serve the CTA gets cut.
- Structure: hero (clear value proposition in one sentence), 3-5 concrete
  benefits (outcomes, not features), social proof placeholder, FAQ, CTA.
- Full SEO/meta set: title/description, canonical, Open Graph + Twitter card
  with a real og-image, favicon set, sitemap.xml, robots.txt.
- System font stack or ONE self-hosted variable font; no font CDNs.
- Contact/signup form posts to a placeholder endpoint with client validation
  and an accessible error/success state -- wire-ready, not wired.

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
