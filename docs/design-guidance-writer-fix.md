---
mission_id: m-77df8e59
---

# Protect tracked guidance and attribute each write

## Trigger and approval

The [writer audit](design-guidance-writer-audit.md) identified three capable
writers of the same generated guidance: explicit `brief --apply`, Health Fix,
and opt-in notification-driven directive sync. It could not identify the exact
historical caller of the saved lessons-only rewrite. That remains unknown.

Owner approval, relayed by the coordinator on 2026-10-20, was “do all of those
and approve experimental progress,” explicitly including this guidance-writer
fix. This unit changes those three writer paths only. It does not run them on
the owner's projects, change auto-sync opt-in, or authorize provider calls.

## Criteria and current-source discrimination

Criteria preceded private synthetic Git fixtures. When any tracked guidance
target has uncommitted changes, each actual writer must leave all three targets
unchanged. Clean directive updates must still work. Preview/read/check/off/ask
and handled-episode controls must not write. New project memory must be a
visible freshness note, with history refreshed only by explicit brief. Healthy
writes must record the actual before/after hashes without recording content.

The initial fixture incorrectly required the entire initialized repository to
be clean, despite unrelated untracked setup files. Those two runs are retained
as **INSTRUMENT_INVALID**, not product evidence. The sole repair scoped that
precondition to CLAUDE.md, AGENTS.md and GEMINI.md.

On unchanged product source at `3d47572e`, the corrected dirty-target baseline
returned naturally with exactly three failing writer leaves and nine file
preservation assertions. Only CLAUDE.md had been dirtied; all three writers
rewrote all three files. The separate policy/receipt baseline had 21 identities:
11 PASS and 10 intended FAIL. Its clean writers, five read-only opposites and
explicit lesson refresh passed; five lessons-policy leaves and three missing
receipt leaves failed, plus their parent statuses. No fixture INVALID remained.

Additional API-free CLI/Health controls had 39 identities: 14 PASS and 25 FAIL,
including 22 semantic leaves and three parents. They exercise staged and
unstaged guidance changes, deletion, nested repositories, unrelated dirt,
non-Git/untracked opposites, and lessons-only Health state. Counts include
parent statuses; they are not counts of independent experiments.

## Shared write boundary

`PlanGuidance` reads all selected target preimages before any write. `Apply`
checks the complete tracked canonical guidance set, including a deleted mirror
not selected for creation. A dirty or unverifiable Git state returns a named
refusal before replacing any target. Unrelated project dirt and untracked
guidance do not constitute a tracked-guidance conflict. A genuinely unchanged
plan is a no-op, even if unrelated or outside-block text is dirty.

Each apply rechecks preimages and Git state before the first rename, then each
target's preimage before its own rename. It prepares unique owned temporary
files rather than sharing a fixed sibling temporary name. It never rolls back
a file that another editor may have changed. Three renames are **not** one
filesystem transaction: later failure returns the actual successful write
count and a visible failure. An editor can race the final check and rename;
this is not a compare-and-swap or universal concurrent-edit guarantee.

Git inspection uses bounded commands without index refresh writes, inherited
repository pins, filesystem monitors, or repository-configured clean filters.
Guidance with an applied filter or concealed index state is deferred as
`guidance_git_state_unknown`; an unrelated configured LFS filter remains inert.
Noncanonical tracked filename casing also defers, including on case-sensitive
hosts; this conservative rule does not promise writes to lowercase guide names.
Git child commands scrub inherited pathspec overrides before inspection.
The generic `AtomicWrite` utility is unchanged for unrelated queue/config users.

## Directive freshness and explicit history refresh

The directive-only composer uses the same module, project-fact and group inputs
as full composition, without selecting new lessons. Health and automatic sync
preserve each target's previous generated history snapshot. Health reports
`brief directives current; recorded lessons differ (refresh explicitly with commandem brief --apply)`
as a passing, nonfixable freshness note when that is the only difference. A real directive/module change still recomposes directives.
Explicit `brief --apply` remains the operation that refreshes current lessons.
The existing directive episode hash still excludes memory.

Old guidance has no cryptographic lesson provenance. Preservation recognizes
only the reserved canonical terminal lesson format inside one valid managed
marker pair. It does not remove headings from outside prose or strip newly
authored directive text. Duplicate/nonterminal reserved tails or an authored
reserved-format collision defer automatic surgery to explicit brief refresh.
Malformed markers retain their refusal. This conservative boundary can refuse
ambiguous legitimate content; it does not pretend that legacy formatting proves
historical authorship.

## Content-free origin receipts

`guidance_writes.jsonl` in the support directory records schema version, time,
random operation ID, fixed writer/trigger names, an opaque project-directory
digest, fixed phase/reason and actual written count. Each fixed guidance
basename carries existence, before SHA256, intended-after SHA256 and whether
that target was written. It contains no guidance, lesson, project-name, path,
command argument, raw Git diagnostic or error payload.

The payload file is private (0600). The reused empty metadata-only advisory
lock follows the existing store lock mode; it contains no receipt content.
Lock failure/refusal never falls back to unlocked writing. An intent is synced
before project mutation; completion/failure records distinguish actual writes
from intended ones. Receipt failure prevents an initial write or returns the
actual written count if it occurs later. A crash after intent does not prove
completion. Receipts are attribution records, not an authenticated audit log.

## Qualification and remaining limits

A first candidate review exposed two additional defects before acceptance:
tracked lowercase aliases bypassed canonical Git path checks on the Mac fixture,
including with inherited literal-pathspec mode, and malformed-mirror preview
reported false success. The healthy canonical-dirty opposite already refused.
Those candidate failures are retained separately from unchanged-product RED.
The corrected candidate passes the same 92 matching identities (23 top-level
tests), including the alias, preview, actual-writer and receipt controls.

The first broader race runs remain graded failed: library 219/220 and CLI/E2E
65/66. Each sole failure used an empty dummy `.git` directory, which the new
preflight correctly refused as unverifiable. One helper now uses a plain
non-Git project and the automatic-sync helper initializes a real isolated Git
repository. Their original assertions were preserved. The unchanged identity
sets then passed: 220 library and 66 CLI/E2E identities, 286 unique scoped race
identities with no failures or skips. All 92 matching identities are included
in that set; overlapping runs are not independent experiments. Scoped vet and
CLI build also passed. The nested E2E executable is ordinarily built; its race
run covers the harness, not an instrumented child executable.

Raw source freezes, natural command closures, original negatives and matching
results are retained under
`orchestration/evidence/codex-guidance-writer-fix-20261020`. Normal commit hooks
are a separate gate recorded in the READY packet. Partial-failure count wording
is source-reviewed; the runtime controls do not induce a later rename failure.

No full suite, live project apply, installed-app behavior, historical caller,
provider call, publication, restart, or universal filesystem-race claim is
implied by the isolated qualification. The coordinator runs full acceptance and
owns product integration after READY.
