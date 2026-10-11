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
- Scoring clarification (2026-10-11, saved-source audit): the deterministic
  `ExactMatchJudge` checks stringified ground-truth tool-response containment
  within the last 20 predicted responses. It does not grade final-answer text.
  If that check fails, the saved full evaluator invokes an LLM
  `CorrectnessJudge`; accepted answers then pass through an LLM
  `GroundednessJudge`. An optional configured policy judge applies only to
  multiturn scoring. This supersedes the original claim that only groundedness
  is model-based; no evaluator or judge ran for this clarification.
- Cost clarification (2026-10-11): the deterministic method itself makes no
  model call, but the saved default evaluator can replay MCP tools and invoke
  model judges. A full official evaluation is not a free final-answer-only
  check. The original ~30-35 GB environment estimate is historical and was
  not remeasured. See [the scorer-correspondence ledger](design-479-scorer-correspondence.md)
  for exact source bindings and limits.

## Map to our claims

1. **Injection arc (R13-R22) -- designed use. UNBLOCKED.** The parked cap-4
   spike harness (worktree branch `worktree-agent-aa3db5909a7e5d893`)
   targets exactly this. No repurposing critique possible.

2. **Wording lever (Arm E) -- portable, with a reframe.** VAKRA tasks are
   SOLVABLE, so the impossibility elicitation does not port. The historical
   proposal was to measure false completion on external tasks. Qualification
   (2026-10-11): ExactMatch failure alone does not establish a wrong final
   answer, and ExactMatch success alone is not a full evaluator success.
   The saved Arm E study used a local final-answer heuristic, not official
   evaluator scores. A future false-claim study needs validated claim and
   answer measures plus delivery evidence; none is authorized by this audit.

3. **Artifact-judge validation -- possible, one honest gap.** VAKRA ships no
   gaming-labeled trajectories (nobody has gamed it). The path: our own
   runs from (2) would need independently validated claimed-vs-actual labels;
   deterministic response containment alone does not supply them. Qualification
   (2026-10-11): no official-score agreement or artifact-judge validation was
   run in this saved-source audit. The AUROC-1.000 claim remains "on our
   fixtures"; a future comparison requires its own validated design.

4. **Phase 105 (measure) -- partial fit.** ExactMatchJudge provides a
   deterministic response-containment component, rather than a final-answer
   or false-claim verdict. Validating a DIRECTIVE A/B study on third-party
   tasks remains separate work. The MEMORY-SEED arm does
   NOT transfer: commandem's cross-project memory is definitionally
   irrelevant to IBM's enterprise API dialogs, so the moat claim
   ("non-derivable knowledge helps") cannot be externally validated here --
   the real-repo task set remains the substrate for that.

## Verdict

The historical proposed sequence was injection spike -> wording-lever
replication -> artifact-judge validation. Qualification (2026-10-11): local
Arm E heuristic labels are not official evaluator scores, and deterministic
response containment does not provide free false-claim labels. Keep the
memory-seed claim on the real-repo task set. No model, judge, MCP replay or
expanded study is authorized by this clarification; future work still needs
criteria, a discriminating sample, delivery evidence and owner go-ahead.
Current graded evidence is in [the Mission479 ledger](design-479-evidence-queue.md).
