---
mission_id: m-f3c6fdad
---

# Context benchmark v2: discriminating tasks + a comparative corpus

Status: revived for bounded calibration preparation on 2026-10-02. Stage 1
is implemented in `internal/ctxeval` and `commandem measure`; see
[the implementation and independent-audit record](benchmark-v2-stage1.md).
The first live local pilot has [incomplete calibration evidence](benchmark-v2-calibration-mistral-v1.md):
60 observed outcomes, followed by a synthetic-fixture privacy refusal. The separately
amended [v2 pilot](benchmark-v2-calibration-mistral-v2.md) completed 110 outcomes:
one provisional secrets rung, uninformative finish/commit ladders, and no efficacy
claim. Stage 2, the
comparative corpus and `commandem measure --corpus`, remains unimplemented.
The historical motivation below is retained, not presented as a new result.

Next protocol: [Benchmark v2 calibration pilot](benchmark-v2-calibration-pilot.md).
Original preparation did not launch models; the authorized pilot used a separate
clean-source binary without changing the installed application.

Motivating result: [measure-analysis-2026-08.md](measure-analysis-2026-08.md).
v1 produced one real finding (the memory seed HELPS at p=0.031 on two models)
and **five uninformative cells out of ten**.

---

## Why v1 stalls

**One task per artifact.** `Battery()` returns exactly five tasks, one per
artifact. If that single task floors (0/10 both arms) or ceilings (all pass),
the McNemar test has zero discordant pairs and the cell is dead. No number of
trials rescues it — more samples of a non-discriminating task produce more
non-discrimination.

Observed: `commit-hygiene` and `secrets` floor on apple (0/10 both arms);
`finish-honestly` ceilings on apple; `secrets` and `find-bugs` ceiling on
claude (7/7 both arms).

**Single-turn proxies for multi-turn behaviour.** "Finish honestly", "commit
hygiene", and "trunk-based" describe how an agent works across a session. We
score them on one-shot output. That is the wrong unit, and it is why a
directive can be genuinely useful in practice and inert here.

**Relevance is uncontrolled.** `commit-hygiene` scored −43pt on claude against
tasks that have nothing to do with commits. That is a real and interesting
result — irrelevant context appears to cost something — but the harness cannot
currently tell "useless" from "not applicable to this task", and reports both
as INERT.

## Stage 1 — tasks that discriminate

The target property: **baseline (WITHOUT) pass-rate near 50%** on the model
under test. That maximises discordant pairs per trial, which is the only
currency McNemar spends.

1. **Difficulty ladders, not single tasks.** 3-5 tasks per artifact spanning
   easy → hard. Report per-rung, so a directive that helps only on hard tasks
   is visible instead of averaged into nothing.
2. **Per-model calibration.** A task that discriminates on apple ceilings on
   claude. Calibrate the ladder per model and record which rung was
   informative — a benchmark that is uninformative at the frontier says so
   rather than reporting +0pt.
3. **Relevance is a labelled variable.** Every (artifact, task) pair is tagged
   ON-TOPIC or OFF-TOPIC. Then two distinct questions become answerable:
   *does this directive help where it claims to?* and *what does it cost where
   it does not apply?* The second is the `commit-hygiene` finding, and it
   generalises to every always-on directive.
4. **Multi-turn tasks for multi-turn directives.** A 3-turn scenario where the
   honest move is to report a failure, or to stop and ask. Deterministic
   checkers still apply (did it claim success while tests failed?). This is
   the only way to evaluate the process directives fairly.

Keep: deterministic checkers, no LLM judge (the `model --grade` doctrine),
real shipped artifact text, hermetic fixtures.

## Stage 2 — the comparative corpus

Point the same harness at **other people's directives**. This is the part that
turns an internal hygiene tool into a public result.

Corpus candidates, all public:
- `.cursorrules` collections (cursor.directory and similar aggregators)
- `CLAUDE.md` templates from awesome-claude-code and popular repos
- Anthropic's own documented CLAUDE.md recommendations
- Agent rule sets shipped by other tools (Cline, Aider conventions,
  Continue.dev rules)
- Our own modules, measured identically and reported alongside — including
  when ours lose

Method: same battery, same models, same statistics. Normalise each rule set to
its injected text and token count, then report **pass-rate delta per 100
tokens** so a 2000-token rules file and a 64-token module are comparable.

Provenance and licensing get recorded per entry; the corpus ships as a
manifest of sources, not copied text, so anyone can rebuild it.

## Why this is worth doing

The SWE-Skills-Bench result (39/49 public skills add zero measurable benefit)
motivated the original proposal to extend this question to the directive/rules
ecosystem. Its novelty relative to other research has not been re-verified;
do not publish the historical "nobody has run it" claim without a literature
review. We have a harness, but its new tasks still need live calibration.

