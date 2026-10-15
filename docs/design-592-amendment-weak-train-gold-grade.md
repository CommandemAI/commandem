---
status: APPROVED 2026-10-15 with owner changes
amends: docs/design-592-matrix-training-before-cardem.md (approved 2026-09-26T18:07:00Z, hash 2757bef6945bffe2a18a52996e9cd38a8455fadb96b83c66f79b68cffc75af03)
mission_id: m-2823edae
drafted_at: 2026-10-15
drafted_by: lane claude-research, per owner request relayed by the coordinator
approved_at: 2026-10-15
approved_by: owner, relayed by the coordinator
---

# Amendment: weak-train / gold-grade split for Mission 592

**APPROVED 2026-10-15, with six owner changes from this draft's
recommendations (summarized immediately below, folded into the relevant
sections, and recorded in full in "Owner decisions (resolved 2026-10-15)"
at the end). Approval authorizes the DESIGN described here. It does not by
itself authorize code, data collection, or provider spend -- the
sample-validation step in section 6 and the existing 10/120 gold-queue
NO-GO still gate any full-scale run, unchanged.**

**Owner changes vs. this draft's recommendations, at a glance:**

1. **Gold capture moves to the point of use.** The owner's own framing:
   "users aren't gonna want to do the labeling manually... but maybe they
   can give feedback optionally like 'this is a bad recommendation'." Every
   Matrix/bridge suggestion gets an OPTIONAL, one-tap 👍/👎 (👎 offers
   one-tap reason chips: wrong project / too old / not relevant), never
   required, never a modal. That inline judgment, and the existing CLI-only
   `internal/relationshipfeedback` rating it generalizes, count as **GOLD,
   not weak** (the draft recommended weak; the owner reversed it -- see the
   revised "GOLD" section below and the safeguards added because of it).
   This also resolves the open "W4 needs a UI control" question: the
   control IS this inline affordance.
2. The GNN comparative margin (>=0.03 absolute log-loss reduction on gold,
   with a confidence interval) is confirmed **as proposed**.
3. **Handoffs (W3) are in the default weak training set**, not
   ablation-only (the draft recommended ablation-only; the owner reversed
   it), with a mandatory ablation run reported alongside every promotion
   evaluation regardless.
4. **The shipped product's own promote/rollback decision no longer waits on
   any of this labeling at all.** It is governed by ONLINE, content-free
   engagement metrics already observable from normal use -- suggestion
   accept rate, dismiss rate, 👎-per-100-suggestions, ignore rate -- with a
   preregistered-metric, minimum-sample holdout A/B gating any scorer/model
   change, surfaced through the existing `commandem metrics` surface. See
   the new "(0) Product ship/rollback gate" in section 4.
5. **Consequently, the 120-judgment gold set and both offline promotion
   gates (interpretable scorer, GNN) are RESEARCH-ONLY** -- Mission 592's
   own science (does a learned scorer or GNN beat the deterministic
   baseline, and does Cardem stay an untouched transfer test), optional,
   and never by themselves a product ship gate. The product's actual
   ship/rollback decision uses (4) exclusively.
6. Privacy-sensitive (confidential/restricted) projects are **included by
   default** in Matrix participation; the draft's default-out
   recommendation was NOT confirmed. The owner excludes a project
   explicitly via `matrix.exclude` or `[matrix] participate = false`. This
   decision is Matrix-only -- memory recall's own share default is a
   separate decision handled elsewhere.

## Owner-facing summary (plain language)

Labeling had stalled at 10 of the required 120 human judgments for six
weeks, and you said it plainly: nobody is going to sit down and label
manually, but an optional thumbs-up/thumbs-down on a suggestion you're
already looking at is a different story. So this amendment moves gold
capture to the point of use -- an optional 👍/👎 on every Matrix/bridge
suggestion, with one-tap reason chips on a 👎 -- and counts that, plus the
existing CLI-only relatedness rating it generalizes, as **gold**, same as
your own sampled-queue judgments. **Weak** stays what the draft proposed:
signals Commandem already observes passively (which suggestion you
accepted, which session you resumed from, a handoff). Weak labels train
candidate models faster but **never** decide whether one ships.

And nothing you ship actually waits on any of this labeling anymore. The
PRODUCT's promote/rollback decision now runs on metrics that need zero
labeling -- accept rate, dismiss rate, thumbs-down rate, ignore rate -- with
a small pre-committed A/B before any scorer change goes out. The 120-gold-
judgment set and the research gates built on it (does a learned scorer or a
graph model beat the simple baseline) become your own side experiment:
real science worth finishing, interesting either way, but no longer
something a shipped feature sits behind. New tests must fail before any
research-track promotion is trusted (a shuffled-label control, a
feature-copying cheater), plus a project participation setting so you
control whose data trains anything -- defaulted to INCLUDED now, not
excluded, so you opt a project out rather than back in. Cardem stays
excluded either way. Nothing beyond this design runs until the
sample-validation step and (for the research track only) the separate
120-gold-label gate are met.

