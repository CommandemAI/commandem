---
status: PROPOSED
amends: docs/design-592-matrix-training-before-cardem.md (approved 2026-09-26T18:07:00Z, hash 2757bef6945bffe2a18a52996e9cd38a8455fadb96b83c66f79b68cffc75af03)
mission_id: m-2823edae
drafted_at: 2026-10-15
drafted_by: lane claude-research, per owner request relayed by the coordinator
---

# Amendment: weak-train / gold-grade split for Mission 592

**This document is PROPOSED, not approved. Nothing in it authorizes any
code change, data collection, provider call, or product mutation. It is a
design amendment for the owner to accept, reject, or redline.**

## Owner-facing summary (plain language)

Labeling has stalled at 10 of the required 120 human judgments for six weeks.
This amendment splits "label" into two kinds. **Gold** stays what you already
approved: your own judgments from the sampled queue, the only thing ever used
to grade a model. **Weak** is new: signals Commandem already observes when
you use a bridge (which suggestion you accepted, which session you resumed
from, a handoff, an explicit relatedness rating). Weak labels train candidate
models faster but **never** decide whether one ships -- only gold can. New
tests must fail before any promotion is trusted (a shuffled-label control, a
feature-copying cheater), plus a project participation setting so you control
whose data trains anything. Cardem stays excluded either way. Nothing runs
until you approve this and the separate 120-gold-label gate is met or
revised.

## What changes vs the approved prereg

1. **New label category.** The prereg has one label source (the sampled
   queue). This amendment adds a second, lower-trust category ("weak") mined
   from existing behavioral records, with a hard rule: weak labels train,
   they never grade.
2. **The 120-judgment gold gate is UNCHANGED and stays the only evaluation
   set.** This amendment does not lower it, does not let weak labels count
   toward it, and does not change any of the coverage/balance/cross-provider
   thresholds in the approved Data contract.
