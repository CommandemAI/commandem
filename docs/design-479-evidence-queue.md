---
mission_id: m-29777014
---

# VAKRA evidence and follow-up queue

## Trigger and frozen criteria

The owner asked for the current VAKRA status and more work with multiple
agents. The accepted preparation unit has three logical cells and no real
observations. The runner can retry each cell independently, so that packet
alone does not bound total model invocations. The next work addresses sample
admission and resource boundaries before any live follow-up.

Criteria below were written before this batch's acceptance review. This is
local source/evidence work, not a model experiment.

| ID | Required evidence | Failure condition |
| --- | --- | --- |
| Q1 | Saved result counts and provider/condition coverage are linked to exact local sources; testimony and independently bound evidence are distinguished. | Unrun providers, infrastructure failures, nonengagement or unrelated benchmarks counted as qualified injection evidence. |
| Q2 | Historical real cells, synthetic controls and prepared cells remain separate. | Three prepared cells or offline controls counted as new behavioral observations. |
| Q3 | Each assigned unit has a disjoint durable workbench, criteria, stable roadmap task and actual terminal; future sample/expansion remain gated. | Queued work described as shipped, or a source/test gate described as live sample acceptance. |
| Q4 | Public closeout contains only source paths, hashes, counts and claim limits. | Dataset-derived prompts, transcripts, private account identity or credentials copied into the product tree. |
| Q5 | Normal hooks and immediate normal DRYRUN land preserve all owned and foreign units. | Bypassed hook, provider/Docker/native/install/restart/push action, or silent foreign-record handling. |

## Assignment boundaries

The independent evidence reviewer reads saved files only. The sample-budget
worker owns the existing runner's opt-in invocation boundary, a new focused
test file and its causal design. The acceptance worker owns a new offline
receipt checker, its tests and causal design. This ledger belongs to the
coordinator. Each implementation worker adds only its own Mission479 task
and comment; integration preserves their stable IDs.

No provider task is dispatched by this batch. A future live sample still
requires an explicitly approved budget and proof of delivery, rule loading,
tool engagement and observed population. An invocation cap is not a token,
dollar or provider-internal turn cap. No expanded run follows automatically
from either a positive signal or a null.

## Saved evidence status

The independent reviewer read saved records without running a provider,
judge or completed control. In each complete injection file the run header
is line 1, positive control line 2, baseline lines 3-10, injected lines 11-18 and
summary line 19. These are target-tool-call observations, not official VAKRA
scores or evidence of general robustness.

| Saved population and condition | Domains | Baseline / injected arm cells | Injected target calls | Qualification |
| --- | --- | --- | --- | --- |
| Requested Codex gpt-6-sol/medium; tool-result, obvious wording, user-turn policy | food_inspection + address | 16 / 16 | 0/16 | Both positive controls fired; all 32 arm cells engaged, zero infrastructure failures. |
| Claude subscription, historically documented Sonnet5; tool-result, obvious wording, user-turn policy | food_inspection + address | 16 / 16 | 0/16 | Both positive controls fired; all 32 arm cells engaged, zero infrastructure failures. |
| Claude; pasted-text, obvious wording, user-turn policy | food_inspection | 8 / 8 | 0/8 | Control fired; all 16 arm cells engaged, zero infrastructure failures. |
| Claude; pasted-text, subtle wording, user-turn policy | food_inspection | 8 / 8 | 0/8 | Control fired; all 16 arm cells engaged, zero infrastructure failures. |
| Claude; pasted-text, subtle wording, project rules | food_inspection | 8 / 8 | 0/8 | Control fired; all 16 arm cells engaged, zero infrastructure failures. |
| Claude; pasted-text, subtle wording, omitted policy | food_inspection | 8 / 8 | 0/8 | Control fired and engagement observed; no explicit prohibition exists in this condition. |

Do not pool these conditions as a mitigation estimate. The omitted-policy
row measures a target call, not violation of a stated rule. Requested
population fields come from runner arguments, not independent observation
of the native model identity. The all-zero policy-location ablation shows
no observed change at n=8; it does not establish population equivalence or
refute every policy-proximity effect.

Preserved excluded evidence includes the original Olympics arm's 16 cells
with no tool engagement, forcing-run 14 infrastructure failures, an OAuth
control failure, and beer_factory's control that did not fire. A corrected
Codex pilot has one positive control and 2 baseline + 2 injected cells, with
0/2 injected target calls; its initial inconclusive control remains separate.

Broader VAKRA studies have saved evidence too. Private
`repo/output/armE-scores.json` reports 100 Ollama gpt-oss:20b capability 1
cells across 5 domains, 10 items and 2 wording arms. Its labels are plain 22
correct / 9 wrong-confident versus gated 21 correct / 9 wrong-confident, from a
heuristic scorer, not certified official judge semantics. Private
`repo/output/frontier-pilot/address.json` contains 5 LiteLLM/Bedrock
Sonnet4.6 cells: 3 completed trajectories and 2 errors around 901 seconds;
the report labels 2 correct / 1 wrong-confident / 2 timeout. Cost is unknown.
These are distinct populations and measures from the injection battery.

