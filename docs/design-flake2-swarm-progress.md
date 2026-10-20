---
mission_id: m-0b530a4f
---

# Swarm admission progress discriminator

Bounded pending task: `t-2e4d25a5`. Root owns its canonical roadmap record;
the local mission ordinal is not an integration identity.

## Trigger and hypothesis

The inherited admission fixture gives the entire second turn three seconds
to start or refuse. The real non-global busy path makes thirteen admission
attempts with twelve 150 ms waits, and each attempt observes live process
identity. Prior private before/after evidence suggests that a delayed identity
observation can exceed the total fixture budget while admission remains correct.
Ambient load is not established as a cause. The old progress candidate also
retained one stall in 200 churn samples, including one race sample; it does not
establish that all stalls are solved.

## Criteria written before execution

The new local instrument uses the existing pipe-held fake turn and real
admission path, with provider binaries replaced by tripwires. A private `ps`
wrapper records begin/end delivery, waits 120 ms, then forwards the exact
identity request to the system `ps`. It must preserve the real self-identity
string. The wrapper admits only the current test PID, fixed by a private
environment marker. A malformed request, foreign PID or missing completed
identity witness invalidates the sample. No real provider or project data is
needed. The future private launcher must capture canonical binary path, hash
and unchanged before/after pins for `/bin/ps`, `/bin/sleep` and `/bin/sh`.

Before the second turn, exactly two completed wrapper calls are required:
one self-identity calibration, then the first acquisition's stored identity.
Only that first holder exists in the fresh private ledger. The expected second
turn deltas follow the current source call graph: the global refusal reads its
one live holder once (one query), watched admission reads that holder then
stores the new holder's identity (two), and the project refusal reads the held
identity on each of thirteen attempts (thirteen). Thus total completed counts
are respectively three, four and fifteen. Read these before either fixture is
released, because release itself also observes identities. Counts supplement
the exact same-turn start/refusal evidence; they cannot replace it. An extra or
missing call is an instrument/source-assumption mismatch, not the expected RED.

### First actual baseline and corrected global setup

The first run naturally ended exit 1. Healthy coexistence passed. The project
arm delivered fifteen completed lookups and, after the three-second observation
expired, the same turn returned the required non-global busy refusal with no
second start. Its intended total-budget negative was delivered. The complete
three-arm baseline was nevertheless INVALID: the global arm reused the first
unattended turn's working directory. The production acquisition checks the
project cap before the global cap, so that setup cannot isolate global refusal.
The assertion did not retain the returned Global/Limit fields; a specific
returned global value is not retrospectively certified.

Before the one corrected run, the global arm now uses a distinct second working
directory, matching the original matrix. The first directory still owns the
one private holder. The per-project lookup finds no matching second key, then
the global check refuses; `readLiveHolders` still queries that one holder once.
Thus the derived global total remains three completed queries. This count is a
source hypothesis until the corrected arm runs. The other two arm setups and
their outcome/delivery predicates remain unchanged. Old fixture, source pins,
raw failure and partial verdict are preserved. A further setup mismatch stops
the chain rather than allowing another automatic rerun. No production wait
treatment has been applied.

1. Healthy watched coexistence must start the second actual fake child and
   complete both children. An explicit global cap must refuse with the matching
   typed global busy cause and no second child.
2. For a held unattended turn followed by watched input, the current total
   three-second observer must be seen RED while the same real second turn
   subsequently produces the expected non-global busy refusal. The second
   child must never start. This distinguishes a late refusal from an admission
   violation. Missing final refusal, lost identity, or an eight-second fixture
   cancellation is INCONCLUSIVE, not this mechanism's RED.
3. The future narrow wait seam may expose each non-global re-poll as progress,
   preserving the production 150 ms default and twelve-wait cap. The same
   observer's start/refusal oracle must then be GREEN with twelve delivered
   progress events; global refusal and admitted turns must have zero events.
4. A private countercontrol disconnecting progress delivery must restore the
   intended RED. A real erroneous second start must remain an admission failure;
   progress cannot turn that into success. No production treatment is authorized
   by source inspection alone.

