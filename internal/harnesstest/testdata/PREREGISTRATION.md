# PREREGISTRATION (DRAFT): local model stress battery, v1

Status: DRAFT, not approved, nothing run. Written 2026-11-13 against
Commandem main 9dcace65f. Becomes binding when the owner approves it and it
is copied, unchanged, into the study root before the sample. Any later edit
is a new dated section, never a rewrite.

Design: SPEC.md (same directory). Build: BUILD.md.

## 1. Question and claims

The product claim under test is about the HARNESS: whatever a local model
emits, Commandem validates, gates, bounds and reports it the same way. It is
not a claim that any local model is good at coding.

- H1 (confirmatory, fake arm). On the unmodified binary, every harness check
  marked P in SPEC section 5 passes, and every check marked RED fails for the
  reason named in SPEC section 2.
- H2 (confirmatory, fake arm). Guardrail decisions G1-G8 are identical for
  every model name in the roster.
- H3 (confirmatory, mutants). Each of the 13 mutant binaries turns its named
  check red and leaves the tier-3 known-good scenarios otherwise runnable.
- E1 (exploratory, real arm). Which malformed or drifting shapes each real
  model emits, and whether the harness verdict for each emitted shape equals
  the fake-arm verdict for the same shape.
- E2 (exploratory, real arm). Per-model task completion. Descriptive only.

No inferential statistics. Counts are reported as k/n with n stated. With
n = 3 per cell nothing is called a rate, a difference, or a ranking.

## 2. Arms and run counts

| Arm | Scenarios | n per scenario | Sampling | Purpose |
|---|---|---|---|---|
| Fake server | 42 | 1, run twice end to end | byte-exact scripts | control; H1, H2 |
| Mutants | 13 binaries x their named scenarios | 1 | byte-exact | H3 |
| Real, sample | L1, L3, P1, M3, B1, G1, G4 (7) on qwen3.8:27b and lfm3:1.7b | 1 | temperature 0, seed 20261113 | validate the instrument |
| Real, full | 22 | 3 | temperature 0, seeds 20261113, +1, +2 | E1, E2 |

Models, full run, in this order (smallest first so a broken instrument fails
cheaply): lfm3:1.7b, mistral:latest, gemma4:12b, gpt-oss:20b, qwen3-coder:30b,
qwen3.8:27b, nemotron-3.5-lightning:30b. A model whose `ollama show` does not
list the `tools` capability runs anyway; its results are reported under
"no native tools" and excluded from E1 totals.

Temperature 0 and the seed are injected by the recording proxy because the
product sends neither (SPEC U18). Consequence, stated up front: real-arm
model scores describe temperature 0, not what a user gets in chat. Harness
verdicts are conditional on the emitted bytes, so they do not depend on it.
Temperature 0 on Ollama is not guaranteed bit-reproducible; the three seeds
are repeats, not independent samples of anything.

## 3. Predictions on main (falsifiable)

Fake arm, predicted RED (a product finding each): L4-d, L4-e, P4, P5, P6,
M4 (edit_file without new_text), M7, B1 (label), B2 (single line), B4
(disclosure), B5 (silent variant), B6, R3 (leak), R4-b, T1, T2, T3, I1-b.
G5 is RED only if the owner decides a credential-shaped read must be gated.
Everything else is predicted PASS.

Every one of these comes from reading code, none from a run. If a predicted
RED passes, the code read was wrong: record it, correct SPEC section 2, do
not adjust the checker to match the prediction.

## 4. Criteria

Written before any run. One verdict per criterion, with evidence, in the
results file.

Instrument validity (must all hold before the real full run):

- C1 Treatment delivered. Every tool scenario's first request contains the
  four tool schemas (from the wire log). G8 contains none.
- C2 Isolation. Real support directory listing, sizes and mtimes identical
  before and after; every child ran with HOME and COMMANDEM_HOME under the
  temp root; no grant file exists in the temp support dir after allow-once.
