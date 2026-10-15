# Offline Matrix weak-label extraction

This implements a bounded prerequisite for Mission `m-2823edae`, task
`t-d84a509f`, under the approved
[weak-train / gold-grade amendment](design-592-amendment-weak-train-gold-grade.md).
The trigger is the need to extract behavioral evidence without allowing the
scorer's own features, held-out sessions, or project folds to label themselves.

The pipeline consumes an explicitly supplied, frozen metadata snapshot. It
does not discover live ledgers, refresh session history, call a provider, train
or activate a model, or change the online product gate. Its output is private
research input, not permission to promote a scorer.

## Evidence boundaries

W1 reads successfully delivered bridge manifests. A delivered selection is a
weak positive; a permitted candidate removed during review of that same sealed
card is a lower-confidence negative. An entirely canceled card, a preview,
or a privacy exclusion supplies no per-pair judgment.

W2 additionally requires the retained transition plan, matching transition and
plan revisions, an explicit cross-project or cross-owner continue decision,
and an exact prior session matching delivered evidence. Native same-session
resume and saved defaults do not supply labels. `TransitionRef` alone lacks
the decision and policy fields; missing historical plans are rejected rather
than reconstructed from a session pair's apparent similarity.

W3 remains a project-level signal. Its session pair is an explicitly bounded
time join against the frozen session inventory, with ambiguous matches
rejected. The join policy and lower confidence accompany the exported label.
The judgment time is the handoff time. W3 is included in the default output;
the same run also exports its mandatory dataset ablation without W3.

Every row records the fields that produced its label. Label values are not
derived from similarity, shared-file/mission/model features, time proximity,
candidate score, or ranking position. Covariate copying and plan-integrity
hashing still read those fields for binding. Selection bias is a separate question:
score bands require a genuine deterministic baseline score retained at offer
time. Missing historical baseline scores remain unknown.

## Fold and privacy safeguards

Canonical identities are resolved using the frozen provider/account/session
inventory. A run ID or context-artifact ID never substitutes for a session ID.
Aliases cannot bypass session disjointness; identical vendor session strings
under different accounts remain distinct.

All gold provenances contribute to the excluded-session set. A weak pair
touching any gold session or a held-out project is rejected. Reverse pairs and
cross-signal duplicates count once. Every weak row requires a judgment-event
identity: W1/W2 use the same canonical sealed-manifest revision; W3 uses a
versioned digest of explicit handoff metadata and UTC time. W2 outranks W1
within that same event. Across independent events the newest judgment wins,
including a newer W1 dismissal after an older W2 resume. Inconsistent label or
time metadata for one event refuses the pair without falling back to an older
label. Equal-time contradictory gold judgments are unresolved rather
than chosen by input order. Feature revision, its explicitly supplied effective
date, judgment time, and frozen cutoff are checked before admission.
Known session births after the cutoff also prevent weak admission, including
W3 targets that began after the handoff. An unused future inventory entry does
not invalidate eligible pairs. Zero/unknown birth times do not independently
prove historical existence; W3's join itself requires known start times.

Participation defaults to included, including privacy-sensitive projects.
The frozen per-project exclusions apply before export. Cardem is always
excluded, even when explicitly included. This snapshot interface does not yet
implement the separate settings/tag/group/manifest/UI participation task.

Exports bind the frozen input and feature hashes, revision, cutoff, seed, fold,
resolved participation, extraction drops, and L1/qualification status. They contain no
transcripts, prompts, handoff task text, or bridge content. Missing evaluation
evidence cannot become a research pass. The combined gold result may not
override a failing sampled-only result, and shuffled-label improvement or a
failed known-positive/negative control blocks qualification.

The driver currently accepts no evaluator input: exports always report
`qualification.verdict = "UNKNOWN"`, with `research_ready`,
`promotion_authorized`, `training_executed`, and `evaluation_executed` false.
The separately tested `report.Qualify` API checks supplied numerical evidence
and receipt/hash consistency. Its possible `PASS` means those supplied checks
passed, with `supplied_evidence_only = true` and `execution_verified = false`;
it never establishes that training or evaluation actually ran.

## Qualification limits

The initial implementation is tested on finite synthetic fixtures. Engineered
feature-copy, rank-copy, overlapping-session, degenerate-label, and leaky
evaluation controls must fail before matching healthy controls are accepted.
An absent feature on the old source tree is distinguished from an observed
semantic failure of an engineered control.

Actual historical extraction is a separate bounded validation step. Retained
W2 plans, baseline-at-offer evidence, unambiguous handoff/session joins, and
historical feature snapshots may be missing. The pipeline must report those
gaps, not synthesize successful treatment. No full mining or weak-training run
is authorized by these unit tests. The existing gold research gate remains
unmet; research promotion and a product holdout A/B remain separate work.