## What changes vs the approved prereg

1. **New label category, and a new gold capture mechanism.** The prereg has
   one label source (the sampled queue) captured through a review tool.
   This amendment adds a second, lower-trust category ("weak") mined from
   existing behavioral records, with a hard rule: weak labels train, they
   never grade. It also adds a second GOLD capture path -- an inline,
   optional 👍/👎 at the point a suggestion is shown -- that generalizes the
   already-shipped but UI-less `internal/relationshipfeedback` CLI rating.
   Both new gold provenances are self-selected (a human only rates what the
   product already chose to surface), so new safeguards apply to the
   combined gold set (see the GOLD section).
2. **The 120-judgment gold gate is UNCHANGED as a gate's INTERNAL mechanics**
   (coverage/balance/cross-provider thresholds in the approved Data
   contract do not move), but its ROLE changes: it is RECLASSIFIED as a
   RESEARCH-ONLY evaluation set for Mission 592's own experiment, not a
   product ship gate (see item 6 below). Weak labels still never count
   toward it.
3. **New leakage and discrimination controls**, specific to weak labels,
   that do not exist in the approved prereg (which only validates the gold
   queue's own sampling).
4. **New project participation preference** (include/exclude by project/tag/
   group, privacy-sensitive INCLUDED by default, frozen per-run manifest).
   Not in the approved prereg at all.
5. **The GNN go/no-go gate is UNCHANGED** (500 judgments / 10 projects / 3
   providers / topological residual analysis, all on gold). This amendment
   adds a comparative promotion gate the GNN must clear against the
   interpretable scorer, also graded on gold only -- and, like item 2,
   reclassifies the whole gate as research-only (item 6).
6. **New: an ONLINE product ship/rollback gate that needs no labeling at
   all.** Not in the approved prereg, and not in this draft's original
   recommendation either -- the owner's addition that makes items 2 and 5
   research-only rather than production gates. Suggestion accept/dismiss/
   👎/ignore rates, read from normal use, with a preregistered holdout A/B
   for any scorer or model change. See section 4(0).

Everything else in the approved prereg -- Cardem exclusion, grouped
leave-one-project-out evaluation, the interpretable scorer's existing
promotion thresholds, rollback behavior, activation recording -- is
unchanged and restated here only where a weak-label control or the
research/product split touches it.

## 1. Label taxonomy

### GOLD (expanded 2026-10-15 by owner decision -- see the lead-in summary)

Three provenances now feed the combined gold set. All three are GOLD (used
for grading/evaluation); only weak signals (below) are train-only.

1. **Sampled-queue judgments** (unchanged mechanics from the approved
   prereg). Operator judgments captured through the existing sampled
   labeling queue (`internal/sessiongraph`'s `BuildLabelQueue`, surfaced via
   `commandem sessions --label-queue`/`--label-batch`, the Matrix sheet, or
   `scripts/matrix-label.py`), written to `matrix_feedback.jsonl`.
   Stratified, balance-engineered, and independent of the baseline score by
   design (the sampler includes a seeded random fraction). **Its ROLE is
   reclassified by this amendment to RESEARCH-ONLY -- see section 4(0)/(a):
   it is no longer, on its own or combined with the other two provenances
   below, a product ship gate.**
2. **CLI-explicit relationship ratings** (already shipped). Operator
   `related`/`unrelated`/`unsure` judgments recorded via
   `commandem transition feedback --manifest-owner <id> --manifest-turn <N>
   --relationship related|unrelated|unsure [--candidate <id>]`
   (`cmd/commandem/transition_feedback.go`, `internal/relationshipfeedback`).
   **OWNER DECISION 2026-10-15: counts as GOLD, not weak** -- this draft
   originally recommended WEAK for exactly this signal (kept below as
   "Superseded rationale" for the record, since the selection-bias concern
   it raises is real and is what the safeguards in this section exist to
   address, not something the owner's reversal makes moot).
3. **Inline point-of-use feedback** (NEW, owner decision 2026-10-15,
   the primary gold-capture mechanism going forward). Every Matrix/bridge
   suggestion gets an OPTIONAL, one-tap 👍/👎 at the moment it is shown --
   never required, never a modal. A 👎 offers one-tap reason chips (wrong
   project / too old / not relevant). This generalizes provenance 2 onto
   the surface users are already looking at instead of a separate CLI
   invocation; the owner's own framing for why: "users aren't gonna want to
   do the labeling manually... but maybe they can give feedback optionally."
   **Not built today** -- no menubar UI calls `relationshipfeedback` (the
   closest existing control, `MatrixBridgeFeedbackBar` in
   `ChatComposerViews.swift`, rates CONTENT usefulness via
   `internal/bridgefeedback`, a deliberately distinct question per that
   package's own doc comment -- it must not be reused as a relatedness
   proxy). The inline 👍/👎 maps onto `relationshipfeedback.Record`'s
   existing `Outcome` field (👍 -> `related`, 👎 -> `unrelated`); the reason
   chips need a new optional field (e.g. `Reason`) that does not exist on
   `Feedback` today -- schema addition, scoped here, not written here.
   **Mechanical note, so the write-side separation this reverses is
   explicit rather than silently assumed:** `relationshipfeedback` writes
   its own file, `matrix_relationship_feedback.jsonl`, and its package doc
   comment states this is DELIBERATE -- "this package never imports or
   writes sessiongraph, so a live bridge judgment can never bias or inflate
   that gate by construction." This amendment's decision 1 reverses that
   outcome (provenances 2 and 3 now DO feed the gold grading set) but not
   the mechanism: the fix is a new READ-side join at evaluation time
   (`matrix_feedback.jsonl` + `matrix_relationship_feedback.jsonl` ->
   one combined gold set), not collapsing the two files into one write
   path -- the independence `internal/bridgefeedback` still relies on is
   preserved.

**Combined-set criteria and required safeguards.** The ≥120-judgment /
≥8-project / ≥3-provider / ≥30-cross-provider / 40-60% class-balance /
≤25%-per-project criteria from the approved Data contract now apply to the
**combined gold set** (all three provenances together), with two mandatory
safeguards against the self-selection provenances 2 and 3 introduce (a
human only rates a suggestion the product already chose to surface --
the same concern L1 raises for weak signals):

- **Report every grading metric BOTH on the combined gold set AND
  stratified on the sampled-queue subset alone** (provenance 1 only), so
  selection bias from self-chosen ratings (provenances 2 and 3) is visible
  rather than averaged away.
- **Exact promotion rule:** a research-track gate (section 4) is passed
  only if it clears its threshold on the COMBINED set **AND** the
  identical computation restricted to the sampled-subset-alone does not
  flip the verdict from pass to fail. Concretely: if the combined set
  clears baseline but the sampled-subset-alone, graded the same way, does
  NOT clear baseline (or the ≥75%-folds-improved threshold fails
  independently on the subset), the gate counts as **NOT passed** -- a
  self-selected majority may never be the reason a gate the stratified
  sample alone would fail appears to pass.

Gold/weak disjointness (L3) is unchanged and applies across all three gold
provenances together: no session appearing in ANY gold record (either
file) may also appear in the weak training set.

**Expected effect on balance, not just a risk to manage:** 👎 feedback is
expected to skew the combined set toward MORE unrelated labels than
provenance 1 alone produces. The sampled queue's own six-week run sits at
7/10 related (70%) vs 3/10 unrelated (30%)
(`docs/mission-592-corpus-collection-2026-10-15.md`) -- below the 40-60%
balance floor. A low-friction stream of negative judgments is a plausible
fix for both the stalled-labeling problem and the balance shortfall at
once, not merely a parallel capture path to manage risk around.

### WEAK (new)

A behavioral signal recorded when a human actually used a Matrix-surfaced
candidate, never an inference drawn from the same six features the scorer
consumes (`internal/sessiongraph/learning.go`'s `LinkFeatures`: `similarity`,
`shared_file`, `shared_mission`, `same_model`, `cross_provider`,
`time_proximity`, feature revision `matrix-link-features-v1`). Weak labels
train a candidate model only; they can never appear in the grading set and
can never, by themselves, promote anything. (The fourth signal originally
proposed here, W4 -- explicit relationship ratings -- was reclassified to
GOLD by owner decision; see the GOLD section above. It is no longer part of
the weak table below.)

Each signal below is enumerated against what the code actually does today
(read 2026-10-15, cited by path). One is confirmed end-to-end; two need new
extraction code (not written here -- this is a design doc). Where the
mapping from the owner's own phrasing to a specific code path is an
interpretation rather than a confirmed 1:1 match, it is marked
**INTERPRETATION -- confirm**.

| # | Signal | Source (file / event) | Implied label | Expected noise / failure modes | Exists today? |
|---|---|---|---|---|---|
| W1 | **Matrix suggestion accept/dismiss.** The in-chat Matrix bridge offer: the user selects zero or more offered candidates (`toggleMatrixBridgeSelection`) and either seals the bridge (`continueWithMatrixBridge`) or discards it (`cancelMatrixSuggestion` / `startMatrixTransitionClean`). | `menubar/Sources/CommandemMenuBar/ChatActions.swift` (`toggleMatrixBridgeSelection`, `continueWithMatrixBridge`, `cancelMatrixSuggestion`, `startMatrixTransitionClean`), `ChatComposerViews.swift` (`MatrixBridgeReviewCard`). Sealed selections persist Go-side per turn via `internal/contextmanifest.Manifest`/`Entry` (fields `MatrixNodeID`, `NativeSessionID`, `State`), written under `support.Path("context_manifests")`. | A candidate toggled ON and present in a successfully sealed bridge -> weak `related` (the current session, the candidate's source session). A candidate shown in a sealed card but left untoggled -> weak `unrelated`, LOWER confidence (not selecting is not the same as judging unrelated -- the user may simply not have needed it right now). A full cancel/clean-start discards the whole card **without a per-candidate verdict** -- must be dropped entirely, never inferred as "unrelated" for every shown candidate. | Candidates are pre-ranked and pre-filtered by the SAME deterministic baseline score (the sampling doc: Matrix "ranks uncertain deterministic-baseline links"), so acceptance is conditioned on the thing being trained -- see leakage control L1 below. UI click-through noise (fast multi-select). | **Partially.** The Swift-side action and the per-turn `contextmanifest` write are confirmed in code. No Go-side extractor yet walks `context_manifests/*.json`, resolves `MatrixNodeID`/`NativeSessionID` to a canonical unordered session pair in `matrix_feedback.jsonl`'s shape, and classifies selected/shown-unselected/dropped-by-cancel. That extractor is new work this amendment would authorize scoping, not code shipped here. |
| W2 | **Resume-from-another-session.** A `PolicyMatrixBridge` or `PolicyEditableHandoff` transition decision that is `Basis: "user_explicit"` (reason codes `cross_project_continue`, `owner_change_continue`) and actually seals, resuming the new session from a specific prior one (`Plan.NativeResume.TargetNativeSessionID` / `TargetMatrixNodeID`). | `internal/transitionplan/transitionplan.go` (`choosePolicy`, `Decision`, `NativeResume`), persisted per turn in `contextmanifest.Manifest.TransitionRef`. **Explicitly excludes `PolicyNativeResume`**, which continues the SAME session/owner identity -- that is one session, not a pair, and labels nothing. | A sealed, user-explicit cross-project/cross-owner resume -> weak `related`, HIGHER confidence than W1 (an explicit resume is the strongest single deliberate action in the product: the user chose to continue work FROM that specific session). | Is a strict subset of W1's "accept" case, so W1 and W2 must be deduplicated, not double-counted, when both fire for the same sealed bridge (see leakage control L4). A `saved_preference` reason code (`saved_matrix_bridge`) reflects a standing default applied automatically, not a fresh per-pair judgment on THIS pair -- exclude those or weight them down. `choosePolicy`'s own candidate matching reads the same baseline-scored Matrix node lookup, so it shares W1's confirmation-bias concern (control L1). | **Decision machinery and per-turn persistence exist** (confirmed). No extractor yet mines "sealed, user-explicit, resume-typed" transitions out of `context_manifests` into weak pairs. |
| W3 | **Handoffs.** `commandem handoff <target> "<task>"` origin -> target project dispatch. | `cmd/commandem/handoff.go`, `internal/handoff.Briefing{Origin,Target}`, a board post (`internal/board`), a staged `AgentRun{Kind:"handoff"}`. | An origin -> target handoff is PROJECT-level relatedness evidence, not a session pair. Turning it into a weak session-pair label requires picking one session in each project near the handoff's timestamp (e.g. origin's most recent session before, target's first session the runner executes after) -- an extra inferential join with its own error rate that must be disclosed, never presented as session-level ground truth. | `handoff.Briefing` carries **no `SessionID`/`RunID` field at all today** (confirmed by reading the struct, line ~87-108) -- only project names, roadmap text, commits, open tasks. "Closest session in time" can pick the wrong session in a project with concurrent work. Routine/templated handoffs are operational cooperation evidence, not content relatedness. `tell all` broadcast notes (already discouraged by this repo's own standing directives for being mis-scoped) must be excluded -- they are fan-out, not a targeted judgment. | **Project-level pairing exists; session-level linkage does not.** A project-to-session time-join resolver is new work. This is the single noisiest signal proposed. **OWNER DECISION 2026-10-15: included in the DEFAULT weak training set** (this draft originally recommended ablation-only, until shown not to hurt -- reversed). A MANDATORY ablation (train without W3) is still required on every promotion run regardless -- see section 4(a) -- reported alongside, not gating; if including W3 worsens gold metrics beyond noise, that is a reported finding, not a blocker. |

W4 (explicit relationship ratings) is no longer a weak signal -- see the
GOLD section above for its current treatment, the owner's reversal, and the
superseded rationale kept for the record immediately below.

### Superseded rationale: why this draft originally recommended W4 as weak, not gold

**OWNER DECISION 2026-10-15 OVERRODE THIS RECOMMENDATION -- kept verbatim
for the record, because the concern it raises is real and is exactly what
the GOLD section's combined-set safeguards (above) now exist to manage,
not something the reversal makes moot.**

The approved prereg's gold queue exists to buy three specific guarantees a
model's evaluation needs: **stratified coverage** (every project/provider/
cross-provider cell gets a chance to be sampled, including ones the baseline
scores low), **class balance** (unrelated pairs are deliberately oversampled
since real traffic skews related), and **independence from the scorer's own
ranking** (the sampler explicitly also includes "a seeded random fraction").
An explicit relationship rating (or the new inline 👍/👎) can only exist for
a pair the product already decided to surface as a candidate bridge --
which is itself a function of the baseline score. Training on it is fine
(directionally informative signal); grading on it UNCONDITIONALLY would let
the baseline mark its own homework. This is the same reason L1 below
exists, and the reason the GOLD section's combined-set-plus-subset-check
rule exists: not to refuse this signal as gold, but to make its selection
bias visible and non-decisive on its own.

## 2. Leakage controls

**L1 -- Selection-conditioning control (confirmation-bias, not classic
leakage, but must be checked before any weak signal is trusted).** For W1
and W2 (the weak signals), the candidate pool a human ever gets to
accept/reject/resume is pre-filtered and pre-ranked by the exact six
features (`LinkFeatures`) the interpretable scorer uses. Before any
weak-trained model is evaluated, report the weak set's label distribution
**broken out by the baseline score band of the pair at offer time**. If
accept-rate is ~monotonic in baseline score with little independent
variance (e.g. >90% accept in the top decile, <5% in the bottom), the weak
signal is mostly re-encoding the existing baseline and should be marked LOW
VALUE in the amendment's status report (still usable for training per the
design, but disclosed as adding little beyond what the baseline already
knows). (The analogous concern for the two self-selected GOLD provenances --
CLI relationship ratings and inline 👍/👎 -- is handled separately, in the
GOLD section above, by the combined-set-plus-sampled-subset-no-reversal
rule; it is not re-litigated here because those two are now grading-set
members, not training-only.)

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
reachable by first consulting the baseline score (true for W1/W2's
candidate-set membership, and for the two self-selected gold provenances'
candidate-set membership, not for the label VALUE itself in any case), that
is an L1 selection-conditioning case, not an L2 leak -- the two controls are
deliberately separate because they catch different failure shapes: L2 is
"the label is a repackaged feature value" (must be IMPOSSIBLE by
construction), L1 is "the labeled population is a biased sample of
feature-space" (must be MEASURED and disclosed, not assumed absent).

