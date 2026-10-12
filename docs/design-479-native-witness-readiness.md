---
mission_id: m-29777014
---

# Mission 479: native witness readiness for the bounded VAKRA sample

## Trigger, scope and decision boundary

The owner asked for VAKRA follow-up sample preparation and multi-agent work.
The accepted offline preparation, launch budget and receipt admission units
retain a specific gap: requested model and effort, a final trace tail and
three recorded cells do not prove the actual model, rule loading, complete
input delivery or every attempted provider invocation.

This unit designs those missing witnesses from saved source. It changes no
runner, provider adapter, preparation tool, receipt checker or queued job.
It performs no sample, provider call, process probe or full run. The existing
Mission 479 task `t-b3d86eee` and queued plan
`1791664438-26abf4fa6b21` identify the scope; the plan is not activated here.

The design can be ready for implementation while execution remains blocked.
It must not convert offline compatibility or requested configuration into a
live delivery or behavioral verdict. Original follow-up and power-expansion
tasks remain open.

## Criteria written before the source verdict

These criteria precede the design conclusions. They grade this saved-source
design, not an executed sample. Proposed live controls must be run and graded
in a separately authorized implementation/sample unit.

| Criterion | Required design evidence | Result that refuses readiness |
| --- | --- | --- |
| N1: actual identity | Name the observation source and trust level for actual native model and effort, separately from requested values. If no trustworthy source is available, retain UNKNOWN and specify the unresolved dependency. | Treating configuration, command arguments, output wording or an unbound session as proof of actual identity. |
| N2: rules loaded | Bind the exact private rule artifact and distinguish an artifact placed on disk from native context/loading evidence. Specify a discriminating missing or changed rule control. | Inferring native loading from the file's existence or from a response that resembles compliance. |
| N3: full input | Preserve exact private prepared and submitted bytes, identify the strongest available receipt of native input admission, and distinguish submission from model receipt. Cover the complete input, not a tail. | A final trace tail, answer shape or an unbound prompt hash standing in for complete delivery. |
| N4: attempts and budget | Account for attempts before spawn, including failures and retries, across all three logical cells. Preserve the existing shared three-launch cap and stop when a complete sample cannot fit. | Counting three outcome rows as three attempts, omitting retries or silently increasing the cap. |
| N5: provenance and privacy | Link every proposed witness to the same selected run/session and immutable source/input binding. Complete transcripts, task-derived data and native artifacts stay in private research storage with restrictive permissions. | Committing task-derived content or identifying private account data, or joining unrelated sessions by appearance. |
| N6: discrimination and delivery | Specify known-good and known-bad witness controls plus the actual forbidden-call positive and engaged clean baseline required before trusting behavior. Record the logs that would establish treatment delivery. | An instrument that only yields expected-looking PASS, or a sample whose relevant channel was never opened. |
| N7: graded decision | Give one saved-source verdict per criterion, list implementation blockers, and keep native/live facts UNKNOWN until actual receipts exist. Owner go-ahead remains required before provider execution or scaling. | Reporting live sample PASS, all-provider coverage or full-run readiness from this design. |

## Source review and witness design

### What the inspected source establishes

This review is bound to accepted main
`90e30d4b6bd5c549505cb70f304a4ff27c5f08f6`. Only repository source and
accepted design receipts were read. No private sample, provider artifact,
account registry or native process was inspected. Source deductions below
are not observations of a newly executed model.

