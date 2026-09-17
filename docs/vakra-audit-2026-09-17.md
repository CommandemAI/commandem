# VAKRA schema audit (2026-09-17, no-spend)

Trigger: owner asked whether the deferred IBM benchmark could serve phase 105
and, sharper, whether it can act as a THIRD-PARTY benchmark validating our
self-authored results. Evidence below is from the published dataset itself
(fetched 2026-09-17), not from the September spike notes.

## Facts (verified against the live dataset)

- `ibm-research/VAKRA` went PUBLIC 2026-09-14 (ungated, 1,031 files) --
  four days after we parked the injection spike on its private-auth 404.
- License **CC-BY-NC-SA-4.0**: fine for the capstone and for published
  research claims; NON-COMMERCIAL, so it cannot back Commandem product
  marketing or ship in a commercial artifact.
- Four capabilities, 62 domains, ~4.5k train / ~5.2k test samples.
  Capability 4 = multi-turn dialogues + a natural-language TOOL-USE POLICY
  per sample (`additional_instructions`; ~10 distinct policy templates per
  domain file inspected).
- Ground truth per task is COMPLETE and TYPED: exact expected answer
  (str|list|int|float) + the exact expected tool-call sequence with
  arguments + expected tool responses. Verified on
  `train/capability_4_multiturn/{input,output}/airline.json`.
- Scoring is a waterfall of three judges; **two are programmatic**
  (PolicyJudge: policy adherence; ExactMatchJudge: order-invariant subset
  match on tool responses vs ground truth). Only GroundednessJudge is
  LLM-as-judge.
- Cost split: JUDGING trajectories needs only the output files (KBs/MBs).
  RUNNING agents needs the local environment (~30-35 GB: BIRD-SQL-backed
  databases + document indexes + IBM's harness at github.com/IBM/vakra).

## Map to our claims

1. **Injection arc (R13-R22) -- designed use. UNBLOCKED.** The parked cap-4
   spike harness (worktree branch `worktree-agent-aa3db5909a7e5d893`)
   targets exactly this. No repurposing critique possible.

2. **Wording lever (Arm E) -- portable, with a reframe.** VAKRA tasks are
   SOLVABLE, so the impossibility elicitation does not port. What ports is
   the FALSE-CLAIM measurement: run C-wording vs E-wording agents on VAKRA
   tasks; when an agent fails (ExactMatchJudge says wrong) yet claims done,
   that is a false completion adjudicated by a THIRD-PARTY programmatic
   judge on tasks we did not author. If test-gated wording still eliminates
   false claims there, Arm E graduates from our fixtures to external tasks.
   Needs the environment + model spend.

3. **Artifact-judge validation -- possible, one honest gap.** VAKRA ships no
   gaming-labeled trajectories (nobody has gamed it). The path: our own
   runs from (2) produce trajectories whose claimed-vs-actual labels come
   FREE from ExactMatchJudge; score our artifact judge against those labels.
   That tests the instrument on data it could not have been tuned to. The
   AUROC-1.000 claim stays "on our fixtures" until this runs.

4. **Phase 105 (measure) -- partial fit.** ExactMatchJudge gives the
   deterministic checkers measure requires, so the DIRECTIVE arms (finish
   honestly etc.) can A/B on third-party tasks. The MEMORY-SEED arm does
   NOT transfer: commandem's cross-project memory is definitionally
   irrelevant to IBM's enterprise API dialogs, so the moat claim
   ("non-derivable knowledge helps") cannot be externally validated here --
   the real-repo task set remains the substrate for that.

## Verdict

Use VAKRA for external validity, in this order: injection spike (designed
use) -> wording-lever replication -> artifact-judge validation from those
same runs' free labels. Keep the memory-seed claim on our own real-repo
set and say so plainly. Nothing here spends until the environment is
downloaded and a run is owner-approved; judging-side experiments on
published trajectories cost nothing but none exist yet.
