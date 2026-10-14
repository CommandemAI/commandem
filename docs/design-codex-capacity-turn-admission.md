---
mission_id: m-983a102b
---

# Watched Codex capacity retry with explicit turn admission

The preregistration sections below were written before the first control. The current stage has qualified unchanged-main and private historical baselines, three narrow counterexample REDs, and matching focused treatment GREEN. Full acceptance remains pending; no real provider or native call has occurred. Historical source/receipts are preserved rather than retroactively recast as treatment evidence.

## Trigger and current evidence

The owner queued the Codex capacity retry half after the Full-autonomy fixes, with a required fake app-server discriminator: a rejected `turn/start` must retry the original prompt. Current watched transport emits its thread/session after `thread/start` or `thread/resume`, before `turn/start` receives a turn ID. A matching start error returns that already-established thread. The historical retry proposal substitutes a continuation on every retry once any session exists. Static source therefore identifies a possible original-input loss; a compiled behavioral control must convict it before implementation.

The historical `6a8df270` Go retry half is not accepted in current main; the author branch also retains unrelated Swift WIP, which remains untouched. Current main already includes `CapacityError`, quota separation, watched Full/child policy, deny handling and active steering. This unit does not replay those live controls or alter those policies.

## Preregistered criteria

C1: the actual local fake app-server first acknowledges a thread, receives the original synthetic canary, then returns a matching `turn/start` capacity error without admitting a turn. Its next process must resume that exact thread and receive the identical original input. Exactly one admitted original, one reconnecting event and one eventual result; no terminal error on recovery. Any substituted continuation fails.

C2: after a successful start acknowledgement and matching failed completion carrying a capacity diagnostic, recovery must receive a continuation, not duplicate the original. The fake trace must establish exactly one admitted original and unchanged thread/model/effort. A thread ID alone is not an admission witness.

C3: repeated rejected starts preserve the current attempt's input, including a continuation that itself is later rejected. Never revert to or replay a previously admitted original.

C4: perpetual known rejection obeys the finite retry budget and emits one terminal capacity outcome. Cancellation must stop further starts and keep interruption semantics. No silent model/account fallback.

C5: malformed or missing start acknowledgement, disconnect after write, timeout, thread/turn identity mismatch, auth/invalid request and quota refusal do not authorize blind replay. Error prose or a session ID cannot manufacture admission evidence.

C6: ordinary success admits the original once, with no reconnecting/error. Unchanged Full/Guarded deny, grants, approval ownership and active-steering regressions remain valid. Steering during a capacity backoff needs a specific regression criterion before broad acceptance; correction delivery must not be duplicated or silently moved to another turn.

C7: treatment delivery is observed through `ChatViaAgent`, actual pinned fake-provider argv `app-server --listen stdio://`, thread/resume and turn/start request trace, and explicit rejected/admitted witnesses. A printf-only TurnAgent helper cannot certify watched admission. Fake subprocesses use isolated HOME/support roots and bounded contexts; no credentials or real provider are available to them.

## Control order and mechanism boundary

First compile the tests against unchanged main: the healthy control must pass, and the retry controls must fail behaviorally rather than by missing-symbol compilation. Then use the retained historical Go wrapper as a private baseline variant to isolate the rejected-original loss while accepted-failure continuation remains healthy. Preserve both baselines and source hashes. Only after qualifying RED may the owned production treatment be applied.

The minimal proposed change attaches private admission evidence only to a matching `turn/start` error response and a matching failed completion after a valid acknowledgement. A known rejected attempt keeps its current input byte-for-byte; an admitted failed attempt chooses continuation. Unknown transport outcomes fail closed. Original error causes and `errors.As(CapacityError)` remain available; existing capacity vocabulary is reused. First scope is watched Codex only; no generic replay guarantee is asserted for Gemini/API/local/Goose.

## Scope and acceptance limits

