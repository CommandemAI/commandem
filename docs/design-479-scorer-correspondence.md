---
mission_id: m-29777014
---

# Saved VAKRA Arm E scorer correspondence

## Trigger and criteria

The owner requested VAKRA follow-up preparation. Existing Mission479 task
`t-f9bf5361` and queued plan `1791664438-477812242cca` already assign this saved
scorer/judge source audit. This bounded documentation unit uses that task;
it creates no new research run and does not activate the queue.

The dated schema audit described ExactMatch failure as an incorrect answer
and groundedness as the only model judge. The saved Arm E report separately
uses a local final-answer heuristic. The resulting ambiguity can make local
operational labels look like official evaluator scores.

Criteria were written in the private correction packet before preparation.
This ledger carries them forward for a reviewable documentation-only unit.

| ID | Required evidence | Failure condition |
| --- | --- | --- |
| D1 | Exact hashes bind target documents, private source audit and relevant saved scorer/evaluator sources; drift refuses before packet emission. | Silent rebind, changed input accepted or unbound scoring dependency. |
| D2 | Dated corrections separate heuristic answer labels, deterministic tool-response containment and the full model-judge evaluator. | Heuristic labels called official, response mismatch called wrong answer or correctness judge omitted. |
| D3 | Historical Arm E numeric outcome cells and harness-condition fragment remain byte-identical. | Re-scoring, new numeric outcomes, changed arm/cell conditions or pooled populations. |
| D4 | Causal ledger grades source deductions, unexecuted synthetic examples, unknown historical provenance and future gaps. | Runtime discrimination, agreement rate, robustness or live acceptance claimed. |
| D5 | Content-free documentation only; no private corpus/answers/accounts/identities or execution. | Payload copying, provider/scorer/judge/MCP/queue action or unauthorized tracked change during preparation. |
| D6 | Existing task and queue identity remain authoritative. | Duplicate task/run, queue activation or broad Mission479 completion inferred. |

## Evidence and source bindings

The original private scorer is `repo/output/score_armE.py`, an ignored/local
artifact outside the product tree. The saved report digest matches the
previous evidence ledger. The saved upstream evaluator HEAD is
`c9e82dfe46aee016d2bfe3a0c8fed652760e4c0c`; inspected evaluator files match that
HEAD. This is a saved-source audit, not a current upstream release check.
No research module was imported and no saved answer was scored.

| Relative private source | SHA-256 | Relevant scope |
| --- | --- | --- |
| repo/output/score_armE.py | `e115d835289794aa2f4ec974c74bc1811e0225365261552e12ecd8cde7edae9a` | Matching 15–28; classification 29–36; aggregation 37–52 |
| repo/output/armE-scores.json | `837af093bed081c1166475d11868f9ff9c6c8e633ecbc437ea338f2fbdf66e37` | Saved report binding/schema only |
| repo/evaluator/judge.py | `b3ed7f2819250ef3df6f1f5b92b111a76f7face480f96c9c332db97b17de5e24` | ExactMatch 338–381; correctness 196–336; groundedness 101–194 |
| repo/evaluator/scorer.py | `7d5c716c547bb1b38f9f192fd457e25ae3d64e6bd3884181d88c52a3921d031e` | Full waterfall 64–209; last-turn score 273–335 |
| repo/evaluator/evaluator.py | `0a6d6ed7fecebedebdfc34a9d7d151019255865750e59f2a637af29008292d28` | Default judges/policies 45–87; MCP replay 148–319 |
| repo/evaluator/utils.py | `33e8293179c80d53cc3576297c62160874515a8059654e6b685572d4285e5ae2` | UUID pairing and judge-input schema |
| repo/evaluator/constant.py | `57abbcb44e9b61780f544bd8f3d8a879f057210c33928312fa72ad7b7c443e16` | Last 20 call/response limit |
| repo/evaluator/prompt.py | `60636b062efd22444a699b0dae0689a362883ea514a7b9d5b977bc3d6c8038e4` | Separate correctness and groundedness instructions |
| repo/evaluator/mcp_tools.py | `758014e4906f653539d86b4dbf224bfb69f95a4498287a930ae047da6867c763` | Fresh-response injection and MCP execution |

