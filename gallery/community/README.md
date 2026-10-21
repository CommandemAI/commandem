# Community recipes

Drop a recipe here as `<name>.md` and open a PR &mdash; it shows up in the
[Marketplace storefront](../storefront.html) tagged **community**. Same PRF
recipe format as the builtins:

```
+++
title = "Optional human-readable display name"  # falls back to a humanized <name>
tags  = ["api", "reliability"]   # optional facets, all optional
stack = "go"
level = "intermediate"
+++
<!-- one-line description shown on the card -->
Your prompt template, with {{project}} / {{cwd}} / {{input}} /
{{diff}} / {{status}} / {{files}} placeholders (filled from the target
project's real git when the recipe runs).
```

Validate locally before you PR:

```bash
commandem recipe import gallery/community/<name>.md   # parses + installs it
make gallery && open dist/storefront.html            # see it in the Marketplace
```

Rules:

- `<name>` can't shadow a builtin (the build skips it, on purpose).
- Keep it a **coding** recipe &mdash; an analysis prompt (run against an existing
  project) or a build-a-project **starter** (name it `site-*` / `app-*` for a
  web/service surface, or `research-*` for a reproducible-research repo).
- No secrets in the template.

`README.md` (this file) is ignored by the build; every other `*.md` is a recipe.