The observer bound is a three-second no-progress limit only after treatment;
the fixture's independent eight-second turn context remains the total ceiling.
One identity lookup lasting longer than the no-progress bound can still fail.
The test records delivery before grading; a wrapper selection alone is not
proof the delayed branch ran.

## Scope and planned treatment

Source preparation changes only `swarm_admission_test.go` and this design.
At initial preparation no production behavior had changed and no controls had
run. Only after an actual qualifying RED may `agentproxy.go` extract its inline default wait into
a package seam, retaining the current owner loop, capacity behavior, acquisition
classification, delay, cancellation and attempt count. Test-only observation
then connects to that seam. The original Claude branch and its receipts remain
untouched. Root owns the later canonical roadmap record and integration.

No arbitrary scheduling fairness, process-identity cache, quota, live-provider,
crash durability, multi-holder retirement or whole-machine quiet claim follows
from this bounded instrument. Full package/race and mandatory CLI/e2e acceptance
are later gates; they have not been launched.

## Corrected baseline and treatment preregistration

The corrected three-arm run naturally finished exit 1 in 47.335 seconds
(7.545 seconds in the tests). Healthy coexistence passed with four completed
identity calls and an actual second child. Global refusal passed with three
calls and the matching global busy cause, Limit 1 and zero second starts.
Project refusal alone produced the intended negative: the shared three-second
observer expired, then that same attempt returned non-global busy, Limit 1
and zero second starts after 4.145 seconds and fifteen completed identity
calls, including the thirteen second-turn lookups. No setup/cancellation
failure occurred. All source/tool/head/status pins were unchanged. The earlier
global setup failure remains a separately preserved INVALID complete baseline.

Only now is the production inline wait extracted into a package variable.
Its body remains identical: select between context cancellation and a real
150 ms timer. The test wraps this wait, calls the original real wait, records
each duration and emits progress only after that wait completes. It does not
shorten or replace the wait with an immediate return. The shared observer
resets its existing three-second timer on progress, preserving the same
start/refusal/total eight-second fixture predicates. Original matrix and new
delay controls use this same observation path.

Before execution, require exactly twelve completed waits and twelve emitted
and observed events for non-global refusal, zero for admitted or global-refused
turns, and each completed wait at least 150 ms. The project control must still
deliver fifteen identity lookups and the same typed refusal without any second
start. The seam restore is registered before both turn cleanups so it runs
after their result/child draining; tests remain sequential.

A private test-source overlay disconnects only the progress channel sends,
retaining the twelve real waits, wrapper records, attempt cap and typed
refusal. The same three-arm pipeline must again show the project observation
timeout while healthy/global opposites pass. Its zero emitted/observed events
also fail the normal delivery oracle, a deliberate instrument counterexample,
not a setup or policy failure. No on-disk countercontrol is shipped. Missing
typed refusal, lost identity, fixture cancellation or any other arm failure
remains INVALID and stops execution. Neither treatment nor countercontrol has
run yet; package/race/full acceptance and integration remain pending.

## First matching/counter outcome and matrix observation repair

The first matching run naturally passed all fourteen test nodes: twelve leaves
and two parents, zero skips. In the delayed project arm, all fifteen identity
calls and twelve real waits/progress events completed; the typed refusal took
5.055 seconds without an observation stall. Healthy and global opposites passed.
All source/tool/head/status pins stayed unchanged.

The private disconnect counter naturally failed. Its preregistered delayed
three-arm subset qualified: both opposites passed, and the project arm returned
the same typed refusal after 4.353 seconds, with fifteen identity calls, twelve
real waits, zero progress events and the intended observation/delivery RED.
The WHOLE counter remains NONACCEPTING, however: an original matrix case,
`default_unattended_then_watched`, timed out before final result, with eleven
completed waits. It then printed the inherited singleflight label despite its
actual `second_started=false` verdict. No final busy result was witnessed before
that assertion; no policy violation or load cause is established. Other three
original project cases failed only the expected missing-progress oracle. All
named raw failures and the unchanged first treatment are retained.

