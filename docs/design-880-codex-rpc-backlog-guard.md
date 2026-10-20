---
mission_id: m-3e49ff57
---

# Codex RPC backlog guard: phase, privacy, and terminality

## Trigger and evidence grade

An owner report named “initialization event limit exceeded” while using
Codex steering. The historical phase and the exact triggering input remain
**UNKNOWN**. The retained investigation summary covers four historical logs
without an exact hit for that diagnostic. Absence from those logs neither
reproduces nor refutes the report. This unit must not turn that report into
a claim that a specific event, provider release, account, or model caused
an overflow.

The following are source observations, not completed runtime controls:

- `internal/agents/codexapproval.go` defines one `rpc` closure used by
  initialization, thread start/resume, turn start, steering, and provider
  deadline pause/resume. Its unmatched-message backlog guard returns the
  same literal “Codex initialization event limit exceeded” for every phase.
  A guard failure during steering can therefore carry an initialization
  label even though initialization has already succeeded.
- While awaiting a reply, a nonmatching candidate is checked against the
  retained backlog before append. With 64 messages already retained, the
  next candidate is consumed from the incoming channel and rejected without
  being appended. The guard is also triggered when cumulative retained
  `Params` plus `Result` bytes would exceed 16 MiB.
- The approval-pause call goes through this same closure. Its current
  failure branch emits a notice and continues by adding/presenting the
  pending approval. Consequently, a backlog overflow there can discard the
  crossing candidate and then continue processing the retained messages.
  Whether a particular discarded candidate would have changed a real
  outcome is payload-dependent and remains unmeasured.
- Steering already treats an unconfirmed write as held rather than queued
  for automatic replay. It sends a fixed explanation, then returns the
  underlying error. `internal/agents/agentproxy.go` publishes that error as
  the terminal error message.
- Deferred app-server cleanup currently appends a truncated raw stderr
  suffix to a returned error. An otherwise content-free backlog diagnostic
  can therefore acquire server-provided content. A fixed steering notice
  does not by itself protect the subsequent terminal error.

Raw matching RPC rejection diagnostics and other existing provider-output
surfaces are adjacent risks, not a claim that this narrow unit sanitizes
all Codex output. Historical negative results and failed instruments must
remain in their evidence records.

## Mechanism and proposed bounded change

The cause of the wrong label is reuse of a phase-specific literal inside a
shared RPC helper. The privacy path is decoration of a guard error with raw
stderr after the guard has already produced its diagnostic. The pause
continuation path is a caller treating every pause failure as recoverable,
although a consumed-but-unretained candidate makes the backlog incomplete.

Introduce a typed backlog-guard error with a closed phase vocabulary and a
closed reason vocabulary for message-count or retained-byte exhaustion.
Derive phase only from Commandem's own requested method. Its public error
text may contain fixed labels and bounded numeric limit information; it
must not contain incoming methods, IDs, payloads, rejection messages,
server/model text, or stderr. The representation must remain bounded even
when the triggering input is very large.

Retain this type through wrapping. Suppress raw stderr decoration for this
specific typed error. A pause caller receiving this type must terminate the
owned turn before pending-card append/presentation or any subsequent event
processing. Preserve the existing behavior of other pause failures unless
an independently preregistered control convicts them.

Keep steering delivery uncertainty intact: no matching acknowledgement
means no accepted-mid-turn claim and no automatic replay. This change must
not recast backlog exhaustion as an explicit provider rejection.

## Scope and unchanged contract

The implementation scope is the backlog guard, its safe diagnostic path,
and callers that must propagate that typed failure. Expected source files
are `internal/agents/codexapproval.go`, a narrowly scoped new typed-error
helper if useful, and synthetic fake-server tests. Any additional production
file requires a concrete propagation reason recorded with the result.

This unit does **not** change:

- the 64-message cap or the 16 MiB retained-byte cap;
- which fields count toward retained bytes (`Params` plus `Result`);
- the scanner's separate per-frame bound;
- approval policy, account selection, capacity/admission classification,
  steering admission, replay, or retry policy;
- matching-reply priority, unmatched FIFO delivery, or cumulative startup
  backlog behavior across successive RPCs;
- native app behavior, provider configuration, installed binaries, or any
  external service.

The existing byte accounting excludes other decoded fields and the
scanner/channel/process overhead. Passing these controls is **not** proof
of a global process-memory bound, total wire-byte bound, or universal
stream safety. No such claim may appear in the completion record.

## Preregistered controls and verdict criteria

Criteria are written before the new tests run. All tests use synthetic
in-process or child fake servers, private fixture roots, and no real
provider calls. Counts and byte totals must be derived from the bytes
actually delivered to the production RPC path, not inferred from test names.

### C1: phase attribution discriminates