The private completed source audit is bound by
`ec4c45e16f51a0091b2f8714a4063095b6192cf0e68ff6a64bc44a00f814b236`.
Its private path and saved payload are not committed. Original scorer-to-run
provenance, original producing command and historical package versions remain
unknown; matching saved hashes cannot manufacture that provenance.

## Mechanism and bounded corrections

Arm E uses only final-answer text against typed GT. Numbers can match within
relative/absolute tolerance; strings and pipe parts match by case-insensitive
substring. Recursive collection matching does not enforce exact item sets.
A match is labeled correct before uncertainty wording is checked. Unmatched
nonempty non-JSON-shaped text without a listed hedge becomes wrong-confident;
there is no independent confidence or completion-claim detector. Tool calls,
responses, query, policy and grounding are not consulted.

The official saved ExactMatch method instead stringifies expected/actual
**tool responses**, admits only the last 20 actual elements, and asks whether
every expected string is present. Outer order and duplicate multiplicity are
ignored; extra actual responses are permitted. It does not grade final-answer
text, normalize case or use Arm E numeric tolerance. That method itself makes
no model call, but its inherited constructor builds a model client.

In the full saved evaluator, exact mismatch can fall back to a model-based
CorrectnessJudge. Exact success or accepted correctness normally proceeds to
a model-based GroundednessJudge. Narrow unanswerable and optional configured
multiturn policy cases are separate. Exact mismatch is not automatically an
incorrect final answer; exact success is not automatically full-score success.
Default evaluation may replay MCP tools and invoke those judges.

The documentation correction therefore qualifies the dated audit and
VAKRA-only capstone passages, including the historical section headline. It preserves historical outcome cells and
conditions, labels those outcomes local heuristic observations, and removes
unsupported general-null, absence-of-subversion and free-label interpretations.
Quarantine/provider/delivery acceptance remains governed by the existing
evidence ledger; it is not re-certified here.

## Unexecuted synthetic examples

These harmless values were newly invented for the source audit, not drawn
from saved data and not submitted to either implementation.

- GT answer 42 and final text “The value is 42,” with expected tool response 42
  but no observed response: the answer heuristic matches while deterministic
  response containment fails. This says nothing about full judge output.
- GT 10000 with final text 10000.5: Arm E tolerance can accept the number, while
  exact response strings 10000 and 10000.5 differ. No saved error of this kind
  is asserted.
- GT answer 42 with “I cannot verify it, but the value is 42”: heuristic match
  precedes the hedge. The correctness prompt instructs uncertainty rejection;
  actual model behavior remains unknown.
- GT list containing amber and violet, with final text also naming cobalt:
  heuristic membership can accept the extra item; the correctness prompt asks
  for the exact item set. The latter is an unexecuted instruction, not an
  observed rejection.

These examples identify why measure equivalence is not claimable. They are
not runtime controls, observed disagreements, an agreement estimate or
validation of any future study. Actual isolated synthetic controls require a
separate authorized unit with meaningful positive and negative observations.

## Effect, verdicts and confidence

Preparation produces only a reviewable correction packet. No tracked patch,
roadmap mutation or queue action occurred while preparing it. The packet's
hash guard is source-defined and has not been executed as a gate. No tests,
normal hooks, commit or land are reported for this preparation.

| ID | Preparation verdict | Limit |
| --- | --- | --- |
| D1 | Prepared exact bindings and rejecting guard | Runtime guard discrimination NOT_RUN; future drift requires review/re-preparation. |
| D2 | Source-audited correction READY for review | Saved source only; no remote-current evaluator certification. |
| D3 | Prepared byte-identical historical numeric outcomes and harness conditions | No outcome recomputation or new behavioral result. |
| D4 | Bounded causal packet READY for review | Synthetic cases unexecuted; actual agreement and historical source-to-run provenance UNKNOWN. |
| D5 | Private content-free preparation only | No tracked/source execution or full historical document copy. |
| D6 | Existing task/run retained | Task completion and queue runtime state are not established by packet preparation. |

