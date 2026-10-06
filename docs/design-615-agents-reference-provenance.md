---
mission_id: m-bf5eb082
---

# Agents reference provenance correction

## Trigger, evidence and mechanism

The reference's CLI paragraph and search summary name `.claude/agents/*.md`
but omit the additional read-only set; they do not literally say "only". The
Agents center paragraph likewise omits that set. Source `61d89aeb` adds
`.github/agents/*.agent.md` to listing and `--show`,
without exposing those files to authoring paths. Source `83579f9a` adds the
desktop's **Make editable copy** boundary: the original is retained, and VS Code
model/tool overrides are intentionally not copied into the editable definition.

This is authored content drift, not missing inventory coverage. At accepted
source `82227361`, the actual reference verifier passes, while the actual global
freshness verifier reports fifteen changed source files. Updating their pins
under the unchanged `11249a60` source pointer would contradict the manifest's
source-proof check. This unit therefore fixes provenance prose, not the global
freshness claim.

## Criteria written before content edits

- Explain the editable `.claude` and read-only `.github` sets, read-only listing
  and `--show`, same-name `.claude` listing precedence, and the exclusion of
  `.github` originals from edit/delete/rename paths.
- Explain the explicit desktop editable-copy operation, original preservation,
  and deliberate omission of VS Code model/tools overrides. Do not imply that
  authoring launches an agent, authenticates an account or changes Guardrail
  policy. Starter/template workflows are outside this correction.
- Change only `reference-settings.html#agent-personas`,
  `reference-cli.html#command-agents` and that command's search row. Preserve
  their stable targets and every other section. The CLI/index first paragraphs
  must still match the unchanged exported short-summary contract. Label those
  paragraphs as baseline exported-help evidence before the paragraph, then
  follow with a source-qualified correction, not a second CLI export.
- Label the additional section review with the two actual source commits and
  the unchanged handbook baseline. No installed-build or whole-handbook
  currency claim is added. CLI help and `reference-cli.json` stay unchanged.
- Before content edits, run a semantic guard against the actual source and
  obsolete checked-in prose and retain its RED result. After correction, real
  old-prose fixtures must still fail that guard even when the production
  reference verifier passes. Actual source mutations must also fail; markers
  or citations alone cannot establish provenance.
- Run focused tests, the actual reference/site functions, local gallery build,
  rendered text/link checks and diff checks. Keep the fifteen inherited global
  freshness failures explicit. Only the three manually reviewed owned HTML
  digest cells may change in `docs-review.json`; source/date/release and all
  other cells remain byte-equivalent.

## Scope and confidence

The exact six-file unit consists of those three pages, their three manifest
hash cells, one uniquely named Python regression module and this design. It
changes no CLI, Swift, provider, inventory, verifier, installed tool, default,
roadmap or user-owned definition. Tests inspect checked-in declarations and
temporary copies, not runtime account or agent state. They support the bounded
prose/source contract; they are not new Go/native execution certification.

Commit/landing require the parent's fresh review grant and normal documentation
hooks. This is a partial source review, not a refresh of the handbook baseline.

## Observations and verdicts

The first two-test sample ran before prose edits. The actual source declaration
check passed; the actual obsolete prose check failed in 0.608 seconds with three
missing-provenance paragraphs and two missing baseline labels. This discriminated
source support from the incomplete existing documentation. The first corrected
12-test run passed in 10.612 seconds; the final module adds a false-copy-prose
control, for 13 tests total. Its final focused rerun passed 13/0 in 6.139 seconds.

The corrected test module preserves three old-prose fixtures, four actual-source
mutations (listing, read-only flag, precedence and copy-model boundary), a false
copy-prose fixture, and a removed-baseline-label fixture. Each must be rejected
by the new semantic guard. Old/false prose fixtures still pass the unchanged
production reference verifier, proving why that inventory/export check alone
does not establish the added provenance claims. These are declaration and prose
controls, not execution of agent authoring or native copy operations.

The combined local suite passed **105 tests** in 51.910 seconds:

```sh
PYTHONPATH=scripts python3.11 -m unittest \
  test_615_agents_reference_provenance test_615_reference_coverage_repair \
  test_reference_quality test_reference_inventory test_verify_site \
  test_verify_docs_freshness
```

The actual `reference_errors`, Agents source/prose guard and
`quality_errors(gallery)` returned no errors. A separate byte comparison against
`82227361` found exactly one owned heading scope/search row in each page and
identical bytes everywhere else. The three actual rendered scopes match their
built copies. Recursive manifest comparison found exactly the three owned
`sha256` cells changed; the global source/date/release fields, source pins and
every unrelated content digest are unchanged.

The static local build and actual site/anchor verification passed for 39 pages:

```sh
env -u COMMANDEM_RECIPE_REGISTRY -u POLARIS_RECIPE_REGISTRY \
  python3.11 scripts/build-gallery.py
python3.11 scripts/verify-site.py
git diff --check
```

This uses the retained ignored `dist/recipes.json` built-in export (29 built-ins,
zero community recipes); it is not a new Go export/build claim. The built-in
recipe sources and parser have no diff between `11249a60` and `82227361`. No
runtime agent definitions, installed tool or provider was accessed.

An additional validation probe incorrectly called `quality_errors(dist)` without
the review-only `reference-cli.json`, which the public build intentionally does
not copy. It failed with missing CLI summary evidence. A temporary fixture of
the actual built HTML plus the unchanged source review JSON passed that same
quality function. Two follow-up one-off assertions also rejected guessed
`section` markup and a guessed `files` manifest key; using the actual `h3`/`li`
scopes and `sha256` paths produced a complete passing integrity probe. These
were instrument/context failures, not hidden page failures, and no production
verifier or public build was weakened to make them pass.

The actual freshness command still fails with exactly the fifteen inherited
changed-source pins, and no owned HTML failures:

```text
Makefile
cmd/commandem/agents.go
cmd/commandem/cobracmd.go
internal/planningsync/roadmapsource/mission.go
menubar/Sources/CommandemMenuBar/ProjectSavedViews.swift
menubar/Sources/CommandemMenuBar/SettingsWindow.swift
menubar/Sources/CommandemMenuBar/ChatAutoScrollPrefs.swift
menubar/Sources/CommandemMenuBar/CommandemChatPane.swift
menubar/Sources/CommandemMenuBar/ChatTranscriptViews.swift
menubar/Sources/CommandemMenuBar/AgentPersonaSettings.swift
menubar/Sources/CollaborationSyncContract/CollaborationSyncContract.swift
menubar/Sources/CommandemMenuBar/CollaborationAdaptersPanel.swift
menubar/Sources/CommandemMenuBar/LocalCommentsThread.swift
menubar/Sources/CommandemMenuBar/CommandemWindow.swift
menubar/Sources/CommandemMenuBar/DirectivesSettingsPane.swift
```

Criteria verdict: the bounded provenance, copy boundary, preserved exported
summary, source/installed qualifications, discriminating controls, unchanged
unowned scopes and three-cell manifest criteria pass. Global handbook freshness
does not pass and is intentionally not claimed. No deployment, installation,
agent launch, native/Go gate or roadmap update is part of this unit.
