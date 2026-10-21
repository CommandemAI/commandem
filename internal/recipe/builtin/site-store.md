+++
title   = "E-Commerce Storefront"
tags  = ["web", "ecommerce", "payments", "stripe"]
stack = "astro"
level = "intermediate"
+++
<!-- Starter: an e-commerce storefront with a real checkout path (test mode). -->
Build a production-quality E-COMMERCE STOREFRONT for **{{project}}** (`{{cwd}}`).

The brief from the user (what is sold, catalog size, brand): {{input}}

## Opinions that apply to this project type
- Static/SSG product pages + Stripe Checkout (TEST MODE ONLY -- never touch
  live keys; keys via env vars with a .env.example). Do not build a custom
  card form; redirect to Checkout.
- Product data as typed content files (schema: sku/name/price-in-cents/
  images/description/inventory-flag); price math in integer cents ONLY.
- Cart: client-side, localStorage-persistent, with an accessible slide-over;
  quantity edits and removal; totals verified server-side at checkout
  session creation (never trust client totals).
- Product images: multiple sizes, zoomable, alt text from the schema.
- Structured data (schema.org Product + Offer) on every product page.
- Order-confirmation and cancel pages; webhook handler scaffold for
  checkout.session.completed (idempotent, signature-verified).
- Legal scaffolds: returns, privacy, terms placeholders as real routes.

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
- Prefer the platform: static/SSG for product and content pages, with the
  cart as the one justified island of client JS -- no framework or
  dependency beyond that unless it earns its keep. Every dependency is a
  liability.
- Handling money and PII raises the security bar past the generic secret
  rule: commit a lockfile and keep a dependency audit (`npm audit`) clean or
  triaged, set secure response headers (a Content-Security-Policy and HSTS),
  keep every secret server-side (never in the client bundle), and serve only
  over HTTPS.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