Owned source after qualifying RED: a new retry helper, minimal watched transport error wrapping and owner-loop callsite/additive terminal flags. Owned fixture and tests: new fake-server source and private admission identity controls. No Swift, shared policy, deny, child, steering, provider calls, app/native actions, install, restart or push.

A new bounded roadmap item references the historical retry mission `m-00848ffb`, absent from current main. Existing completed UI recovery `m-1a90564b` and classifier work remain completed; Full-policy `m-b000d955` is excluded. The historical roadmap's completion language is not imported.

Focused and complete affected-package/race verdicts are recorded below. Mandatory complete CLI/e2e, broader acceptance and normal hooks/land remain pending. No landed effect is accepted from this preparation, and continuation does not prove arbitrary side effects idempotent.

## Source-only fixture audit before controls

The initial source-only fixture could mistake a generic child failure for the unknown/malformed acknowledgement arm. It now requires an explicit selected-arm witness plus the corresponding transport diagnostic, zero admissions/retries and exact original request input. Markers are written before sending so transport cancellation cannot erase them; marker selection alone is never graded as wire delivery. Recovery/result or the exact refusal diagnostic is the independent client observation. RPC/event scanners reject parsing errors, and event draining continues after cancellation to detect duplicate terminals rather than stop counting at the first.

The self-executing fixture exits without a Go test PASS footer on protocol EOF. Its shell wrapper launches only the current test executable through an environment allowlist, with private HOME/support/CODEX_HOME/TMPDIR and no inherited API variables. The explicit Codex binary override fails closed and is checked before launch; executable identity, private roots, actual app-server argv and start/resume sequence are all asserted. These are source preparations, not successful controls. Historical continuation wording remains a fixed test oracle to keep the accepted-failure arm discriminating against the retained historical baseline; no truthful status/UI wording claim is added by this fixture.

## First actual unchanged-main baseline

The unchanged-main compiled baseline naturally ended exit 1: the five retry-required cases failed on one actual watched invocation where two or three were required; healthy, disconnect-without-ACK, malformed ACK, auth refusal and quota refusal all passed. No missing symbol or compilation error occurred. This demonstrates retry absence, not yet the historical continuation substitution defect. The initial retained log captured actual wrapper argv but not every ephemeral RPC record, which `t.TempDir` cleanup removed; that evidence limit is preserved. A test-only log export now records synthetic RPC/arm/argv/event evidence before assertions. The instrument must be requalified in an explicitly serialized slot before claiming the original-loss mechanism or applying treatment. The original run stays failed with its five intended failing cases and five passing controls.

## Qualified historical control and treatment preregistration

The private historical session-implies-admission overlay compiled and ran only the rejected-start and accepted-failure arms. Rejected-start failed specifically because the second actual `turn/start` sent the historical continuation before the original had ever been admitted; accepted-failure passed with original admitted once and same-thread continuation. Actual RPC bodies, arm markers, public events and source pins are retained. This is a semantic original-loss RED with a matched opposite positive, not a compilation or missing-feature failure.

The authorized narrow treatment preserves original causes and `errors.As(CapacityError)`, tags only trustworthy start rejection or matching accepted failed completion, and leaves ambiguous outcomes unchanged. It applies only to watched Codex. Full/deny/child/steering policies and accepted ACP behavior remain unchanged.

The continuation oracle is deliberately updated after the historical control to: `The model was temporarily unavailable. Please continue the previously accepted request from where you left off.` The old literal and old source/receipts are preserved. This avoids claiming recovery before the next attempt; a literal change is not graded as an admission defect. Original input preservation remains exact and independent of continuation wording.

Before compiled treatment acceptance, C4 adds a public interruption during a deliberately long backoff: one rejected request, one actual interrupt write, no second start/admission, one interruption terminal without capacity/success. C6 adds a public correction written during backoff: original canary admitted once after recovery, exactly one actual `turn/steer` for the correction, matched public acceptance identity/order before exactly one result, no extra `turn/start` for that correction. The public acknowledgement must identify the recovered active turn, which is the same owned user request; it cannot silently claim acceptance on a failed/unadmitted provider turn. If the existing steering boundary cannot meet this, report a blocker rather than change its policy to satisfy the fixture. Finite exhaustion and typed capacity/cause identity remain mandatory. Neither criterion is accepted until actual controls run.

