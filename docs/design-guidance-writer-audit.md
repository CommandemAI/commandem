---
mission_id: m-77df8e59
---

# Audit generated guidance rewrites before choosing a refresh policy

## Trigger and criteria

On 2026-10-15 the coordinator retained a lessons-only rewrite of CLAUDE.md,
AGENTS.md and GEMINI.md at 18:12. Dirty tracked guidance prevents fast-forward
integration. The request was to identify the writer/selection mechanism and
propose a remedy, without changing behavior before owner review.

Criteria were written before a private source-overlay probe: frozen inputs
must produce stable bytes; same-project and foreign-memory changes must be
distinguished; each real writer must carry an observed caller/target receipt;
read-only/disabled/same-episode opposites must not write guidance. Exercise only
synthetic Git repositories and private support roots. Never watch the owner's
filesystem or apply anything to the live primary checkout.

## Source findings

The sole generated-guidance renderer is internal/brief/compose.go:
ComposeForProject -> ProjectLessons -> memory.TopForProject -> Compose.
TopForProject filters active memory by project, stable-sorts CreatedAt newest
first, and preserves store order for equal timestamps. ProjectLessons caps at
three, filters known generated-sync subjects, and adds recorded dates/IDs.
The renderer is deterministic for unchanged inputs. A new eligible project
memory can rotate the top three; this is input change, not random selection.
Not every new memory changes visible bytes: a foreign-project, older, excluded,
or truncated-equivalent entry may have no displayed effect.

All three current write entrypoints render that full content, then use
brief.AtomicWrite's sibling-file/rename path. Existing AGENTS.md and GEMINI.md
are targets even with mirrors=false; that flag controls creation, not updates.
None of these entrypoints checks Git dirtiness before writing:

| Writer | Entry path | Trigger |
| --- | --- | --- |
| cmd/commandem/brief.go: briefSyncOne | brief --apply | Explicit CLI; app Brief Apply, Settings Propagate, or Notification Center Sync now |
| internal/health/health.go: applyFixBrief | health --apply, optionally --check claudemd_brief | Explicit CLI/Health Fix; Guided creation quality step for its newly created project |
| internal/brief/sync.go: ApplyProject | checkDirectiveSync -> notify watcher | Opt-in directive_sync=auto when an unhandled directive-source episode is stale |

Bare brief, health without --apply, and the app's periodic dry-run brief poll
read project guidance only. They may maintain separate support state; that is
not a guidance write. Default directive_sync is ask. The auto-sync episode hash
covers directives text plus rendered modules and deliberately excludes memory:
once an episode is handled, memory changes alone do not trigger auto writes.
A directive-source change can trigger auto and refresh lessons incidentally.

The installed post-commit script invokes commandem post-commit. That captures
eligible commit subjects/body/stat in memory.jsonl; it does not invoke brief or
write guidance. The present generated-brief-only commit guard suppresses the
old direct self-capture loop. Other eligible commits can legitimately supply
new lessons, which a later write refreshes. At this inspection the installed
post-commit and post-merge hooks exactly matched the tracked scripts and had
no direct brief/health command. This is current-state evidence, not the
historical18:12 hook state. Health's expected block includes
those lessons, so it can report stale after a memory-only change even though
the notify source hash stays unchanged.

## Historical evidence and attribution limits

The saved diff replaces the same three lesson IDs in all three files. Removed
entries were recorded at 2026-10-14 02:10-02:32 UTC; replacements at
20:40-22:49 UTC that day, each with a recorded commit source. This is consistent
with the deterministic newest-three selection and changes no directive prose.

At inspection, the directive_sync preference was absent (default ask), and
neither directive_sync_state.json nor directive_sync.jsonl existed in the
inspected support root. These are current observations, not proof of its 18:12
configuration or process environment. The existing app perf log has a lifetime
brief --apply entry, but those command rows lack timestamps. No matching
directive-sync action was found in the inspected interaction journal. Absence
of a receipt does not prove absence of execution.

Therefore the formatter and capable write paths can be convicted, but the
EXACT historical caller of the 18:12 write is UNKNOWN. The three writer paths
can generate the same diff. Neither its filename (autosync) nor its bytes
identify which command/button ran. Do not label the post-commit hook or the
read-only Health refresh as the direct writer.

## Private fixture results

The observational probe compiled and passed all 11 parent/subtest nodes: 100 identical compositions are stable;
foreign memory is inert; three newer project memories replace only the lesson
section; the directive-source hash is unchanged; freshness becomes stale
without project writes. Real writer caller stacks and opposite cases were
checked using a private overlay, not a shipped instrumentation change.

A second run asserted the proposed safety property (do not write any guidance
when a tracked target is dirty). It compiled and FAILED on exactly the three
writer subtests: nine file-level safety assertions, no infrastructure errors.
Each actual writer stack was retained. All three paths wrote all three tracked
files despite a pre-existing dirty CLAUDE.md; the user's outside prose remained
present. This convicts the missing Git-dirty gate, not a random-selection bug,
and does not establish which historical trigger ran. These are deliberately
retained semantic negatives; no safety treatment was applied.

## Proposed fix, NOT implemented

1. Put a shared, preflighted policy in front of ALL three writers: when any
   target instruction file is tracked and dirty, refuse before writing any
   target. Preserve the old files and return a disclosed deferred/conflict
   result, rather than partially updating the three files. Recheck preimages
   immediately before replacing; do not silently overwrite a concurrent edit.
   This guards against rewriting a user's managed-block draft as well as
   outside prose (which Merge already preserves).
2. For unattended sync into tracked primary checkouts, prefer a preview/patch
   requiring explicit integration. A clean-file guard alone cannot prevent an
   auto write from making a previously clean primary dirty between merges.
3. Separate directive freshness from rotating history. Health/automatic sync
   should not demand a tracked-file refresh solely for new memory. Keep the
   dynamic lessons in the existing runtime recall/seed path, or pin the lesson
   snapshot in tracked guidance until an explicit project brief refresh.
   Retain explicit preview/apply for an owner-chosen refresh; do not introduce
   another memory store. The exact policy requires owner review.
4. Before claiming a future historical caller, add bounded write receipts at
   the common writer boundary: origin (brief/health/notify), project/target,
   process/time, old/new hashes, dirty/preflight verdict. Record no instruction
   text, memory text, credentials or private session contents. This is a
   proposed source-level instrument, not a live filesystem watcher.

No product code or installed behavior is changed by this audit. The proposed
policy and any runtime instrumentation remain unimplemented pending the
coordinator's owner review. No full suite, native build, provider call, install,
land or push is part of this unit.