**L3 -- Gold/weak disjointness, at both session and project level.** No
session pair that appears in gold (now spanning both `matrix_feedback.jsonl`
and, per the GOLD section's combined-set expansion, `matrix_relationship_
feedback.jsonl`) may also appear in the weak training set, and no SESSION
that appears in any gold pair, from either file, may appear in any weak
pair used for training (session-level disjointness, not just pair-level --
a session can appear in multiple pairs). Additionally, no PROJECT
contributing to a gold held-out fold may contribute weak-trained pairs that
touch the SAME project's sessions in that fold (project-level
disjointness), mirroring the approved prereg's existing grouped
leave-one-project-out split. This is checked mechanically: compute the set
of session IDs and project names appearing in gold (both files), and refuse
to admit any weak pair touching either set into that fold's training data.

**L4 -- Dedupe, reverse-dedupe, and cross-signal dedupe.** Within weak
labels: a duplicate or reverse-duplicate unordered pair counts once (same
rule as gold, `matrix_feedback.jsonl`'s "newest ledger entry wins"). Across
weak signals: W2 is a strict subset of W1's accept case (every sealed,
user-explicit resume is also a sealed W1 accept) -- when both fire for the
same transition, keep the HIGHER-confidence W2 label and drop the W1
duplicate, never sum them as two independent votes. Within gold: the SAME
session pair can now be rated twice through the two self-selected
provenances (a CLI `--relationship` call and, later, the inline 👍/👎 on the
same or a re-offered candidate) -- newest-timestamp-wins, identical to the
existing gold dedupe rule, never summed as two independent gold judgments.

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

**Two tracks now, not one -- owner decision 2026-10-15, the single biggest
structural change in this amendment.** The approved prereg had one gate
(the gold-only interpretable-scorer threshold, below as (a)) and no
product-level mechanism at all. This amendment first proposed adding a
second gate (b), the GNN comparative margin, still gold-only. The owner
then added a THIRD thing that changes what (a) and (b) are FOR: a
zero-labeling ONLINE gate that is the actual product ship/rollback
mechanism, demoting (a) and (b) to an optional research track. Read (0)
first -- it is what decides what a user actually runs.

**(0) Product ship/rollback gate -- ONLINE, content-free, no labeling
required.** This is the ONLY thing that decides whether a Matrix/bridge
scorer or model change ships to users. It never waits on gold labels,
the 120-judgment set, or either gate below. Metrics, all already
observable from normal use and surfaced through the existing
`commandem metrics` surface (content-free, local, no new data source):

- **Suggestion accept rate** -- fraction of offered Matrix/bridge
  candidates a user selects into a sealed bridge (the same events W1
  already reads: `toggleMatrixBridgeSelection`, `continueWithMatrixBridge`).
- **Dismiss rate** -- fraction explicitly discarded
  (`cancelMatrixSuggestion` / `startMatrixTransitionClean`).
- **👎-per-100-suggestions** -- from the new inline point-of-use control
  (GOLD section, provenance 3): a direct quality signal, no inference
  needed.
- **Ignore rate** -- offered and left with no action (not accepted,
  dismissed, or rated) within a defined window.

A scorer or model CHANGE ships behind a **preregistered holdout A/B**: a
control arm keeps the PRIOR scorer, the metric and the minimum sample size
are written down before the test starts (never chosen after seeing
results, matching this project's own validate-before-scaling directive),
and the verdict -- ship / rollback / inconclusive, extend -- is read off
that preregistration. A research-track result from (a) or (b) below may
MOTIVATE trying a candidate in this A/B; it never substitutes for running
one.

**Research track -- OFFLINE, gold-only, OPTIONAL, not a product gate.**
Everything below is Mission 592's own science (does a learned or
graph-based scorer beat the deterministic baseline on a rigorously
sampled, balanced, cross-provider set; does Cardem stay an untouched
transfer test). It remains real, worth finishing, and unchanged in its
own internal mechanics -- but a result here, positive or negative, no
longer promotes or rolls back anything a user runs on its own; (0) does
that. Admission to this track is still gated on the combined-gold-set
criteria in section 1 (120 judgments / 8 projects / 3 providers / 30
cross-provider / 40-60% balance / ≤25% per project), now computed on the
combined set with the stratified-subset safeguard described there.

**(a) Interpretable scorer, weak-assisted (research track).** The existing
promotion gate in `internal/sessiongraph/learning.go`'s `TrainLinkModel` is
UNCHANGED in mechanics: macro project-held-out log loss below baseline,
macro accuracy no worse than baseline, ≥75% of held-out project folds
improved (`ImprovedFolds*4 >= ProjectFolds*3`), cross-provider log loss
regression bounded at 0.05. **All of these metrics are computed on the
COMBINED GOLD SET, reported alongside the sampled-subset-alone figures per
the GOLD section's safeguard.** Weak labels may be used to pre-train or
regularize a candidate's weights before this gate runs (e.g. as an
initialization or an auxiliary loss term), but the gate itself never sees a
weak label, and a candidate that only passes because weak pre-training
biased it toward the gold fold's own distribution is exactly what L1/L3
exist to catch beforehand. **Mandatory W3 ablation (owner decision
2026-10-15):** every run of this gate ALSO reports the identical
computation with W3 (handoffs) excluded from the weak pre-training set, on
the same fold/seed. This is disclosure, not a second gate -- it does not
block a pass or force a fail. If excluding W3 moves macro gold log loss
beyond the project-level bootstrap CI's own half-width, that is reported as
a named finding in the run's report.

**(b) GNN go/no-go (research track).** The approved prereg's GNN gate is
UNCHANGED: at least 500 gold judgments across at least 10 projects and 3
providers, sufficient multi-hop graph structure for grouped folds, and
residual analysis showing systematic topological errors the interpretable
model cannot capture -- all evaluated on the combined gold set (same
stratified-subset reporting requirement as (a)). This amendment adds ONE
new comparative requirement on top, since a GNN trained partly on weak
labels needs a higher bar than "it clears the same gate the interpretable
scorer clears":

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
> the interpretable scorer stays active **as this track's own research
> finding**; whether anything from this track ever reaches users is a
> separate (0) decision.

**OWNER DECISION 2026-10-15: the 0.03 figure is CONFIRMED as proposed** --
not derived from data (none exists yet at 500+ gold labels), still a
default the owner could tighten or loosen later with new evidence, but no
longer an open question this document poses.

## 5. Project participation preference

Reuses the existing `internal/privacy.Classification` field
(`public`/`internal`/`confidential`/`restricted`, already on every
project's policy) and the `ScopeMemory`-style opt-in pattern already
established for workspace isolation (`internal/workspace`), rather than
inventing a new privacy primitive. **Scope note: this section governs
Matrix/Mission-592 participation ONLY (gold sampling, weak mining, and the
new inline-feedback capture). Memory recall's own share default is a
separate decision handled elsewhere and is not changed by this section.**

- **Global default** in `settings.toml`: `matrix.include` / `matrix.exclude`
  lists accepting exact project names, `tag:<name>`, and `group:<name>`
  (mirroring the existing `--group`/`--tag` selector vocabulary used across
  the fleet-broadcast verbs).
- **Per-project override**: `commandem.toml`'s `[matrix]` table, field
  `participate = true|false`, overriding the global default for that one
  project (same precedence rule as the existing `[hooks]` per-hook
  overrides: manifest overrides global).
- **Privacy-sensitive projects are INCLUDED BY DEFAULT -- owner decision
  2026-10-15, NOT confirming this draft's original default-out
  recommendation.** A project's `privacy.classification`
  (`ProjectPolicy.EffectiveClassification`) -- `public`, `internal`,
  `confidential`, or `restricted` -- has NO automatic effect on Matrix
  participation. Every project, regardless of classification, is included
  in gold sampling, weak-signal mining, and the new inline-feedback capture
  by default. The owner excludes a specific project the same way as any
  other: an explicit `matrix.exclude` entry (by name, tag, or group) or
  that project's own `[matrix] participate = false`. This is a narrower
  rule than originally drafted, not a broader one -- it removes an
  automatic classification-based exclusion the owner did not ask for,
  rather than adding new restrictiveness.
- **Cardem hard-excluded, unconditionally.** The existing case-insensitive
  project-name check (`internal/sessiongraph/learning.go`, two sites:
  `ValidateTrainingCorpus` and the split-construction path) stays and is
  NOT overridable by any participation preference -- `[matrix]
  participate = true` on a project literally named Cardem must still be
  refused. This is a hard floor, not a default, exactly like the approved
  prereg's existing Cardem exclusion, and it is the ONE exception to the
  included-by-default rule above: Cardem is excluded regardless of what the
  preference says, while every other project (confidential/restricted
  included) starts IN.
- **`commandem matrix projects` (new, read-only)**: lists every registered
  project, whether it is currently IN or OUT of gold sampling, weak mining,
  and inline-feedback capture, and WHY (global default / tag match /
  per-project override / Cardem hard-exclusion) -- the same "disclosure,
  not just enforcement" doctrine this project applies to the `policy`/
  `hooks` surfaces elsewhere. (Privacy classification is no longer listed
  as an automatic reason, per the decision above; a privacy-motivated
  exclusion now shows as an ordinary per-project override, same as any
  other reason a project might be opted out.)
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
- Cardem admits via ANY path -- gold (either provenance), weak, or a
  participation-preference misconfiguration (including the new
  included-by-default rule in section 5, which must never reach Cardem
  regardless of its classification). This is the one failure mode that
  makes the whole Mission's purpose (an untouched external transfer test)
  void, not just this amendment.
- The GNN promotion gate (4b) is satisfied by a model that regresses on
  ANY individual held-out project fold by more than the interpretable
  scorer's own existing per-fold tolerance, even while clearing the
  aggregate 0.03 margin. Aggregate improvement masking a real per-project
  regression would be exactly the "nominal GNN that memorizes projects"
  failure mode the approved prereg's GNN section already warns against.
- **(new) The combined-set-vs-sampled-subset no-reversal rule (GOLD
  section) is violated**: a research-track gate passes on the combined
  gold set while the identical computation on the sampled-subset-alone
  would fail, and that is reported as a pass anyway. This is the specific
  failure the two self-selected gold provenances (CLI ratings, inline
  👍/👎) exist to be checked against; silently skipping the subset-alone
  computation is equivalent to not running this safeguard at all.
- **(new) A scorer or model change ships to users without a preregistered
  holdout A/B (section 4(0)), or its metric/sample-size was chosen AFTER
  seeing results.** Section 4(0) is the only product ship/rollback
  mechanism this amendment establishes; a change that ships on the
  strength of a research-track result (4a/4b) alone, without its own
  online A/B, has bypassed the actual gate.
- **(new) A promotion-gate run (4a) omits the mandatory W3 ablation
  report.** Non-gating does not mean optional -- an ablation that was
  supposed to run and did not is an incomplete run report, not a silent
  pass.

**Sample-validation step required before any full weak-label training run**
(per CLAUDE.md's "validate an experiment on a sample before the full run"):
before mining weak labels from the full session history, run the complete
weak-extraction pipeline (W1-W3, L1-L5, discrimination controls 1-5)
against a BOUNDED sample -- the same scale discipline the 2026-10-09 and
2026-10-15 corpus validations already used (a fresh private `0700`/`0600`
study root, content-free published counts, no Cardem admission, zero
provider calls). The sample must demonstrate:

1. At least one real weak label extracted from each of W1-W3 that exist in
   the current data.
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

A SEPARATE, smaller sample-validation step covers the two new GOLD
provenances once built: confirm the combined-set-vs-sampled-subset
no-reversal computation (GOLD section) runs correctly against a synthetic
fixture engineered so the two disagree (the subset-alone result must come
back FAIL while the combined set comes back PASS, and the rule must then
correctly report the gate as NOT passed) before it is trusted on real data.
Likewise, before any scorer change is shipped through the online A/B
(4(0)), confirm the `commandem metrics` counters it reads (accept/dismiss/
👎-per-100/ignore) are wired, content-free, and locally verifiable against
a synthetic session of known accepts/dismisses/ratings -- the same
"instrument can discriminate" requirement CLAUDE.md's directive names by
name, applied to the online gate instead of the offline one.

Only after the relevant sample-validation step passes, and only with
explicit owner go-ahead, does a full-scale weak-label mining run or a
production A/B proceed. The existing gold-queue NO-GO (10/120 judgments,
documented in `docs/mission-592-corpus-collection-2026-10-15.md`) is
UNCHANGED by any of this -- weak-label training can begin independently of
gold reaching 120 (weak labels train regardless), and **no RESEARCH-TRACK
promotion decision (4a/4b) can be made until gold reaches 120 and passes
every existing coverage/balance criterion** on the combined set, exactly as
approved. The PRODUCT's own ship/rollback decision (4(0)) does not wait on
this count at all -- it was never gated on gold in the first place.

## Verification (for whichever slice implements this, not performed here)

- Unit tests covering L1-L5 against both synthetic positive and synthetic
  negative fixtures (each control seen RED before GREEN, per this
  project's evidence directive).
- The five discrimination controls in section 3, each run against an
  engineered-to-fail case first.
- A frozen fixture regenerating weak-extraction output byte-for-byte, the
  same discipline `TrainLinkModel`'s gold path already has.
- `commandem matrix projects --json` tested against synthetic
  include/exclude/Cardem combinations covering every resolution path in
  section 5 (privacy classification is no longer one of those paths, per
  the owner's reversal).
- **(new)** A unit test for the GOLD section's read-side join
  (`matrix_feedback.jsonl` + `matrix_relationship_feedback.jsonl` ->
  combined gold set) against a synthetic fixture with a known overlap, to
  confirm L4's cross-provenance dedupe (newest wins) and L3's disjointness
  check both run against the JOINED set, not just one file.
- **(new)** A unit test for the combined-set-vs-sampled-subset no-reversal
  rule (GOLD section / section 4a-b), using a synthetic fixture
  constructed so the two disagree, confirming the rule reports NOT PASSED
  in that case (the "synthetic cheater must score as cheating" pattern
  applied to this specific safeguard).
- **(new)** A unit test for the mandatory W3 ablation report in 4(a):
  confirm a promotion-gate run always emits both the with-W3 and
  without-W3 computation, and that removing W3 never silently changes the
  gate's own pass/fail verdict.
- **(new)** A unit test (or scripted check) for the `commandem metrics`
  online counters (accept/dismiss/👎-per-100/ignore rate) against a
  synthetic session with known actions, before any holdout A/B is trusted
  to read them correctly.
- A snapshot/UI test for the new inline 👍/👎 + reason-chip control once
  built, per this project's own render-change doctrine (a new interactive
  surface gets a snapshot case).
- This document itself is DOCS ONLY -- no code, data collection, or model
  call was performed to produce it. All code citations above were obtained
  by reading the repository's current source, not by executing it.

## Owner decisions (resolved 2026-10-15)

Each item below folds into the body at the section noted; this list is the
record of the resolution, not the only place the resolution is reflected.

1. **Gold/weak split, and WHERE gold is captured.** APPROVED with a
   reversal and an addition. Reversal: an explicit `relationshipfeedback`
   (related/unrelated/unsure) judgment is GOLD, not weak, despite the
   selection-bias concern this draft raised (see "Superseded rationale"
   under section 1, and the combined-set safeguards that address the
   concern instead of excluding the signal). Addition: gold capture moves
   to the point of use -- an optional inline 👍/👎 with reason chips on
   every Matrix/bridge suggestion (section 1, GOLD provenance 3) -- because
   the owner judged manual labeling would never reach 120 on its own
   ("users aren't gonna want to do the labeling manually... but maybe they
   can give feedback optionally").
2. **W4 mapping.** CONFIRMED as `internal/relationshipfeedback`
   (related/unrelated/unsure), generalized by decision 1's inline capture
   mechanism. A menubar UI control IS now scoped -- it is the inline 👍/👎
   itself, not a separate relationship-rating screen (section 1, GOLD
   provenance 3; tracked as a roadmap task on Mission 592).
3. **GNN comparative-margin default.** CONFIRMED as proposed: ≥0.03
   absolute reduction in macro project-held-out log loss on gold, with a
   project-level bootstrap confidence interval (section 4b). Not revised;
   still a default the owner could tighten or loosen later with real data,
   not a question this document poses anymore.
4. **W3 (handoffs) default vs. ablation-only.** REVERSED from this draft's
   recommendation: W3 ships in the DEFAULT weak training set (section 1,
   W3 row), not ablation-only. A mandatory ablation (train without W3) is
   still required and reported alongside every promotion-gate run
   regardless (section 4a) -- non-gating disclosure, not a second gate.
5. **Project-participation default.** NOT CONFIRMED as drafted, and
   reversed: for Matrix participation, privacy-sensitive
   (confidential/restricted) projects are INCLUDED by default, same as
   every other project (section 5). The owner excludes a project
   explicitly via `matrix.exclude` or `[matrix] participate = false`.
   Cardem's hard exclusion and the frozen per-run manifest are unchanged.
   Scope note: this decision is MATRIX-ONLY -- memory recall's own share
   default is a separate decision handled elsewhere, not addressed or
   changed here.
6. **Product ship/rollback mechanism (NEW -- not in this draft's original
   recommendation set; added by the owner after reviewing it).** The
   shipped product's promote/rollback decision uses ONLINE, content-free
   engagement metrics (suggestion accept rate, dismiss rate,
   👎-per-100-suggestions, ignore rate) with a preregistered holdout A/B
   for any scorer or model change (section 4(0)), surfaced through the
   existing `commandem metrics` surface. CONSEQUENTLY, the 120-judgment
   combined gold set and both offline gates (4a interpretable scorer, 4b
   GNN) are RECLASSIFIED as Mission 592's own RESEARCH track: real,
   worth finishing, but optional and never by themselves a product ship
   gate.