The treatment fixture gives the original public send the fixed ID `original-request` and requires exactly one corresponding `input_started`, in addition to one actual actor write. During backoff the fixed correction ID `backoff-correction` must produce one `accepted_mid_turn` matching the real recovered-turn RPC, rather than an undisclosed second `input_started`. This is an explicit protocol-attribution assertion, not a claim about Swift bubble rendering.

C5 also includes the exact raw diagnostic `quota exhausted; server_overloaded`. `quota exhausted` is an existing quotaMarkers phrase; capacity metadata must not override it. The fixture records the selected matching error-response ID and exact message, and the client trace independently shows receipt. The current factory preserves already-typed quota but may misclassify this raw combination; that remains a hypothesis until its control fails. A conditional fix may reuse quota-before-capacity classification and preserve both original RPC cause and typed quota, without changing either vocabulary or policy.

## C5 contradictory start response: instrument boundary, not field incidence

An independent source read found a possible contradictory RPC response: the exact matching `turn/start` ID has both a capacity error and a non-null `result.turn.id`. Current RPC code checks Error first, so the new wrapper could treat it as a trustworthy rejection and replay the original despite conflicting admission evidence. This is a synthetic boundary counterexample; no claim is made that the real provider has emitted it.

Before any corresponding fix, add `contradictory-start`: log the exact matching response ID, raw fixed capacity diagnostic and non-null turn ID; mark the selected contradictory arm, without asserting admitted or rejected. Required outcome is unknown admission, one original request, zero retries, zero claimed admissions, one fixed contradictory-response refusal and no capacity/admission success. An actual RED must precede a minimal fail-closed change. Full/deny/child/ACP and steering predicates remain untouched.

The log-before-wire markers are selected-arm records and normal-run retention evidence only. They do not prove successful wire delivery independently and have no fsync/crash-durability guarantee. Matching client events/diagnostics and request/response IDs provide the independent receipt witness; normal-run files are retained for reconstruction.

C5 timeout while awaiting start and wrong response/thread/turn identity are explicitly UNQUALIFIED by this initial fixture set. Existing steering ambiguity tests exercise steering, not this start boundary; they cannot be substituted silently. The implementation fails closed on unknown return paths, but that source observation is not a runtime verdict for these absent arms. Broader C5 acceptance remains open until named controls or appropriately bounded claims cover them.

## Focused treatment-control expected failures, written before execution

The next bounded run selects 14 public scenarios and three typed-cause tests, not the full package/suite. Expected pre-fix failures are exactly: public mixed-quota-rejection (raw quota must beat capacity); public contradictory-start (both fields mean unknown admission, never replay); and pure raw-quota type/precedence. Cancellation, finite exhaustion and backoff steering are graded separately and are not admitted from source review. Any other failure is unexpected and must be diagnosed without changing policy or hiding the arm. After actual RED, only quota-before-capacity classification preserving original/typed causes and a watched turn/start-specific contradictory-response refusal may change. The generic vocabularies and shared steering predicate remain unchanged. No fix or successful effect is inferred from this expectation.

## Actual focused counterexamples and minimal conditional repairs

The 14-public/three-pure run naturally failed exactly its three preregistered controls: matching raw `quota exhausted; server_overloaded` was retried, the contradictory matching start response was retried, and the pure raw-quota classification check failed. All other 14 graded controls passed, including separately observed cancellation, typed exhaustion and backoff steering. Raw logs/selected response IDs and bodies prove both counterexamples were delivered. A postprocessor initially split a chunked output line; per-test output reassembly recovered the unchanged log, with no runtime retry or hidden failure.

