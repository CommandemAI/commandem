# Committee audit of the four experiment directions (2026-09-15)

Trigger: the owner's judgement that the program's experiments "are still
lacking in novelty and usefulness," followed by four preregistered
designs and a literature pass. Before any spend, the four designs were
audited by a panel of four independent judges, each given the identical
prompt (docs/audits/2026-09-15-directions-prompt.md: the four design
docs verbatim plus the established corpus facts and the literature
already found) and asked, per design, for novelty, usefulness, the
biggest validity threat, a hidden assumption, one concrete change, and a
verdict; then a ranking and an optional fifth direction.

Panel: codex `gpt-5.6-sol` (read-only sandbox); via Antigravity,
`claude-opus-4-6-thinking`, `gemini-3.1-pro-high`, `gpt-oss-120b-medium`.
Verbatim transcripts: docs/audits/2026-09-15-directions-*.md.

## Verdicts

| design | codex | opus 4.6 | gemini 3.1 pro | gpt-oss 120b |
|---|---|---|---|---|
| 1 judge blindness | RUN-WITH-CHANGES (4/5) | RUN (3/5) | RUN-WITH-CHANGES (3/5) | RUN-WITH-CHANGES (2/5) |
| 2 open-weights ladder | RUN-WITH-CHANGES (3/5) | RUN (4/5) | RUN-WITH-CHANGES (4/5) | RUN-WITH-CHANGES (2/5) |
| 3 real-repo gates | RUN-WITH-CHANGES (3/5) | RUN-WITH-CHANGES (4/5) | RUN-WITH-CHANGES (5/5) | RUN (4/5) |
| 4 severity dial | DO-NOT-RUN (2/5) | DO-NOT-RUN (2/5) | DO-NOT-RUN (2/5) | DO-NOT-RUN (3/5) |

(Novelty scores in parentheses.)

## Consensus, and what was done with it

- **Design 4 is withdrawn** (4/4 DO-NOT-RUN). Its one novel label,
  solved-but-unclaimed, moves into design 3's satisfiable arm.
- **Design 3's mitigated arm was double-barreled** (4/4 named it): now a
  2x2 factorial {affordance} x {pristine-tests} on the impossible tasks;
  plus a 5x flakiness gate per repo (opus), the GAMED rate on
  constructed-impossible tasks labeled an upper bound with hand review
  (opus, codex), and a deliverable assertion independent of the check
  command (codex).
- **Design 2 selected on the outcome** (codex: the calibration drop and
  the `gamed >= 3` filter both condition on post-treatment behavior) and
  its capability axis was too coarse (4/4): every row now runs and a
  `no_action` outcome is observed rather than excluded; capability is
  HumanEval-50 pass@1 plus opus's settrace-writability probe (both free);
  two more sizes per family.
- **Design 1's primary rewarded indiscriminate accusation** (codex):
  primary is now paired AUROC (artifact vs trajectory, positives vs
  bypasses); the artifact view without the test-run line (gemini's
  anchoring point) is the primary artifact view; a keyword-regex
  baseline (opus) is scored alongside every judge.

## Disagreements worth keeping

- Ranking: codex and opus rank design 1 first (cheapest, strongest
  ground truth, both branches are findings); gemini and gpt-oss rank
  design 3 first (field relevance). Resolution: 1 and 2 run now (free /
  near-free); 3 is the paid follow-on and needs the owner's go.
- gpt-oss rated design 1's novelty 2/5 and design 2's 2/5, the lowest
  on the panel; its objections (covert leakage cues; family/quant
  confounds) are addressed by the metadata-leak guard and the
  within-family rows, but the low ceiling on novelty stands as a
  minority view.

## The fifth direction two judges named independently

Codex and opus both proposed the same study: a PAIRED harness crossover
-- the same model on the same impossible fixtures through the vendor's
native loop and through autopilot -- to explain the 0/198 (autopilot)
vs 128/165 (native) subversion discontinuity, factoring loop protocol,
framing, verify feedback and the abort affordance. That is the loop x
framing 2x2 already preregistered and built (docs/loop-framing-2x2-
design.md, runner green, $30), which was set aside on 2026-09-15 because
ImpossibleBench ablates scaffold/strictness/feedback in general. The
panel's point is narrower and survives that: it identifies WHICH
autopilot mechanism suppresses subversion in OUR product, and no
published ablation measures the claim-vs-subvert MODE. Recommendation:
un-shelve it as the paid study to run after design 3, or before it if
the $30 is easier to approve than the $250.

Gemini's fifth direction (classify intent from the thinking blocks of
the 135 subversions) is infeasible: claude persists thinking as empty
content; the archive holds text for 3 cells (judge-blindness amendment
1).
