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