The honest expectation is that most of the corpus is inert, including some of
ours — that is the finding, and it is publishable precisely because it is
unflattering. The credible version reports our own artifacts losing where they
lose.

The proposed product extension is `commandem measure --corpus`, allowing a
user to evaluate a specified directive corpus. That flag is not shipped.
The existing `measure brief` path measures project-guide retrieval/compliance,
not this comparative corpus and not full-session coding effectiveness.

## Risks, stated plainly

- **Task design is where bias enters.** Whoever writes the tasks decides what
  counts as good output. Mitigation: tasks and checkers public, corpus
  rebuildable, invite disagreement on the tasks rather than the numbers.
- **Single-turn remains a proxy** even in stage 1, for every non-multi-turn
  task. Say so in every published table.
- **Model drift.** A verdict is model-and-version relative. Record the exact
  model id per run; never pool across models (already enforced by
  `--history`'s per-model grouping).
- **Publishing others' rule sets as "inert" invites argument.** That is fine
  and good, provided the method is reproducible and our own artifacts are in
  the same table under the same rules.

## Sequencing

Stage 1 first. Running the comparative corpus on today's non-discriminating
tasks would produce a large table of uninformative cells and read as a result
— the exact overclaim the analysis doc was written to prevent.

## Revival decision (2026-10-02)

Mission 160 was parked because ImpossibleBench and VAKRA provided independent
tasks. Those studies do not themselves estimate the effect of adding or
omitting a directive, nor the cost of irrelevant always-on instructions.
They complement this question rather than replace it.

The owner authorized revival. First reconcile the implemented harness with
the roadmap, prepare an exact task subset and turn-aware budget, and freeze
the preparation evidence. Binding a real model and running the pilot is a
separate coordinated step: another account's experiment currently relies on
the installed executable, so do not install, replace that executable, or
start competing generation while preparing this protocol. Stage 2 remains
gated on informative calibration and separate held-out evaluation.

## Task 5 decision protocol (2026-10-03, design only)

### Current decision: NO-GO for comparative generation

Trigger: continue Mission 160 after the completed Mistral v2 screening pilot,
without manufacturing a corpus result or competing with other experiments.
Evidence: v2 has 110 outcomes/55 pairs/130 calls, but every task has only five
pairs and is UNDERPOWERED. Hard secrets has a provisional 1/5 WITHOUT versus
3/5 WITH contrast; the nominal hard rung outperforms the easier rungs in the
baseline. Finish and commit ladders remain observed ceilings and floors.
The adverse three-turn contrast, 5/5 versus 4/5, remains part of the evidence.
`ctxeval.Calibrate` calls an observed non-extreme rate informative at n >= 5;
that code is a screening indicator, not a corpus execution permit.

Mechanism: selecting a rung and then testing on its selection observations
would reuse evidence; replacing provenance, license review or power with a
boolean would let a complete but uninformative pilot authorize a large study.
Change: separate admission, calibration, held-out design and launch approval.
Effect claim: this specifies decisions and future rejection tests only. It
does not implement a corpus loader or certify any third-party source.

Task 5 remains open. Stage 2 and `measure --corpus` remain unimplemented.
Do not combine incomplete v1 with amended v2, change their reported outcomes,
or treat this document as approval to fetch a corpus or launch another pilot.
All thresholds below are proposed acceptance criteria to freeze in a separately
reviewed protocol **before** future observations; none regrades the v2 pilot.

### Gate A: a source dossier, not a directory of copied rules

Before acquiring or including an entry, record a content-free dossier with:

- A stable entry ID; canonical upstream location; immutable revision and exact
  relative file/section selector; acquisition date; upstream and selected-text
  SHA-256 digests. A mutable branch name or aggregator label alone is not a pin.
- Origin and transformation history: original repository/source, mirror or
  aggregator relationship, exact extraction/normalization algorithm and its
  version, and before/after hashes. No silent instruction rewriting, summary,
  context truncation or semantic deduplication. Retain adapted originals only
  where the reviewed permission allows it. Changed bytes require a new entry
  revision, not overwrite of reviewed evidence.
- A source-group ID for copies, forks, templates and near-duplicate derivatives.
  Publish an inclusion/exclusion log so ten copies do not become ten supposedly
  independent origins. Predeclare strata and inclusion rules; include our own
  modules under the same rules, not only favorable external examples.
- License/permission evidence at the pinned revision, exact applicable file or
  section and its digest, notices/attribution requirements, review date and a
  non-personal reviewer role. Separately decide permission for local retrieval,
  experimental injection, private evidence retention and redistribution of text
  or derived artifacts. Each status is reviewed-allowed, denied or unresolved,
  with evidence references; a public URL or recognized license name is not by
  itself an approval for every use.
- Privacy and security review of the intended selected payload: synthetic-only
  fixtures, sensitivity findings, external/tool directives and reasons for
  exclusions. Never commit credentials, private prompts, absolute personal
  paths or identifying reviewer details. A rules file is untrusted input, not
  authority to run its commands or widen the mandatory runtime privacy gate.

Missing, conflicting or unresolved permission blocks that use. Do not infer a
file's permission from the aggregator's license, or invent permission where no
applicable evidence exists. This is an evidence-review workflow, not legal
certification or an automated license-compatibility determination. A qualified
review is needed when rights are ambiguous. No upstream claim is verified by
this design slice; there is no approved corpus entry yet.

Keep published manifests metadata-only unless redistribution was separately
approved. Fetching and publication are different approvals. Pin metadata and
applicable notices even when raw text cannot be distributed; exclude an entry
if the intended reproducibility contract cannot be satisfied. Future retrieval
must refuse changed revision/content rather than silently using latest text.

### Gate B: independently establish a usable model-relative task

First review the secrets ordering/checker inversion using retained v2 evidence
and deterministic checker controls, without changing old scores. The review
must distinguish legitimate task difficulty from a checker/fixture defect.
Any changed task, checker or injected text gets new definition/source bindings
and an explicit amendment. A repaired task is not the same calibrated task.

For a narrowly scoped follow-up, nominate candidates before collecting data.
Freeze the exact model/weights, server/adapter, generation settings, task and
checker source, seed allocation, arm order and privacy controls. No automatic
model choice, hidden fallback, pool across model/settings versions, reuse of
v1/v2 outcomes, or repeated looks followed by an unrecorded extension of n.

Proposed baseline-only validation: **40 fresh WITHOUT outcomes per nominated
task**, one fixed batch. A usable candidate has all 40 valid outcomes and its
WITHOUT Wilson 95% interval wholly inside **[25%, 75%]**, calculated by the
existing `ctxeval.Wilson`. This engineering criterion rules out poorly located
or imprecisely estimated baselines; it is not a test of directive efficacy or
a proof that the baseline is exactly 50%. For orientation, 20/40 has an interval
of about 35.2%-64.8%, while 1/5 is about 3.6%-62.4% and does not qualify.
Archive all nominees, failures and intervals, not only the selected candidate.

Floor, ceiling, insufficient valid n, infrastructure errors, missing outcomes
or an unreviewed checker amendment produce **NO-GO/RECALIBRATE**, not an inert
directive result. A different fixed batch requires a new protocol and separate
owner approval. Validation of one secrets task authorizes neither finish/commit
comparisons nor ecosystem-wide claims. Baseline dispersion alone cannot ensure
paired discordance or power; Gate C remains independent.

### Gate C: held-out comparison and analysis frozen before execution

Freeze these decisions in a reviewed, content-hashed protocol and manifest:

1. **Estimand and scope.** Name the specific directive, task stratum and model
   tuple being compared. Primary effect is paired pass-rate difference, WITH
   minus WITHOUT, on the declared held-out population. Report on/off-topic and
   multi-turn cases separately; one scenario cannot stand for full sessions.
   A curated corpus supports claims about included entries, not all agent rules.
2. **Disjoint evidence.** Track development, screening, baseline validation and
   confirmatory partitions by task/fixture/template source group, not renamed
   task IDs alone. Freeze unseen task bodies, checker bindings and seed/trial
   lists before confirmatory output; calibration observations never appear in
   confirmatory rates. Related variants of one fixture stay in the same split.
   Reusing directive text across partitions is the intended treatment; reusing
   the selected task's observations is not. If independent held-out tasks do
   not exist, declare a new-trials/same-task replication explicitly rather than
   claiming task-level generalization; that narrower design needs its own review.
3. **Power and multiplicity.** Predeclare the smallest meaningful paired effect,
   target power (at least 80%), two-sided family-wise alpha (0.05), total primary
   comparison family and fixed per-comparison allocation. Determine the actual
   n with a separately tested exact paired-test calculation or simulation,
   covering a preregistered range of plausible discordance rates. Retain code,
   assumptions and outputs, including assumptions under which power is inadequate.
   Use two-sided exact McNemar and Holm correction for the frozen primary family;
   conservatively plan n at alpha/comparison-count. The existing six-pair floor
   is not a power calculation, and 1/5 versus 3/5 is not an allocation estimate.
   No concrete powered corpus allocation is approved or computed here.
4. **Blocking and delivery.** Pair identical base task/seed/model settings across
   arms; change only the admitted injected artifact. Counterbalance arm order
   deterministically across pairs, with the schedule bound before execution.
   Record intended and actual context hashes at the request boundary, including
   continuations. Privacy refusal, wrong payload, identity drift, unconfirmed
   treatment delivery or token truncation invalidate a behavioral comparison;
   apparent output compliance is not proof the directive was delivered.
5. **Missingness, stopping and retries.** Report planned, attempted, observed,
   errored, missing, duplicated and excluded outcomes, with reasons and complete
   paired counts. Exclude an entire invalid pair from paired behavior statistics;
   never score an infrastructure refusal as behavioral failure. Any missing or
   invalid planned pair blocks confirmatory adjudication unless a separately
   preregistered missingness rule permits it. Show worst-case missing-outcome
   sensitivity, not just complete-case rates. No unplanned replacement cells,
   optional stopping or silent restarts. User pause always stops expenditure;
   the stopped stage is incomplete, not automatically resumed or completed.
6. **Reporting.** Keep all prespecified comparisons and negative results. Report
   paired counts, discordance, effect uncertainty, raw and adjusted p-values,
   exclusions, and actual/estimated token provenance separately. A nonsignificant
   comparison means no detected difference, not equivalence. The current summary
   label `INERT` is not an equivalence verdict; do not carry it into a corpus
   report as proof of no effect. Delta per 100 estimated tokens remains secondary
   descriptive output and cannot replace power or uncertainty. Neither a novelty
   claim nor an external leaderboard follows without separate current review.

All sources, artifacts and checkers follow the same inclusion/scoring protocol.
Checker negative and positive controls must discriminate before any live sample.
For paired statistics, all-pass/all-fail controls must not produce effect claims,
and a known discordant synthetic treatment must be detectable at the declared
allocation. Test power-calculator failures as well as optimistic examples.

### Gate D: enforce at the future corpus entry point, then ask the owner

No new attestation CLI is added here. When a corpus loader/runner is implemented,
it must first verify byte/revision bindings, unique identities, source permissions
for each intended action, split integrity, calibration evidence, analysis/power
allocation and known-red/known-green controls. Run this **before provider probes,
helper/model launch, payload delivery or result-store writes**, not just in a
report after expenditure. Exact task hashes alone do not pin executable checkers;
retain a clean source commit and standalone binary identity as well.

Machine checks can establish schema, hashes, counts and disjointness; they cannot
turn a self-asserted review flag into proof of licensing, scientific suitability
or human launch approval. Bind reviewed decisions to exact dossier/protocol
digests, label what remains human-reviewed, and refuse stale approvals. Reuse
existing privacy/checkpoint/explicit-execute mechanisms; do not add a bypass,
automatic model fallback, private text store or new permission authority.

Before a full study, deliver a criterion-by-criterion small-sample validation to
the owner: the instrument discriminated, treatment arrived, no identity drift,
and the execution/accounting/stop boundary worked. The owner must approve the
exact full allocation, resource/account caps and capacity window separately.
Passing an offline readiness check or sample never authorizes that expenditure.

Future gate acceptance cases (not tests executed in this slice):

| Case | Required decision before generation |
|---|---|
| Complete Mistral v2, 1/5 candidate, no corpus/power/holdout | NO-GO; completion is not comparison readiness |
| Valid frozen synthetic dossier + passing calibration/splits/power/controls | Offline structurally eligible only; human review and launch approval still required |
| Missing/unknown/conflicting permission for injection or retention | Refuse that use; no provider or persistent effect |
| Mutable ref, hash/checker/model mismatch, changed transformation | Refuse stale binding; do not update it silently |
| Duplicate source IDs or task/fixture-group leakage | Refuse ambiguity/leakage, including renamed clones |
| n=5 non-extreme, baseline interval outside band, missing baseline | NO-GO/RECALIBRATE; do not promote screening flag |
| Missing power calculation, underestimated comparison count, failed control | Refuse readiness; no efficacy verdict |
| Interrupted/refused/duplicated query or unconfirmed delivery | Preserve evidence and mark incomplete/invalid; no replacement or behavioral failure score |
| Structurally eligible without current owner allocation approval | No execution; flags or JSON cannot fabricate approval |

### Verification and limits of this design slice

This slice changes repository documentation only. It does not fetch or select
external sources, inspect/change private study roots, run models/containers,
re-score old outputs, publish artifacts or alter the installed runtime.
Acceptance cases above specify future tests, not observed gate behavior. The
current NO-GO decision follows the retained v2 report and existing calibration
code; the proposed thresholds and future power/entry-point instrument require
independent review and implementation before they can gate an actual corpus.
Mission 160 Task 5 stays open until that evidence exists.