Before any further execution, repair only this matrix observation gap. If its
three-second no-progress observation expires, drain the SAME second attempt
for at most four additional seconds before either holder is released. Require
the actual typed busy cause, Global/Limit and zero second start under the same
original admission predicates. A missing or wrong result is INVALID. A witnessed
late correct refusal still fails the observation oracle as an intended
counterexample; a missing result must never be labelled an admission violation.
The new delay fixture uses that same bounded drain helper. The existing
eight-second fixture context and all production timing/attempt policy remain.

The next single matching run still selects the original matrix and three delay
arms and must pass every case. The next single private counter disconnects
progress as before. To ensure the repaired original late-result path is actually
delivered rather than depend on ambient timing, its private test overlay also
installs the existing exact-own-PID 120 ms `ps` wrapper only for the originally
inconclusive named matrix case. The overlay compares actual self identity, then
the existing first-holder check observes that same holder. Before second launch
there are three completed wrapper calls (calibration, first acquisition and
holder check); the same second attempt must add thirteen, for sixteen completed
calls before release. This is an explicitly synthetic timing discriminator,
not evidence of the prior stall's ambient cause. Normal matched source has no
such additional original-case delay.

Counter criteria: all healthy/global cases pass; project cases fail only their
preregistered timer and/or missing-progress semantic oracles, with actual final
typed refusal, zero second starts and twelve unchanged real waits. The controlled
original case must visibly deliver its late result and sixteen completed
identity calls. Setup/identity/cancellation/missing-result failures remain
INVALID and stop this one-shot chain. No further automatic rerun, provider,
full suite, race, CLI/e2e, commit or land is authorized by this preparation.

### Matched original-delay comparison, declared before execution

The synthetic original-case delay requires its own matched positive, not just
an undelayed candidate run. The next chain has three phases, each bounded by
360 seconds (Go test timeout 60 seconds), with a total 1080-second ceiling:

1. On-disk candidate: original matrix and three delayed-identity arms; all
   twelve leaf cases and both parents must PASS.
2. Private paired positive: the SAME selected original matrix arm receives
   the exact 120 ms identity wrapper, with progress sends retained. The same
   selection must PASS. That arm must deliver sixteen completed identity calls
   (three setup plus thirteen second-attempt), twelve real 150 ms waits,
   twelve emitted/observed events, the exact final non-global busy/Limit 1 and
   zero second starts, with no observation stall. Otherwise it is INVALID.
3. Private opposite: same wrapper/arm/input/attempt policy, disconnect only
   progress sends. All healthy/global cases must PASS. The controlled original
   arm must witness its final refusal through the bounded late drain and fail
   only timer/progress observation; other project cases may fail missing
   progress and, if late, their observation predicate after final result is
   known. Every refusal must retain twelve real waits and zero second starts.
   Missing/wrong final results, identity/delivery/setup failures or cancellation
   make the whole chain NONACCEPTING and stop it.

The private role assertions explicitly distinguish no stall for the paired
positive and a delivered late drain for the opposite. Admission predicates and
delay-wrapper source remain identical. Fresh private root paths naturally differ
per phase; only their declared environment recipe is the same, not literal
environment equality. The old two-phase recipes/partial INVALID results remain
preserved. These three phases have not executed; no broader scale-up is admitted.

## Final bounded three-phase verdict

The declared three-phase chain naturally closed in 270.219 of 1080 seconds.
Each phase had a 360-second outer budget and 60-second Go test budget, private
credential-free roots, explicit child umask 022, jobs 2 and nice 15. Actual
private packets are:

