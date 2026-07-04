<!-- Starter: a command-line tool (fast, scriptable, predictable). -->
Build a production-quality CLI TOOL for **{{project}}** (`{{cwd}}`).

The brief from the user (what it does, primary workflows): {{input}}

## Opinions that apply to this project type
- Go, stdlib-first: flag/os/exec until the verb count genuinely outgrows
  them (cobra at ~6+ subcommands, not before). Single static binary,
  sub-10ms cold start.
- Scriptable by contract: --json on every read surface (a top-level OBJECT,
  never a bare array), clean stdout (diagnostics to stderr with a
  'toolname:' prefix), meaningful exit codes (0 ok, 1 failure, 2 usage).
- Dry-run-first for anything destructive; --yes to skip confirmation;
  never prompt when stdout is not a TTY.
- Helpful -h on every verb with one realistic example each.
- Golden tests for output formats; the help text is part of the contract.
- Respect NO_COLOR, pipe correctly, and never emit ANSI codes into a
  non-TTY.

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
