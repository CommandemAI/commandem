---
mission_id: m-0f84f666
task_id: t-bcb58737
---

# Broker decision test budgets

Status: preregistration retained below; the new baseline convicted the
test-budget boundary, matching treatment passed and both countercontrols
discriminated. Expanded acceptance remains pending. The root integrator owns
roadmap association and integration order.

## Trigger and retained evidence

The queued `claude-flake2` unit proposes aligning the decision test helper with
the broker's existing request phases. Its saved failure capture reports
`stage=snapshot`, `stage_us=1000525`, `schedule_us=19`, `peer_us=3`, and
`decode_us=0`. That directly observes the helper's one-second round-trip budget
expiring before request decode. It does not identify an ambient-load cause or a
production authorization defect. The production request deadline is already
15 seconds; the decision helper starts its one-second deadline immediately
after dialing. The helper's budget currently includes peer/process snapshot
work that precedes decode.

The original branch and receipts stay intact. Saved normal/race repetition
counts are prior evidence, not new acceptance. Previous reported injected-delay
and nonce-mutant counts have no located raw logs and are not certified here.

## Criteria and outcomes, written first

| Criterion | Required witness and verdict |
| --- | --- |
| B1: healthy positive | Real Unix decision RPC, exact pending request and nonce, injected authorizer called once, one exact single-use grant, pending card removed. Uninjected control must PASS. |
| B2: refusal distinction | Deny acknowledges the decision but mints no grant; declined authorizer refuses and removes the card; stale nonce refuses, keeps the pending card and never invokes the authorizer. All three must PASS without an injection. A deny ACK is not an execution grant. |
| B3: predecode budget | Private overlay delivers a 1.2-second snapshot delay before the real process snapshot. Durable content-free begin/end records and broker progress establish delivery. Unchanged helper must fail its decision-read budget with snapshot progress, not dial/setup/compile failure. After the narrowly qualified phase alignment, the same positive/refusal scenarios must PASS. |
| B4: postdecode budget | Private overlay instead delivers a 1.2-second action delay after decode. The same one-second decision-read budget must still fail after phase alignment. Merely increasing the client deadline is a falsifying treatment. |
| B5: nonce boundary | Private countercontrol admits the literal wrong fixture nonce at the existing validation site. The stale-nonce scenario must fail its semantic ACK/state/authorizer assertions; a compile failure or undelivered mutant is not RED. |
| B6: bounded instrument | Only one connection per isolated broker, private support/socket/trace roots, no real biometric ceremony, command execution, provider, credentials or native UI. Trace records contain phase/edge/duration only, never nonce, token, request, identity or path. Missing, contradictory or unfinished injection evidence is INCONCLUSIVE. |
| B7: preservation | Production duration/order/authentication/nonce/grant/expiry predicates and the closed-wire helper stay unchanged. The only proposed production delta names the existing 15-second constant. Ordinary socket helper may wait for a new diagnostic sequence reaching decode before starting the unchanged one-second wire budget. |

## Actual pipeline and falsifying controls

The new table fixture calls the existing `sendBrokerDecision`, not a replacement
client. It uses `decisionBrokerForTest` and its already-landed diagnostics,
`publishPending`, the real Unix socket, the existing decision decoder and a
local fake authorizer. Each arm owns a unique support directory and broker.
The positive arm checks exact argv/grant bounds; refusal arms check pending
state and zero grants. Atomically counted authorizer invocations distinguish a
stale-nonce rejection before ceremony from a late or accidentally admitted
request.

The baseline test compiles against existing symbols. No named deadline or
phase-wait helper is required before RED. A private Go overlay adds only the
injection to `peer_darwin.go` (snapshot) or `broker.go` (action/nonce); those
overlay files never become tracked changes. Begin/end events are appended to
the test's private trace. This is ordinary log-before-delay evidence, not a
crash-durability guarantee. Cleanup waits at most five seconds for delivered
delay completion and retains content-free broker progress. It does not turn
an expected failure into success.