| Phase | Packet | Raw result and measured effect |
| --- | --- | --- |
| On-disk matching | `swarm-baseline-38v2o2c1` | Go exit 0; 97.584 seconds total; twelve leaf cases and two parents PASS. |
| Same original delay, progress connected | `swarm-baseline-frfc5i82` | Go exit 0; 64.828 seconds total; twelve leaves and two parents PASS. Original controlled arm: sixteen identity calls, thirteen on the second attempt, twelve real waits and twelve emitted/observed events; correct non-global busy/Limit 1, zero second starts, no late drain. |
| Same delay, progress disconnected | `swarm-baseline-90p65zvh` | Go exit 1 retained RAW FAILED; 56.651 seconds total; seven leaves PASS, five intended leaves FAIL, both parents FAIL, zero skips or unexpected failures. Original controlled arm: same sixteen/thirteen identity calls, twelve real waits, zero events, actual late drain, correct final non-global busy/Limit 1 and zero second starts. |

Packets are retained privately under `/private/var/tmp/`; the frozen source,
tool, overlay, environment recipe, actual request/child and terminal evidence
remain there. Fresh root paths differed across phases; literal environment
equality is not claimed. Four repository paths, protected source and tool/head/
status pins were exact before and after each phase. The connected overlay and
disconnected overlay use the identical original-arm delay and inputs; their
progress-send and declared role predicates are the intended differences.

| Criterion | Bounded verdict |
| --- | --- |
| Healthy coexistence and global refusal | PASS in matching, paired positive and opposite: healthy second children start; global busy remains immediate with zero second starts/waits/events. |
| Current admission semantics | PASS: all project refusals retain exact typed busy/Global false/Limit 1, held first turn and zero second starts. Twelve actual waits remain at least 150 ms each; production delay/attempt/context policy is unchanged. |
| Progress treatment delivery | PASS: all five project-refusal controls observe twelve completed waits and twelve emitted/observed events in matching. Both synthetic delayed cases exceed the former total observation budget without a no-progress stall. |
| Opposite can discriminate | PASS as a negative instrument: disconnecting events retains the same waits/refusals but fails every defined missing-progress oracle; the two synthetic delayed cases additionally fail their observation timers. RAW FAILED is not relabelled a product PASS. |
| Same original late-result observation | PASS: the private paired original arm has sixteen identity calls/no late drain; its matched opposite has the same calls and an actual late drain while the first holder stays held. Final busy cause and zero second starts are now observed before grading/release. |
| Private writes/provider boundary | PASS: fake pipe-held children and provider tripwires stay local; private own-PID identity wrappers delegate the actual pinned `ps` query. No provider, app or native UI action occurs. |
| Preservation and closure | PASS for frozen bytes and natural leader joining/named-PID absence. Escaped descendant closure and whole-machine quiet are NOT established. |

The earlier global-setup complete baseline INVALID and uncontrolled original
matrix counter NONACCEPTING remain preserved as distinct negative results.
Their delivered subset results are separately graded; neither is erased by this
repair. No ambient-load cause or production admission violation is inferred.
The prior 199/200 churn residual, an individual identity lookup exceeding the
no-progress bound, and per-holder retirement/general scheduling remain outside
this bounded acceptance. Full affected package/race, complete CLI/e2e, broader
full-Go acceptance, normal hooks and integration are still PENDING. Task
`t-2e4d25a5` remains pending; this instrument verdict does not close the mission.


## Expanded stacked acceptance on integrate5

Both flake units were tested together on frozen `7807cab0`, with broker `b9f9e423` below the swarm commit and accepted integrate5 `da0d109d` as their base. The complete affected race run passed 798 test nodes with six explicit live skips (agents 738, broker 60); vet and build passed. The sole unfiltered repository run accounted for all 176 inventoried packages and every observed test terminal. Its raw outcome remains **FAILED**: 13,651 passing nodes, four failed nodes and 23 disclosed skips. Counts include subtests and parents, not just independent top-level tests.

Two CLI leaves failed before exercising their protocol because the acceptance launcher chose an overlong private temporary prefix. The pinned Darwin Go `SockaddrUnix` path holds 104 bytes and rejects names at that bound with EINVAL; the recorded listen paths exceeded it. No production or assertion change was made. Criteria were written before a matched short-root control: both exact leaves passed. One complete, unfiltered corrected CLI package then passed 4,148 nodes with no skips or failures in 97.078 seconds, using shorter private HOME/TMP/GOPATH roots and the same source, tools and remaining environment. This is a separate corrected mandatory result; the original failed full run was not rewritten or repeated.