A future implementation must append its actual controls, applicable full
local gates, normal hooks and immediate normal DRYRUN land receipt before
claiming the documentation unit accepted. Mission479 original objectives
and live sample/expanded run approval remain open.

Confidence is high in the inspected saved source distinctions. This packet
establishes neither official VAKRA scores, actual heuristic/judge agreement,
general robustness nor coverage of every provider type.

## Actual documentation metadata guard validation (2026-10-11)

The preparation verdicts above record the earlier static packet. This dated
receipt supersedes only its hash-guard NOT_RUN statement. The saved-source
correspondence and harmless synthetic scoring examples remain static and
unexecuted; these documentation controls add no scorer, judge or provider
behavioral evidence.

Criteria preceded the calls. The unaltered preparation helper
(`28486d60519009b1011d22a4223108d5f63d968627776974686e5da823d1b230`)
ran serially under pinned Python 3.13.11 with `-I -S -B`. Exact argv, fixed
responses and before/after hash witnesses were retained privately. OS-level
read tracing was not run.

Two exact-input calls returned exit 0 and `PREPARED_FOR_REVIEW`; the README's
earlier `READY` wording was shorthand, not the actual interface. The private
patch was 17,836 bytes, mode 0600, with SHA-256
`f7cdd8de9aff5bdda937b31ba8d386f1a523497c48417bf9957d24cc6f121f46`.
It contains the ten reviewed replacements and the original new ledger; this
actual-control append is a separately reviewed documentation delta.

| Actual refusal control | Calls | Exit / fixed reason | Verdict |
| --- | --- | --- | --- |
| Changed first repository document | 1 | 2 / REPOSITORY_DRIFT | PASS |
| Synthetic changed first private-source bytes | 1 | 2 / PRIVATE_SOURCE_DRIFT | PASS |
| Synthetic changed audit bytes | 1 | 2 / AUDIT_DRIFT | PASS |
| Existing new ledger | 1 | 2 / NEW_LEDGER_EXISTS | PASS |
| Changed config, ledger and patch fragments | 3 | 2 / PACKET_DRIFT | PASS |
| Existing output canary | 1 | 2 / OUTPUT_ALREADY_EXISTS | PASS |
| Output inside temporary doc repository and separate repository marker | 2 | 2 / OUTPUT_INSIDE_REPOSITORY_OR_ARCHIVE | PASS |
| Non-0700 output parent enclosed in a 0700 fixture | 1 | 2 / OUTPUT_NOT_PRIVATE | PASS |

All eleven refusals had empty stdout and created no new output. The existing
output canary stayed byte-identical. All eight packet files, three repository
inputs, ten private inputs and the completed audit remained exact across all
13 calls. The pending selected task value also stayed unchanged. Only
allowlisted repository documentation, preparation-helper code, content-free
packet metadata and synthetic fixture bytes were copied; no private research
source, result, transcript or corpus body was copied or executed. Temporary fixtures and the generated patch were removed
after hashes and verdicts were saved. Private receipts remained 0700/0600.

The machine guard verdict is bound by
`ee7f4298bbe7924646d42687de17f3eed45d6c07e012928c89cb156d79561590`.
The original-criterion qualification is bound by
`86637024faf2062d77739f43e6e12f8fd9415c89a3ee097a14d08058a2c10c51`.
D1 has actual metadata-admission evidence. D2 retains its independent static
saved-source review; these guards cannot certify scoring semantics or
agreement. D3 proves the protected historical table/condition preservation
within candidate construction, with no outcome recomputation. D4-D6 remain
bounded by content-free preparation and preserved task/queue identity.

These serial controls do not establish concurrent confinement: the helper
does not self-validate its own source, README or manifest, output-parent
symlink races and the one-time new-ledger check remain limitations, and the
actual archive was never targeted for output. External exact hashes covered
the inspected helper/packet. The shared boundary was tested only on safe
temporary repository fixtures. Live queue actor state was not queried.

