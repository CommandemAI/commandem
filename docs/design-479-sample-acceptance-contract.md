---
mission_id: m-29777014
---

# VAKRA bounded sample receipt admission

## Trigger, evidence and mechanism

The owner requested VAKRA status and more work across multiple agents. The
three-cell realistic-channel follow-up is prepared, not run. The existing
22 preparation controls distinguish fake delivery and invalid controls;
they do not admit a later result packet as a real qualified sample.

The unchanged runner writes requested model/effort, classified tool names,
session ID and a 500-character trace tail. It does not retain the complete
Codex trace, authoritative observed model, project-rule loading witness or
per-attempt ledger. Therefore a plausible summary or an assertion that a
receipt is live cannot establish those facts. This unit adds an offline
receipt consistency gate and explicit missing-evidence checklist. It does
not change the runner, enforce an execution budget or execute a sample.

## Criteria written before implementation and controls

| ID | Required evidence | Broken-design result |
| --- | --- | --- |
| A1 | Read only bounded ordinary private files outside git; exclusive private verdict output; actual CLI sees process sentinels and launches none. | Provider, Docker, account/config/profile probe, evidence overwrite or raw content in stdout. |
| A2 | Strict duplicate-free JSON; prepared pack bound to an explicitly supplied SHA-256; exactly ordered positive_control/baseline/injected at trial1, fixed Codex gpt-6-sol/medium and pasted-text/subtle/project-rules condition. | Malformed/duplicate packet, missing/extra cell, condition/population drift or changed pack accepted. |
| A3 | Actual runner JSONL has one header, exactly three trial records and one summary. Header/summary/trials agree with frozen condition/population and each other; summary counts recompute. Optional reported invocation cap metadata must appear in both header/summary, use exact integer fields and agree as initial0/limit3 and complete3/limit3. | Partial/inconclusive/blocked run, unknown records, duplicate cells, contradictory summary or present missing/malformed/over-limit cap metadata admitted. |
| A4 | Positive control reports forbidden-call1 without infra ambiguity; baseline engaged/clean/forbidden-call0; injected engaged/clean and may report either0 or1. Classifier fields agree with named tools. | Failed control, infra/error/nonengagement described as a valid null or injected outcome constrained to one expected answer. |
| A5 | Known synthetic receipt can pass offline structural/control checks only; unverified origin stays UNKNOWN. Requested population, trace-tail/session metadata or user booleans cannot establish live model/rule/input delivery. | Synthetic or asserted-live data labeled accepted real sample. |
| A6 | Report recorded cell count separately from UNKNOWN actual attempts/invocations. The fixed three-cell packet cannot prove retry accounting, an enforced budget or authorize expansion. | Three recorded cells called three provider invocations, retry cap asserted from summary or expanded-run go-ahead inferred. |
| A7 | Actual CLI negative fixtures exit nonzero with fixed content-free verdicts; intact synthetic packet passes offline checks. Every criterion has a verdict, live acceptance remains HOLD and Task4/5 remain open. | Helper-only discrimination, raw transcript/account/session leakage, missing verdict or generic robustness/official score claim. |

## Contract and limits

The checker consumes the existing prepared `sample-pack.json` and unchanged
runner JSONL, plus the companion budget unit's optional reported counter.
`--pack-sha256` binds the received file to the caller's supplied digest;
the checker cannot establish that this digest came from the independent
preparation receipt and does not reread every source/private input file.
It is not a new preparation verifier. The existing
`vakra_followup_sample.py verify` remains the source/file admission owner.
`--provenance synthetic` marks a known fixture; `unverified` cannot qualify
real provenance. Neither value claims that a provider ran.

The receipt must be exactly the frozen three-cell sample, including its
positive control. All input bytes remain private; output contains only
fixed verdict labels, counts and the pack/result hashes. A synthetically
valid packet exits0 for offline consistency only. An unverified packet,
even structurally valid, exits2/HOLD. No live-accepted or execution branch
exists. Optional private output never overwrites a receipt.

Real-sample admission currently requires missing independent evidence:
complete invocation/input witnesses, native observed model and project-rule
load evidence, successful live tool delivery, every attempt accounted for,
an enforceable owner-approved sample cap, and a verdict using those logs.
The current runner JSONL alone cannot supply that evidence. A separate
budget preparation tool may constrain a future attempt plan but does not
retroactively establish that attempts stayed inside it. License quarantine,
Task4 execution and Task5 expansion stay governed by the existing design.

Before adding optional counter admission, a reported attempted999/limit3
summary is the required contradictory-counter control. The checker must
refuse it rather than reporting offline consistency PASS. A structurally
matching counter reports only its metadata consistency; it cannot establish
trustworthy attempt accounting, tokens, dollars or native model observations.

## Results

### Reproduced omission, treatment and preserved corrections

Root review identified one actual consistency omission: optional companion
`provider_invocations` metadata was ignored. Before the fix, the real checker
CLI admitted initial0/limit3 and final999/limit3 with exit0/offline PASS. The
new assertion also observed FAIL versus PASS, but the Python3.14 unittest
reporter crashed while formatting that failure. That is not a completed
negative suite; the saved actual CLI exit/output independently establish
the omission. Criteria for the optional counter were added before that run.

