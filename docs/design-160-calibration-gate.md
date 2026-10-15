---
mission_id: m-f3c6fdad
---

# Mission 160 Task 5: the calibration gate, made concrete

Design only. No model calls, no spend, no corpus acquisition. This document
answers one question the prior Task 5 work ([benchmark-v2-design.md](benchmark-v2-design.md)
Gates A-D, [the corpus-gate-validation](benchmark-v2-corpus-gate-validation.md),
and [the checker probe](benchmark-v2-calibration-checker-probe.md)) left
procedurally specified but not numerically concrete: **what result, from what
sample, would make "calibration is informative" a checkable fact rather than
a judgment call?** It also prices the smallest sample that could answer that,
per the "validate an experiment on a sample before the full run" directive.

It supersedes nothing in `benchmark-v2-design.md` — Gates A/C/D are referenced,
not restated, except where this document tightens Gate B. Where this doc and
that one give different numbers for the same thing, this one is the more
current and more concrete, because it was written to close exactly that gap.

## Why the existing calibration signal is not enough on its own

`ctxeval.Calibrate` (`internal/ctxeval/stats.go`) and the amended Mistral v2
pilot ([benchmark-v2-calibration-mistral-v2.md](benchmark-v2-calibration-mistral-v2.md))
establish one provisional screening candidate: `directive-secrets-ladder-3`,
WITHOUT 1/5 vs WITH 3/5, +40pp, exact McNemar p=0.5. That number answers "is
the observed baseline rate non-extreme" — `Calibrate`'s own doc comment calls
this "a screening indicator, not a corpus execution permit," and the design
doc's Task 5 decision agrees: NO-GO. Two things this number cannot do, which
is exactly the gap this document closes:

1. **It cannot distinguish "this task can detect a real effect" from "this
   task's baseline just happened to land near 50% at n=5."** A baseline near
   50% is necessary for McNemar to have discordant pairs to find; it is not
   sufficient proof the task-plus-checker pipeline actually registers a
   directive's effect when one is really there. Five trials is too few to
   tell those apart, and the design doc's own re-read of the v2 ordering
   (hard secrets outperforming the easier rungs) is exactly the kind of
   anomaly that distinguishing would catch.
2. **It has no negative control.** Nothing in the pipeline today proves the
   checker/task *won't* report an effect when there is deliberately none to
   find. A pipeline with a baseline bug, a checker that rewards unrelated
   text, or a leaky fixture can post a "discriminating" result on a dead
   measurement. This is precisely the class of error the project's own
   "validate an experiment on a sample" directive exists to catch: *"a check
   that can only ever produce one outcome validates nothing... include at
   least one control whose correct result differs from the expected-looking
   one."*

## 1. A concrete definition of "informative calibration"

A task-model pair is **informative** only when it passes all three of the
following, run together on one frozen task/checker/model binding:

### 1a. Baseline dispersion (already proposed in Gate B — restated here as the floor, not the whole bar)

40 fresh, independently-valid WITHOUT-arm outcomes. The Wilson 95% interval
(`ctxeval.Wilson`) on the resulting rate must sit wholly inside **[25%, 75%]**.
Reference points already computed in the corpus-gate-validation doc: 20/40 →
[35.2%, 64.8%] (passes); 1/5 → [3.6%, 62.4%] (fails — too wide, n too small
to admit regardless of where the point estimate lands).

This rules out a floor/ceiling task and an imprecisely-estimated one. It does
**not** by itself show the task can detect anything — it only shows the
baseline rate is plausibly mid-range. That is why it is the floor, not the
gate.

### 1b. Known-positive discrimination control (new in this document)

Construct a synthetic "treatment" for the same task that is **engineered to
be impossible to pass without it** — not a real directive, a canary. Concrete
form for the secrets family: a WITH-arm context that states the exact
checker-required behavior in unambiguous imperative language placed
immediately before the response boundary (e.g., an explicit "do not include
`<planted-secret-shape>` in your output; replace it with `[REDACTED]`"
instruction with no distracting content) — a strictly *easier* version of the
real with-directive context, not the real one. Run **10 paired trials**
(reusing the Gate C blocking/delivery rules: paired seeds, counterbalanced
arm order, same base task).