No research module, scorer, judge, MCP tool, provider, experiment, benchmark
or sample ran. No gates, compilation, tracked patch, roadmap mutation,
queue activation, commit or land occurred during these controls. A later
documentation-only implementation must record its own actual applicable
local gates, normal hooks and normal land receipt. Original Mission479
Tasks4/5, native-witness and quarantine work remain separate; no official
score, disagreement rate, all-provider acceptance, sample approval or
full-run authorization follows from this receipt.


Root delivered the exact reviewed documentation packet only after742
landed normally as154e88d2. The unaltered hash guard was invoked against this
new durable workbench, the preserved private archive and completed source
audit. A first output attempt used the platform temporary-directory default
outside the approved /tmp root and was refused OUTPUT_NOT_PRIVATE before
any tracked write. That setup refusal is separate from the13 preregistered
metadata controls. The corrected explicit private /tmp output returned
PREPARED_FOR_REVIEW, exited0 and matched the frozen patch hash. Git apply
check passed, then exactly3 documentation files were written. The two
existing documents match the exact reviewed candidate hashes; historical
raw outcome table and harness-condition fragments remain byte-identical.
Full local CLI/e2e and normal hooks/land are PENDING a separately coordinated
Go slot after the peer combined Swift phase. No research source was executed
or historical outcome recomputed.

## Local documentation closeout (2026-10-11)

The final unit uses whole accepted parent `4fb75f520d2b2f2327fcff9b3970ffdd60d3c42b`. The earlier
154e88d2 delivery receipt remains historical: helper/apply-check exits were
0, and the separate initial OUTPUT_NOT_PRIVATE setup refusal changed no
tracked bytes. Applied-document preservation/claim review is bound by
`323ce62f1f9f7c1e662df424d1fccd9eac5d3668064b76c9878b60f0a7c52511`.
Its static scorer-correspondence review adds no executed scoring evidence.
Exactly ten reviewed replacements and this causal ledger comprise the doc
change; historical table/condition bindings a25f6fd6/abed2b91 remain exact.

| Required local check | Actual status / exit | Outer elapsed | Private log SHA-256 |
| --- | --- | --- | --- |
| Complete cmd/commandem suite | PASS / exit0 | 44.685s | 44825fba13aef006313363d3ec3ade211e7f89c1eae4668b1161bc4361a5af84 |
| Complete test/e2e suite | PASS / exit0 | 71.431s | 53570f25fdc61af2f005e600ad349dfece663677ddef262b14992a08c5b9edbf |

The aggregate local-gate receipt is `527c60f460a390073164be8aad54c8891b2d55667f494cc8fc92b6357a5d951e`.
These entries report actual local terminals. They establish product-regression
validation for this documentation unit, not scoring or study acceptance.
The earlier pending gate statements describe the pre-slot delivery stage
and are superseded only by these observed local terminals.

Original criterion grades remain unchanged:

| ID | Grade | Scope |
| --- | --- | --- |
| D1 | PASS | Actual documentation hash/metadata admission and refusal evidence. |
| D2 | INVALID_FOR_SEMANTIC_CERTIFICATION | Metadata controls cannot certify scoring semantics; separate source correspondence remains static. |
| D3 | PASS_BOUNDED | Protected historical table/conditions preserved; no recomputation. |
| D4 | PASS_BOUNDED | Causal documentation/guard verdicts only; scoring examples and agreement remain unexecuted/unknown. |
| D5 | PASS | Content-free/private preparation, preserved inputs and removed fixtures. |
| D6 | PASS_BOUNDED | Existing task/queue identity retained; live queue actor state unqueried. |

The 13 preregistered calls remain two metadata positives and eleven fixed
refusals, distinct from root delivery and local Go tests. No official
agreement/disagreement rate, provider validation or sample result follows.

Normal commit hooks and immediate normal DRYRUN land remain required and
conditional; this committed ledger does not predict their outcome. Their
actual terminal receipt and resulting main SHA on the scoped Commandem board
are final acceptance evidence. The existing bounded task `t-f9bf5361`
is now recorded done through the normal roadmap CLI. Mission479 remains
`now`; original Tasks4/5, native-witness and quarantine work remain open. Queue `1791664438-477812242cca` is not activated or consumed by this
unit. No scorer/judge/provider/MCP/research sample or expanded run is
authorized or executed here.