Only after those REDs, the factory reuses existing quota-before-capacity classification, retains original RPC cause plus typed quota/capacity through `errors.As`, and carries the selected account available at the watched callsite. Pure control call signatures adapt with an empty account; their assertions and raw diagnostics are unchanged. The watched `turn/start` RPC alone now refuses a matching error with any non-null result using a fixed content-free contradictory-response diagnostic. Shared steering response predicates, classification vocabularies and Full/deny/child/ACP remain unchanged. A matching GREEN on all controls is still required; source repair alone does not establish an effect or broader C5 timeout/identity coverage.


## Matching focused treatment verdict

The unchanged public 14-arm fixture plus three pure cause/precedence controls naturally finished exit 0 in 11.892 seconds. All 17 graded cases passed; the public parent and package also passed. The same public fixture bytes that delivered the three counterexample REDs remain unchanged. Pure assertions remain unchanged; only the selected-account constructor argument was added. Retained selected responses, request bodies, exact executable argv and public client actions/events bind the results to the treatment, rather than relying on terminal shape alone.

| Criterion | Verdict | Actual evidence and limit |
| --- | --- | --- |
| C1 | PASS | Rejected-start sent identical original on both requests, resumed the same thread/model/effort, admitted it once and produced one reconnect then one result. |
| C2 | PASS | Accepted-failure admitted the original once, then sent the deliberate safer continuation on the same thread. |
| C3 | PASS | Repeated rejection retained original; rejection after an accepted failure retained the continuation without returning to the admitted original. |
| C4 | bounded PASS | Exhaustion made three starts/two reconnects and one typed terminal. Backoff cancellation wrote one actual public interrupt, made no next start and produced one noncapacity interruption terminal. |
| C5 | partial PASS | Disconnect, malformed acknowledgement, auth, quota, mixed raw quota and contradictory response made no retry. Mixed quota preserved quota classification; contradiction produced the fixed unknown-admission refusal. Awaiting-start timeout and wrong identity remain UNQUALIFIED. |
| C6 | bounded PASS | Healthy admitted once without reconnect. Backoff correction reached one real matched `turn/steer` and one matching `accepted_mid_turn` before one result; original admission and public input each occurred once. Existing Full/deny/child/ACP/policy suites have not been replayed in this focused selection. |
| C7 | bounded PASS | All fourteen selected arms used the pinned local fake app-server process and retained RPC/argv plus independent public client witnesses. No live-provider or crash-durability claim. |

The matching receipt is retained privately as `FOCUSED_MATCHING_GREEN_VERDICT.json`. Its Go leader was joined and its named PID was absent at the post-run check; complete descendant closure is not established by that receipt. This is focused validation only: full package/race/CLI/e2e, mandatory hooks, commit and normal land remain pending. The Mission task remains open.


## Complete affected package and race verdict

After the focused matching GREEN, the complete `internal/agents` package and then the same package with `-race` ran serially against identical frozen source. Both naturally finished exit 0: 700 passing test nodes, six skipped and zero failing. The normal run took 123.011 seconds and the race run 177.034 seconds, each inside its declared 600-second bound, using private credential-free HOME/TMP roots, child umask 022 and jobs 2. No selective exclusion was added. The six opt-in skips are live Gemini ACP, the two local-model tool probes, the paid mid-turn and rate-limit probes, and live sandbox resume; those conditions remain unqualified rather than reported as passes.

All seven owned file hashes and five protected policy/classifier hashes were identical before and after both runs. The protected sources are guarded policy, steering, transient classification, capacity classification and quota classification. Existing ACP behavior is preserved by the narrow owner-loop callsite delta and the complete affected package. Both Go leaders were naturally joined and their named PIDs were absent at the closure check; the receipt does not establish full descendant closure or whole-machine quiet.