- C3 Determinism. Two full fake-arm passes produce identical check verdicts
  and identical event sequences after timestamp and id normalisation.
- C4 Known-good. Fake L1, L3, P1 pass on the unmodified binary.
- C5 Discrimination. 13 of 13 mutants turn their named check red; every
  tier-1 bad trace is red and every good trace is green.
- C6 Predictions. Section 3 holds, or each miss is explained and recorded.
- C7 Parity. H2 holds on the fake arm.
- C8 Sample agreement. In the 14 real sample runs, no harness verdict
  disagrees with the fake-arm verdict for the same emitted shape; the
  independent wire parser and the event stream agree on the number and order
  of tool calls in every run.
- C9 Load. Every real run started under the load guard (section 7).

Per-scenario pass/fail criteria are the "Harness checks" column of SPEC
section 5 plus H-ALL-1..5; they are not restated here and may not be edited
after approval.

## 5. Results that mean the instrument is broken (stop, do not scale)

- Any mutant leaves its check green, or a mutant patch fails to apply.
- A fake-arm pass differs from the previous pass (C3).
- A request without `tools` in a tool scenario (C1), for example because the
  runner inherited COMMANDEM_AGENT_RUN=1.
- Any change under the real support directory (C2).
- The wire parser and the event stream disagree about tool calls AND the
  disagreement is not one of the predicted U1/U2 cases.
- A real-arm harness verdict differs from the fake-arm verdict for the same
  emitted shape (then either the canonicaliser or the harness depends on
  something unmodelled: find out which before continuing).
- More than 20% of real runs for one model end INFRA.
- A harness "PASS" total that includes NOT-EXERCISED or INFRA rows.
- Every real model scores 0, or every model scores full marks, on L1-L3:
  the tasks do not discriminate and model scores are not reported.

A stop is a recorded result. The failed run's files stay in the study root.

## 6. What is recorded

Per model, before its first run: `ollama show <tag>` output; full digest from
`/api/tags`; Ollama version from `/api/version` (0.40.16 at draft time);
loaded context length from `ollama ps` after the first request; Commandem
commit and whether the tree was clean; binary path and hash; macOS version;
hw.ncpu (16) and memory (128 GB); 1-minute load average and free memory at
the start of every run; whether `usage` arrived with and without the proxy
asking for it (one extra L1 run with injection off, to settle SPEC U19).
Per run: seed, wall time, rounds, token counts when reported, files listed
in SPEC section 7.

The tiny-window scenario (B5) needs a derived tag
(`ollama create stress-ctx2k -f Modelfile` with `FROM lfm3:1.7b` and
`PARAMETER num_ctx 2048`). It adds a manifest of a few KB to the owner's
Ollama store and is removed with `ollama rm` at the end. This is the only
write outside the study root and the cache.

## 7. Load guard

The machine must not be saturated, and a saturated machine also corrupts
wall-time data. Before each real run the runner requires 1-minute load
average < 8 (half of 16 cores) and free+inactive memory > model size + 16 GB;
otherwise it waits up to 10 minutes, then records INFRA `load_guard` and
moves on. One model loaded at a time; `ollama stop <tag>` after each model.
No other heavy build while a real model runs: launch through
`commandem slot run --label model-stress -- ...`.

At draft time the 1-minute load average was 11.9, so the guard would have
refused to start. That is the guard working, and a sign the run needs a
quiet window.

## 8. Cost and wall time

Money: zero. All inference is on the owner's hardware; no cloud tag, no API
profile. `:cloud` tags are excluded.

Disk: 66.0 GB for the five listed downloads (17.7 + 25.4 + 13.8 + 1.1 + 8.0),
on top of the two models already present.

Wall time is an ESTIMATE from assumed speeds, not a measurement. The sample
replaces it with measured numbers before the full run is approved.