3. **New leakage and discrimination controls**, specific to weak labels,
   that do not exist in the approved prereg (which only validates the gold
   queue's own sampling).
4. **New project participation preference** (include/exclude by project/tag/
   group, privacy-sensitive default-out, frozen per-run manifest). Not in
   the approved prereg at all.
5. **The GNN go/no-go gate is UNCHANGED** (500 judgments / 10 projects / 3
   providers / topological residual analysis, all on gold). This amendment
   adds a comparative promotion gate the GNN must clear against the
   interpretable scorer, also graded on gold only.

Everything else in the approved prereg -- Cardem exclusion, grouped
leave-one-project-out evaluation, the interpretable scorer's existing
promotion thresholds, rollback behavior, activation recording -- is
unchanged and restated here only where a weak-label control touches it.

## 1. Label taxonomy

### GOLD (unchanged from the approved prereg)

Operator judgments captured through the existing sampled labeling queue
(`internal/sessiongraph`'s `BuildLabelQueue`, surfaced via
`commandem sessions --label-queue`/`--label-batch`, the Matrix sheet, or
`scripts/matrix-label.py`), written to `matrix_feedback.jsonl`. **This is
the only label source ever used for evaluation or promotion.** The
≥120-judgment / ≥8-project / ≥3-provider / ≥30-cross-provider / 40-60%
class-balance / ≤25%-per-project criteria from the approved Data contract
are the GRADING set's admission criteria and do not change. Nothing in this
amendment adds a second path into `matrix_feedback.jsonl` or into the
grouped leave-one-project-out evaluation `TrainLinkModel` already runs.

### WEAK (new)

A behavioral signal recorded when a human actually used a Matrix-surfaced
candidate, never an inference drawn from the same six features the scorer
consumes (`internal/sessiongraph/learning.go`'s `LinkFeatures`: `similarity`,
`shared_file`, `shared_mission`, `same_model`, `cross_provider`,
`time_proximity`, feature revision `matrix-link-features-v1`). Weak labels
train a candidate model only; they can never appear in the grading set and
can never, by themselves, promote anything.

Each signal below is enumerated against what the code actually does today
(read 2026-10-15, cited by path). Two of the four are confirmed end-to-end;
two need new extraction code (not written here -- this is a design doc) or
a UI control that does not exist yet. Where the mapping from the owner's
own phrasing to a specific code path is an interpretation rather than a
confirmed 1:1 match, it is marked **INTERPRETATION -- confirm**.

| # | Signal | Source (file / event) | Implied label | Expected noise / failure modes | Exists today? |
|---|---|---|---|---|---|
| W1 | **Matrix suggestion accept/dismiss.** The in-chat Matrix bridge offer: the user selects zero or more offered candidates (`toggleMatrixBridgeSelection`) and either seals the bridge (`continueWithMatrixBridge`) or discards it (`cancelMatrixSuggestion` / `startMatrixTransitionClean`). | `menubar/Sources/CommandemMenuBar/ChatActions.swift` (`toggleMatrixBridgeSelection`, `continueWithMatrixBridge`, `cancelMatrixSuggestion`, `startMatrixTransitionClean`), `ChatComposerViews.swift` (`MatrixBridgeReviewCard`). Sealed selections persist Go-side per turn via `internal/contextmanifest.Manifest`/`Entry` (fields `MatrixNodeID`, `NativeSessionID`, `State`), written under `support.Path("context_manifests")`. | A candidate toggled ON and present in a successfully sealed bridge -> weak `related` (the current session, the candidate's source session). A candidate shown in a sealed card but left untoggled -> weak `unrelated`, LOWER confidence (not selecting is not the same as judging unrelated -- the user may simply not have needed it right now). A full cancel/clean-start discards the whole card **without a per-candidate verdict** -- must be dropped entirely, never inferred as "unrelated" for every shown candidate. | Candidates are pre-ranked and pre-filtered by the SAME deterministic baseline score (the sampling doc: Matrix "ranks uncertain deterministic-baseline links"), so acceptance is conditioned on the thing being trained -- see leakage control L1 below. UI click-through noise (fast multi-select). | **Partially.** The Swift-side action and the per-turn `contextmanifest` write are confirmed in code. No Go-side extractor yet walks `context_manifests/*.json`, resolves `MatrixNodeID`/`NativeSessionID` to a canonical unordered session pair in `matrix_feedback.jsonl`'s shape, and classifies selected/shown-unselected/dropped-by-cancel. That extractor is new work this amendment would authorize scoping, not code shipped here. |
| W2 | **Resume-from-another-session.** A `PolicyMatrixBridge` or `PolicyEditableHandoff` transition decision that is `Basis: "user_explicit"` (reason codes `cross_project_continue`, `owner_change_continue`) and actually seals, resuming the new session from a specific prior one (`Plan.NativeResume.TargetNativeSessionID` / `TargetMatrixNodeID`). | `internal/transitionplan/transitionplan.go` (`choosePolicy`, `Decision`, `NativeResume`), persisted per turn in `contextmanifest.Manifest.TransitionRef`. **Explicitly excludes `PolicyNativeResume`**, which continues the SAME session/owner identity -- that is one session, not a pair, and labels nothing. | A sealed, user-explicit cross-project/cross-owner resume -> weak `related`, HIGHER confidence than W1 (an explicit resume is the strongest single deliberate action in the product: the user chose to continue work FROM that specific session). | Is a strict subset of W1's "accept" case, so W1 and W2 must be deduplicated, not double-counted, when both fire for the same sealed bridge (see leakage control L4). A `saved_preference` reason code (`saved_matrix_bridge`) reflects a standing default applied automatically, not a fresh per-pair judgment on THIS pair -- exclude those or weight them down. `choosePolicy`'s own candidate matching reads the same baseline-scored Matrix node lookup, so it shares W1's confirmation-bias concern (control L1). | **Decision machinery and per-turn persistence exist** (confirmed). No extractor yet mines "sealed, user-explicit, resume-typed" transitions out of `context_manifests` into weak pairs. |
| W3 | **Handoffs.** `commandem handoff <target> "<task>"` origin -> target project dispatch. | `cmd/commandem/handoff.go`, `internal/handoff.Briefing{Origin,Target}`, a board post (`internal/board`), a staged `AgentRun{Kind:"handoff"}`. | An origin -> target handoff is PROJECT-level relatedness evidence, not a session pair. Turning it into a weak session-pair label requires picking one session in each project near the handoff's timestamp (e.g. origin's most recent session before, target's first session the runner executes after) -- an extra inferential join with its own error rate that must be disclosed, never presented as session-level ground truth. | `handoff.Briefing` carries **no `SessionID`/`RunID` field at all today** (confirmed by reading the struct, line ~87-108) -- only project names, roadmap text, commits, open tasks. "Closest session in time" can pick the wrong session in a project with concurrent work. Routine/templated handoffs are operational cooperation evidence, not content relatedness. `tell all` broadcast notes (already discouraged by this repo's own standing directives for being mis-scoped) must be excluded -- they are fan-out, not a targeted judgment. | **Project-level pairing exists; session-level linkage does not.** A project-to-session time-join resolver is new work. This is the single noisiest signal proposed -- see promotion-gate note below; it should enter an ablation, not the default weak set, until shown not to hurt. |
| W4 | **Cross-agent bridge accept/reject** and **explicit links** (owner's two remaining phrases, folded into one signal below -- see interpretation note). | `internal/relationshipfeedback` (`related`/`unrelated`/`unsure`), reachable today only via `commandem transition feedback --manifest-owner <id> --manifest-turn <N> --relationship related\|unrelated\|unsure [--candidate <id>]` (`cmd/commandem/transition_feedback.go`). | An explicit, human-authored related/unrelated/unsure judgment tied to one delivered candidate -> weak label with the OUTCOME taken at face value (it is a real human judgment, not an inference). | **Despite being human-authored, this is NOT eligible for GOLD** (see rationale below) because it is opportunistically sampled: a candidate can only be rated if it was already delivered, and delivery is gated by the same baseline score the scorer produces -- so every rated pair is pre-filtered toward "probably related," which would make a "beats the baseline" evaluation circular if mixed into grading. It has none of the gold queue's coverage/balance/stratification guarantees. | **INTERPRETATION -- confirm with owner.** `relationshipfeedback.Record` and the `--relationship` CLI flag exist and are wired through `transition_feedback.go`. But the only live UI control found (`MatrixBridgeFeedbackBar` in `ChatComposerViews.swift`, `rateLastMatrixBridge`/`dismissMatrixBridgeFeedback` in `CommandemChat.swift`) calls `commandem transition feedback --rating` (useful/distracting/stale -- `internal/bridgefeedback`, CONTENT usefulness), not `--relationship`. The package doc comment for `bridgefeedback` says explicitly: "Bridge outcome values stay distinct from the related/unrelated judgments used by the relationship labeling queue" -- so bridge content-usefulness must NOT be used as a relatedness proxy at all; it answers a different question. `relationshipfeedback` is CLI/API-reachable but **has no menubar UI entry point today**, so this weak signal will be sparse-to-empty until either (a) a UI control is added, or (b) the owner confirms a different mechanism was meant by "explicit links" (e.g. something in `internal/collabsync`, which was not found to have a session-relatedness link feature on inspection). Flagging rather than guessing further. |

### Rationale: why W4 is weak, not gold, despite being an explicit human judgment

The approved prereg's gold queue exists to buy three specific guarantees a
model's evaluation needs: **stratified coverage** (every project/provider/
cross-provider cell gets a chance to be sampled, including ones the baseline
scores low), **class balance** (unrelated pairs are deliberately oversampled
since real traffic skews related), and **independence from the scorer's own
ranking** (the sampler explicitly also includes "a seeded random fraction").
A W4 judgment can only exist for a pair the product already decided to
surface as a candidate bridge -- which is itself a function of the baseline
score. Training on it is fine (directionally informative signal); grading
on it would let the baseline mark its own homework. This is the same reason
L1 below exists.

## 2. Leakage controls

**L1 -- Selection-conditioning control (confirmation-bias, not classic
leakage, but must be checked before any weak signal is trusted).** For W1,
W2, and W4, the candidate pool a human ever gets to accept/reject/resume/
rate is pre-filtered and pre-ranked by the exact six features
(`LinkFeatures`) the interpretable scorer uses. Before any weak-trained
model is evaluated, report the weak set's label distribution **broken out
by the baseline score band of the pair at offer time**. If accept-rate is
~monotonic in baseline score with little independent variance (e.g. >90%
accept in the top decile, <5% in the bottom), the weak signal is mostly
re-encoding the existing baseline and should be marked LOW VALUE in the
amendment's status report (still usable for training per the design, but
disclosed as adding little beyond what the baseline already knows).

