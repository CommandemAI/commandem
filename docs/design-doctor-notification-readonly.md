---
mission_id: m-59b6972f
---

# Doctor notification gathering must leave an absent board absent

## Trigger, evidence and hypothesis

The release inventory prompted a bounded audit of the owner's-eye doctor's
read-only contract. At source revision `951bbd81`,
`gatherOwnerEyeNotificationEvents` opens the board and lists every message
before asking `notifications.ClassifyBoardMessage` whether each is eligible.
The classifier unconditionally returns false under the existing owner decision.
`board.Open` delegates to `OpenIn`, which calls `os.MkdirAll` for the board
directory. The file's header promises that the audit never writes a file.

The source therefore suggests an unnecessary directory write on a fresh
support root, while no board message can contribute a notification-budget
event. This is a source hypothesis until the baseline below runs. No claim is
made about the full doctor command, other gatherers, health, notification
delivery, performance or historical owner state.

## Preregistration, written before execution

Run only synthetic, in-process tests with a new private HOME and support root
per case. Use the existing `ownerEyeEligibilityFixture` isolation helper.
Do not invoke the doctor CLI, gather other surfaces, use a real board, spawn a
provider or deliver an OS notification. Test compilation/execution waits for
the coordinator's serialized Go grant.

The proposed exact sample filter is:

```text
^TestOwnerEyeNotificationGather(LeavesMissingBoardAbsent|IgnoresSeededBoard|PreservesInputs)$
```

Pass/fail criteria:

1. **Fresh-root baseline discrimination.** Confirm the private support root
   exists and its `board` path is absent before calling the real gatherer.
   The baseline must return no events and a passing budget, but fail ONLY the
   postcondition that the board remains absent, with
   `READ_ONLY_BOARD_CREATED`. A missing fixture, compile error, permission
   error or different result invalidates this baseline. Stop and diagnose;
   do not edit production based on that result.
2. **Seeded-board healthy control.** Seed and verify 100 synthetic board
   posts through the existing fixture helper. Gathering must return no
   events, a passing budget, and unchanged board-log bytes. This control
   must pass both before and after any treatment.
3. **Retained-input discrimination.** Compare complete gathered event tuples
   against the supplied synthetic inbox/activity rows, then score them with
   the actual budget builder at a fixed reference time. Expected outcomes:

   | Input | Gathered events | Budget |
   | --- | ---: | --- |
   | Empty surfaces | 0 | PASS |
   | 10 distinct eligible approvals | 10 | PASS |
   | 11 distinct eligible approvals | 11 | FAIL |
   | 11 explicit `notify:false` approvals | 0 | PASS |
   | 5 distinct failing check events | 5 | PASS |
   | 6 distinct failing check events | 6 | FAIL |
   | Successful and neutral activity | 0 | PASS |

   These controls must pass on both baseline and treatment. A no-op gatherer
   must fail the eligible-input controls; an always-passing budget must fail
   the over-budget controls. Finding counts are checked as well as status.
4. **Treatment acceptance, only after measured RED and coordinator review.**
   Remove this gatherer's board dependency rather than opening a store whose
   entire vocabulary is ineligible. Preserve the inbox/activity gathering
   code and scorer behavior. Correct nearby comments so they describe the
   actual source boundary. All sample identities must then pass with no
   skips. Retain the original negative result and record natural exit codes.
5. **Affected acceptance.** After the sample, run the existing
   `TestOwnerEyeNotificationBudget*` cases, `internal/notifications` and
   `internal/ownereye` under the coordinator's grant. Broader validation,
   normal commit and integration belong to the coordinator. No production
   edit or completion claim is authorized by an unexecuted test.

## Results and limits

The exact preregistered sample ran against unchanged production on
`951bbd81`: natural exit 1 in 26.543 seconds, with the single expected
`READ_ONLY_BOARD_CREATED` failure. The seeded-board case and all seven
input-control subcases passed. The aggregate input-control parent also
passed; it is reported separately from the eight healthy leaf identities.
No skipped case, invalid fixture or additional failure occurred. The source
pins remained unchanged throughout the run.

After coordinator review of that negative result, the treatment removed only
the board open/list branch, its two unused imports and stale nearby comments.
The inbox/activity branches, scorer and board classifier remain unchanged.
The same three-class sample then naturally exited 0 in 24.296 seconds:
all nine leaf identities passed, plus the input-control aggregate parent,
with no skips or failures. Source pins were again unchanged during execution.
Both runs used the cached direct Go 1.27.2 toolchain, `nice 15`, package
parallelism 2, fresh private state and offline dependency resolution.

Raw output, source pins and natural-terminal receipts are retained in local
orchestration evidence under `codex-doctor-notification-readonly-20261023`,
in `baseline-r1` and `matching-r1`. This results text was updated after the
matching run; the Go source and test bytes remain the qualified bytes.
Affected normal/race/vet checks and integration are still coordinator work.
No full doctor read-only guarantee, notification delivery claim, broad suite,
build or release claim follows from this bounded sample. The runner waited
for its direct Go process; no saved process-group identity exists to support
an independent descendant-closure claim.

The measured mechanism is removal of a board open/list operation that creates
an otherwise absent directory while producing no eligible events. Future
notification eligibility for
board messages would require a deliberate new gathering contract rather than
silently restoring this write-capable open path.
