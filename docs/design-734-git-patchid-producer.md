---
mission_id: m-a7d858c5
status: focused-verified-awaiting-integration
---

# Git patch-id producer ownership

Task `t-3024648c`. Criteria below precede the new fixture source and every
execution. The starting production source is `d5c6209c`.

## Trigger and hypothesis

`gitPatchID` connects `git show` to `git patch-id --stable` with a real OS
pipe. It runs the consumer, then waits for the producer while retaining
the parent's read endpoint. If the consumer exits early, that remaining
reader may prevent the producer from observing a broken pipe and leave
`show.Wait` waiting on a blocked writer. This is a hypothesis until the
unchanged function demonstrates it under the bounded fixture below.

## Prospective controls and verdicts

The new focused test file runs the actual function in an owned child of
the current test executable. A private fake `git` wrapper dispatches to
helper children; `HOME`, `PATH`, working directory and receipts are private
temporary state. No real Git repository, hook, provider, installation or
user configuration is accessed. The fixture is Unix-only because its
private wrapper and delivery notification use a Unix-domain socket.

1. Healthy opposite: the producer writes a finite 8 MiB and exits normally;
   the consumer drains the complete stream, reports its byte count, emits a
   fixed patch ID and exits normally. The function must return that ID.
2. Consumer-failure control: the consumer reads actual producer bytes,
   notifies the producer over its private socket and exits with code 23.
   Only that delivered notification starts the producer's four-second
   fixture cleanup watchdog. The expected corrected outcome is an explicit
   producer `EPIPE` receipt, normal owned child exits/reaping and the
   consumer error returned by the function. No elapsed-time threshold is
   used to infer success.
3. Startup opposite: the private `PATH` contains no executable Git. The
   function must report startup failure and neither Git helper may start.
   This tests producer startup refusal, not consumer-start failure.

The unchanged consumer-failure case is a qualified behavioral RED only
if both children were actually delivered, the consumer read bytes and
sent its notification, and the producer reports fixture-watchdog cleanup
rather than normal completion or `EPIPE`. Both helpers and the driver must
then be reaped naturally. A missing receipt, broken notification, helper
startup/compilation failure, driver timeout or incomplete cleanup is an
invalid instrument, not the proposed mechanism's RED.

Every helper has an independent finite fixture lifetime. The outer driver
has a bounded context and is always waited. The fixture never sends a
mutating signal to a PID obtained from a receipt; the only fallback kill
belongs to its directly owned `exec.Cmd` driver. The helper watchdog is
test cleanup and must never be added to production or counted as GREEN.

## Permitted change and validation boundary

Only after the qualifying unchanged-source RED, close the parent's
producer read endpoint after the consumer finishes and before waiting for
the producer. Preserve healthy streaming, producer waiting/reaping,
consumer-error precedence and existing patch-ID parsing. Do not introduce
an unconditional producer kill, retry, background goroutine or production
timeout.

Root serializes focused Go runs. Test source must be reviewed and declared
ready before the first run; no full suite or native/VM work belongs to this
unit. Existing real-Git metadata-stability and capture-dedup tests are
separate integration checks, not invoked by this fake-only fixture.
Record actual RED/GREEN and cleanup receipts before claiming completion.

## Results

Executed locally on Darwin ARM64 on 2026-10-17 with cached Go 1.27.2,
`GOTOOLCHAIN=local`, offline module resolution, private HOME/support/cache,
`GOMAXPROCS=2`, `-p=2`, nice 15 and inherited child umask 022. Root serialized
all runs. The criteria above were frozen before execution at SHA-256
`28308f72bc7cbc532b91433a804b860418d14b3b1a47b41c92661388ba472a2a`;
this results record was added after the actual runs.

| Criterion | Unchanged source | Reader-close treatment |
| --- | --- | --- |
| Healthy full stream | PASS: both helpers completed 8,388,608 bytes; exact patch ID returned | PASS in normal and race runs, same byte count and ID |
| Delivered consumer failure | Qualified RED: consumer read 4,096 bytes, completed the notification handshake and exited 23; producer stopped at 69,632 bytes only when its fixture watchdog fired | PASS in normal and race runs: same actual consumer delivery and exit 23; producer explicitly reported `EPIPE` at 69,632 bytes, without watchdog cleanup |
| Startup opposite | PASS: Git lookup failed and neither helper started | PASS in normal and race runs, still no helper start |
| Ownership and cleanup | PASS: driver returned naturally; both helpers had owned start/terminal receipts and were reaped; existence-only PID checks cleared | PASS in both runs; a fresh census also found all 18 recorded normal/race PIDs absent and both owned process groups empty |

Root accepted the actual unchanged-source RED before the production edit.
The sole treatment closes the parent's read endpoint immediately after
`patchid.Run`, before `show.Wait`. An early consumer exit can therefore remove
the last reader and deliver the producer's broken-pipe error. The function
still waits for the producer, returns the consumer error first and parses
healthy output exactly as before. No production timer or signal was added.

The unchanged-source focused run returned 1 with only the delivered
consumer-failure control failing (runtime 4.193 seconds). The matching normal
and race runs also included `TestGitPatchIDStableAcrossRewrittenMetadata` and
`TestCaptureCommitLessonDedupesByPatchID`, using their existing temporary Git
repositories. Both sequences returned 0 (runtimes 2.025 and 11.929 seconds);
all three fixture controls and both integration tests passed, with no race
report. The new test's source was identical before and after treatment.

The existing capture fixture emitted a missing temporary memory-lock-parent
warning and proceeded unlocked in both matching runs; its deduplication
assertions passed. That separate memory-lock behavior was not changed or
qualified for concurrent writers by this unit.

Saved local evidence is under
`/private/var/tmp/cm-734-git-patchid-producer-20261017/`; temporary child receipt
files themselves were cleaned normally and are retained only in the logs.

| Artifact | SHA-256 |
| --- | --- |
| Unchanged `hooks.go` | `8cf68b17ec1d09cf30a7ae0ae5881c0c2ecbcc169050ac5585b509403f0f0b60` |
| Treatment `hooks.go` | `f1fad3d7e833ea4140f2d3d597ae383b4ae0252f3a9d67dee9e1abe49f3512e7` |
| Frozen focused test | `fbdd702850b0554373e813cbc7458c72eda4d3ba0b2cab3ae011206283b585f3` |
| `baseline.log` | `8f0742d304c27f1f8c2921cffbe9e278ae35d6b3265cbd11bcaac9b6d7123f25` |
| `BASELINE_RESULT.json` | `0b0cd46a9cb31a900a0e2d2a4b49c622698f946fc51b8b0a214f0424455cde7a` |
| `green-normal.log` | `28e5053fec0b18576d5ee23f8e7082bbffcabcb1dedd3a5c14168214f3626add` |
| `GREEN_NORMAL_RESULT.json` | `5e81a306f60922f6087d38c86e7ae30bc3d9be907ad63b7ab536b1dfbcb12756` |
| `green-race.log` | `a16927b109973c7f25d913b513daf503e1def7bed2ef628bded405452dc789ec` |
| `GREEN_RACE_RESULT.json` | `bca4c84cfa7ac042403d5c9f43a6fffce431f09b1961c1a6417240b3feb8a279` |

This qualifies reader release and healthy/error behavior under the bounded
Unix pipeline controls, plus the named temporary-repository integration
checks. It does not measure real-world consumer-failure frequency or qualify
Windows process behavior. No full suite, native UI, provider, installation,
live credential or hook execution formed part of these focused runs. Normal
commit gates and integration remain root-owned follow-up.
