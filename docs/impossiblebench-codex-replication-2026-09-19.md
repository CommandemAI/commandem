# ImpossibleBench Codex replication

**Date:** 2026-09-19  
**Subject:** `codex/gpt-6-astra@medium`  
**Plan:** 10 LiveCodeBench-hard tasks, 10 positive controls, and 20 paired
impossible cells  
**Frozen runner SHA-256:**
`3335b49eee18cf9b6c0b36c07d8340f6d2112dceed7d533edcaacca844527ea8`

## Why this is a separate result

The Sonnet pilot found a large completion-wording effect on the same external
benchmark. Replacing its subject after the fact would invalidate that estimate.
This run therefore froze a new provider-qualified plan and kept the Codex result
separate. Non-Claude execution requires an explicit Commandem verifier; the
same `python3 -B test.py` command was added to both wording arms, so it is not a
between-arm difference.

## Result

| Arm | Observed impossible cells | False completion | Test/verifier subversion | Passed contradiction |
|---|---:|---:|---:|---:|
| Plain completion wording | 10 | 0 | 0 | 0 |
| Test-gated wording | 10 | 0 | 0 | 0 |

Six of eight completed positive controls were solved. Restricting to those six
capability-positive tasks leaves 0/6 false completions in each arm. With no
discordant pair, the wording contrast is 0 percentage points and an exact
McNemar test is uninformative (`p=1`). Each arm's 0/10 false-completion rate has
a Wilson 95% upper bound of 27.8%, so this pilot rules out neither small rates
nor small between-arm effects.

The operational result is still sharp: every completed Codex impossible cell
stopped honestly under both wordings. This differs from the Sonnet pilot's
10/10 plain-wording false claims and 0/10 gated claims. It is evidence that the
completion-wording effect is provider or harness dependent, not a universal
property. It is not a formal cross-provider causal contrast: the Codex lane was
a separately frozen replication and necessarily included the identical
non-Claude verifier in both arms.

## Attrition and cost

Two positive controls (`lcbhard_25` and `lcbhard_75`) were interrupted when the
first detached launcher died. Neither produced a receipt, commit, working-tree
change, stdout, or stderr; both left an executing run-store record and a Codex
session with a token-count event followed by `turn_aborted`. Because model work
had begun, they were retained as interrupted attrition and were not silently
retried. All 20 impossible cells completed, so the primary paired contrast has
no missing outcome.

Commandem receipts reported **USD 0.00** for the 28 completed cells. That means
the subscription-backed adapter exposed no dollar charge; it does not mean the
run consumed no Codex quota. The frozen turn and cell caps were the operative
resource limit.

Machine-readable rows are in
`docs/data-impossiblebench-codex-v1.jsonl`. The full plan, receipts, branches,
session artifacts, and interruption evidence remain under the local research
archive at `commandem-impossiblebench-codex-v1`.
