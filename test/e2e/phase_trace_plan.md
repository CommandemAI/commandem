# Process inventory and common-directory timeout handoff

Mission m-625f8d30, task t-ead371b3 (67.29).

## Evidence and scope

The task note records contested-load failures on November 27 but does not
contain raw per-call timings. The subsequent fix receipt, `f455e9414`, records
1,063 observations: four Git checks exhausted the shared two-second context;
two began after its deadline and two never started. That receipt supports
shared-budget exhaustion for that historical Git run. It explicitly reports
no lsof kill (worst observed 3.2 seconds), so an inventory timeout remains a
hypothesis. Current source already uses a 20-second cwd inventory ceiling and
a lazy 10-second auto-close budget. No further timeout change is justified.
The original raw trace was not recovered during this task.

Existing helpers inspected: RunningCwdsChecked, ProcessStart, DiscoverOwner,
AutoCloseProbe.git/commonDir, squadron gitRaw, squadronBudget, the CLI overlay
writer, the slot sampler overlay, and workbenchEnvRunner. The latter substitutes
known-empty lsof output for environment tests; it is not evidence about host
inventory latency.

Only test/e2e is edited. No production helper, T19 source, land wrapper,
roadmap, provider integration, or security policy is changed. Production lane
ownership could not be independently established, so no production edits were
made. Workbench listing completed but lease reads reported sandbox lock-write
refusals; it was not treated as proof that other lanes were idle. The starting
workbench was clean. Nothing was staged.

## Instrument

COMMANDEM_E2E_PHASE_TRACE_DIR opts test builds into an overlay. It must name an
existing absolute directory. The ordinary macOS fixture and alternate fixture
builds compose the overlay; the ordinary non-macOS build adds it only when
requested. The shipped sources remain unchanged. Every observed subprocess
returns the original output/error and retains its original context and timeout.

Per-process phase-<pid>.log files (0600) record elapsed_ns, bounded,
remaining_ns at entry, context_before, context_after, and failed. Phases name
lsof cwd inventory, ps start/owner probes, and squadron Git/common-dir checks.
No argv, repository path, inventory content, or subprocess output is recorded.
Trace write failures report on stderr; absent traces cannot be claimed green.
Trace output has overhead; this diagnoses phases, not baseline performance.

## Red/green and deferred gates

Observed red: the lightweight command below failed all four source cases with
"duplicate instrumentation accepted". Added the duplicate guard; green exit 0,
then green again with observer runtime controls (0.147 seconds final run).
Source-drift refusal, original-statement preservation, subprocess call counts,
opt-in behavior, overlay composition, and generated syntax are covered.
Runtime controls compile only the emitted observer and distinguish success,
ordinary error, expired-on-entry, and a controlled context changing to expired.
The last is synthetic context evidence, not a real subprocess timeout.

```sh
COMMANDEM_GO_JOBS=2 ./scripts/git-hooks/go-test-capped.sh ./test/e2e/phase_trace_overlay_test.go ./test/e2e/phase_trace_overlay_checks_test.go -count=1
```

`git diff --check` also passed. No full CLI build, affected e2e test, heavy gate,
EC2 run, provider action, commit, install, or publication was performed.

Parent's focused build/e2e gate (private fixtures; no load burners):

```sh
trace_dir=$(mktemp -d /tmp/commandem-phase-trace.XXXXXX)
commandem slot run --label e2e-inventory-phases -- env COMMANDEM_E2E_PHASE_TRACE_DIR="$trace_dir" COMMANDEM_GO_JOBS=2 ./scripts/git-hooks/go-test-capped.sh ./test/e2e -count=1 -v -run '^(TestPhaseTrace.*|TestWorkbenchTakeE2E$|TestWorkbenchTakeReservationLifecycle$|TestSquadronAutoCloseAfterMainLands$|TestSquadronAutoCloseReportsLatestLoadDeferral$)'
```

Require nonempty trace files for executed probes and inspect each failing call:
negative remaining_ns or expired context_before means inherited budget already
exhausted; live-before/expired-after means the context expired during that call;
failed=true with live context means another error, not a proven timeout. A
passing run without a reproduced failure does not convict load or close the
original issue. Preserve command output and traces together. Also run the same
focused selection without the trace option to check the unchanged default path.

Concrete blocker: parent must compile the combined CLI overlays and run the
focused affected e2e cases in its authorized test window. This task cannot claim
those tests green, prove a current inventory timeout, or mark the Mission task
done. Parent owns roadmap recording and mandatory commit gates.

## Nil-context regression handoff (December 6)

Receipt `linux-go-test.8ap_zgei` exits 1: both
`TestSquadronAutoCloseAfterMainLands` and
`TestSquadronAutoCloseReportsLatestLoadDeferral` panic during squadron join in
generated `gitstate.go:163`. The stack shows `ObserveGit` passing nil through
`gitRaw` into `e2ePhasegitstate`. The observer dereferences nil at `Deadline`,
before the subprocess runs; its entry and completion `Err` calls are unsafe
too. This is an instrumentation failure, not evidence of a load timeout.

The probe now maps nil to `context.Background()` in its own local argument.
The command still receives its original context and deadline. Runtime controls
exercise the generated gitstate helper with nil success and ordinary error,
requiring `bounded=false`, `remaining_ns=0`, nil context errors, and the correct
failure flag. Existing live/expired context controls remain to catch accidental
normalization of non-nil contexts.

No builds or tests were run on the Mac for this patch. Root owns exclusive EC2
verification and the commit gate. Run the following from the repository root
in the authorized EC2 checkout, sequentially through its build slot. Red uses
the pre-fix generator and the new controls; expect a nil-pointer panic, not a
compile failure. The temporary file is removed even on failure.

```sh
(
  set -eu
  red=test/e2e/phase_trace_red_control_test.go
  test ! -e "$red"
  trap 'rm -f "$red"' EXIT
  git show b71b5ccb011bf40475c72d83091b75ff9ff56459:test/e2e/phase_trace_overlay_test.go > "$red"
  commandem slot run --label phase-nil-red -- env COMMANDEM_GO_JOBS=2 ./scripts/git-hooks/go-test-capped.sh "$red" ./test/e2e/phase_trace_overlay_checks_test.go -count=1 -v -run '^TestPhaseTraceRuntimeControls$'
)
```

Green uses the fixed generator; require all six runtime observations and the
source-preservation controls to pass:

```sh
commandem slot run --label phase-nil-green -- env COMMANDEM_GO_JOBS=2 ./scripts/git-hooks/go-test-capped.sh ./test/e2e/phase_trace_overlay_test.go ./test/e2e/phase_trace_overlay_checks_test.go -count=1 -v
```

Then run the focused instrumented e2e gate above, retaining nonempty traces,
and repeat that selection with `COMMANDEM_E2E_PHASE_TRACE_DIR` unset. Neither
green is claimed yet. A passing nil-context control repairs the instrument;
it does not establish the underlying load mechanism. That still requires a
reproduced failing call, its phase trace before/after context state and timing,
and contemporaneous host load/process evidence. Distinguish inherited expired
budgets, expiry during the call, and errors with live contexts. Linux results
alone cannot establish macOS lsof latency; that needs an authorized capture
on the affected platform. Preserve raw output and traces with the tested
revision and environment. Root owns roadmap updates outside this patch's
`test/e2e` scope.
