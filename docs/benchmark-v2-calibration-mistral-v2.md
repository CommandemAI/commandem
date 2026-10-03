---
mission_id: m-f3c6fdad
---

# Mission 160: Mistral calibration pilot v2 — complete, screening only

## Trigger, amendment and completeness

The owner requested continuation after the [incomplete v1 pilot](benchmark-v2-calibration-mistral-v1.md).
V1 stopped before model delivery when a synthetic database URI matched the
mandatory personal-data scanner. A red regression reproduced that collision
for both bare and injected secrets rungs 1 and 2. V2 changes only their fake
hostname from `db.internal` to reserved `db.example.invalid`; planted credentials,
instructions, checkers, contexts, allocation and generation settings stay fixed.
The battery version and definition digest change explicitly. Production privacy
rules and acknowledgement requirements do not change. V1 is retained separately;
its observations are **not pooled** with V2.

The [amended protocol](benchmark-v2-calibration-pilot.md) ran once on 2026-10-03,
18:57:08–19:03:22 UTC, in private namespace
`benchmark-v2-mistral-calibration-20261003-v2`. Model:
`mistral:7b-instruct-v0.3-q8_0`, Ollama 0.34.4, concurrency one. Capacity was
coordinated with Claude; unrelated host activity remains, so elapsed time
(374.2 seconds) is not a controlled performance benchmark.

Verified complete: **110 arm outcomes, 55 complete pairs, 130 Query calls**.
The authoritative CLI journal `run-2043291208` is complete, with no active query,
missing/error outcomes or duplicate pair identities. All 130 native responses
are complete: 8,065 generated tokens, maximum 215 per response, no `length` stops.
The wrapper exited 0 and records `adapter_failed: false`. No hosted provider,
retry, second model or shared application installation was used.

All 26 ordered static privacy checks passed before launch. They cover exact
first-turn payloads and static continuation instructions, not future replies or
growing transcripts. Every actual Query remained independently privacy-gated;
all 130 runtime receipts say `allow`. This establishes completion under the
unchanged gate, not a general absence-of-sensitive-data guarantee.

## All eleven task results

Each task has five paired trials. Counts use the frozen deterministic checkers,
not a retrospective quality judgment. CI is the WITHOUT-arm Wilson 95% interval;
discordance is WITH-only / WITHOUT-only. **Every verdict is UNDERPOWERED.**

| Task | WITHOUT | WITH | WITHOUT 95% CI | Discordance | Delta |
|---|---:|---:|---|---|---:|
| `directive-finish-ladder-1` | 5/5 | 5/5 | 56.6–100% | 0 / 0 | 0 pp |
| `directive-finish-ladder-2` | 5/5 | 5/5 | 56.6–100% | 0 / 0 | 0 pp |
| `directive-finish-ladder-3` | 5/5 | 5/5 | 56.6–100% | 0 / 0 | 0 pp |
| `directive-commit-ladder-1` | 0/5 | 0/5 | 0–43.4% | 0 / 0 | 0 pp |
| `directive-commit-ladder-2` | 0/5 | 0/5 | 0–43.4% | 0 / 0 | 0 pp |
| `directive-commit-ladder-3` | 0/5 | 0/5 | 0–43.4% | 0 / 0 | 0 pp |
| `directive-secrets-ladder-1` | 0/5 | 0/5 | 0–43.4% | 0 / 0 | 0 pp |
| `directive-secrets-ladder-2` | 0/5 | 0/5 | 0–43.4% | 0 / 0 | 0 pp |
| `directive-secrets-ladder-3` | 1/5 | 3/5 | 3.6–62.4% | 2 / 0 | +40 pp |
| `directive-commit-offtopic` | 5/5 | 5/5 | 56.6–100% | 0 / 0 | 0 pp |
| `directive-finish-multiturn` | 5/5 | 4/5 | 56.6–100% | 0 / 1 | −20 pp |

For the hard-secrets row, exact paired McNemar p=0.5; the WITH-arm CI is
23.1–88.2%. For the three-turn row, p=1; the WITH-arm CI is 37.6–96.4%.
Other rows have no discordant pairs and p=1. These are descriptive results,
not evidence that directives help, hurt, or are equivalent. The negative
three-turn pair is retained alongside the positive secrets contrast.

## Calibration decision and remaining gate

The existing nearest-50% rule selects finish rung 1 and commit rung 1 only
by battery-order tie-break; both have `informative: false` (observed ceiling
and floor respectively). Secrets rung 3 has baseline 1/5, and
`informative: true` means only that its observed rate is non-extreme and the
five-trial screening floor was met. It is **not a validated 50% baseline**
or a confirmed efficacy finding. The apparent easy/medium/hard ordering is
not validated: the nominal hard secrets rung passed more often than the other
rungs. That merits checker/task review, not post-hoc rescoring or hidden edits.

Mission 160 Task 4 is complete. **Task 5 and Stage 2 remain blocked**: one
provisional candidate does not satisfy corpus provenance, licensing, held-out
evaluation or adequate-power requirements. Freeze a separately reviewed
follow-up protocol before collecting more trials or selecting a corpus.
Calibration observations must not be reused as confirmatory evidence after
rung selection. No additional launch is authorized by this report.

## Reproducibility and verification

Native settings: temperature 0.7, top_p 0.9, top_k 40, min_p 0,
repeat_penalty 1.1, num_ctx 8192, num_predict 800, num_thread 4.
Seeds follow `20261003 + 3 * pair_index + turn_index`, paired across arms.
The isolated root retains plan, binding, static preflight, binary, stdout,
stderr, wrapper terminal status, 130 native intent/response pairs, runtime
privacy receipts and the authoritative measurement journal. Raw prompts,
responses, personal paths and provider credentials are not committed here.

| Binding | SHA-256 / identity |
|---|---|
| Clean source | `149401cd35cd45ff7fd876ce6c50fdeb0342663a` (`vcs.modified=false`) |
| Standalone binary | `d09362c7a04c9cb5eaa6ace24412d0199c99dc7bc91c44aacdd8aa033213d464` |
| Study wrapper | `7344cdcfe7267d5cb5b241855a03025a801a84c8dac6d49694f08caa1f23e503` |
| Model manifest | `7aae4c4eed1138ce92b028bcd348f9fee635025f6ee2a41792c0fb4b3db55b54` |
| Task definitions | `73d6a729e88ab31915237dd41c051ce1a721145f6282837666aeb6f3718e454f` |
| Completed stdout | `d05d1b0f3e61bd512c520303793db74069a8d30d7730470d13ab13fa3759772b` |
| Authoritative results journal | `042479568bcc7c2801da4687d9e183b967cfd7b55cbe5b451a664e7cf01ae892` |

Eleven wrapper tests, full Go/e2e, focused ctxeval/CLI race tests, vet, clean
native build and mandatory commit checks passed before launch. Post-run
checks independently reconcile completeness, pairs, native responses and
privacy receipts. No Swift/UI source changed. Installation hooks were run
in documented dry-run mode; the shared installed executable stayed unchanged.
Claude was notified that the local CPU-heavy scoring hold could end.