**L2 -- Feature-copy test (the leakage test proper).** A weak signal must
not be *derived from* the same `LinkFeatures` fields the scorer consumes,
either directly or as a disguised re-encoding. Concretely: for every weak
label source, enumerate the exact fields read to produce the label (e.g. W1
reads `MatrixNodeID`/`NativeSessionID`/`State`; W3 reads project names and a
timestamp) and confirm NONE of `similarity`, `shared_file`, `shared_mission`,
`same_model`, `cross_provider`, `time_proximity` appears, directly or via a
value that was itself computed from them (e.g. a UI ranking position IS
computed from `similarity` and counts as a feature-copy even though it is
not literally one of the six field names). Where a source's label is only
reachable by first consulting the baseline score (true for W1/W2/W4's
candidate-set membership, not for the label VALUE itself), that is an L1
selection-conditioning case, not an L2 leak -- the two controls are
deliberately separate because they catch different failure shapes: L2 is
"the label is a repackaged feature value" (must be IMPOSSIBLE by
construction), L1 is "the labeled population is a biased sample of
feature-space" (must be MEASURED and disclosed, not assumed absent).

**L3 -- Gold/weak disjointness, at both session and project level.** No
session pair that appears in `matrix_feedback.jsonl` (gold) may also appear
in the weak training set, and no SESSION that appears in any gold pair may
appear in any weak pair used for training (session-level disjointness, not
just pair-level -- a session can appear in multiple pairs). Additionally, no
PROJECT contributing to a gold held-out fold may contribute weak-trained
pairs that touch the SAME project's sessions in that fold (project-level
disjointness), mirroring the approved prereg's existing grouped
leave-one-project-out split. This is checked mechanically: compute the set
of session IDs and project names appearing in gold, and refuse to admit any
weak pair touching either set into that fold's training data.