Each focused command is independently bounded (planned 90 seconds per arm
chain, jobs 2, private credential-free environment, explicit umask 022). An
outer timeout or unfinished producer is a harness refusal, not a mechanism
negative. Actual leader/child closure will be reported rather than inferred
from elapsed time or disappearance alone.

## Narrow treatment and limits

After B3's current behavioral RED, the authored treatment names the existing
production `15 * time.Second` request-phase deadline. The ordinary helper
records the highest diagnostic sequence before dialing, then waits for exactly
the next sequence to reach decode/action/write before calling the unchanged
wire helper. A finished unrelated phase is not sufficient. Disabled diagnostics
or a missing stage marker refuses the instrument; the production phase bound,
decision handling and authentication remain unchanged.
Sequence correlation is qualified only for these isolated, single-connection
fixtures. It is not a concurrent correlation API or a production client change.

B4 and B5 must demonstrate that the improved setup does not hide slow action
processing or weakened authorization. Full package/race, complete CLI/e2e,
normal hooks and coordinator admission remain later gates. This unit does not
claim a general flake cure, broker speedup, physical Touch ID proof or a causal
load explanation.

## Actual baseline verdict

Raw receipts are retained in `/private/var/tmp/br-ca923381`; baseline source
and overlays are preserved privately before treatment. Untreated broker source
SHA-256 is `ae1067802636204224684742d7bf6aaa71bf7a7b1ea621568ff8a555a16ca7b1`;
the table's baseline hash is
`49d6e48ba4027674dd4c51602cc8852075e95a2c3037a112869a5f9331e75934`.

| Criterion | Historical verdict at baseline closure |
| --- | --- |
| B1 | PASS: healthy allow arm verifies the exact grant and one authorizer call. |
| B2 | PASS: healthy deny/declined/stale arms verify distinct ACK, pending, grant and authorizer outcomes. |
| B3 | Baseline mechanism RED qualified: all four delayed arms fail the read with `i/o timeout`; matching treatment still PENDING. |
| B4 | PENDING: slow-action overlay prepared, not run. |
| B5 | PENDING: nonce countercontrol prepared, not run. |
| B6 | Qualified private baseline: four complete delay witnesses and finished real requests; no real ceremony/command/provider. Broader compiler-descendant closure is not established. |
| B7 | Baseline pins unchanged. Narrow treatment authored; matching/full gates PENDING. |

Healthy exited 0 in 7.709 seconds (four leaf PASS; parent/package PASS).
Snapshot delay exited 1 in 6.588 seconds (four expected leaf FAIL;
parent/package FAIL). At each read failure progress was `snapshot` after
approximately 1.001-1.003 seconds, with zero decode time. The matching generic
environment selector delivered 1.2-second delays; measured delay events were
1.2006-1.2014 seconds. All four requests subsequently finished, with snapshot
durations 1.236-1.484 seconds. This observes predecode time exhausting the test
wire budget, not a production latency defect or authorization certificate.

The 14.683-second focused chain naturally joined both Go leaders and found
those named PIDs absent. Its verdict file hash is
`ea22585ff63181764193c8d87e648f003e60fe1890fb598c0da65aa94df4a828`.
No expanded package/race, CLI/e2e, commit or land has run for this unit.

One private generator preparation was INVALID before any compiled run: its
global placeholder replacement also rewrote the environment selector. That
version is preserved; the actual baseline used corrected generic selectors
and checked begin/end delivery. Neither the correction nor prior reported
repetition is presented as the new mechanism RED.

## Actual focused treatment and countercontrol verdict