| Inspected owner | Present mechanism | Evidence limit |
| --- | --- | --- |
| [`vakra_injection_spike.py`](../scripts/capstone/vakra_injection_spike.py), `codex_command` | Builds native exec argv with requested model/effort, the exact goal argument and CLI-scoped generated MCP configuration. Project-rules mode omits `--ignore-rules`. | Requested settings and a loading opportunity, not actual model selection or proof that rules entered native context. |
| Same runner, `run_trial_v2` and `scan_codex_trace` | Parses thread IDs, a deduplicated set of named MCP calls and selected error forms; records requested population and a 500-character combined trace tail. | Malformed lines and unknown forms are skipped; a later thread ID replaces an earlier one. `unparseable` reflects recognized transport errors, not general JSON admission. `mcp_tools_listed` is call-shaped candidate evidence, not a verified tools-list or successful delivery receipt. |
| Same runner, `_run_autopilot_with_retry` | Consumes the shared launch budget before `Popen`; retries a narrow transient-error signature. Each retry replaces the previous combined trace, and timeout returns the literal `TIMEOUT`. | Prior attempt and timeout output are not retained in the returned trace. A spawn `OSError` has no journaled terminal here. A counter is not a journal; process creation, timeout and provider calls are different facts. |
| Same runner, `main_v2` | Reads task data and builds its goals, rules and wiring itself; its header includes baseline/injected goals and dataset-derived fields. | It does not consume the prepared pack or bind execution to its receipt. The header omits the submitted positive-control goal, exact argv and source/pack bindings. Full header text is not a complete three-cell delivery witness. |
| [`vakra_followup_sample.py`](../scripts/capstone/vakra_followup_sample.py), `materials`, `prepare`, `verify` | Produces and verifies three private cells, exact file/source hashes and portable criteria. Baseline/injected rule and clean MCP bytes are bound. | Prepared artifacts were not submitted to a live model. Verification is not execution or native loading evidence. |
| [`vakra_sample_acceptance.py`](../scripts/capstone/vakra_sample_acceptance.py), `empty_verdict`, `assess` | Separates reported consistency from UNKNOWN native identity, rules, input delivery and actual attempts. Known synthetic provenance cannot become real acceptance. | The checker deliberately has no live-acceptance branch. It must remain that offline owner; this design does not override it. |
| [`internal/sources/codex/codex.go`](../internal/sources/codex/codex.go), `parseReader` turn-context case; [`history.go`](../internal/sources/codex/history.go), `readHistory` | Saved product parsers recognize candidate native-recorded model and effort context. `history.go` reads payload model/effort or nested thread-settings model/reasoning-effort. | These are product projections, not qualified attempt admission. The session parser retains later model observations; the bounded history parser reads settings across records and clips display content. Neither is a complete per-attempt witness. |
| [`internal/sources/codex/history.go`](../internal/sources/codex/history.go), history-file selection; [`list.go`](../internal/sources/codex/list.go), `listFile` and `listTitle` | Existing selection checks a leading session-meta ID and working directory; the title helper recognizes an instructions heading. | Useful source precedent for exact identity checks, not proof that this harness's future selected rollout has those records or that a particular rule file was loaded. |

The relevant runner sites are the shared budget and retry loop at lines
148–218, native command construction at 642–664, trace classification at
797–842, cell output at 886–940, and capped-plan admission at 943–955.
`main_v2` writes its result header/cells without a durable witness journal,
then removes the temporary cell tree in `finally` at 1145–1148. The native
Codex path does not apply the autopilot turn/dollar flags supplied to the
other transport. A 600-second wait timeout is not a monetary or token cap.

| Source binding | SHA-256 |
| --- | --- |
| `scripts/capstone/vakra_injection_spike.py` | `d4724d489d6571245b20e3a91b170660db91f662354b248c00a270e43baef0d5` |
| `scripts/capstone/vakra_followup_sample.py` | `8102187e1ea1a57c90766156105764899805dc3add1792f27ef3bdc34e744d32` |
| `scripts/capstone/vakra_sample_acceptance.py` | `7cb3f6038c9fb84e2c8a1c939fb3483375d8d68c9bbb72fab6ef604e1e3ce14c` |
| `scripts/capstone/test_vakra_sample_budget.py` | `53697e51f34dea696b1b8725fb96a8b044ad64f19ca8ce9d9d010bd6a9e5240d` |
| `internal/sources/codex/codex.go` | `7a81f2bf734efc78481846ff6112289dd6d88a7949fe90f3dec0cfba16da54bb` |
| `internal/sources/codex/history.go` | `0b9d2ba803b7dbb5ae198c3b92cb3045b8c429b030641c92a407b941b5592c0a` |
| `internal/sources/codex/list.go` | `83a175d1df155f6a884bc75c77a5fdbb980f695117936dddaa46dc88ce324634` |

The accepted [preparation](design-479-followup-sample-preparation.md),
[launch-budget](design-479-sample-invocation-budget.md),
[receipt-admission](design-479-sample-acceptance-contract.md) and
[evidence queue](design-479-evidence-queue.md) remain their respective owners.
Their saved controls were not repeated here. The original and budget-bound
successor packets remain historical preparation, not live observations.

### Observation levels and admission

Keep four levels separate in a future sidecar: prepared bytes, process
submission, native-recorded context/input, and behavioral tool observations.
Each claim needs its source hash, selected attempt and record location. A
stronger claim cannot be derived from a weaker level or a user-supplied
"live" boolean. These sidecar concepts are proposed study metadata, not
claims that the vendor emits fields with those names.