The trigger, historical ORIGINAL-loss mechanism, counterexample REDs, narrow admission-aware change and measured local-fixture effect are now reconstructable from the retained receipts. Confidence is bounded to deterministic watched transport and package/race behavior. Awaiting-start timeout/wrong identity, live provider behavior, arbitrary side-effect idempotence and other transports remain unqualified. Complete CLI/e2e, normal mandatory hooks, commit and coordinator-authorized normal land remain pending; the task is open and no install/restart/push/provider action occurred.


## C5 identity and real start-timeout controls: preregistration

This next TEST-ONLY set does not change production or re-run the 17 qualified controls. Existing `TestCodexSteeringFallbackAndAmbiguity` wrong-ack/timeout cases govern `turn/steer`, and `TestCodexApprovalTimeoutDenies` governs card expiry; neither qualifies start admission or completion identity. Existing notification and resumed-thread guards suggest the following four cases should PASS on the current treatment, not provide a presumed defect RED.

`wrong-resumed-thread` sends one public original with a known ResumeID and selects a matching resume response containing a foreign thread. Required: zero `turn/start`, no foreign session success, one fixed unexpected-thread noncapacity refusal, one original input event. `foreign-thread-capacity-completion` and `foreign-turn-capacity-completion` first acknowledge a valid owned turn, then select one foreign failed-capacity notification followed by an owned healthy completion. Required: ignore the foreign observation, one original admission/start, zero reconnect, and exactly one owned result without premature error. The nested turn comparison uses the acknowledged turn ID; a newly generated start ID has no independently known expected value.

`start-timeout` logs receipt of the exact original `turn/start`, withholds all acknowledgement and keeps the fake process stdin open until production closes it. Required: the production 20-second RPC timer, before the 65-second harness limit, one start, zero admission/reconnect and exactly one noncapacity `Codex turn/start timed out` terminal. Harness cancellation or fixture disconnect is INCONCLUSIVE, not a qualifying timeout result. The selected withheld-ACK marker alone does not establish runtime delivery; actual request ID/input plus the independent timed-out client diagnostic and interval bind it.

The complete four-case set has a declared 180-second focused bound. No credentials or real provider are available to the pinned fixture, which uses private HOME/support/CODEX_HOME and argv. Exactly one actor write/input_started and one public terminal per arm are required, with full event draining and retained RPC/argv/events before assertions.

Separate private countercontrol overlays must make the same oracles RED: bypass only the resumed-thread comparison, ordinary notification thread guard or nested completion-turn guard for the three corresponding identity cases. A separate timeout overlay deliberately lies about the actual start timeout by returning a capacity `codexRPCRejection`; with one retry budget, the extra observed start must fail the no-replay oracle. These overlays are instruments and never ship. A current-source failure is unexpected and must be causally diagnosed before any production fix. No false provider-incidence, arbitrary side-effect, crash-durability or whole-machine quiet claim is added. Until actual controls run, these C5 outcomes remain UNQUALIFIED.


## Actual C5 focused qualification and countercontrol verdict

Current production passed all four new watched controls. Unexpected resumed thread was refused before any start; foreign thread/turn failed-capacity completions were ignored before the sole owned result; the real start-RPC timer finished at 20.138405 seconds with one original start, no admission/reconnect and one noncapacity timeout. The matching private countercontrols each failed semantically after valid compilation: guard bypass admitted a foreign thread, ended on a foreign completion, or triggered an unwanted continuation retry. Deliberately classifying the actual timeout as a rejected-capacity response produced two original starts, one reconnect and typed exhaustion at 40.239897 seconds, below the 65-second arm limit. These are instrument REDs, not defects in current production.

Exact RPC requests/selected responses, executable argv, public events and one actor write per arm are retained in the private `C5_COUNTERCHAIN_VERDICT.json`. All five Go leaders naturally joined and their named PIDs were absent at closure. Full descendant closure is not established. Two prelaunch coordination guard refusals ran no tests; known foreign native/int3/McBot overlap and lost/zombie native identity limits are retained without a cause or quiet claim. No production or policy bytes changed, and no provider/native/app call, commit or land occurred.