**L4 -- Dedupe, reverse-dedupe, and cross-signal dedupe.** Within weak
labels: a duplicate or reverse-duplicate unordered pair counts once (same
rule as gold, `matrix_feedback.jsonl`'s "newest ledger entry wins"). Across
weak signals: W2 is a strict subset of W1's accept case (every sealed,
user-explicit resume is also a sealed W1 accept) -- when both fire for the
same transition, keep the HIGHER-confidence W2 label and drop the W1
duplicate, never sum them as two independent votes.

**L5 -- Timestamp cutoffs.** A weak label's `CreatedAt` must be no earlier
than the feature revision it was scored under (`matrix-link-features-v1`'s
effective date) and no later than the training run's frozen cutoff. A weak
signal recorded after a gold-fold's evaluation cutoff but using session data
from before it is still admissible for training (it is a new judgment on
old data, not time travel) but must be stamped with the judgment time, not
the session time, for cutoff purposes.

## 3. Discrimination controls (must be seen RED before any promotion)

Per CLAUDE.md's validate-before-scaling directive ("a check that can only
ever produce one outcome validates nothing"), every control below must be
run against a synthetic case engineered to FAIL and observed failing before
it is trusted to pass real data.

1. **Label-shuffled weak set must not beat baseline on gold.** Take the real
   weak training set, randomly permute its outcome labels (breaking the
   true label/pair association while preserving the label distribution and
   every feature value), train a candidate model on the shuffled set, and
   evaluate it on gold. It MUST score no better than the deterministic
   baseline (within noise) on gold log loss/accuracy. If a shuffled-label
   model beats baseline, the pipeline is leaking signal through something
   other than the weak labels themselves (e.g. a feature engineered from
   the shuffle-invariant structure of the data) and training is blocked
   until found.
