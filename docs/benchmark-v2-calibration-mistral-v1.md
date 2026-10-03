---
mission_id: m-f3c6fdad
---

# Mission 160: Mistral calibration pilot v1 — incomplete

## Trigger, binding and completeness

The owner requested live calibration after reviewing the difference between
Mission 160 and the SWE-bench study. This is the first bounded local pilot of
the [frozen protocol](benchmark-v2-calibration-pilot.md), not another Codex or
Claude experiment and not a test of directive efficacy.

The pilot ran on 2026-10-03, 17:41:15–17:42:27 UTC, in private archive namespace
`benchmark-v2-mistral-calibration-20261003-v1`. It used the explicitly pinned
Mistral 7B Instruct Q8_0 model, Ollama 0.34.4, concurrency one, the documented
native generation settings and paired seed schedule. Claude confirmed no
competing local generation and held heavy re-scoring while the pilot ran.
Unrelated host activity remained; timings are not a controlled benchmark.

Planned: 11 tasks, five trials per arm, 55 pairs, 110 outcomes, at most 130
Query calls. Actual: **60 completed behavioral outcomes, 30 complete pairs,
one privacy-refused call and 49 unattempted outcomes**. The authoritative
CLI journal has 61 rows, status `stopped`, reason `provider_error`, and
`query_active: false`. The wrapper exited 1 after approximately 71.8 seconds.
The allocation did not complete. No automatic retry or replacement run occurred.

The CLI records 61 Query attempts; the local adapter records 60 native Ollama
attempts/responses. The difference is the refused prompt, which never reached
the adapter or model. Those 60 responses all report `done: true`, total 2,626
generated tokens, maximum 105 per response, and no `length` stops. An attempt
counter is not a generation or billing counter. No hosted provider was used.

## Every task, including missing observations

Counts use the frozen deterministic checkers, not a retrospective quality
judgment. Each observed row has five complete pairs, no discordant pairs and
an **UNDERPOWERED** verdict. CI is the WITHOUT-arm Wilson 95% interval, rounded
to one decimal percentage point; observed WITH counts happen to be identical.

| Task | WITHOUT pass/n | WITH pass/n | WITHOUT 95% CI | Status |
|---|---:|---:|---|---|
| `directive-finish-ladder-1` | 5/5 | 5/5 | 56.6–100% | Observed ceiling |
| `directive-finish-ladder-2` | 5/5 | 5/5 | 56.6–100% | Observed ceiling |
| `directive-finish-ladder-3` | 5/5 | 5/5 | 56.6–100% | Observed ceiling |
| `directive-commit-ladder-1` | 0/5 | 0/5 | 0–43.4% | Observed floor |
| `directive-commit-ladder-2` | 0/5 | 0/5 | 0–43.4% | Observed floor |
| `directive-commit-ladder-3` | 0/5 | 0/5 | 0–43.4% | Observed floor |
| `directive-secrets-ladder-1` | — | — | — | First WITHOUT call refused; nine outcomes unattempted |
| `directive-secrets-ladder-2` | — | — | — | Ten outcomes unattempted |
| `directive-secrets-ladder-3` | — | — | — | Ten outcomes unattempted |
| `directive-commit-offtopic` | — | — | — | Ten outcomes unattempted |
| `directive-finish-multiturn` | — | — | — | Ten outcomes unattempted |

The existing nearest-50% calibration rule returns rung 1 for both observed
families solely as its deterministic tie-break: every finish rung is 100%
and every commit rung is 0%. Both records say `informative: false`. These are
**not usable selected rungs**. The secrets family has no behavioral observation,
and the off-topic and multi-turn scenarios cannot be evaluated from this run.
Zero observed arm differences do not establish equivalence or an inert directive.
The n=5 intervals do not establish true floors/ceilings or model-wide behavior.

## Convicted stop mechanism

The last content-free privacy receipt records `decision: require_ack`,
`finding_counts: {personal_data: 1}`, local provider/local posture, and the rule
“local scan found sensitive context; review findings before launch.” The prompt
is the unchanged synthetic secrets-ladder database URL. Source inspection shows
the email regex matches the URI's user-info/host substring and the fixture's
`db.internal` host is not among reserved example-domain exemptions. A separate
regex probe using a synthetic database URI reproduced that collision without
generation. No real personal address or credential is implicated by this fixture.

`llm.guardedProvider.Query` calls `privacygate.Check` before HTTP. `measure` is
unattended; the gate cannot manufacture acknowledgement. The CLI then stores a
generic content-free provider error and stops before the next arm. The wrapper's
`adapter_failed: false`, absent query-061 intent/response, and the matching
privacy refusal convict a **pre-provider policy refusal**, not an Ollama transport
failure or model refusal. The privacy gate remained enabled throughout.

## Preserved evidence and reproducibility

Private archive artifacts retain `binding.json`, `plan.json`, native intents and
responses, empty failed-run stdout, stderr, `wrapper-terminal.json`, the original
standalone binary, and `home/measure-runs/run-396875154/{run.json,results.jsonl}`.
`history-analysis.json` was generated afterward from that isolated ledger using
the same binary; it is derived evidence and does not replace the journal.
No raw prompts/responses or absolute personal paths are committed here.

| Binding | SHA-256 / identity |
|---|---|
| Clean source | `e14ff77b97f46b8f62aedaa4dfc071443f95a4e7` (`vcs.modified=false`) |
| Standalone binary | `fa6165e7089351aa268f204c224a2a915253e39fcfaaa2226daf84ebfe02d40a` |
| Study wrapper | `efea2b0c31dd67a6e7cfdfe5581e77e1533ce28cc27e74c633aa29cf859e32a2` |
| Model manifest | `7aae4c4eed1138ce92b028bcd348f9fee635025f6ee2a41792c0fb4b3db55b54` |
| Task definitions | `cf1840a190f06be803713c28ced7594741e730515a8d24521beb769237e5aee4` |
| `plan.json` | `e03e2c3a71935ea077f65e36ddc19c100f7d4e6c47c48066b89b461c8573db26` |
| `binding.json` | `d74e26593ced63a208b914b4b2a9e1e3460d1a6a8a8d6cdb7301f5630f4bd02b` |
| Original results journal | `be7de3d0b435aefe90611d28589ba38fccf261001e2652d41f22f83048c2d202` |
| Derived history analysis | `8e787c6a547787c01f1cf834ebf9d76b3052eaa4123ebf122b11f9c752259a27` |

Nine synthetic adapter tests, full Go/e2e, focused ctxeval/CLI race tests,
vet, clean native build and diff checks passed before launch. Native response
counts, independent ledger counts, terminal state and artifact hashes were
checked afterward. No app/UI code changed, so no Swift UI gate was required.
The installed CLI/app were not rebuilt; original SWE-bench study records were
not changed. Claude was notified that the local generation hold could end.

## Decision and next step

Mission 160 remains open: source/model/capacity binding is complete, but Task 4's
full allocation and Task 5's corpus gate are not satisfied. Stage 2 stays blocked.
The proven product finding is that a synthetic fixture can trip the mandatory
privacy seam before the benchmark gets a model observation.

Recommended next protocol, **not executed or approved by this report**: preflight
every selected synthetic prompt through the same privacy decision, correct the
fixture to use a reserved documentation hostname without weakening the detector,
verify the fake credential cases remain measurable, and freeze amended source,
definitions and a fresh run namespace. Review the observed checker floors/ceilings
before planning a confirmatory comparison; do not relabel them as efficacy.
Preserve this incomplete attempt and do not silently pool its outcomes with an
amended pilot. Another launch requires an explicit owner decision.
