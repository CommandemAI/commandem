---
mission_id: m-2823edae
---

# Matrix corpus collection re-check -- 2026-10-15

Status: **re-validated, unchanged, NO-GO**. Task t-7dba1103 ("Collect the
preregistered non-Cardem multi-project and cross-provider corpus") stays
open; this slice collects no new labels and touches no product state.

## Trigger

Lane `claude-research` was assigned t-7dba1103 directly: find the
preregistration, collect exactly what it specifies, validate on a small
sample before scaling (CLAUDE.md's "Validate an experiment on a sample
before the full run"), use local data only, zero paid model calls, and stop
at any criterion that fails or that a model would have to fill. This note
is that validation and its result.

## Preregistration, restated (source: the Data contract)

From `docs/design-592-matrix-training-before-cardem.md` (approved
2026-09-26T18:07:00Z, hash `2757bef6945bffe2a18a52996e9cd38a8455fadb96b83c66f79b68cffc75af03`):

- **Sources.** Session transcripts the local Matrix graph already indexes
  across the three local session providers (Claude, Codex, Gemini), read
  through the existing `sessiongraph` reader. No new data source; no
  transcript content retained in a label.
- **Inclusion.** A session pair the Matrix graph connects: an
  above-threshold `similar` edge, or -- since Mission 606's fix closed the
  "only three reachable cross-provider pairs" blocker -- a below-threshold
  cross-provider review-only candidate. Any non-Cardem project is eligible.
- **Exclusion.** Cardem is excluded absolutely: no Cardem label, candidate,
  or graph node may be admitted at any stage, so Cardem stays unseen for its
  own transfer trial (Mission 591 stays blocked on this Mission).
- **Size targets** (all required before any promotion decision): at least
  120 unique human judgments; at least 8 non-Cardem projects; at least 3
  session providers (when the local inventory supports 3); at least 30
  cross-provider judgments; related and unrelated classes each at least
  40%; no project contributes more than 25% of judgments; duplicate and
  reverse-duplicate pairs count once.
- **Labeling protocol.** A label is an operator judgment captured through
  the Matrix labeling queue (`commandem sessions --label-queue`/
  `--label-batch`, or the labeling queue in the menubar's Matrix pane) or the keyboard
  helper (`scripts/matrix-label.py`). The prereg states, verbatim: "A label
  remains an operator judgment, never an automatic inference from the same
  features being trained." A label retains session IDs, project/provider
  identities, timestamp, feature revision, and feature values -- never
  transcript content.

## What this slice actually did (read-only; zero mutation; zero spend)

1. Re-ran the existing offline validator's discrimination-control suite
   unchanged (`scripts/studies/test_matrix_corpus_sample.py`, 7 tests): all
   pass. Two are the direct discrimination controls this kind of validation
   needs -- a healthy synthetic 120-judgment/8-project/3-provider/balanced
   fixture reads `STRUCTURALLY_ELIGIBLE_ONLY`, and three judgments plus their
   reversed duplicates (60 rows on the wire) still count as 3, not 120, and
   read `NO-GO`. Confirms the instrument can discriminate, not just run.
2. Re-ran `scripts/studies/matrix_corpus_sample.py` (bounded, offline,
   no-refresh, no-provider-call) against the real saved Matrix index and
   feedback ledger under the support dir. Output went to a fresh private
   `0700` root under `/tmp`, files `0600`, content-free (counts and hashes
   only; no session/project identity, title, or transcript text).
3. Cross-checked with a second, independently-coded, purely read-only path:
   `commandem sessions --learning-status --json`. Read `cmd/commandem/
   sessions.go` first to confirm this flag only calls
   `sessiongraph.LoadLinkFeedback` + `InspectTrainingCorpus` -- it never
   calls `loadCombinedSessionGraph`, so it touches no transcripts, no
   embedding adapter, no provider, no refresh. Its numbers matched the
   offline validator exactly.
4. No provider call, embedding call, graph refresh, training run, or
   feedback write happened. No Cardem data was opened or admitted.

## Result: byte-identical to the 2026-10-09 validation

The saved index and feedback ledger are unchanged (same mtimes, same sizes,
same SHA-256 as `docs/mission-592-corpus-sample.md`). No labeling happened
in the intervening six days.

| Criterion | Observed 2026-10-15 | Verdict |
|---|---:|---|
| Cardem exclusion | 0 admitted | PASS |
| Unique human judgments >= 120 | 10 | FAIL |
| Projects >= 8 | 9 | PASS |
| Providers >= 3 | Claude, Codex, Gemini | PASS |
| Cross-provider judgments >= 30 | 3 | FAIL |
| Related/unrelated each >= 40% | 7/10 related (70%), 3/10 unrelated (30%) | FAIL |
| Max project share <= 25% | 3/10 (30%) | FAIL |
| Typed/canonical provenance | 10 valid; 0 invalid/duplicate/conflicting | PASS |
| Candidate pool (informational, not a size gate) | 234 non-Cardem sessions / 25 projects / 3 providers; cached 2026-09-28, 17 days stale | n/a |

Decision: **NO-GO** (unchanged). `launch_authorized: false`,
`provider_calls: 0`, `human_authorship_independently_verified: false`.

| Binding | SHA-256 |
|---|---|
| Saved index, 2,200,254 bytes | `2ac9535d3e91079d269c07ef84e41c5e70decfe0579e10a1d1f8165dac1f0e33` |
| Feedback ledger, 4,155 bytes | `20624da03185251315840c52918a73df61c4dd1dce602363b8f4b4023f9f21cd` |
| Ten-label normalized dataset | `068d8ffd48c2f40021cd25740db9136c67a39a26fc9169ff9c91fb73a1de0c01` |

Private evidence (stdout/stderr + the validator's own dataset/
candidate-sample/verdict JSON) lives under a freshly created
`/tmp/commandem-m592-claude-research.*` `0700` root, `0600` files; not
committed, and removed at the end of this slice per the raw-material
privacy instruction. Nothing beyond the counts/hashes above left that
directory.

## Why this stops here, rather than scaling or substituting

The only missing ingredient is roughly 110 more operator judgments --
including about 27 more cross-provider ones, a shift off 70/30 toward at
most a 60/40 related/unrelated split, and spreading judgments off the
single most-labeled project. Every document in this Mission's history
states the same constraint with increasing explicitness: the original Data
contract ("A label remains an operator judgment, never an automatic
inference from the same features being trained"), the 2026-10-09 corpus
sample validation, and the offline-review-preparation slice ("Missing
judgments cannot be filled by a model or features"). Generating the missing
labels with a model -- even a free local/apple one -- would not be a
smaller version of this task; it would substitute exactly the thing this
pilot exists to measure the model against, corrupting the training/holdout
split it is meant to produce. That is "improvising the design" in the sense
CLAUDE.md's validate-before-scaling directive forbids, not a legitimate
reading of "labeling that needs a model uses free local/apple only." This
lane stops at that gate.

There is also no remaining non-labeling *collection* action available: the
candidate pool (234 non-Cardem sessions, 25 projects, 3 providers) already
exceeds every coverage minimum in the prereg, and Mission 606 already fixed
the one structural blocker that could have made 30 cross-provider judgments
unreachable regardless of operator effort (the below-threshold
cross-provider review pool). Refreshing the live candidate pool further
would not change this verdict -- it is purely operator time at the keyboard
now: roughly 110 keypresses via `commandem sessions --label-queue
--cross-provider` / `--label-batch`, the labeling queue in the Matrix pane, or
`python3 scripts/matrix-label.py`.

## Possible next steps (owner decision; not evaluated or chosen here)

- Do the remaining operator labeling (any of the three existing surfaces
  above) until the table above reads all PASS, then this task can close and
  t-bf7e9918 (train/promote) becomes reachable.
- Accept a reduced-scope pilot with a formally revised, re-approved Data
  contract (smaller minimums) -- a design change, not a collection task.
- Leave Mission 592 at NO-GO/open and keep Mission 591 (Cardem transfer
  trial) blocked until labeling resumes.

## Verification

- `python3 -m unittest scripts.studies.test_matrix_corpus_sample` -- 7/7
  pass (focused, Python only; no Go changed by this slice).
- `scripts/studies/matrix_corpus_sample.py` and `commandem sessions
  --learning-status --json` agree exactly on every count.
- `commandem redact` ran over this file before commit; no secrets flagged.

Task t-7dba1103 remains open. No corpus labels were added, no model was
trained or activated, and no product state (`matrix_index_v2.json`,
`matrix_feedback.jsonl`) was touched by this slice.
