---
mission_id: m-8feb9153
---
# Mission 617: bounded read-only gh process output

## Trigger, evidence, and mechanism

The Mission poll reader rejects captured stdout/stderr above 1 MiB, but only
after the existing `ExecCLICommandExecutor` finishes. That executor captures
both streams in unbounded `bytes.Buffer` values. The post-process refusal is
not a bound on capture memory or the duration of a process still writing.
The local process controls below reproduced the oversized capture and its
incorrect final-GET classification before correction.

The partition is a separate read executor and its tests, the existing poll
handler's executor selection, and the reader's size-error priority. The shared
mutation executor, remote-write owner, reconciliation stamps, and store remain
unchanged. All process controls use a pinned local test binary, never real gh,
credentials, a provider, or a remote request.

## Criteria written before controls

1. Healthy stdout/stderr, including exactly 1 MiB, are preserved byte-for-byte.
   A real local child writing more than the limit to either stream must fail
   with a typed size refusal and expose no partial result. The old delegated
   executor must fail this control through actual output, not a compile error.
2. A child that exceeds the limit and then waits is stopped at the output
   boundary, rather than waiting for its eventual normal exit. Parent
   cancellation and an earlier parent deadline must also stop the owned child
   and return a cancellation/deadline error, not resource-unavailable evidence.
   Treatment mode is recorded by the child in a temporary witness file.
3. Ordinary nonzero exits within the limit retain the existing exit-code
   contract. A size refusal at the exact final Issue GET, including wrapped
   size errors, must produce a generic, zero-preview refusal, never
   `read_unavailable`/`deletion_or_access_unknown`. Existing valid unavailable
   and closure controls must keep their meanings.
4. Only the read-only Mission poll uses the new executor. Its requests remain
   the existing exact github.com GETs; no source, stamp, state, or remote write
   is added. The mutation executor's bytes remain unchanged.
5. The proposed per-stream capture cap is 1 MiB. Each read subprocess gets at
   most 30 seconds under a child context (a shorter caller deadline wins), with
   a 2-second pipe-drain allowance. These are controller budgets, not hard
   kernel scheduling guarantees or whole-process-tree cleanup certification.
   Local controls test these policies with short injected budgets; no 30-second
   sleep or live network test is required. A child exiting while a short-lived
   local descendant holds its output pipe must return a drain refusal before
   caller expiry; that descendant is allowed to exit naturally and observed
   through its own temporary completion witness, not claimed killed by gh cleanup.
   Test both successful and nonzero parent exits: Go's `Cmd.Wait` can suppress
   `ErrWaitDelay` behind a nonzero process status, so status alone must not
   certify complete capture or turn drain uncertainty into `read_unavailable`.
6. Retain actual negative/control logs and report each criterion separately.
   Restored package/race checks, full CLI and e2e suites, vet/build and normal
   hooks must pass before normal landing. Hooks use installation DRYRUN; no
   installation, restart, push, or provider request is authorized by this unit.

## Claim boundary

This unit supports the polling/gate portions of original Tasks 5/6; it does
not complete either original task or Mission 617. It bounds bytes retained by
this executor, not gh's own memory, total batch duration, filesystem/kernel
latency, or arbitrary detached descendants. Existing live/private-repository,
auth, concurrency, and bespoke-sync retirement evidence remains separate.

## Actual verdict

The initial delegate compiled and ran the real local test child. All four
healthy/exact-limit/nonzero-exit controls passed, while both cap+1 stream
controls failed: 1,048,577 bytes were returned without an error. Direct and
wrapped size refusals at the exact final GET also failed their semantic guard,
becoming `read_unavailable`. The baseline exited 1, not a compiler failure.

Independent source review then identified Go's suppressed-drain-error edge.
The added process control reproduced it: the successful parent correctly
refused, but the parent exiting 7 returned 19 partial bytes and no executor
error while its descendant retained the output pipe. That run exited 1.
The correction uses separately owned output pipes and bounded capture
goroutines; drain completion is checked independently of process status.
Closing those read descriptors does not signal a descendant.

