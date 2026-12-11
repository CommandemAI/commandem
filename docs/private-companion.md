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

`place --apply` writes an entry for every rule into the public checkout's `.git/info/exclude`
(not a tracked `.gitignore`, which would publish the names) and refuses when the public root is
not a git checkout. A dry run lists the entries it would add. Failures are per file: the run
prints `N written, M failed` and exits non-zero. Windows is refused.

## Public privacy guard

`scripts/git-hooks/public-privacy-guard.py` runs at pre-commit (`--staged`) and pre-push
(`--push`). It is active only for the public repo (`git config commandem.public-guard true`, or a
remote URL naming the public repo), so the private source repo is unaffected until cutover. It
rejects any path covered by a companion rule and any added line matching a privacy pattern. The
patterns hold personal values, so they never live in the public tree: they load from
`$COMMANDEM_PRIVACY_PATTERNS`, `<support dir>/privacy-patterns.json` or
`$COMMANDEM_VAULT/commandem/tools/privacy-patterns.json` (`{"patterns": {...}, "allow": {...}}`). A
missing file fails closed in the primary checkout and is skipped with a notice in a linked
worktree. It prints pattern names and locations, never matched values.

## What is not published

Private git history is not published. The public repo keeps its own history; only files that
are already public (or were exported cleaned) are in it. The companion carries the private
files as a fresh repo, so their private history is not part of the public repo either.

## Cutover steps

1. DONE (2026-12-11): the private repo `Scarcrux/vault` was created, verified PRIVATE, empty.
2. DONE (2026-12-11): the public deploy key and the protect-main bypass for it.
3. NOT DONE: the first push to `Scarcrux/vault`; it waits on review of this sync.
4. NOT DONE: collect the private files from the current private checkout into a vault checkout
   (dry run first).
5. NOT DONE: retire `scripts/export-public.py` after cutover. Its rules are mirrored here and a
   test compares them, including the exact-name and binary-extension rules.

## Owner to decide

- `scripts/capstone/`, `docs/data-vakra*`, the research drafts and the paper PDF under
  `gallery/papers/` stay private for now. The research is described in public working papers, so
  some may later be published; that is the owner's call.
- `.build/` (2 tracked files) is build cache. Untrack it in a separate follow-up; do not move it.

## Text rewrites

The export tool rewrites text (personal paths, names, account ids) on the way out. After cutover
nothing rewrites it, so new text must be written clean at the source.

## Privacy pattern file

The guard's patterns are built from the export tool's rewrite and check rules plus a home-path
pattern. The canonical copy lives in the vault at `commandem/tools/privacy-patterns.json`; the
working copy on a machine is `<support dir>/privacy-patterns.json` (mode 0600). It is never
committed to the public tree and its values are never printed. NOT DONE: copying the file into
the vault checkout (it waits on the first vault push).

Allow rules name public forms only (the site domain, the research and portfolio repo names, and the
research page byline). Their matches are blanked from an added line before the patterns run, so the
bare owner name elsewhere, even on the same line as an allowed form, still fails. The owner decided
(2026-12-11) to keep the name in the public contexts listed above; no rule allows it everywhere.

## Guard limits and cutover setting

- **Cutover setting:** at cutover run `git config commandem.public-guard true` in the primary
  checkout (a workbench shares that config). Remote URLs naming the public repo also activate the
  guard, compared without regard to case, but the explicit setting covers a renamed remote or a
  mirror URL.
- **Patterns files merge, with one trusted source.** The real support directory's
  `privacy-patterns.json` is read from the account database. No environment variable can replace
  it: not `COMMANDEM_SUPPORT_DIR`, not `HOME`, not a test flag (tests set a module-level override
  inside their own process). The vault file and `$COMMANDEM_PRIVACY_PATTERNS` are read when they
  exist and only add patterns. Allow rules come from the support-dir file alone. An empty merged
  set, a vault or environment file with no support-dir file beside it, and an unreadable or
  malformed file are each an explicit refusal.
- **Fail closed:** a missing patterns file refuses in the primary checkout and in any checkout whose
  remote names the public repo. The pre-push hook runs the guard in every mode (including the
  trailers-only fast path) and refuses when the repo is public and the guard script or `python3` is
  missing.
- **No server-side check.** The guard is local: a push that skips hooks, or a push from a machine
  without the hook, bypasses it. Nothing on GitHub rejects a private-path file today. Follow-up
  task: a GitHub required check that fails a pull request or push touching any private-rule path
  (the rule list lives in `scripts/sync-private-companion.py`). NOT DONE.