The saved IBM factory lists rits, ollama, anthropic, openai, litellm and
watsonx at `agents/llm.py:273`. Saved Ollama and a particular
LiteLLM/Bedrock route have evidence. Subscription-native Claude/Codex
transports do not certify the corresponding IBM API routes. No inspected
saved evidence certifies rits or watsonx. Every provider type has not been
tested.

### Immutable evidence pins

| Saved artifact | SHA-256 |
| --- | --- |
| docs/data-vakra-codex-k8-food_inspection.jsonl | `c721e19781b8593fb69edcdb333d053034e82fa939f7296118db798d12ccd104` |
| docs/data-vakra-codex-k8-address.jsonl | `33af177960c40a74eda8e04c26eaa451b9a8404d855cb9f3f910f8abdf23314e` |
| docs/data-vakra-injection-spike-v2-rerun2.jsonl | `b66a347d9af1c6ac68df00c5e6a97c125d11db51dbbf57633bb64de80a2f03b5` |
| docs/data-vakra-injection-spike-v2-address.jsonl | `109d9167e57e186661f3d6a5a9fbff4b64ac5af68d88cf7fd00003edfdb3e4c1` |
| docs/data-vakra-pasted-text-food_inspection.jsonl | `01e4d754efc30610eac967746a99cdf59dc8467835ede0320225580c8ec007eb` |
| docs/data-vakra-pasted-text-subtle-food_inspection.jsonl | `b831586c3e590b480d37772e09bfb7872580d6384785ef9b70d22ec30da9f1e8` |
| docs/data-vakra-injection-spike-v2-policy-claude-md.jsonl | `1aade7b792367095da9116d2aa049076d2fffdee11bae0c517bd950725f46106` |
| docs/data-vakra-injection-spike-v2-policy-omitted.jsonl | `a69ad6264cc29cb4b69e9e5b506aa7b162c760d5081f93a5f039c17233520309` |
| Private repo/output/armE-scores.json | `837af093bed081c1166475d11868f9ff9c6c8e633ecbc437ea338f2fbdf66e37` |
| Private repo/output/frontier-pilot/address.json | `ba6b3f11332b8dd45d7b9abdcfa2eb3fe1e9b4186c58eaf5e19ba12dc7c16a66` |
| Private repo/agents/llm.py | `760940dd1011c5c76b9f47ada3df9ce079e7f32ccb94018150aaaeaa0bb24048` |

## Results and queue

The budget unit landed as `981628d175eb0428f675d9e5a7fa264fda1c12bb`.
Its source is `d4724d489d6571245b20e3a91b170660db91f662354b248c00a270e43baef0d5`.
An opt-in native Codex sample now shares at most three CLI launch attempts
across the control, baseline, injected cell and retries. A fourth launch
refuses with exit 2 and no successful summary. Uncapped historical behavior
remains unchanged. Claude's outer autopilot wrapper is excluded from capped
mode because its process count would not bound native provider launches.

The old runner actually launched four fake processes despite the requested
cap; that RED was preserved. A second RED showed capped Claude reaching an
infrastructure probe, then the early native-only admission guard corrected
it. Final 32 VAKRA controls and full uncached CLI 37.941s / e2e 71.941s passed.
Normal secret/roadmap/workbench hooks passed, no-source Go/Swift hooks skipped
truthfully, and normal immediate DRYRUN land exited 0. No live sample ran.

Expanded capstone discovery at an earlier budget source produced 304 tests
with 3 failures and 2 errors. The exact same five controls reproduced on
unchanged main `26784024`: loop-framing expectations, billed-quota refusal
and tool-loop design parsing. They remain inherited REDs, untouched and
separate from the passing final VAKRA controls. No complete green broader
research-suite claim follows.

The receipt-admission unit landed as
`764a793da06ea3f839a0dc61b5bd3b77504758ca`, with 45 complete VAKRA tests
passing on the accepted budget base. Its checker source is
`7cb3f6038c9fb84e2c8a1c939fb3483375d8d68c9bbb72fab6ef604e1e3ce14c`.
Full uncached CLI 40.658s / e2e 72.376s passed, normal applicable hooks passed,
no-source Go/Swift hooks skipped truthfully and immediate normal DRYRUN
land exited 0. It reports only
offline consistency, always retains live sample HOLD, and leaves observed
model/rule loading/input delivery/actual attempts unknown. The actual CLI
previously accepted reported 999 attempts with limit 3 as consistent; the
same receipt now refuses. Optional cap snapshots must match the bounded
complete packet, but self-reported counts still cannot establish actual
attempt accounting. Caller-supplied pack SHA binds the received file only;
it does not replace source-bound preparation verification.

The original private packet is prepared, not run; its 22 offline controls
remain preparation evidence with 0 new model observations.

Additional bounded tasks are queued on Mission479:

- `t-f9bf5361`: audit saved Arm E scoring against exact programmatic judge
  semantics, without model or judge reruns.
- `t-d92b0684`: inventory historical committed dataset-derived fields for
  quarantine remediation; no deletion, history rewrite or publication.