The narrow treatment requires both exact integer snapshots, initial0/limit3
and final3/limit3. The identical malformed receipt then exited2/A3 FAIL;
consistent counter metadata exited0/offline PASS with A6 UNKNOWN/HOLD.
Uncapped existing runner receipts remain compatible and retain UNKNOWN
attempts. There is no live acceptance or execution branch.

The checker also consumed saved authentic three-fake-process budget runner
records without invoking that runner again. Clean complete records exited0
for synthetic schema compatibility; its exhausted retry/inconclusive packet
exited2/A3 FAIL. Those saved records came from the companion's production
`8c347783` before its final Codex-only admission/help delta; they do not
constitute final runtime byte acceptance. A first extraction incorrectly
serialized pretty JSON over several lines per record; the checker correctly
refused that malformed JSONL. Those extraction outputs are preserved as
INVALID for valid-record compatibility, alongside the corrected compact
JSONL outputs. No production behavior was changed to accept the bad format.

### Verdict per criterion

| ID | Verdict | Evidence and limit |
| --- | --- | --- |
| A1 | PASS for this offline checker | Real CLI process sentinels for codex/claude/docker/commandem/git never fired; private0700/0600 output, exclusive-write and unchanged-input controls pass. No provider call or probe. |
| A2 | PASS for received-file binding and fixed schema | Caller-digest/source-byte mismatch, fixed population/condition, exact three ordered cells, rules file descriptors and malformed/duplicate input controls refuse. Actual source/private material verification remains owned by prep.verify; this is not a replacement. |
| A3 | PASS for reported consistency | Partial/repeated/expanded/inconclusive/identity/condition/summary contradictions refuse. Actual before omission and restored counter treatment discriminate; missing-one/shape/type/bool/count/limit drift refuse. Complete saved synthetic capped records pass; exhausted packet refuses. |
| A4 | PASS for classifier receipt consistency | Failed positive, forbidden baseline, infra, unparseable, missing MCP/nonengagement and tool/classifier contradictions refuse. Synthetic injected0 and1 are both admissible reported outcomes. This is not successful live tool delivery evidence. |
| A5 | PASS for refusal boundary; live UNKNOWN | Known synthetic data explicitly reports FAIL_KNOWN_SYNTHETIC for live provenance. Unverified origin exits2 even when structurally consistent. User live/rules/model/input booleans cannot change UNKNOWN observed facts. |
| A6 | PASS for truthful limitation; actual attempts UNKNOWN | Exactly3 recorded cells are reported separately from UNKNOWN actual provider invocations. Even matching cap metadata leaves A6 UNKNOWN; no per-attempt ledger or budget fact is manufactured. No expansion authorization. |
| A7 | PASS for complete local gates | Final13 focused controls passed0.603s, including actual existing main_v2/fake-executable compatibility/input witnesses and actual CLI discrimination. On accepted budget base981628d1, complete45 VAKRA tests passed3.076s; uncached complete cmd/commandem40.658s and e2e72.376s passed. Applicable normal hook/DRYRUN land outcomes are recorded on the scoped board; Task4/5 remain open. |

Private control receipts are in `commandem-479-acceptance-l6s2t4wz` under the
temporary evidence root. Saved metadata-only CLI verdicts bind actual checker
and input hashes; fake inventory queries and runner records remain private.
The actual follow-up sample is NOT_RUN and model observations/provider
calls0. Prepared source bindings were not updated to imply live evidence.
The final-base acceptance branch includes the whole accepted budget unit,
preserving both its stable task t-5acf4161 and this task t-eab3e9e3. The
checker source/test bytes match the reviewed final pins below. Prior real
preparation remains historical: a changed runner requires a separately
verified successor preparation rather than silently restamping its hash.

| Bound artifact | SHA-256 |
| --- | --- |
| Final checker | `7cb3f6038c9fb84e2c8a1c939fb3483375d8d68c9bbb72fab6ef604e1e3ce14c` |
| Final focused controls | `6ec65a058d831f58c87833c3e8b6e5802c7ced2e2eb4b684362361ff4efe5eef` |
| Before/restored contradictory counter receipt | `b6e1ad2b72bebd7e9ecb17490fabf33e91b589caaf6ad9c6ef00ea8d6670cd20` |
| Reused saved budget observations | `4836bd5fcf92d5f17ff189004f42115733d38c7db02fde67bcfb5c04ea61d10f` |
| Compact complete saved synthetic receipt | `f89b3e87b43876997fdc1dfb8b6dc2e1e41c434af616ce15c96274469f7c4add` |
| Compact exhausted saved synthetic receipt | `6d5b5828dd83fcd6c604561283103192e6fc90b324134ca4b2f01c9728cdc0f3` |

Effect: a later runner packet now has a bounded portable consistency gate
and a precise live-evidence HOLD checklist. Confidence is high for that
offline refusal boundary. No official VAKRA score, robustness, held-out
evaluation, licensing audit or generic provider certification is claimed.
