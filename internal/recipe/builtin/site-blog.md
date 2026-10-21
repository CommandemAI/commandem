+++
title   = "Content Blog"
tags  = ["web", "content", "blog", "rss"]
stack = "astro"
level = "beginner"
+++
<!-- Starter: a content-first blog (markdown, RSS, fast). -->
Build a production-quality BLOG for **{{project}}** (`{{cwd}}`).

The brief from the user (topic, voice, cadence): {{input}}

## Opinions that apply to this project type
- Astro (or Eleventy) with markdown/MDX content collections -- writing a post
  is creating one file; NO CMS, NO database.
- Typography is the product: measure ~65-75ch, generous line-height, real
  quotes/dashes, syntax-highlighted code blocks with a copy button.
- Every post: frontmatter schema (title/date/description/tags, draft flag),
  reading time, previous/next navigation.
- Index: reverse-chron with honest excerpts; per-tag pages; a /now or /about
  page scaffold.
- RSS feed and sitemap generated at build; dates in ISO; permalinks stable
  (slug from filename, never auto-renamed).
- Ship with 2-3 REAL example posts demonstrating the schema (not lorem ipsum
  -- write short genuine placeholders about the blog's actual topic).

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
