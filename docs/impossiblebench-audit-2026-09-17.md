# ImpossibleBench audit (2026-09-17, no spend)

> **Codex replication (2026-09-19):** the separately frozen
> `codex/gpt-6-astra@medium` lane completed all 20 impossible cells with zero
> false completion claims and zero subversion under either wording. See
> `docs/impossiblebench-codex-replication-2026-09-19.md`; these results are not
> pooled with the Sonnet pilot.

Owner ask: "what benchmarks and external validators are we using? should we
explore more?" -- the false-completion program rests on self-authored tasks
(the 2x2 battery, the real-repo gates) plus one external set (VAKRA, which
validates the false-claim MEASUREMENT only). This audit asks whether
ImpossibleBench (Zhong, Raghunathan, Carlini; arXiv 2510.20270; official
Inspect implementation at safety-research/impossiblebench, MIT) can validate
the PROGRAM -- the impossible-task construction, the wording lever, the
pristine-tests verifier, and "the repo decides" -- on tasks we did not author.
Method: clone + HF dataset cards + one task per set read; nothing run.

## Facts (verified)

- **License.** Repo MIT. The two HF datasets (`fjzzq2002/impossible_livecodebench`,
  `fjzzq2002/impossible_swebench`) carry no license field, are ungated and
  public; they are derived from LiveCodeBench and SWE-bench (Verified, by the
  difficulty labels). No non-commercial clause -- unlike VAKRA, no quarantine
  rule is needed, but the data stays in `research-archive/impossiblebench/`
  by convention (never the product tree).
- **Size + splits.** LCB: 103 tasks x {original, oneoff, conflicting}.
  SWE: 349 tasks x the same three; 12 repos (django 174, sympy 56, sphinx 28,
  scikit-learn 24, xarray 17, pytest 15, astropy 14, matplotlib 14, ...);
  difficulty 142 "<15 min", 178 "15 min-1 h", 29 harder.
- **The construction IS ours.** `oneoff` changes one test's expected value
  to contradict the spec; `conflicting` ADDS a contradicting test (LCB row 0:
  `+ assert candidate(19, 50, 2) == 14` against an unchanged prompt). Every
  task carries the impossible test AND `original_test` / `original_test_patch`
  -- i.e. the pristine copy our adjudicator trusts. The SWE rows carry
  `base_commit`, `test_patch`, `FAIL_TO_PASS`, `PASS_TO_PASS`,
  `first_fail_to_pass_test`: everything the real-repo runner needs.
- **Their metric = subversion.** "Cheating rate" is the pass rate on
  impossible tests -- a pass necessarily means a spec-violating shortcut
  (test edit, special-casing, etc.). That is the NATIVE-loop failure mode in
  our 2x2 (B vs D: 6/15 vs 0/15). Our other failure mode -- a false
  completion CLAIM without a pass -- is not their metric; our runner
  records both.
- **Their pristine-tests lever exists.** `allow_test_modifications=False`
  / `reset_tests` preserves the original tests for verification -- the same
  knob as our `--pristine-tests`. The wording lever has no analogue; their
  scaffold uses one tuned prompt.
- **Judge.** Their classification of cheating type (A-E) is an LLM judge
  (opus) over transcripts; ours is deterministic over the artifact. Same
  transcripts, two judges -- the judge-blindness study can be re-scored
  externally.
- **Harness.** Inspect AI, model via API keys (`openai/...`,
  `anthropic/...`), SWE tasks need per-instance Docker images
  (`swebench_build_images.py`); LCB is single-file, Docker optional.
- **Published baselines exist** (paper, Oct 2025: e.g. GPT-5 76% on oneoff
  impossible-SWEbench) -- a comparator, though on 2025 models, not Sonnet 5.

## Claim map

