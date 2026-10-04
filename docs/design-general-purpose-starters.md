---
mission_id: m-fc242977
---

# General-purpose starter workspaces

## Trigger and evidence

The owner requested a Documents option, simpler uses and a blank start. The
guided picker currently filters recipes to `site-*` and `app-*`, labels every
card app/site, requires a build brief, runs engineering Health setup and stages
a build task. CLI `bare` is not truly blank: it writes coding-oriented
`CLAUDE.md` and `.gitignore`. This is a workflow assumption, not a missing label.

Registry validation already supports a local project with neither periodic
checks nor a long-running process. Such projects do not automatically trigger
failing-check attention. Explicit engineering Health still applies coding
checks; this Mission does not pretend those checks passed or generate a no-op
check command to silence them.

## Contract

| Picker option | Recipe identity | CLI template | Setup |
| --- | --- | --- | --- |
| Documents | `workspace-documents` | `documents` | README, document/notes/reference organization and neutral agent guidance |
| Simple workspace | `workspace-simple` | `simple` | Minimal README/notes and neutral agent guidance |
| Blank | `workspace-blank` | `blank` | Only the Commandem manifest and existing local Git initialization metadata |

All three create and register a folder only. No language package, commit hook,
engineering Health action, design materialization, recipe execution or queued
build task is implied. No provider call, remote repository or initial commit is
needed. The wizard asks for name/location, explains the footprint, and ends
with a created-project state and access to existing project surfaces. A blank
project does not invent content, guidance or an ignore policy.

Documents/Simple guidance lives in provider-neutral `AGENTS.md`, with provider
entry-point references as appropriate. Writing guidance preserves originals,
separates notes from source material and avoids invented evidence/citations.
It does not masquerade as a language project.

Only recipe identities returned successfully by the CLI, intersected with
exact built-in template names from a successful `new --list`, enable these
choices. A custom recipe shadow or older installed CLI cannot advertise an
unsupported scaffold. Site/app starters retain their current real templates,
required briefs, design support, engineering setup and approval queue.

Preserve existing files under `--force`. Refuse a same-name/different-folder
registry collision before creating files. A failed registration must report
the created folder and manual registration recovery, not claim success.
Collision preflight is not an atomic cross-process registry transaction.
Existing language/bare compatibility remains separate from these new types.

## Scope and verification

The owner explicitly extends starters to folder-scoped writing/research and
lightweight workspaces. This is not a calendar, email or generic PM product.
Do not change chat lifecycle, experiment/scorer scripts, account routing or
installed study binaries without proving an update is safe.

Test exact Blank footprint, valid manifests, real registration, preservation,
collision/partial failure and no language tooling. Test the same pure creation
policy consumed by the wizard, not a parallel test-only plan. Verify every new
card/category, no mandatory brief, correct completion, and unchanged coding
flows. Render and inspect picker and create-only review/completion fixtures.
Run focused and mandatory full gates, keep source/help/recipe classification
consistent, then perform a research-safe integrated install if possible.

Explicit engineering Health remains an honest limitation for non-code folders.