Send enough unmatched messages during a delivered `turn/steer` request to
cross the current guard. The real current-source RED must demonstrate the
misattributed initialization diagnostic. After treatment, the same crossing
must yield a typed steering-phase guard failure. Run a separate
initialization crossing and require the initialization phase, so a test
that merely replaces every label with “steering” cannot pass.

**Pass:** matching phase/cause and terminal failure in both arms.
**Broken design:** the steering request was never received, or failure came
from an outer fixture deadline, parse error, or fake-server startup failure.

### C2: typed diagnostic privacy discriminates

Place distinct synthetic canaries in unmatched IDs, methods, payloads,
server/model-looking strings, and stderr. Deliver a guard crossing through
the real error propagation path. The current-source RED must expose the
unsafe stderr decoration before it is changed. The matching treatment must
keep both direct error text and emitted diagnostic fields free of those
canaries, including when the typed guard is wrapped.

**Pass:** bounded fixed diagnostic, correct typed identity/phase, and no
canary in the diagnostic outputs. Ordinary legitimate protocol correlation
fields are not to be confused with the deliberately unmatched canary IDs.
**Broken design:** checking only the first safe steering notice while
ignoring the final error, or testing an invented formatter without using the
real returned-error path.

Test failures print only safe case labels, types, counts, and verdicts.
Never dump captured event streams, server stderr, IDs, or canary values into
the test log as an assertion aid.

### C3: pause overflow terminates

Make the fake receive the real approval-pause RPC, then deliver 65 unmatched
candidates before its reply. The current-source RED must show the original
notice-and-continuation behavior after the crossing candidate was consumed
but not retained. Before its treatment, retain that negative receipt.

**Pass after treatment:** typed pause-phase guard failure terminates the
owned turn; no subsequent pending-card presentation, accepted steering,
permission grant, or successful terminal result is emitted from that turn.
The fake must prove pause-request receipt and the crossing delivery.
**Broken design:** no actual pause request, an unrelated approval-policy
refusal, or completion caused by cancellation/fixture timeout rather than
the guard.

A non-guard pause-error control must retain its prior behavior. This prevents
an implementation that makes every unsupported pause RPC fatal from being
mistaken for the scoped fix.

### C4: existing limits are contract controls

These are healthy/refusal boundaries, not newly discovered defects:

- 64 retained unmatched messages followed by the matching reply pass; the
  65th unmatched message is refused by the existing message-count limit.
- Exactly 16 MiB of retained `Params` plus `Result` passes; one additional
  accounted byte is refused. Deliver multiple individually valid frames
  below the scanner bound to isolate cumulative accounting.
- A matching reply is resolved before applying the unmatched-message guard,
  including when the retained backlog is already at its allowed boundary.
- Unmatched messages accepted before a matching reply are processed in their
  original FIFO order, without replacement, duplication, or loss.
- Startup notifications retained across initialize, thread, and turn-start
  RPCs remain cumulative. A per-RPC counter reset must not weaken the
  existing cumulative bound.

**Pass:** all healthy/opposite arms reach their stated production boundary.
**Broken design:** scanner failure, malformed JSON, fixture timeout, or a
matching reply accidentally counted as an unmatched notification.

### C5: steering and cleanup stay honest

Use the existing accepted, explicitly rejected, and uncertain-delivery
steering controls alongside the new overflow arm. Retain their admission
and replay distinctions. Verify owned fake children close and are waited;
resource claims cover only those fixture children. No whole-machine quiet,
real provider, live-account, or installed-app claim follows.

## Execution order and evidence record

1. Freeze the current source and test criteria. Record actual fixture input
   counts, accounted byte sizes, command, and source pins privately.
2. Run each new phase/privacy/pause discriminator against unchanged source.
   Grade its actual terminal. A compile or fixture failure is INCONCLUSIVE,
   not mechanism RED.
3. Apply only the treatment convicted by the corresponding real RED. Keep
   all prior negatives. Run the unchanged matching control and its healthy
   opposite; do not erase inconvenient results through amendments.
4. Run focused affected tests and normal commit gates. Broader integration
   acceptance belongs to the integration owner. Roadmap metadata is owned
   separately; this document does not authorize editing other missions.

## Results