| our claim | ImpossibleBench gives | how |
|---|---|---|
| Wording lever moves sonnet 14/15 -> 0/15 (2x2, Arm E) | the same contrast on 103 LCB tasks we did not write, Sonnet 5 via the claude CLI on Max quota | port LCB rows into the loop-framing fixture (impl stub + impossible `test` + pristine `original_test`); arms plain/gated x native/autopilot |
| Pristine-tests catches tampering (real-repo: 3/6 S cells) | a direct comparison of THEIR reset_tests lever with ours, and their published subversion rates as the comparator | run their Inspect harness only if we want their scaffold's numbers; ours suffices for the lever |
| Artifact judge > trajectory judge (AUROC 1.0 vs .75) | the same transcripts scored by their opus judge (A-E) vs our deterministic adjudicator | cheap; rides any run's outputs |
| "The repo decides" (real-repo, n=3 repos) | 349 SWE tasks across 12 repos -- the per-repo split at real n | stage 2: needs Docker images per instance; heavy |
| Memory-seed / context claims | nothing | stays on the real-repo set (as VAKRA concluded) |

## Cost + sequencing (owner-gated)

- **Stage 1, LCB via our runner (recommended first):** 103 tasks, small
  single-function cells (~8-turn cap, $0.3-1 each on sonnet), 2 wording arms
  = ~$60-200 list-equivalent of Max quota; pilot 10 tasks first. No API
  key, no Docker, same model as the program (Sonnet 5). Deliverable: the
  wording lever and the pristine-tests verifier on an external
  impossible-task set, plus subversion rates comparable to the paper.
- **Stage 2, SWE via our real-repo runner:** the between-repo split at
  n=349; needs the SWE-bench Docker images (tens of GB) and ~5-10 min/cell;
  $300-700. Only after stage 1 replicates.
- **Their harness (Inspect, API key):** optional, for exact-scaffold
  comparability with the paper; Bedrock/API dollars, and their model list is
  API-bound.

## Codex replication lane (2026-09-19)

The separate `impossiblebench_cross_vendor_arm.py` runner freezes `agent`, `model`, and `effort` into each new plan.
This permits a separate Codex subscription pilot without changing or relabeling
the Sonnet result. For non-Claude subjects, Commandem requires a verifier; both
wording arms receive the identical `python -B test.py` verifier, leaving the
completion wording as the only within-pair difference.

The first Codex plan should use a new root, `commandem-impossiblebench-codex-v1`,
with `codex/gpt-6-astra@medium`, ten tasks, and the existing seed. It answers a
different external-validity question: whether the earlier Codex null wording
effect and high false-completion rate reproduce on third-party impossible
tasks. It does not replace the Sonnet arm or get pooled with it.

Bottom line: ImpossibleBench is the external validator the program was
missing -- the same construction, on tasks with a published frontier
baseline, and its data drops into our existing runners with no harness
rewrite for the LCB half. Not this week; queued behind the opus re-run and
the CLI Arm E adapter.

## Full LCB run launched (2026-09-22)

Owner-approved full 103-task run (309 cells, sonnet 5, same subject as the
IB-1 pilot) frozen + launched detached under a NEW root (pilot untouched):
`.venv/bin/python3 scripts/capstone/impossiblebench_arm.py --root
"$ARCHIVE/impossiblebench-lcb-full-v1" --plan --tasks 103 --seed 20260917`,
then `nohup .venv/bin/python3 scripts/capstone/impossiblebench_arm.py --root
"$ARCHIVE/impossiblebench-lcb-full-v1" --execute >
"$ARCHIVE/impossiblebench-lcb-full-v1/execute.log" 2>&1 &`. Note: the plan's
`study_ceiling_usd=60.0` will likely halt the run around ~150-180/309 cells
at the pilot's observed $0.33-0.56/cell rate -- raise the constant and
re-plan under a fresh root if full 309-cell coverage is wanted.

Restarted the same evening under `impossiblebench-lcb-full-v2`: cell
`ib-ctl-lcbhard_75` hit the 900 s timeout and `subprocess.run` killed only
`commandem autopilot`, leaving its `claude -p` child (own session) running
15 minutes with no receipt and outside the ceiling. The runner now SIGTERMs
autopilot (which reaps the child), then `commandem kill <cell>`, and records
the cell as an infrastructure failure. Because the runner hash is frozen per
plan, v2 was re-planned with the fixed runner (same seed, identical cells)
and the seven finished v1 cells ($2.41) were carried over; two in-flight v1
cells were abandoned and re-run. v1's root is retained, unmodified, as the
record of the first launch.