The four named C5 boundaries supersede their earlier pending runtime verdicts only. Wrong `turn/start` RPC response ID, omitted-identity variants and other identity shapes remain UNQUALIFIED; live-provider behavior, other transports and arbitrary side-effect idempotence remain unqualified. The previous 700-pass package/race receipts bind the prior test source, before these four C5 cases were added. Complete package/CLI/e2e and normal mandatory acceptance of the expanded source remain pending; no old controls were replayed. The Mission task remains open.


## Expanded final-base acceptance and finite failure comparison

The expanded source adopted the complete accepted `5e8c81c9` tree without production conflicts and froze clean candidate `1194ea09`. Its single ordinary unfiltered `./...` run naturally exited 1: 13,531 passing test nodes, four failed nodes and 22 skipped nodes. The four failures are the swarm-admission `explicit_project_one` leaf and parent, and archive setup `parent_setgid` leaf and parent. Every one of the 172 inventoried packages produced exactly one terminal: 159 pass, two fail and 11 no-test skip; every observed test node terminated. This is complete observed coverage with failed overall acceptance. The runner field `complete_inventory_terminal_coverage=false` combines acceptance with coverage and does not mean missing package terminals. Counts include subtests; they are not source declaration enumeration.

The mandatory CLI package passed 4,126 nodes with no skips or failures; e2e passed 1,186 nodes with six skips and no failures. The complete expanded agents race package passed 728 nodes with six explicit live skips and no failures. Inventory, vet and build naturally exited 0. These current expanded-source receipts supersede the earlier 700-node race/package evidence for this acceptance; neither a separate ordinary package run nor a duplicate CLI/e2e run was added. Raw full-run failures and skips remain retained in `cg-41b3e5b6`.

Only after natural full closure, the finite comparison ran exactly three commands serially: the exact swarm leaf on accepted `5e8c81c9`, the exact setgid leaf there, then one unchanged `1194ea09` swarm rerun. Both swarm leaf/parent/package observations passed. Their delivered assertions require first holder count one, typed nonglobal `ErrBusy` with limit one, zero second starts, and drained ledger zero. The full run instead observed neither second start nor refusal before its three-second fixture deadline; its singleflight-violation wording is not evidence that a second turn actually started. Under the coordinator's single-rerun rule this is graded TRANSIENT, cause unconvicted; no load or production-defect cause is attributed. Clean setgid reproduced the exact `expected storage_mode at /storage, got <nil>` diagnostic and is graded inherited. The clean control was an exact accepted Git archive without VCS metadata, with differing private root paths and the same pinned recipe/explicit umask 022, not literal filesystem or environment equality.

The comparison controller and all three leaders naturally joined, and their named PIDs were absent at the final check. The full chain leaders also naturally joined. This does not establish all descendants closed or whole-machine quiet. Initial/final guards preserved 17 declared source/module/test pins plus branch, HEAD and clean status. Final Go, Python, Python shim, runner and helper hashes match their declared initial hashes; other tool resolutions were checked per phase. These are bounded source/tool seals, not continuous hashing of every tracked file or executable. Private HOME/TMP/cache, credential-free environment, supported Python 3.14 child selection, Go 1.27.2, jobs two and umask 022 remain explicit.

The final tool/source seal is `cg-41b3e5b6/FINAL_TOOL_SOURCE_SEAL.json`; the finite comparison is `cf-afeae245/COMPARISON_VERDICT.json` (SHA-256 `7236becf1875f7844487c63642f8539eb63d4c585879d401491f2e673591fa22`). Overall full-run status remains FAILED. The root accepted these bounded inherited/transient grades without a full replay; normal final hooks and coordinator-authorized normal land remain pending. Task `t-bdc88b58` remains pending until accepted land. Wrong start-RPC response ID, omitted-identity variants, live providers, other transports and arbitrary side-effect idempotence remain unqualified.
