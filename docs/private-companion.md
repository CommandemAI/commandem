# Private companion repo

Status: design and tooling only. Nothing here has been created, pushed or published.

## Why

The public repo (`CommandemAI/commandem`) becomes the one repo we commit to. Some files
have never been public and must stay private. Until now `scripts/export-public.py` withheld
them from the public copy. Once the public repo is the source, those files need a home of
their own: a private companion repo, kept next to the public checkout.

## What is private-only (measured on the tree at this commit)

Counts come from `git ls-files` run through the exclusion rules of `scripts/export-public.py`:
1,665 of 12,601 tracked files.

| Kind | Public path | Files | Companion path |
|---|---|---|---|
| Roadmap store | `.commandem/roadmap/` | 1,402 | `commandem/roadmap/` |
| Research scripts | `scripts/capstone/` | 233 | `commandem/research-drafts/scripts/capstone/` |
| Research data | `docs/data-vakra*` | 17 | `commandem/research-drafts/docs/` |
| Research data | `docs/data-ib-zerospend-part1.jsonl` | 1 | `commandem/research-drafts/docs/` |
| Research drafts | `gallery/research-*`, `gallery/papers/` | 3 | `commandem/research-drafts/gallery/` |
| Architecture log | `docs/architecture/DECISIONS.md` | 1 | `commandem/decisions/` |
| Internal notes | `docs/prepublic-sweep-*`, `RENAME.md` | 3 | `commandem/decisions/` |
| Orchestration notes | `orchestration/` | 1 | `commandem/orchestration/` |
| Export tool | `scripts/export-public.py`, its test | 2 | `commandem/tools/` |
| Build debris | `.build/` | 2 | none (should be untracked) |

The sync script's `RULES` list is the single mapping; a test fails if an export exclusion has
no rule.

## Layout

```
<companion>/
  commandem/                 one directory per project
    roadmap/                 was .commandem/roadmap/
    decisions/               architecture log, sweep notes, rename note
    orchestration/
    research-drafts/         paths mirror the public tree below this point
    tools/
```

Every companion path maps back to exactly one public path, so a file returns to the same
relative location. Companion files outside these rules are reported as `unmapped` and never
copied into the public tree.

## Sync

`scripts/sync-private-companion.py --public <checkout> --companion <checkout>`

- Direction `collect` (default) copies public to companion. `place` copies companion back.
- Dry run unless `--apply`. It prints a manifest: action, SHA-256, destination.
- A differing destination is a conflict (exit 1) unless `--overwrite`. It never deletes.
- It refuses unsafe paths (`..`, absolute), symlinked components and symlink sources, and
  roots that overlap. It never follows a symlink out of either root.
- Copy only, no links, so a companion checkout stays self-contained.

When files are placed into a public checkout, keep them out of public commits: add the public
prefixes to `.git/info/exclude` (do not use a tracked `.gitignore`, which would publish the
names).

## What is not published

Private git history is not published. The public repo keeps its own history; only files that
are already public (or were exported cleaned) are in it. The companion carries the private
files as a fresh repo, so their private history is not part of the public repo either.

## Cutover steps that remain (NOT DONE; owner steps)

1. The private companion repo `Scarcrux/vault` exists (private, empty). Nothing is pushed to it
   until this sync has been reviewed. NOT DONE: the first push.
2. Collect the private files from the current private checkout into a vault checkout (dry run first).
3. Create the public deploy key and the protect-main bypass for it. NOT DONE.
4. Retire `scripts/export-public.py` after cutover; its rules are already mirrored here. NOT DONE.

## Owner to decide

- `scripts/capstone/`, `docs/data-vakra*`, the research drafts and the paper PDF under
  `gallery/papers/` stay private for now. The research is described in public working papers, so
  some may later be published; that is the owner's call.
- `.build/` (2 tracked files) is build cache. Untrack it in a separate follow-up; do not move it.

## Text rewrites

The export tool rewrites text (personal paths, names, account ids) on the way out. After cutover
nothing rewrites it, so new text must be written clean at the source.