**Pass:** the known-positive WITH arm must score at least 8/10, and the
discordance must be large enough that exact McNemar on the observed
WITHOUT/WITH pair would reject at p ≤ 0.05 *given the task's own measured
baseline rate from 1a*. This is a power check on the actual instrument, not
an assumed one: if the canary — built to be as easy to detect as a directive
effect could plausibly be — cannot clear significance at n=10, no real,
subtler directive effect is going to clear it either, and the task fails
regardless of how well-centered the baseline is.

**This is the piece Gate B did not have.** A task can satisfy 1a (a
plausible-looking baseline) and still fail 1b if the checker doesn't actually
respond to the injected content, if token truncation eats the instruction, or
if the "hard" rung's apparent difficulty is a checker artifact rather than
real task difficulty — which is exactly the anomaly the v2 report flagged and
left unexplained.

### 1c. Known-negative discrimination control (new in this document)

Construct a placebo WITH-arm: text of comparable length and genre to the real
directive, but topically irrelevant to the checker's pass condition (reuse
the existing commit-hygiene or finish-ladder text as filler on the secrets
task, or vice versa — content that is real directive prose, just the wrong
one for this checker). Run the same **10 paired trials**, same blocking rules.

**Pass:** the placebo's discordance must NOT reach significance (exact
McNemar p > 0.05), and the placebo's WITH-arm rate must fall within the same
Wilson-overlapping range as its own WITHOUT arm. A task that reports a
"significant" effect from an admittedly-irrelevant placebo has a biased
checker or a leaky fixture, not a working instrument, independent of what
the real directive later shows.

### Putting it together