The original complete e2e package passed 1,206 nodes with six optional skips, including a passing `TestSwarmSmoke`. Both fix packages and every required swarm/broker boundary leaf passed in the ordinary run and race run. The remaining raw failure was the archive `parent_setgid` leaf and its parent. An exact-ID control on accepted `da0d109d`, in an existing clean workbench with VCS metadata, reproduced the same `expected storage_mode at /storage, got <nil>` diagnostic. That failure is inherited for this acceptance. Different checkout/private-root paths are disclosed; the pinned recipe and explicit umask 022 match, not the literal filesystem environment.

The archived alternative replaced the production wait in its matrix with immediate progress. This unit wraps the real 150ms/context wait, verifies each completion and observes emitted progress. The current delayed project refusal took 3.7696 seconds in the ordinary full run and 3.8909 seconds under race, with twelve actual waits, twelve emitted/observed events, the correct nonglobal limit-one busy cause and zero second starts. No observation stall or late drain occurred in those positives. A single identity lookup can still exceed the no-progress budget; this does not establish zero residual flakes or ambient-load causality.

The 23 full-run skips are explicit live/paid probes, unavailable optional fixture/tool states, receipt regeneration tasks, browser/site opt-ins, route availability and missing web React dependencies; none hides an authored fixture. Source, module, HEAD/status and declared Go/Python/shim/primary-runner guards matched around the original phases and corrective controls. Named leaders were joined and absent when checked. These receipts do not establish escaped-descendant closure, whole-machine quiet or continuously hashed bytes for every executable. The original private `/tmp` overlay helpers referenced above are now absent; the five raw `/private/var/tmp` control packets, delivery witnesses and hashes survive. Their historical-source qualification is distinct from this expanded current-source run.

Receipts: `/private/var/tmp/cm-flake2-int5-20261015/run-075046` (original chain); `/private/var/tmp/f2c-a6562c5d` (matched short-root control); `/private/var/tmp/f2q-a3dcb8fc` (complete corrected CLI); `/private/var/tmp/f2m-54d02480` (clean-main setgid control). The normal commit and coordinator integration receipts determine final acceptance. The bounded task stays pending until accepted land; no provider, native app, install or push was used by this validation.


## Accepted integration reconciliation (2026-10-20)

The pending-integration statements above describe the state when those receipts
were written. They are retained as history and are superseded for task status
by this reconciliation. Task `t-2e4d25a5` was accepted and integrated: commit
`96f587c3c8764210253cdca0b3544302e3dbf67a` is an ancestor of integrate6
`13a77d24e1cc1d182e615d0091d13fdbc85d518f`, which is on current main.
The accepted admission fixture is still byte-identical. The production
acquisition loop retains the same real 150 ms/context wait and twelve retries.

Retained `cm-flake2-int5-20261015/FINAL_READY.json` records coordinator grading,
normal hook completion and the original receipt paths. The expanded affected
race result was 798 PASS with six explicit live skips; vet/build passed.
Complete E2E was 1,206 PASS with six optional skips; the corrected complete
short-root CLI was 4,148 PASS. The original full result remains FAILED:
13,651 PASS, four failed nodes and 23 skips. The two overlong socket-path
failures and reproduced clean-main setgid failure are disclosed above, not
relabeled passing. Counts include parents and subtests.

This closes the bounded task's missing accepted-land record, not an admission
policy change or a new test result. No tests or prior experiments were rerun
for this reconciliation. The historical failed and INVALID controls remain;
ambient causality, the old 199/200 churn limit, an individual lookup exceeding
the no-progress bound, and escaped-descendant closure remain unproved. No
universal flake immunity, live provider, native app or installed-runtime claim
follows from closing this record.