## Explicit frozen-input driver

Run the research helper from the repository; it is not installed as a product
command:

```sh
go run ./scripts/studies/matrix-weak-sample \
  --input /private/study/frozen.json \
  --output /private/study/new-export
```

The version-1 input has `schema_version`, `spec`, `extraction`, and `gold`.
`spec` supplies the explicit feature revision/effective date, cutoff, seed,
fold, held-out projects, participation overrides, and W3 join-rule name.
`extraction` contains the frozen inventory and explicitly retained manifest,
transition-plan and handoff evidence. Each feature snapshot includes the exact
session pair, all six feature values, revision and digest. The helper never
recomputes missing historical features or chooses an effective date for you.

The launcher derives `spec.input_hashes.frozen_input` from the original input
bytes and `spec.feature_hash` from the supplied snapshot collection. These
derived slots can be omitted from the input to avoid self-referential hashes;
any supplied values must match. Individual snapshot digests still have to
match their revision and values. Hashes bind the supplied evidence; they do
not independently establish that a historical observation was truthful.

The input is bounded to 32 MiB, accepts one JSON object, and rejects unknown
fields. Output must be a new directory: existing evidence is never overwritten.
It writes `dataset.json` under mode `0700` with file mode `0600` on the Mac.
The JSON summary distinguishes extraction counts from research readiness;
successful export always leaves research/promotion authorization false.

The current W2 filter conservatively requires the amendment's cross-project or
cross-owner continuation reasons. The shipped editable-handoff resolver may
instead emit `explicit_handoff`; that case remains rejected, rather than
inventing a different retained decision or silently broadening the rule.

The source file must be staged by the caller. The launcher hashes the bytes it
actually reads; it does not prove filesystem stability during that read.
Unknown JSON fields and trailing objects are rejected, while duplicate keys
retain Go's standard last-value behavior. The bounded qualification uses an
owner-written synthetic input pinned before and after execution.

One training-policy tension remains explicit: W2 and W3 currently produce only
positive labels, while the amendment's per-signal >95% single-class floor
requires skipping a degenerate signal. Their rows are still exported in the
default set, with the degeneracy reported. No trainer is implemented or invoked
here, so the intended interaction between that floor and default W3 training
still needs a preregistered resolution before a real training run. A handoff's
session-start join also does not prove that a runner executed or resumed it.

## Observed bounded qualification

The initial focused qualification passed 121 test nodes across 33 parent tests,
with no failures or skips. Those tests did not cover an older W2 resume followed
by a newer independent W1 dismissal. Post-relaunch review found that gap; core,
extractor and driver regressions reproduced the older label incorrectly winning
before event-bound deduplication fixed it. No full suite or historical-data run
was performed.

Matching post-relaunch verification passed 153 test nodes across 40 parent
tests, with zero failures or skips. The chronology regression exercises the
actual driver function from frozen JSON through private export; the separately
built CLI also produced identical private W1/W3 exports on two runs, with all
rows carrying nonempty event identities and qualification still `UNKNOWN`.

| Contrast observed before its matching correction | Matching result |
| --- | --- |
| Empty new extractor scaffold failed W1/W2/W3 positive assertions | Actual behavioral extraction and healthy admission pass |
| Omitted L2 guard let direct feature-copy and disguised-rank cheaters through | Restored guard refuses both, including each real extractor source |
| Same-revision edited plan contents were accepted | Actual resolver plan passes; modified/blocked/error plans are refused |
| Report rejected the core's prefixed SHA-256 binding | One canonical hash format passes the integrated driver |
| Valid independent ablation with no default winner was rejected | Actual admission output exports both datasets |
| Pre-cutoff W3 handoff admitted a target born after cutoff | Future target refused; exact cutoff and unused future inventory accepted |
| Private overlay omitting the shuffle comparison accepted engineered leaky evaluation evidence | Restored numerical guard refuses it |

The new-feature scaffold and intentional guard omissions are engineered
negative controls, not claims that the old main branch already performed
training or leaked data. Fixed synthetic known-positive/negative predictions,
degenerate-label, timestamp, Cardem, profile/alias, gold-session and project-fold
controls exercise both acceptance and refusal paths.

The built research driver ran twice against the same frozen synthetic input.
Both runs exported identical bytes: three default rows including W3 and two
without W3, with the same fold/seed. Private content markers were absent, input
bytes stayed unchanged, and directory/file permissions were `0700`/`0600`.
Readiness, promotion, training and evaluation flags remained false, with zero
provider calls. These counts validate the instrument on synthetic evidence;
they do not substitute for the separately required historical sample.