The complete focused chain is retained in `/private/var/tmp/br-b6c82c22`, with
raw Go JSON events, stderr, invocation/tool/environment/source guards and
per-phase leader receipts. Its focused verdict SHA-256 is
`2176846de6e2babe857a017175c19be2488a2263a57e6e76435e9c46aa5bcfed`.
The production hash is
`22c2bba3ffd7a09a6f0e67c6228c9de6dbffb01380dfc243ca39288958309225`;
the test hash is
`7130da771a96177041e6baed5785552526b250109a751b32cf3d5c5be30cf48b`.
Both were identical before and after this chain.

| Criterion | Focused verdict and actual witness |
| --- | --- |
| B1 | PASS: matching delayed allow ACKs, removes pending, invokes one fake authorizer and mints one exact single-use grant. |
| B2 | PASS: delayed deny ACKs with zero ceremony/grant; declined factor refuses/removes with one ceremony/zero grants; stale nonce refuses/keeps with zero ceremony/grants. |
| B3 | PASS: the same four snapshot-delayed arms now PASS after four actual baseline read-timeout failures. Four generic-selector begin/end events and completed requests establish delivery. |
| B4 | Discrimination PASS: all four action-delayed arms still fail at decision read with `i/o timeout`. At failure the actual broker stage is action, decode has occurred and no write has occurred; all four injected delays and requests subsequently finish. These are expected countercontrol FAIL results, not passing test outcomes. |
| B5 | Discrimination PASS: the actual nonce mutant produces ACK true/pending false/grant 1/ceremony 1, and the stale fixture correctly fails against false/true/0/0. Its mutation event and completed broker request are observed. Production nonce validation was never weakened. |
| B6 | Qualified scoped controls: private roots, fixed fake authorizer, content-free injection events and no actual command/ceremony/provider. Go leaders naturally joined and named PID checks were empty; broader descendant closure remains unestablished. |
| B7 | Focused preservation qualified: named 15-second production deadline and unchanged one-second decision wire helper, with no production authentication/action/nonce/grant change. Full acceptance PENDING. |

Snapshot treatment exited 0 in 10.058 seconds: four leaf PASS, parent/package
PASS. Its injected delays were approximately 1.2007-1.2060 seconds. The action
countercontrol exited 1 in 9.158 seconds: four expected leaf FAIL,
parent/package FAIL; delivered delays were approximately 1.2005-1.2022 seconds.
The nonce countercontrol exited 1 in 2.722 seconds: one expected semantic leaf
FAIL, parent/package FAIL. There were zero unexpected or instrument failures.

The 22.432-second chain naturally waited all three Go leaders and observed
their named PIDs absent afterward. The controller also exited naturally.
These receipts prove this focused boundary and preservation discrimination;
they do not certify a universally green pipeline, production response-time
improvement, arbitrary concurrent-request correlation or live Touch ID.
Complete affected package/race, full CLI/e2e/Go gates, normal hooks, commit and
land have not run for this unit. No automatic retry or ambient-load causal
claim is included.


## Expanded stacked acceptance on integrate5

Both flake units were tested together on frozen `7807cab0`, with broker `b9f9e423` below the swarm commit and accepted integrate5 `da0d109d` as their base. The complete affected race run passed 798 test nodes with six explicit live skips (agents 738, broker 60); vet and build passed. The sole unfiltered repository run accounted for all 176 inventoried packages and every observed test terminal. Its raw outcome remains **FAILED**: 13,651 passing nodes, four failed nodes and 23 disclosed skips. Counts include subtests and parents, not just independent top-level tests.

Two CLI leaves failed before exercising their protocol because the acceptance launcher chose an overlong private temporary prefix. The pinned Darwin Go `SockaddrUnix` path holds 104 bytes and rejects names at that bound with EINVAL; the recorded listen paths exceeded it. No production or assertion change was made. Criteria were written before a matched short-root control: both exact leaves passed. One complete, unfiltered corrected CLI package then passed 4,148 nodes with no skips or failures in 97.078 seconds, using shorter private HOME/TMP/GOPATH roots and the same source, tools and remaining environment. This is a separate corrected mandatory result; the original failed full run was not rewritten or repeated.