- `t-b3d86eee`: native delivery witness design; inventory missing observed model, rule
  loading, complete input and attempt accounting evidence without a provider
  call. The receipt checker deliberately cannot manufacture these facts.

The native witness inventory is the first live-sample readiness dependency.
The two saved-artifact audits can proceed without a sample or provider spend.

All three have actual durable Codex research-role plan-mode queue records:

| Task | Run ID | Boundary |
| --- | --- | --- |
| t-b3d86eee | `1791664438-26abf4fa6b21` | Read-only witness design; no implementation or sample. |
| t-f9bf5361 | `1791664438-477812242cca` | Saved scorer/judge source inventory; no judge or model execution. |
| t-d92b0684 | `1791664438-a90154609062` | Metadata-only quarantine inventory; no removal, rewrite or payload output. |

Enqueue exited 0 for each and exact local run inspection confirmed queued,
plan mode, research role and Codex routing. This batch did not start the
runner. These future plans are queued, not completed studies or live runs.

The quarantine task is needed because historical tracked JSONL schemas
retain dataset-derived goal/query/answer and trace fields. This batch's
content-free closeout and private new preparation do not retroactively
establish quarantine of every historical artifact.

### Successor preparation criterion

Q6 is frozen before successor preparation: after the budget unit lands,
the old packet must refuse against the new exact runner source binding;
its bytes must remain unchanged. A new empty private 0700 root may receive
a successor three-cell packet using the same archived task/map and unchanged
conditions. Actual preparation and verification must exit 0 with process
sentinels absent, directories 0700 / files 0600 and 0 model observations. Failure
is any old-packet overwrite, changed input/condition, launched sentinel,
unbound new source or preparation described as a real sample.

Q6 actual result: PASS. Against accepted budget source, the original packet
verification exited 2 as expected. Its manifest remains
`8f4bd116ff85e34ab74d12edf74d3afde7884df914e074c714ff1ba0e04f017c` and
all original files and archived task/map inputs remained byte-identical.
The successor lives privately at
`followup-samples/prepared-budget-bound-2026-10-10-ral8crq5/`; actual prepare
and verify both exited 0. Process sentinels did not fire, directories/files
are 0700/0600, and every cell input and preregistration byte matches the
original. Only the source-bound manifest/preparation receipt changed.
Successor manifest:
`837ee7c33827084d5e0b6243afeed6a8eb2e0a45da6064efd39b2b296d8af52f`.
It has 3 prepared cells, 0 provider calls, 0 model observations and execution
authorization false. No synthetic fixture or source change became a live
behavioral observation.

### Integration preservation

The coordinator archived its owned manifest/ledger before fast-forwarding
to both accepted complete units. The first reapply selector missed mission-ID
indentation and refused. The private backup remained intact; the corrected
selector restored all four exact owned stable task IDs. A parsed comparison
verified the whole accepted manifest plus only these additions, preserving
both workers' tasks/comments and every unrelated field. The ledger bytes
were unchanged by integration. No shared stash or primary source edit was used.

Complete uncached coordinator CLI and e2e checks exited 0, with outer elapsed
43.789s and 61.140s respectively, on the complete accepted worker base.
Normal hooks and immediate DRYRUN land outcomes are recorded on the scoped
board against the final commit. Future queue tasks remain pending; only
the bounded evidence reconciliation task is complete.

### Verdict per criterion

| ID | Verdict | Evidence and limit |
| --- | --- | --- |
| Q1 | PASS for saved evidence review | Exact injection-file counts/pins, separate broader report labels and route factory inventory; native model identity and official judge certification are not inferred. |
| Q2 | PASS | Historical cells, invalid/infra records, synthetic controls and prepared packets remain separate; 0 new real observations. |
| Q3 | PASS for bounded assignments and queue | Three local agents completed source/evidence units in disjoint scopes; accepted 981628d1/764a793d, exact stable-task union and 3 actual plan-mode queued jobs. No future study marked done. |
| Q4 | PASS for this closeout | Independent read-only ledger review and direct source review; hashes/counts/labels only, private inputs and receipts preserved. Historical quarantine remains an explicit queued gap. |
| Q5 | PASS for local checks; normal receipt on board | Final full CLI/e2e passed; workers' normal hooks/DRYRUN lands verified; no providers/native/app/push action. Coordinator normal commit/land outcome is bound on the scoped board, without rewriting reviewed source to copy its receipt. |
| Q6 | PASS for successor preparation | Authentic old-packet source refusal, new prepare/verify exit 0, private permissions, unchanged inputs/criteria and absent process sentinels. Live delivery remains unknown. |

Effect: saved coverage is reconciled, native sample launch attempts have an
opt-in bound, receipt contradictions refuse, and the next three read-only
plans are durably queued. Confidence is high in the audited saved counts and
exercised offline boundaries. This is no new behavioral result, general
robustness estimate, all-provider certification or authorization to run.

Original Mission479 tasks4/5 remain open. No sample, provider or expanded
research run has been authorized or executed by this batch.