2. **Feature-copy cheater must be caught by L2, not by accident.** Construct
   a synthetic weak-label source whose label is literally
   `outcome = (similarity > threshold)` (a direct feature copy) and confirm
   L2's enumeration step flags it before it ever reaches training. This is
   the "synthetic cheater must score as cheating" control the owner's
   validate-before-scaling directive requires by name.
3. **Known-unrelated control pairs.** A small fixed set of session pairs
   from provably unrelated projects (different tech stack, different time
   period, no shared file/mission/model by construction) must score
   `unrelated` under both the baseline and any weak-trained candidate. A
   candidate that scores these pairs `related` fails regardless of its
   aggregate gold metrics -- this is a sanity floor, not a substitute for
   the gold evaluation.
4. **Known-good control pairs.** The inverse: a small fixed set of pairs
   known related by construction (synthetic, like the existing
   `internal/continuityfixtures` controls) must score `related`. Neither
   control set is drawn from real user data, matching the existing
   synthetic/actual separation discipline already used across this
   Mission's prior validation slices.
5. **Selection-conditioning floor (ties to L1).** If the weak set's
   label distribution is >95% one class after L1's score-band breakdown
   (i.e. nearly every offered candidate was accepted), the weak set is
   declared too degenerate to train a useful discriminator from and
   training is skipped for that signal until more negative (dismissed/
   unselected) instances accumulate naturally. This must be seen RED on a
   synthetic near-constant-label fixture before being trusted to pass on
   real data that happens to be more balanced.

## 4. Promotion gates

**(a) Interpretable scorer, weak-assisted.** The existing promotion gate in
`internal/sessiongraph/learning.go`'s `TrainLinkModel` is UNCHANGED and
remains the only gate that activates the deterministic calibrator: macro
project-held-out log loss below baseline, macro accuracy no worse than
baseline, ≥75% of held-out project folds improved
(`ImprovedFolds*4 >= ProjectFolds*3`), cross-provider log loss regression
bounded at 0.05. **All of these metrics are computed on GOLD only.** Weak
labels may be used to pre-train or regularize a candidate's weights before
this gate runs (e.g. as an initialization or an auxiliary loss term), but
the gate itself never sees a weak label, and a candidate that only passes
because weak pre-training biased it toward the gold fold's own distribution
is exactly what L1/L3 exist to catch beforehand.

**(b) GNN go/no-go.** The approved prereg's GNN gate is UNCHANGED: at least
500 gold judgments across at least 10 projects and 3 providers, sufficient
multi-hop graph structure for grouped folds, and residual analysis showing
systematic topological errors the interpretable model cannot capture -- all
evaluated on gold. This amendment adds ONE new comparative requirement on
top, since a GNN trained partly on weak labels needs a higher bar than "it
clears the same gate the interpretable scorer clears":

> The GNN must beat the interpretable (already-promoted) scorer **on the
> gold grading set** by a preregistered margin, reported with a project-
> level bootstrap confidence interval. **Preregistered margin:
> ≥0.03 absolute reduction in macro project-held-out log loss**, with the
> interval's upper bound still showing improvement (not merely the point
> estimate) -- a weaker standard than requiring the interval to exclude
> zero entirely, matching the approved prereg's existing acknowledgment
> that a wide interval is an honest small-sample limitation, not
> disqualifying, PROVIDED the point estimate and bound both clear the
> margin. If the GNN does not clear this margin, it is a **no-go**
> regardless of how much weak-label training improved its raw numbers --
> the interpretable scorer stays active.

The 0.03 figure is a proposed default, not derived from data (none exists
yet at 500+ gold labels) -- the owner should treat it as a placeholder to
accept, tighten, or loosen, not a measured constant.

## 5. Project participation preference