An additional compiled omission control removed only the reader's new
incomplete-capture priority. Both direct/wrapped controls then failed with
the unwanted unavailable label. Restoring that exact branch restored green.
All three authentic negatives remain in private logs; none is relabeled PASS.

- C1 PASS: actual child modes prove healthy/exact-limit bytes, ordinary exit 7,
  and cap+1 refusal for stdout and stderr without partial results.
- C2 PASS: the overflowing-and-waiting child is refused before caller expiry;
  injected 500 ms budgets and witnessed parent cancellation discriminate the
  deadline/cancellation paths.
- C3 PASS: direct/wrapped cap and incomplete-capture refusals remain generic,
  sanitized and zero-preview; existing closure and valid unavailable controls
  pass with unchanged source/baseline checks.
- C4 PASS: only the poll handler selects the new executor;
  the shared mutation executor, reconciliation and stamp-owner files remain
  byte-identical. Existing exact GET/no-write controls pass, as do the full
  unfiltered CLI (52.917 seconds) and e2e (108.902 seconds) suites.
- C5 PASS FOR CONTROLLER POLICY: defaults remain 1 MiB per stream, 30 seconds
  per child and 2 seconds for drain. Short injected controls exercise healthy
  and nonzero inherited-pipe parents. Their descendants reach a completion
  witness; that is not independent whole-process-tree release certification.
- C6 LOCAL VERIFICATION PASS: corrected package checks and final full-package
  race checks (11.539 seconds) pass. Corrected repository-wide uncached Go
  tests report 8,915 PASS, 20 SKIP and zero FAIL across 135 passing packages.
  Full CLI/e2e and serial vet/build pass. Normal hooks and immediate landing
  remain required; their actual receipt and landed SHA will be reported on
  the scoped Commandem board rather than inferred from these local gates.

Private retained logs are `/private/tmp/commandem-617-read-output-before.log`,
`commandem-617-read-output-drain-before.log`,
`commandem-617-read-output-incomplete-omission.log`,
`commandem-617-read-output-package-2.log`, and
`commandem-617-read-output-race-2.log` in the same directory.

### Acceptance invocation correction

The first repository-wide command incorrectly let its private-log `umask 077`
reach the test process. `TestLocalToolEditPromptsAndSavesSharedGrant` creates a
fixture with mode 0640 and checks that editing preserves that mode; under 077
the fixture was already 0600 at creation and the unchanged test failed with
`mode changed to 600`. The same unchanged test under ordinary `umask 022`
passed (0.060 seconds). Neither product code nor its assertion was changed.
The first full-run failure is retained, not counted as passing. The corrected
invocation kept the log private in the outer shell and set only the test
child's mask to 022 before the fresh full run.

The completed first run had 8,912 PASS, 20 SKIP and three FAIL. The other two
failures were the same invocation mechanism: `TestWriteAtomicCreatesFile`
expected its created directory to be 0755 rather than 0700, and
`TestWebDAVManagedFilesPublicTemporarySidecarRefusesBeforeHTTP` deliberately
creates a public 0644 negative fixture that 077 silently made private 0600.
Both unchanged controls pass under 022 (0.018 and 0.029 seconds respectively).
No adapter failure was repaired or excluded; all three original failures
remain in `commandem-617-read-output-all.jsonl`. The focused mask controls are
saved in `commandem-617-read-output-mask-control.log` and
`commandem-617-read-output-mask-controls-2.log`.

The corrected full run exited 0 with 8,915 PASS, 20 SKIP and zero FAIL. Its
complete JSON log is `/private/tmp/commandem-617-read-output-all-2.jsonl`,
SHA256 `b599d6c79e55f87c64aa37aaed0e06ed1f055891990199010b3c65e7c228fb5c`.
Full CLI/e2e and serial vet/build logs use the same private prefix with
`-cli.log`, `-e2e.log`, `-vet.log` and `-build.log` suffixes. Verification ran
against the owned source based on `5af6f86d`; normal landing may rebase over
disjoint peer work, without claiming these tests exercised that later tree.

This verifies the local read boundary and error routing, not live GitHub
availability, account authorization, gh memory, physical UI responsiveness,
total poll-batch time, or arbitrary descendant lifetimes. Original Tasks 5/6
and Mission 617 remain open.