The original complete e2e package passed 1,206 nodes with six optional skips, including a passing `TestSwarmSmoke`. Both fix packages and every required swarm/broker boundary leaf passed in the ordinary run and race run. The remaining raw failure was the archive `parent_setgid` leaf and its parent. An exact-ID control on accepted `da0d109d`, in an existing clean workbench with VCS metadata, reproduced the same `expected storage_mode at /storage, got <nil>` diagnostic. That failure is inherited for this acceptance. Different checkout/private-root paths are disclosed; the pinned recipe and explicit umask 022 match, not the literal filesystem environment.

The archived alternative accepted any later diagnostic sequence or a finished request as its predecode witness. This unit instead requires the exact next isolated request at decode, action or write. It retains the unchanged 15-second server deadline and one-second wire budget; the fixture distinguishes predecode snapshot delay from action delay and nonce rejection. Live Touch ID, arbitrary concurrent request correlation and universal absence of flakes are not certified.

The 23 full-run skips are explicit live/paid probes, unavailable optional fixture/tool states, receipt regeneration tasks, browser/site opt-ins, route availability and missing web React dependencies; none hides an authored fixture. Source, module, HEAD/status and declared Go/Python/shim/primary-runner guards matched around the original phases and corrective controls. Named leaders were joined and absent when checked. These receipts do not establish escaped-descendant closure, whole-machine quiet or continuously hashed bytes for every executable. The original private `/tmp` overlay helpers referenced above are now absent; the five raw `/private/var/tmp` control packets, delivery witnesses and hashes survive. Their historical-source qualification is distinct from this expanded current-source run.

Receipts: `/private/var/tmp/cm-flake2-int5-20261015/run-075046` (original chain); `/private/var/tmp/f2c-a6562c5d` (matched short-root control); `/private/var/tmp/f2q-a3dcb8fc` (complete corrected CLI); `/private/var/tmp/f2m-54d02480` (clean-main setgid control). The normal commit and coordinator integration receipts determine final acceptance. The bounded task stays pending until accepted land; no provider, native app, install or push was used by this validation.


## Accepted integration reconciliation (2026-10-20)

The earlier pending labels are retained historical state, superseded for task
status by the actual accepted integration. Commit
`ea349f6790d422cfaeb6cb9be2f0d4c60f2c71f5` is an ancestor of integrate6
`13a77d24e1cc1d182e615d0091d13fdbc85d518f` and current main. Both broker source
and its decision-test helper remain byte-identical to that accepted unit.
The unchanged fifteen-second server phase deadline, one-second wire budget,
exact next isolated diagnostic sequence and authorization predicates remain.

Retained baseline and focused verdict files still match the SHA256 values
recorded above. They bind four healthy baseline passes, four intended
snapshot-delay timeouts, four matching snapshot-delay passes, four intended
postdecode action timeouts and the intended stale-nonce semantic failure.
These are historical discriminating results; the raw failed countercontrols
remain failed. `cm-flake2-int5-20261015/FINAL_READY.json` records coordinator
accepted grading, successful normal hooks and the final broker head.

The expanded affected race evidence remains 798 PASS with six live skips;
vet/build passed, complete E2E was 1,206 PASS with six optional skips and the
corrected short-root complete CLI was 4,148 PASS. The original full run remains
FAILED with 13,651 PASS, four failed nodes and 23 skips. Its overlong socket
paths and reproduced inherited setgid failure remain disclosed above. Counts
include parents/subtests. Closing task `t-bcb58737` and its bounded Mission
reconciles the missing accepted-land record; it does not certify a new full
run or erase any old failure.

No source/test change, socket opening or test/experiment rerun was needed for
this reconciliation. This does not claim general concurrent sequence
correlation, live Touch ID, a production latency improvement, ambient-load
causality, escaped-descendant closure or universal absence of flakes. The
historical missing private overlay helpers remain disclosed; retained raw
receipts do not recreate those absent files.