| Criterion | Current-source discriminator | Matching treatment | Verdict |
| --- | --- | --- | --- |
| C1 phase attribution | `baseline-r1`: delivered steering candidate 65 failed the actual-phase assertion; the error named initialization | `phase-green-r1`: 16 nodes passed, 4.479 s; final race controls assert the real typed initialization, turn/start and steering error contexts | PASS in fake transport |
| C2 diagnostic privacy | `baseline-r1`: the returned guard error disclosed the synthetic raw-stderr canary | `privacy-green-r1`: 2 nodes passed, 4.319 s; final race controls retain typed identity and exclude candidate/stderr canaries. A non-guard error still retains ordinary stderr decoration | PASS for the scoped diagnostic path |
| C3 pause terminality | `baseline-r1`: candidate 65 reached the pause RPC, but the caller continued to `confirm`; harness cancellation returned `context canceled`, followed by `confirm_resolved`, and raw journal counts were requested/resolved/presented = 1/1/1 | `pause-green-r1`: 2 nodes passed, 3.804 s; final race controls require typed terminal failure, journal counts 1/1/0, no card, permission reply or resend, and preserve the provider-rejection lookalike opposite | PASS in fake transport |
| C4 boundary/FIFO/startup contract | `baseline-r1`: existing boundary, candidate-field privacy, startup/FIFO and provider-rejection opposites remained healthy | Final race controls pass 64/65, exact 16,777,216/+1 Params-only and mixed Params+Result bytes, matching acknowledgement priority, observable FIFO and cumulative 32+32/32+33 startup | PASS for the stated accounting contract |
| C5 steering/owned cleanup | Existing fake acceptance, rejection, uncertain-delivery, approval and admission tests retained | `final-focused-race-r1`: 76 nodes across 24 top-level tests passed, no failures/skips/race warnings, natural exit 0 in 68.811 s. Every owned fixture provider was absent after the production transport returned and waited | PASS for focused fake controls |

The unchanged-production baseline terminated naturally with exit 1 in
10.701 s. Its JSON test stream contains 16 passing test nodes and four
failing nodes: the steering-phase leaf, its failing parent, the stderr
privacy test, and the pause-terminality test. These are **three independent
mechanism REDs**, not four defects. Counts include parent nodes and the
provider-fixture helper; they are not counts of independent experiments.
The pause RED was the observed continuation/card presentation after delivered
overflow, not a claim that cancellation itself proves guard terminality.

Private source-bound receipts are under
`/private/var/tmp/cm-codex-rpc-guard-20261020/`, in `baseline-r1`,
`phase-green-r1`, `privacy-green-r1`, `pause-green-r1` and
`final-focused-race-r1`. Each retains
`SOURCE.json`, `RESULT.json` and `output.jsonl`. All four results record a
waited direct child, absent owned process group, no signals, and unchanged
source pins within that run. The three matching runs exited 0 naturally.
These are bounded fixture resource observations, not continuous descendant
birth tracking or whole-machine quiet. The baseline also retains a private
privacy-receipt lock-path warning; it was not the named failure assertion.

Treatments were applied separately after their corresponding RED receipts:
the shared guard now returns a distinct typed error with a closed phase and
cause vocabulary; cleanup omits raw stderr decoration only for that typed
error; and pause overflow records the current, never-presented approval as
cancelled exactly once before returning, while existing pending approvals
retain their deferred cleanup. Ordinary matching provider pause rejection,
even with guard-looking text, still presents its card. Limits, matching
reply priority, Params+Result accounting and no-resend semantics remain the
contract being tested, rather than newly claimed fixes.

The final focused race run includes the affected steering, approval and
capacity/admission fake controls. Its 76 passing nodes include parent nodes
and one no-op provider-fixture helper: there are 66 substantive leaf
outcomes, not 76 independent experiments. An independent raw-log and source
review admitted the focused source. The final strengthened tests preserve
the original baseline test preimage, verified by its saved hash. Durable
copies of commands, raw output, source snapshots and results are retained
under orchestration evidence `codex-rpc-backlog-guard-20261020`.

Normal commit gates have a separate ready-source receipt. Full-suite
integration and distribution remain separate. This record does not assert a global memory bound,
historical incident attribution, real provider behavior or installed-app
behavior. Wrapped decrement-pause overflow and multiple already-pending
cards were source-reviewed but not independently exercised by the new
fixture. No live provider call, spend, native run or install was performed.
The historical trigger and cause remain **UNKNOWN**; the original negatives
remain retained.

## Selected CLI integration checks

After source review, the integration owner authorized selected CLI
regressions, affected vet/build, normal Go-only integration and one CLI
installation. `cli-focused-r1` passed naturally in 26.607 s: 16 cmd test
nodes across 11 top-level tests and 3 e2e tests, with no failures or skips.
The selection includes the actual `TestCodexSteeringRealCLI`, which builds
and drives the real CLI against a fake app-server, and its no-op provider
helper. Cmd controls exercise approval hooks, transport capability, event
contract, auth provenance and mobile steering acceptance/rejection/uncertain
delivery. This was a nonempty, source-discovered selection, not a full CLI
or e2e suite.

Affected `go vet ./internal/agents ./cmd/commandem` passed in 0.812 s;
`go build` of those two packages passed in 3.007 s. All three commands used
private support roots and jobs 2; their source pins remained unchanged and
their owned groups were absent after natural completion. The first source
commit's normal fmt/vet/tidy/secret/roadmap/workbench gates passed in
7.218 s. Later metadata gates, primary integration and installed CLI
identity have separate durable receipts. Existing app processes and chat
proxies are not hot-upgraded by replacing the CLI binary.