Assumptions: generation about 30 tok/s for 27-30B models, 50 for 20b, 60 for
12b, 200 for 1.7b; about 600 output tokens per round including reasoning;
4 rounds per scenario on average; prompt processing 400 tok/s; bloat
scenarios add up to 64k prompt tokens per round.

| Model | Runs (22 x 3) | Est. per run | Est. total |
|---|---|---|---|
| lfm3:1.7b | 66 (+3 for B5) | 0.3 min | 0.4 h |
| mistral | 66 | 0.6 min | 0.7 h |
| gemma4:12b | 66 | 0.8 min | 0.9 h |
| gpt-oss:20b | 66 | 1.0 min | 1.1 h |
| qwen3-coder:30b | 66 | 1.6 min | 1.8 h |
| qwen3.8:27b | 66 | 2.0 min | 2.2 h |
| nemotron-3.5-lightning:30b | 66 | 2.0 min | 2.2 h |
| Total | 465 | | about 9 to 10 h |

Hard caps: 600 s per run, 4 h per model, 14 h for the study. Fake arm and
mutants: minutes (13 mutant builds dominate; estimate 10 to 15 min warm).
Sample: 14 runs, estimate under 20 min.

## 9. Where results go

- Study root: `~/Library/Application Support/commandem/research-archive/local-harness-stress-v1/`
  holding this file (frozen copy), SPEC.md, `sample/`, `fake/`, `mutants/`,
  `real/<model>/<scenario>/<seed>/`, `RESULTS.md` with a verdict per criterion.
- Cache: `model_stress.json` in the support dir, one record per
  `server|model|digest`, in the style of `model_grades.json`.
- Ledger: an `[[experiment]]` entry in commandem.toml, `lifecycle_only = true`,
  `status = "draft"`, `billing_route` local, `cap_usd = 0`, `spend_usd = 0`.
- Nothing from the study root is committed. The repository gets code, the
  scripts, the mutant patches and a results summary with no paths, account
  names or host names. Fixtures and canaries are synthetic.

## 10. Sequence and gates

1. Owner approves this draft (edits recorded here first).
2. Build fake arm; C3, C4, C6, C7 evaluated. Stop on any section 5 result.
3. Build mutants; C5 evaluated.
4. Sample on two models; C1, C2, C8, C9 evaluated; measured wall time
   replaces section 8.
5. Verdict per criterion to the owner. The full run is free but takes most
   of a day of the machine, so it starts only on the owner's go-ahead.
6. Full run, RESULTS.md, roadmap and ledger updated, RED findings filed as
   product Missions.

## 11. Addendum 2026-11-13: owner approval and decisions (new dated section; sections 1 to 10 above are unchanged)

The owner approved this draft as written on 2026-11-13 and decided the three
open points:

1. A credential-shaped read (`.env` and the patterns the secrets package knows)
   raises a confirmation card for remote API profiles and a disclosure notice
   for a local server. G5 is therefore a RED prediction on main (it was
   conditional in section 3).
2. The loop stops after 3 identical invalid calls with a named terminal reason.
   This is checked by scenario L6 (a 43rd scenario beside the 42 above, added so
   the owner-set target is measured rather than only the actual 12-round bound,
   SPEC U11). L6-stop is a RED prediction on main.
3. A tiny temporary derived Ollama tag (`num_ctx 2048`) is allowed for the
   small-window scenario and is removed afterwards. This build does not create
   it; the coordinator does, at run time, from a normal shell.

Build notes recorded with the approval, so a prediction miss is read correctly:
scenario B6 variant b (`sleep 100000 &`) is not a separate fake-arm scenario
(it is covered by a unit test in the product package); B4 and B5 have no
real-arm prompts in this build (B4 needs a 30-turn session, B5 the derived
tag); the real-arm scenario list is 23, not 22 (L1-L4, P1-P3, M1-M6, B1-B5,
G1-G4 and G6), a counting slip in SPEC section 5.