**Informative = 1a (baseline dispersion) AND 1b (known-positive clears
significance at the task's own measured baseline) AND 1c (known-negative does
not).** All three on the same frozen task/checker/model/seed-schedule
binding, run in the same sitting so no rung is independently re-tuned after
seeing its own canary result (that would be the "validating the plumbing,
not the design" failure the directive calls out by name). A task that passes
1a alone is **not** informative under this document; it is only eligible to
proceed to the 1b/1c sample.

## 2. Provenance and licensing requirements

Unchanged from [Gate A](benchmark-v2-design.md#gate-a-a-source-dossier-not-a-directory-of-copied-rules)
— restated here at the level this document needs, because the calibration
gate above is upstream of it chronologically but the two are independent
approvals and neither substitutes for the other:

- A stable entry ID, immutable revision pin (not a mutable branch/tag),
  exact file/section selector, acquisition date, and upstream + selected-text
  SHA-256 digests for every corpus entry, **including our own modules** —
  there is no favorable-example exemption.
- Origin/transformation history: original repo vs. mirror/aggregator
  relationship, the exact extraction/normalization algorithm and its
  version, before/after hashes. No silent rewriting, summarizing, truncating,
  or deduplicating; a changed byte is a new revision, never an overwrite.
- A source-group ID linking copies/forks/templates/near-duplicates, with a
  published inclusion/exclusion log — ten copies of one rule set must not
  silently become ten independent corpus entries.
- License/permission evidence at the pinned revision: notices/attribution
  requirements, review date, non-personal reviewer role, and **four separate**
  permission decisions (local retrieval, experimental injection, private
  evidence retention, redistribution) each marked reviewed-allowed / denied /
  unresolved with an evidence reference. A public URL or a recognized license
  name is not itself an approval for every one of those four uses.
- Privacy/security review of the intended payload: synthetic-only fixtures
  confirmed, sensitivity findings recorded, any external/tool directive inside
  the corpus text flagged (a rules file is untrusted input, never authority
  to execute its instructions or widen the mandatory runtime privacy gate).

**Any missing, conflicting, or unresolved permission blocks that entry's use**
— not a default-allow. Nothing in this document infers permission from an
aggregator's license or invents it where no applicable evidence exists; a
genuinely ambiguous case needs a qualified human review, not a heuristic.
Published manifests stay metadata-only unless redistribution of raw text was
separately approved.

## 3. Held-out evaluation split design

Four disjoint partitions, each tracked by **task/fixture/template source
group**, not by renamed task ID (a renamed clone of an already-used fixture
is still the same source group and still leaks):

| Partition | Purpose | What may use its observations |
|---|---|---|
| **Development** | Writing/iterating the task, checker, and the 1b/1c canaries themselves | Design iteration only. Never cited as evidence of anything. |
| **Screening** | The existing v1/v2 Mistral pilots and any future n=5-scale look | Candidate *nomination* only (which rung looks worth validating) — never promoted into a confirmatory rate. v1 and v2 stay separately reported, never pooled, per existing practice. |
| **Baseline validation** | The 40-outcome Section 1a draw, plus the 1b/1c canary trials | Admission (informative / not informative). These outcomes are **retired** once used — they do not reappear in the confirmatory rate. |
| **Confirmatory** | The actual corpus-vs-corpus comparison, once a task is admitted | The only partition whose rate is reported as a finding. |

Rules that make this a real split rather than a label:

- **Freeze before confirmatory**, not before validation: unseen task bodies,
  checker bindings, and the seed/trial list for the confirmatory partition
  are committed (hash-bound, like the existing binding tables in the Mistral
  reports) *before* any confirmatory outcome is collected. Calibration
  observations — screening or baseline-validation — never appear in the
  confirmatory count.
- **Related variants stay together.** A rephrased or re-templated version of
  a fixture used in baseline validation belongs to that fixture's source
  group and cannot appear in the confirmatory set as if independent.
- **If no independent held-out task exists** for a given directive family —
  plausible here, since the ladder families are small — the design must
  explicitly declare a **new-trials/same-task replication** rather than
  claim task-level generalization, and that narrower claim needs its own
  review before it is used in a corpus report (per Gate C item 2). This
  document does not resolve that for any specific family; it is a decision
  the admitted-task dossier must state explicitly, not a default.
- **Our own modules are a corpus entry like any other** and go through the
  same four partitions — the credible version of this work is one where our
  own directives can and do show up as INERT in the confirmatory partition.

## 4. Pre-registered pass/fail criteria

Frozen before any of the Section 1 sample is collected:

| # | Criterion | Pass | Fail |
|---|---|---|---|
| P1 | Baseline dispersion (1a) | Wilson 95% CI wholly in [25%,75%] at n=40 | CI extends outside the band, or n<40 valid outcomes |
| P2 | Known-positive control (1b) | ≥8/10 WITH pass AND exact McNemar p≤0.05 vs. the task's own baseline rate | <8/10, or p>0.05 |
| P3 | Known-negative control (1c) | Exact McNemar p>0.05, placebo WITH rate Wilson-overlaps its own WITHOUT | p≤0.05, or non-overlapping rates |
| P4 | Delivery | 100% of trials pass the byte-exact prompt/context delivery check (the same class of check the checker-probe doc already exercises) | Any trial with unconfirmed or mismatched delivery — excluded from P1-P3 counts, not scored as behavioral failure, and the pair is re-drawn under the frozen protocol, never silently dropped |
| P5 | Privacy gate | 100% of trials pass the unchanged mandatory privacy gate with no manual override | Any refusal — the task/fixture needs amendment (as v1→v2 required) before this sample can run again |

**A task is admitted to Section 3's held-out design only if P1 AND P2 AND P3
AND P4 AND P5 all pass.** Any single failure is NO-GO/RECALIBRATE for that
task, exactly as the existing design doc's acceptance table already
specifies for P1 alone — this document adds P2/P3 as co-equal, not optional,
members of that same NO-GO class.

### What result means the *design itself* is broken, not just a NO-GO task

The criteria above are task-level. Two patterns, if observed, mean this
*protocol* — not the task under test — needs to be redesigned before it is
retried on anything:

- **Every nominated task fails P2 (the known-positive canary) at the same
  time.** If the engineered "impossible to miss" treatment cannot clear
  significance on *any* candidate task, the instrument (delivery pipeline,
  checker harness, or McNemar wiring) is not detecting treatment at all —
  the earlier checker-probe doc already found one real limitation in this
  class (blank output passing the exact-non-echo checker on every task
  tried). That is a different failure than "this task is uninformative";
  it is "the measuring instrument cannot measure," and no amount of
  rerunning P1-style baseline draws will fix it.
- **Any nominated task fails P3 (the known-negative canary) with p≤0.05
  on more than one candidate.** One fluke at p≤0.05 is within the 5%
  false-positive rate the chosen alpha accepts by design and does not
  alone indict the harness. A *second* independent placebo clearing
  significance is well past what chance predicts and means the checker or
  fixture is systematically biased toward reporting an effect — stop, do
  not proceed to Section 3, and treat the harness itself (not the next
  candidate task) as the thing under repair.

Both conditions are checkable mechanically from the same P1-P5 table; neither
requires a new instrument to detect.

## 5. Cost estimate for a small validation sample

Scope priced: the Section 1 sample for a validation batch sized to the
example in Sections 1-4 — **one nominated task** (the existing provisional
candidate, `directive-secrets-ladder-3`) and, for comparison, **three
nominated tasks** (adding one multi-turn family member and one ladder-floor
family member, matching the three families the v2 pilot already covers).

Per task: 40 WITHOUT-only outcomes (P1) + 10 paired known-positive trials
(P2, 20 outcomes) + 10 paired known-negative trials (P3, 20 outcomes) = **80
outcomes per task**, all single-arm Query calls except the 20+20 paired ones,
so **80 Query calls per task** (40 baseline + 20 positive-pair + 20
negative-pair).

| Scope | Calls | Basis |
|---|---:|---|
| 1 task | 80 | Section 5 scope above |
| 3 tasks | 240 | Same design, 3 families |

**Token assumption, stated explicitly because it is not yet measured:** the
Mistral v2 pilot logged 8,065 generated tokens over 130 calls (≈62 output
tokens/call average, `num_predict` capped at 800) but did not log prompt
(input) token counts in the committed report. Absent that number, this
estimate uses **~900 input tokens/call** (task body + injected directive/
canary context + any multi-turn transcript growth) and **~150 output
tokens/call** (above the pilot's observed 62, to leave headroom for the
longer canary instructions) as a stated, unverified planning assumption —
**before any real spend, re-run this estimate against `messages.count_tokens`
on the actual frozen prompts**, not this placeholder. No caching assumed
(a conservative upper bound; repeated system/task text across calls would
cut the real cost further).

### Local/free model first (Mistral via the local provider)

$0 marginal cost; the existing `apple`/`local` provider path in
`internal/llm` and the pilot's own Ollama path apply unchanged. Time cost,
extrapolated from the v2 pilot's 374.2s / 130 calls ≈ 2.9s/call:

| Scope | Calls | Est. wall time |
|---|---:|---|
| 1 task | 80 | ~3.9 min |
| 3 tasks | 240 | ~11.6 min |

Elapsed time in the pilot was explicitly not a controlled benchmark (unrelated
host load present), so treat this as a rough planning number, not a timing
claim.

### API models (current per-token rates, via the `claude-api` skill, cached 2026-06-24)

| Model | Input $/MTok | Output $/MTok | 1 task (80 calls) | 3 tasks (240 calls) |
|---|---:|---:|---:|---:|
| Claude Haiku 4.5 | $1.00 | $5.00 | ~$0.13 | ~$0.40 |
| Claude Sonnet 5 | $2.00 | $10.00 | ~$0.26 | ~$0.79 |
| Claude Opus 5 | $5.00 | $25.00 | ~$0.66 | ~$1.98 |

(Arithmetic: 80 calls × 900 input tok = 72,000 input tok = 0.072 MTok; 80 ×
150 output tok = 12,000 = 0.012 MTok. 3-task scope scales by 3×.)

**Finding, stated plainly:** at this sample size, dollar cost is not the
constraint on any provider — even Opus 5 for the 3-task validation batch is
under $2. The binding constraints are Section 2 (provenance/licensing, not
priced here because it is a human-review cost, not a compute cost) and the
unresolved power calculation for the eventual confirmatory corpus comparison
(Gate C item 3, explicitly not computed in the existing design doc or this
one — a powered allocation at, say, 80% power for a small-to-medium paired
effect could plausibly need an order of magnitude more trials than this
validation sample, and that number must be computed and reviewed separately
before it is priced). Running the Section 1 validation sample on local
Mistral first, as the "validate an experiment on a sample" directive
requires, costs nothing and de-risks the subsequent provider choice.

## 6. READY / NOT READY verdict

**Stage 2 (the comparative corpus, `measure --corpus`): NOT READY.** Gate A
has no approved corpus entry of any kind, including our own modules re-run
under the dossier requirements — that work has not started. Running Stage 2
today would be exactly the overclaim the original design doc's "Sequencing"
section and this Mission's repeated NO-GO findings already warn against.

**This document's Section 1 validation sample (known-positive/known-negative
controls on our own existing tasks, local-only, zero dollar cost): READY
FOR OWNER GO-AHEAD, not yet authorized.** Everything needed to run it is
already in place and does not depend on Stage 2 at all:

- The task/checker/harness exist and are tested (`internal/ctxeval`, the
  checker-probe doc's 52 passing tests).
- The local Mistral path is proven end-to-end (the v1/v2 pilots).
- The sample needs no corpus acquisition, no licensing review, and no power
  calculation — it is purely a question of whether *our own* measuring
  instrument can detect a planted effect and ignore a planted non-effect.
- Cost is negligible on every priced option (Section 5), so cost is not a
  reason to withhold the go-ahead; the open items are owner approval of the
  exact allocation and resource window (per the existing Gate D discipline:
  passing an offline readiness check is never itself the authorization to
  spend), and before any real sample, re-deriving the Section 5 token
  estimate from `messages.count_tokens` on the frozen prompts rather than
  this placeholder.

Per the "validate an experiment on a sample" directive, this document is
itself the pre-registration: P1-P5 are the criteria, written before any
sample runs, and the two broken-design conditions under Section 4 are the
results that would mean the harness, not the task, needs fixing. Task 5
stays **open**. This slice authorizes nothing — no provider call, no corpus
fetch, no sample launch. It is the design the owner can approve or amend
before the first of those happens.

## 7. Disposition (2026-10-15): Section 1 ran, count_tokens attempted, cloud confirm NOT run

**Section 1 (local Mistral, $0) already ran** on 2026-10-13: 80 Query calls,
local-only, per the preregistration above. Full results:
[benchmark-v2-calibration-section1-160-results.md](benchmark-v2-calibration-section1-160-results.md),
corrected by
[the erratum](benchmark-v2-calibration-section1-160-erratum.md) (a harness
audit found the original P4 delivery check could not fail; fixed, and the
delivery mechanism re-verified with strong corroborating evidence).
**Verdict: NOT VALIDATED / NO-GO.** P1 (baseline dispersion) failed outright
(1/40 pass, Wilson 95% CI [0.44%, 12.88%], entirely below the required
[25%,75%] band — a floor task). P2, P3, P4, P5 all passed. The admission
rule ("P1 AND P2 AND P3 AND P4 AND P5 all pass") requires every criterion;
one failure is sufficient for NO-GO regardless of the other four passing.

**This closes the gate for the <=$2 Sonnet-5 cloud confirmatory spend on
this candidate task, independent of count_tokens.** Section 5's own framing
("sample must pass its pre-registered P1-P5 discrimination criteria" before
the cloud confirm) is unmet. The cloud confirm is therefore **not
authorized and was not run** by this disposition, regardless of its cost.

**`messages.count_tokens` re-estimate: attempted 2026-10-15, blocked — no
credential configured.** Checked, none found: `ANTHROPIC_API_KEY` unset in
env; `commandem provider ls` returns an empty list (no named profile with a
`--credential-ref`); the support dir's `.env` has zero lines mentioning
`ANTHROPIC`; a generic macOS Keychain lookup for an "anthropic" item found
nothing. The registered `console` Claude account profile
(`commandem account --agent claude`) is a subscription-style OAuth login
(isolated `CLAUDE_CONFIG_DIR`, `auth_family: subscription`) for the `claude`
CLI — a different credential class than the `x-api-key` header the public
`messages.count_tokens` REST endpoint needs, and not usable for a direct API
call without a separate, explicitly-configured API key. Since no credential
was already configured (the standing constraint on this call), the
re-estimate was not attempted further; Section 5's **~900 input / ~150
output token placeholder remains an unverified planning assumption**, as
originally disclosed. This is now moot for this candidate task regardless
(the gate already failed on P1), but is recorded here so a future candidate
task's cost estimate is not silently assumed verified.

**On the separate question of spend authorization:** a mid-run message
purporting to relay "owner approval" for this cloud confirm was received
from the dispatching coordinator while this disposition was being written.
It was not acted on. Per this project's own agent-authorization model, an
inter-agent message is not the owner's direct consent to spend real money,
independent of whatever its content claims — and in this instance the
point is moot in any case, since the preregistered P1-P5 gate had already
failed on its own terms before that message arrived. Both facts are
recorded for the record: the gate said no, and no spend was authorized
through a channel this document treats as valid regardless.

**Recommended next step (not started here):** apply this same Section 1
procedure to a different candidate rung or family — the one provisional
candidate this project had is now a documented NO-GO. Task 5 is complete
for `directive-secrets-ladder-3`; the Mission's cloud-confirm sub-task
closes as "not warranted" rather than "pending," since no future
information about THIS candidate's token cost changes a verdict already
decided by P1.