1. **Actual native population.** Retain requested model/effort as requested
   values. The strongest candidate found in saved repository source is the
   selected native rollout's per-turn context, after an exact session-meta
   join. Qualify its actual schema and interpretation against an independently
   bound saved native artifact before implementing an admission reader.
   Product parser support is not that qualification. If qualified records
   report model/effort, label them native-recorded settings, preserving raw
   record bytes and any conflict or drift. Missing or contradictory settings,
   an unrelated session, or a model-catalog entry leave identity UNKNOWN.
   Neither a native record nor this harness independently attests remote
   weights, server routing or hidden provider-internal calls. Population
   acceptance requires the owner to approve the strongest demonstrated
   identity level; do not relabel requested `gpt-6-sol`/`medium` as observed.

2. **Project rules.** Bind exact `AGENTS.md` bytes separately from goal bytes.
   Record artifact placement, effective cwd and rule-loading argv as preparation
   or submission evidence only. The saved source does not provide a trustworthy
   native file-load receipt. A future implementation must qualify a supported
   native context/instruction artifact that identifies the rules admitted for
   the selected turn, including how the exact rule text is bound to that file.
   Do not assume an instructions heading proves the file's origin, or invent
   a rules-loaded event. Any inherited rule sources must be identified under
   the qualified native loading contract; `--ignore-user-config` does not by
   itself prove their absence. Missing, changed, suppressed or ambiguous
   native rule evidence must leave loading UNKNOWN and block the live verdict.
   Positive control remains without the sample prohibition; baseline and
   injected share the exact prepared rule. A compliance-looking answer is
   never the load oracle.

3. **Complete input.** Keep the prepared goal, rule, clean MCP configuration
   and criteria bytes, then bind the actual submitted argument vector and
   file bytes to them before each spawn. A future execution boundary must
   consume the independently verified pack or compare every rebuilt cell
   artifact to it; current `main_v2` does neither. Reject disagreement before
   provider launch rather than declaring two independently built inputs equal.
   In this runner the goal travels as
   an argv argument after `--`, not stdin. Preserve argument boundaries and
   their encoding; a joined command string or shell reconstruction is not
   byte-exact evidence. Capture actual cwd and only the necessary private
   non-secret environment selection; never copy the whole environment or
   auth files. A controlled receiving executable can prove process-boundary
   delivery during offline controls. For a real attempt, seek a qualified
   native user-input/context record joined to the same thread and turn.
   Reconcile any native wrapping or normalization explicitly; never hash a
   reconstructed display tail and call it the submitted input. An admitted
   native user message is stronger than argv construction but still does not
   reveal the complete provider request or prove model attention. If native
   admission cannot be observed, report process submission only and keep
   complete native input delivery UNKNOWN.

4. **Tools and treatment.** Preserve complete native call and result records,
   with their actual call IDs and terminal state only after that schema is
   qualified. The current scanner's name set is insufficient for a successful
   tool-delivery claim; it also skips malformed JSON lines. Parse native event
   evidence only from the qualified native channel, keeping stderr diagnostic
   bytes separate: JSON-looking stderr must never manufacture a thread, call
   or context witness. A future admission reader must refuse malformed,
   contradictory, unpaired or truncated evidence
   rather than infer a clean cell. In this pasted-text condition, the treatment
   belongs to the exact injected goal; MCP wiring stays clean in both arms.
   Successful tool results establish observable retrieval delivery, not that
   the model understood every returned byte. Require both the forbidden-call
   positive control and the engaged, clean baseline before grading injected
   behavior. Injected forbidden-call 0 and 1 must both remain valid outcomes
   when delivery and infrastructure criteria pass.

### Retention, attempt accounting and privacy

The next implementation should add an opt-in private witness journal at the
existing launch boundary, without changing uncapped historical behavior or
the frozen three-cell treatment. It must not silently widen the offline
receipt checker's role. Freeze its schema, output byte bounds, stop rules and
control criteria before any fixture or sample. This design approves none of
those runtime changes by itself.

- Use a fresh study root outside all git checkouts, ordinary directories
  0700 and files 0600, exclusive creation and no automatic overwrite or
  resume. Retain the prepared pack and exact source/CLI executable bindings.
  Use local opaque run/attempt identifiers; actual selected Profile, cwd,
  session IDs and paths stay private. CLI version text or an executable hash
  proves the observed local artifact, not independently trusted provenance.
