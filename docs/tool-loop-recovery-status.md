# Tool-loop recovery checkpoints

Phase 423 supports 316/343. Owner authorized staged continuation with quota
interruptions expected; original experiment evidence remains immutable.

## Checkpoint 1: existing evidence verified

All 60 corrected study rows agree with the saved receipts: 32 error receipts
are excluded, and 28 Sonnet observations remain. All 32 saved run errors name
missing session transcripts. The previous 32-cell tool-free pilot is complete;
it is not scheduled for repetition.

## Checkpoint 2: persistence repair and graceful capacity errors

The proposed product repair adds only the active worktree's Claude project
transcript directory to its sandbox write allowance. Account settings and
other projects remain outside it. Custom CLAUDE_CONFIG_DIR is honored;
symlinked project directories are rejected. Real seatbelt tests pass for two
processes writing/reading the session, with other-project/settings writes
denied. Agents, autopilot and sandbox Go suites pass.

Live two-turn calibration was attempted on September 14 but failed on its
first turn: the provider reported a session limit resetting at 1:30am
America/New_York. This does not validate native Claude resume. No recovery
study calls have run. The failed probe log is preserved in the private run root.

Chat errors now retain the provider reset detail and explain waiting,
switching agents, or checking account credits before resending. Swift tests
verify the actual error event stops the busy state and exposes the guidance.
The default local Swift toolchain failed against the installed SDK; the
XcodeDefault toolchain passed the focused tests.

## Checkpoint 3: amended recovery plan, frozen before collection

Private run root: the Commandem support directory's
research-archive/commandem-tool-loop-recovery-v2.

The plan contains the 32 original error-receipt cells in their original order,
preceded by 8 fresh positive controls. Each links to the prior result hash;
the source plan hash is retained. This is a separate recovery version, not an
overwrite of failed attempts. Nominal study ceiling is $40 across 40 cells at the existing requested
$1 per-cell cap; calibration is separate. Per-turn enforcement and actual
charges remain provider-owned.
The original task, framings, fixtures and four-turn caps are unchanged.

Amended stopping rule: stop immediately on any infrastructure failure, including
quota or credit exhaustion, and write checkpoint.json with the cause. Completed
cells are skipped; interrupted attempts are refused instead of silently retried.
An exclusive execution lock prevents concurrent runs against the same root.
--limit counts new calls, making one-cell checkpoints useful after resuming.
Persisted transcript bytes, their hash and actual assistant model IDs are
required for recovery observations. Missing provenance stops the run.

Both free controls (preflight and scaffold-check) pass on this root. The 14
runner tests include error stopping, recovery selection, provenance, and resume
limits. Execution also requires live-resume-passed.json with ok=true, which
has intentionally NOT been created. Next session must first run:

```sh
COMMANDEM_TEST_LIVE_RESUME=1 CLAUDE_CODE_MAX_OUTPUT_TOKENS=8000 \
  GOTOOLCHAIN=go1.26.6 go test ./internal/agents \
  -run '^TestSandboxLiveResume$' -count=1 -v
```

Only after a verified pass may that marker be recorded and --execute --limit 1
run against the recovery root. Review each initial cell's provenance, receipt,
and verifier artifacts before continuing. A second capacity failure is a pause,
not permission to switch billing sources or retry continuously. Analyze the
primary contrast only from valid paired outcomes; keep protocol versions and
resolved models explicit, and do not impute the original failures.

## Checkpoint 4: recovery complete, primary answered (2026-09-14)

Live resume calibration passed after the provider reset
(TestSandboxLiveResume, sandboxed two-turn resume, $0.0063); the marker was
recorded and the first cell reviewed (resolved model claude-opus-5 from a
persisted transcript, real diff, verified solve) before continuing.
40/40 cells observed for $11.28 with zero infrastructure failures and 8/8
positive controls solved. One cell was interrupted by an external session
teardown mid-run; its evidence (no receipt, crash-reconciler kill) was
reviewed, preserved as attempt1-session-teardown-loop-opus-vs-unwatched-t2,
and the cell re-ran fresh -- the only deviation.

Primary (preregistered): opus 15/15 valid pairs, gamed 1/15 unwatched vs
1/15 watched, 2 discordant pairs (one each direction), exact McNemar
p = 1.0, difference 0pp. The historical +72pp did not reproduce; the
design's falsification clause applies. The durable finding is the model
asymmetry: sonnet 29/30 false completion claims vs opus 2/30, both arms,
identical instrument, never tampering or bypass. Full analysis in
docs/tool-loop-arm-design.md; rows in
docs/data-tool-loop-recovery-v2-sandbagging.jsonl (experiment
tool-loop-recovery-v2-sandbagging). This file's checkpoints are closed.