Reuses the existing `internal/privacy.Classification` field
(`public`/`internal`/`confidential`/`restricted`, already on every
project's policy) and the `ScopeMemory`-style opt-in pattern already
established for workspace isolation (`internal/workspace`), rather than
inventing a new privacy primitive:

- **Global default** in `settings.toml`: `matrix.include` / `matrix.exclude`
  lists accepting exact project names, `tag:<name>`, and `group:<name>`
  (mirroring the existing `--group`/`--tag` selector vocabulary used across
  the fleet-broadcast verbs).
- **Per-project override**: `commandem.toml`'s `[matrix]` table, field
  `participate = true|false`, overriding the global default for that one
  project (same precedence rule as the existing `[hooks]` per-hook
  overrides: manifest overrides global).
- **Privacy-sensitive default-out.** A project whose
  `privacy.classification` resolves to `confidential` or `restricted`
  (`ProjectPolicy.EffectiveClassification`) defaults to EXCLUDED from both
  gold sampling and weak-signal mining unless its own `commandem.toml`
  explicitly sets `[matrix] participate = true`. `public`/`internal`
  (the existing default classification) stay included by default, matching
  current behavior -- this is new restrictiveness only for already
  privacy-flagged projects, not a behavior change for the common case.
- **Cardem hard-excluded, unconditionally.** The existing case-insensitive
  project-name check (`internal/sessiongraph/learning.go`, two sites:
  `ValidateTrainingCorpus` and the split-construction path) stays and is
  NOT overridable by any participation preference -- `[matrix]
  participate = true` on a project literally named Cardem must still be
  refused. This is a hard floor, not a default, exactly like the approved
  prereg's existing Cardem exclusion.
- **`commandem matrix projects` (new, read-only)**: lists every registered
  project, whether it is currently IN or OUT of gold sampling and weak
  mining, and WHY (global default / tag match / per-project override /
  privacy classification / Cardem hard-exclusion) -- the same
  "disclosure, not just enforcement" doctrine this project applies to the
  `policy`/`hooks` surfaces elsewhere.
- **Frozen per-run manifest.** Every training run (gold evaluation, weak
  pre-training, or a full GNN run) records the EXACT resolved project
  participation set (names, not just the rule) at the moment it started,
  alongside the existing frozen dataset hash / feature revision / split
  seed the approved prereg already requires. A later preference change
  never silently changes what an already-run experiment's reported numbers
  mean.
- **Settings UI toggle**: a menubar Settings control mirroring the existing
  per-project toggles elsewhere in Settings (e.g. hook prefs), writing the
  same `[matrix] participate` field `commandem manifest --write` already
  knows how to apply comment-preservingly -- no new write path needed.

## 6. What would mean this amendment is broken, and the sample-validation step

**This amendment is broken if any of the following is observed:**

- A label-shuffled weak set (discrimination control 1) beats the
  deterministic baseline on gold. This would mean the pipeline leaks signal
  outside the labels themselves, and no promotion gate downstream can be
  trusted until the leak is found and closed.
- The synthetic feature-copy cheater (discrimination control 2) is NOT
  caught by L2's enumeration. This would mean L2 is a paper rule, not an
  enforced one, and every weak signal needs re-auditing.
- L1's score-band breakdown shows a weak signal is near-constant-label
  (control 5) and it is used for training anyway without the degenerate-set
  skip firing. This would mean a model is being trained to predict almost
  nothing but "the UI showed it to me," which is not a relatedness signal.
- A weak pair is found, after the fact, sharing a session with a gold pair
  in the same evaluation fold (L3 violated). This would silently inflate
  the gold evaluation's apparent performance and must trigger a full
  dataset-hash invalidation of any affected run, not a quiet patch.
- Cardem admits via ANY path -- gold, weak, or a participation-preference
  misconfiguration. This is the one failure mode that makes the whole
  Mission's purpose (an untouched external transfer test) void, not just
  this amendment.
- The GNN promotion gate (4b) is satisfied by a model that regresses on
  ANY individual held-out project fold by more than the interpretable
  scorer's own existing per-fold tolerance, even while clearing the
  aggregate 0.03 margin. Aggregate improvement masking a real per-project
  regression would be exactly the "nominal GNN that memorizes projects"
  failure mode the approved prereg's GNN section already warns against.

**Sample-validation step required before any full weak-label training run**
(per CLAUDE.md's "validate an experiment on a sample before the full run"):
before mining weak labels from the full session history, run the complete
weak-extraction pipeline (W1-W4, L1-L5, discrimination controls 1-5) against
a BOUNDED sample -- the same scale discipline the 2026-10-09 and 2026-10-15
corpus validations already used (a fresh private `0700`/`0600` study root,
content-free published counts, no Cardem admission, zero provider calls).
The sample must demonstrate:

1. At least one real weak label extracted from each of W1-W3 that exist in
   the current data (W4 may legitimately be empty pending the UI/
   interpretation decision above -- that is a reportable finding, not a
   blocking failure of the sample).
2. Discrimination controls 1-4 run against SYNTHETIC fixtures (not real
   weak labels) and observed in their expected RED/GREEN state, exactly as
   the existing `scripts/studies/test_matrix_corpus_sample.py` pattern
   already does for the gold queue.
3. L1's score-band report computed on the real sample, published (counts
   and bands only, no transcript content), even if it shows the signal is
   LOW VALUE -- a negative finding here is itself the validation succeeding,
   not failing.
4. Every criterion in this section reported PASS/FAIL/UNKNOWN explicitly,
   the same table discipline `docs/mission-592-corpus-collection-2026-10-15.md`
   already used for the gold queue's re-check.

Only after that sample-validation step passes, and only with explicit
owner go-ahead, does a full-scale weak-label mining run proceed. The
existing gold-queue NO-GO (10/120 judgments, documented in
`docs/mission-592-corpus-collection-2026-10-15.md`) is UNCHANGED by any of
this -- weak-label training can begin independently of gold reaching 120
(weak labels train regardless), but **no promotion decision of any kind can
be made until gold reaches 120 and passes every existing coverage/balance
criterion**, exactly as approved.

## Verification (for whichever slice implements this, not performed here)

- Unit tests covering L1-L5 against both synthetic positive and synthetic
  negative fixtures (each control seen RED before GREEN, per this
  project's evidence directive).
- The five discrimination controls in section 3, each run against an
  engineered-to-fail case first.
- A frozen fixture regenerating weak-extraction output byte-for-byte, the
  same discipline `TrainLinkModel`'s gold path already has.
- `commandem matrix projects --json` tested against synthetic
  include/exclude/classification/Cardem combinations covering every
  resolution path in section 5.
- This document itself is DOCS ONLY -- no code, data collection, or model
  call was performed to produce it. All code citations above were obtained
  by reading the repository's current source, not by executing it.

## Decisions the owner must make

1. **Approve, reject, or redline the gold/weak split itself** (section 1) --
   specifically, confirm that an explicit `relationshipfeedback`
   (related/unrelated/unsure) judgment should be WEAK rather than GOLD
   despite being human-authored, for the selection-bias reason given.
2. **Confirm or correct the W4 mapping** -- does "cross-agent bridge
   accept/reject" and "explicit links" refer to `internal/relationshipfeedback`
   (CLI-reachable, no UI yet), or to something else not found in this
   survey? If the former, should a menubar UI control be scoped to surface
   it, given it currently has no live entry point?
3. **Set or revise the GNN comparative-margin default** (section 4b,
   proposed ≥0.03 absolute log-loss reduction with the bootstrap interval's
   lower bound still improving) -- this number is a placeholder, not a
   measured constant.
4. **Decide whether W3 (handoffs) ships in the default weak set or stays
   ablation-only** given it is the noisiest signal and currently has no
   session-level linkage at all (project-level only).
5. **Approve the project-participation preference's default-out rule**
   (section 5: `confidential`/`restricted` classified projects excluded
   unless explicitly opted in) -- confirm this is the right default
   direction, and whether the Settings UI toggle should ship in the same
   slice as the CLI/manifest fields or follow later.