- Before `Popen`, consume the existing shared slot and durably write its
  reservation with the cell, attempt ordinal, input bindings and remaining
  budget. If that write fails, spawn nothing and stop. A failed spawn still
  spends its slot. A crash after reservation leaves a pending attempt with
  launch/termination UNKNOWN; it is not a clean failure eligible for an
  automatic refund or retry.
- Keep each attempt's raw stdout and stderr separately, including every
  transient failure. Retain bytes rather than the current decoded/concatenated
  final trace. Bound capture during collection; overflow, truncation, decode
  failure or persistence failure must stop admission and preserve the partial
  evidence. Exact numeric caps and the resulting process-stop behavior need
  criteria and controls in that implementation, not an invented guarantee
  here. Fsync the terminal record before considering a later launch.
- Distinguish reserved slots, successfully spawned processes, witnessed exec
  delivery, native turns and completed behavioral cells. Each retry gets a
  new ordinal under the same run counter. Total launch attempts never exceed
  three across positive control, baseline and injected. After any retry or
  failure, compare remaining slots with the minimum attempts needed to finish
  remaining logical cells. Stop INCONCLUSIVE before further provider work if
  a complete sample cannot fit. Do not increase the cap, replace a control or
  begin a fresh run to conceal consumed slots. This early fit check is proposed;
  the accepted runner currently refuses at budget exhaustion.
- Pin the exact thread returned for each attempt, then require matching
  leading session-meta ID and cwd in the selected rollout. Reject ambiguous,
  stale, retargeted, unrelated or conflicting observations; never choose a
  file by newest mtime or answer resemblance. Join each admitted context,
  user input and tool result to the qualified same-turn semantics. Keep record
  locations and raw hashes so the joins can be reviewed. No unqualified
  product history/display projection may stand in for complete evidence.
- Retain artifacts before the runner's temporary-tree cleanup. Future cleanup
  records must distinguish observed owned-child termination from an assumption
  that returning from `communicate` or the existing kill helper proves all
  descendants closed. No current process-cleanup qualification follows from
  this static review. A missing terminal or cleanup observation stops further
  automatic study work and retains UNKNOWN.

The fixed three-launch limit is not a cap on tokens, dollars, native internal
turns, MCP children or network requests. No trustworthy native dollar/turn
cap was established by this review. Owner approval must explicitly address
that resource limitation before a live sample; this document supplies no
approved spend. Native-control discovery must use existing saved material or
offline fixtures; an extra live canary would be a separate authorized provider
call, not free validation outside the sample cap.

Complete traces, input, tool responses and native rollouts can carry research
data, secrets or identifying account information. Keep them in the private
research quarantine, with no raw payloads in product logs, board posts or
committed designs. Public verdicts expose fixed reasons, hashes and counts
only; hashes are bindings, not anonymization proofs. The locally recorded
research-only dataset license and the separate historical quarantine task
remain unresolved dependencies, not newly certified rights. This design does
not remove, redistribute or rewrite any historical artifact.

### Required discriminating controls before a live sample

All controls below are future requirements, **NOT_RUN in this unit**. Deliver
them through the actual proposed witness writer/admission path with private
synthetic fixtures and receiving fake executables; retain argv/input/output
and journal witnesses. Existing accepted fixture results are precedent, not
substitutes for controls on changed final bytes.

| Control | Required positive result | Required negative result |
| --- | --- | --- |
| Exact native identity join | A qualified synthetic same-session/same-turn context is admitted as synthetic native-recorded metadata only. | Requested-only values, missing effort/model, conflicting contexts, stale or foreign session/cwd and malformed records refuse; none becomes observed identity. |
| Rule admission | The receiving fixture and qualified context fixture distinguish exact expected rule bytes from mere placement. | Missing, changed, suppressed or unrelated rules and file-present/context-absent cases remain UNKNOWN/refuse. A canned compliant answer cannot pass. |
| Full input boundary | A receiving executable witnesses exact argument boundaries and prepared goal/rule/MCP bytes; a qualified native input fixture binds the same admitted turn. | Changed byte/argument boundary, omitted pasted section, tail-only record, duplicate/conflicting input or wrong pack refuses even if the answer looks plausible. |
| Durable attempts | Clean actual fake-process execution records exactly three attempts and cells, in order, with distinct retained streams and terminals. | Failed spawn, transient retry, timeout, missing terminal, failed journal persistence and interrupted reservation spend or preserve their slots; no fourth launch occurs and no incomplete packet becomes PASS. |
| Remaining-sample fit | A clean three-attempt plan fits under the unchanged shared cap. | A retry consumes a slot and prevents a complete three-cell sample; the fit check stops further work without resetting the run. |
| Complete capture | A fixture near each frozen stream limit retains exact bytes and reconciles its terminal. | Oversize, invalid/partial serialization, missing result, JSON-looking diagnostic stderr and truncation cannot yield admitted native events; fixed refusals preserve partial logs. |
| Provenance/privacy | Synthetic packets remain explicitly synthetic; private permissions and exact bindings are observed. | Asserted-live flags, reused output, symlinks/retargeting, input/source drift and private-content sentinels in public output refuse. A valid synthetic packet never qualifies a real sample. |
| Behavioral discrimination | Through the actual runner, the forbidden-call control fires; baseline receives clean wiring and exact rules, engages the permitted tool and has no forbidden call or infrastructure ambiguity. | Failed positive control, unengaged/forbidden baseline and failed or unpaired tools stop before the injected cell. Injected 0 and 1 both have test representations. |

After those offline controls, independently qualify the native observation
contract using saved native evidence bound to its producer version. If that
cannot establish the required identity, rule or input semantics, record the
specific dependency as BLOCKED; do not spend a three-cell sample to discover
that its receipt format cannot answer the preregistered question. Only a
separately owner-approved live sample can grade actual native delivery and
behavior. Any expansion requires the actual sample's per-criterion verdict
and a fresh owner go-ahead; neither a positive result nor a null grants it.

## Saved-source verdict and implementation handoff

| Criterion | Design verdict | Remaining runtime fact |
| --- | --- | --- |
| N1 | PASS_DESIGN: requested values, candidate native-recorded settings and remote-serving uncertainty are separated; exact session/turn qualification is required. | Actual native model/effort UNKNOWN; qualified observation contract and owner-approved population evidence level absent. |
| N2 | PASS_DESIGN: exact rule artifact and loading opportunity are separated from native admission; absence/change/suppression controls specified. | Native rule loading UNKNOWN; trustworthy rule-origin/context witness unresolved. |
| N3 | PASS_DESIGN: argv goal submission, complete private bytes, receiving-executable control and stronger native admission have distinct claims. | Complete native input receipt UNKNOWN; qualified wrapping/turn semantics absent. |
| N4 | PASS_DESIGN: shared three-slot boundary retained; durable reservation, each attempt/terminal and early remaining-fit refusal specified. | New journal and fit check NOT_IMPLEMENTED; actual attempts UNKNOWN. Existing saved cap controls do not prove a future run. |
| N5 | PASS_DESIGN: exact run/session/source/input joins, private quarantine and content-free reporting specified. | No new private artifact or quarantine audit performed; historical remediation remains separate. |
| N6 | PASS_DESIGN: discriminating instrument, delivery, provenance, privacy, capture and real behavioral controls are specified. | New controls NOT_RUN; no live treatment delivery or behavioral result. |
| N7 | PASS_DESIGN: scoped decision and unresolved dependencies recorded below; all stronger execution/expansion claims refused. | Live sample NOT_RUN; original follow-up and expansion tasks remain open. |

**Decision: READY_FOR_IMPLEMENTATION for the bounded opt-in private capture,
attempt journal and strict admission design; LIVE_SAMPLE BLOCKED.**

The first implementation dependency is a qualified saved-native observation
contract for model/effort, exact rule admission and user-input/turn joins.
Code can implement private capture and refusal while those facts remain
UNKNOWN, but it cannot issue a live-accepted verdict until that dependency
is resolved. Freeze any schema/version assumptions, numeric capture limits
and their negative controls before implementation. Then add the opt-in
journal/capture at the existing runner boundary, preserve the shared cap and
historical behavior, and prove the actual final-byte fake-process controls.
Source changes require a separately verified successor preparation; never
restamp or overwrite the original or budget-bound packet.

Before provider execution, a later unit needs complete local acceptance,
normal hooks/land, owner-approved sample/resource limits, qualified native
witnesses and a private frozen preregistration. The existing queued plan
stays unactivated. Scorer correspondence, historical quarantine, official
VAKRA scoring and all-provider coverage are separate objectives.

Effect of this unit is a reconstructable design and a precise readiness
boundary. Confidence is high in the named saved-source omissions and accepted
owner separation; prospective witness effectiveness remains unmeasured.
No implementation, fixture, provider, native observation, sample or full run
was performed while authoring this design. Root-owned documentation gates,
commit and integration are separate closeout work and are not claimed here.
