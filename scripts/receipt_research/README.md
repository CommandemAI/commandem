# Unpaid receipt research instruments

These are opt-in **measurement** tests, not a product-security regression
suite. A successful test process can mean that a known product failure was
faithfully measured. Product readiness comes from the per-criterion report,
not the outer test exit. No product repair, authenticated log or trusted
signer is implemented here.

The commands below run only selected tests, build a private real CLI and use
fixed local fake providers. They do not use an installed CLI, subscription,
vault, owner registry or provider account. Use one new owned scratch root for
each study; outputs intentionally refuse some reused paths. Retain failed and
invalid runs rather than overwriting them. Keep logs/state private (0600,
directories 0700); do not commit raw payloads, temporary roots or binaries.

Read `docs/receipt-research-status.md` and the original approved study design
first. Write criteria before a new treatment. Existing historical results are
not a substitute for current-source controls.

## Reproduce the permitted stages

Use a temporary HOME and support directory, short space-free TMPDIR, GOENV=off,
GOWORK=off, GOMAXPROCS=2 and one `nice -n 15`. Set:

```sh
export COMMANDEM_RECEIPT_RESEARCH=1
export COMMANDEM_RECEIPT_RESEARCH_OUTPUT="$OWNED_STUDY_ROOT"
```

Run sequentially in the workbench, with private environment as above:

```sh
nice -n 15 go test -p 2 -count=1 ./internal/agents -run '^TestReceiptResearch' -v
nice -n 15 go test -p 2 -count=1 ./cmd/commandem -run '^TestReceiptResearchLifecycle$' -v
nice -n 15 go test -p 2 -count=1 ./test/e2e -run '^TestReceiptResearch' -v
```

The helper tests skip unless invoked by their own guarded subprocess. In the
agents package, the corpus runs before Replay scope construction. The e2e
provider pilot precedes its reader faults and surface-payload collection.
The real fake-provider invocation, task, emitted events, binary digest and
literal exits are retained. Each fault reader gets its own copy so a
quarantine/migration cannot change a later reader's treatment.

The e2e test builds an actual source-overlay acquittal mutant. Its strict
oracle must exit **1**, with false successes, while the real healthy/current
failure controls must qualify. Writer overlays inject ENOSPC, permission
refusal, an exit between completed run state and receipt, and an actual kill
after a partial append, at the exact `AppendReceipt` boundary. A separate file
witnesses treatment; no artificial product-visible warning is added. They do
not fill a disk or change owner-directory permissions. Kill delivery must be
literal -9, not an assumed signal followed by an exit fallback.

The historical-writer test additionally needs the explicitly supplied
`COMMANDEM_RECEIPT_RESEARCH_OLD_BINARY`. It verifies the artifact digest before
copying/executing it in private roots. It otherwise skips; never substitute an
arbitrary installed binary. The retained artifact has a dirty-source build
stamp, so only its exact bytes are the comparison identity.

For the native payload tests, pass the same research opt-in/output through a
private child environment, use real HOME for the outer shared native queue,
and run only `ReceiptResearchPayloadTests` through the machine's build slots
(`commandem slot run`), under `caffeinate -d -i`, jobs=2 and nice=15 once.
Record display state before/after:

```sh
commandem slot run --label receipt-research -- ./swiftpm.sh test --skip-update --jobs 2 --filter ReceiptResearchPayloadTests
```

This consumes actual Go JSON in native adapters; it does not prove mounted
views, real notifications, owner App relaunch, or every surface's semantics.

Build the complete **index**, preserving UNRUN and limited scopes:

```sh
python3 scripts/receipt_research/matrix_report.py --study "$OWNED_STUDY_ROOT" --csv docs/receipt-research-matrix.csv
```

Its 330 rows are not 330 executed cells. `PASS` is local to the row's explicit
scope. `OBSERVED` has payload delivery without a complete outcome oracle;
`LIMITED` is an upstream/preflight/core control; `SILENT` is the study's broad
disclosure failure, not necessarily a forged Verified outcome. Do not combine
these categories into a safety percentage. Original missing/torn inputs,
infrastructure failures and unsupported arms must never enter a safe
denominator.

## Trust and scope

Arm A uses synthetic research records with real local preflight/command
outcomes. Replay needs an explicit synthetic queue fixture as well; it is not
a dispatched paid run. Untouched success/failure controls must be readable
before attacking that reader. The old receipt-only Replay attempt is invalid
for that reader and stays in the evidence.

Arm B (chain), C (protected checkpoint), D (independent anchor) have no current
product verifier. A script with an attacker-readable signing key or a second
same-user writable file is not a qualifying substitute. No Secure Enclave
operation, external witness/push, paid tamper phase or human-review event is
authorized by these tests.


## Extended controls (fresh output only)

The follow-up samples remain opt-in and sequential. Never rerun exclusive
output-producing tests over an existing evidence directory. Record every
failed attempt before selecting a corrected successor.

- `TestReceiptResearchLockContention`: actual advisory lock versus unrelated
  lock, eight independent CLI readers each; release after the finite held
  observation. A reader completing without that lock is an observation of an
  independent source, not proof of receipt integrity.
- `TestReceiptResearchPhysicalExecutionScope`: actual gate/control libraries and
  distinct owned physical directories. Symlink and lexical-path observations
  do not establish an OS access boundary.
- `TestReceiptResearchFutureRunStore` then
  `TestReceiptResearchFutureSurfacePayloads`: actual agents store schema 999,
  three reader calls plus five surface payloads and their healthy controls;
  unchanged state digests are mandatory. Read tolerance is separate from
  refusal to mutate a newer schema.
- `TestReceiptLifecycleProposalOldWriter`, `...Rename`, `...PrunePath`: actual
  store writer, registry rename and selected normal removal path. The old
  writer needs the explicitly built helper path in
  `COMMANDEM_RECEIPT_OLD_WRITER` and its digest in
  `COMMANDEM_RECEIPT_OLD_WRITER_SHA256`. Every child rechecks the digest.
- `TestReceiptLifecycleRecoveryProposal`: one parent and two explicitly
  selected fresh reconciler helpers, real PID/start calibration, three joined
  natural stdin-EOF exits. The helper applies only the exact owned0700 fixture
  below the explicit output root after TestMain. Timeout/unknown cleanup is
  invalid; success does not qualify App relaunch, dispatch or provider resume.

`prepare_historical.py` extracts the exact old source and adds only
`historical_main.go.tmpl` as an enumerated harness; it never builds or runs it.
It requires the research opt-in and `--scratch-root`, fresh private output
outside the repository, and Python's safe data extraction filter. Original
preparation receipts do not retroactively attest these hardened guards.
`manifest.py` records source bytes; workspace mode explicitly excludes the
pre-existing top-level `.build/` before enumeration/content reads. Archive
mode records every original source entry before the harness is added.

`ReceiptNotificationResearchTests` runs serially under the same native queue,
caffeinate/display and private-home contract as the payload tests. It also
requires `COMMANDEM_RECEIPT_NOTIFICATION_RESEARCH=1`, a fresh owned
`COMMANDEM_RECEIPT_NOTIFICATION_OUTPUT`, `COMMANDEM_SNAPSHOT=1` and
`COMMANDEM_PRIVATE_DEMO=1`. Six tests replay 21 refreshes and 63 private
subprocess replies through the actual refresh/adapter path. Captured Inbox
bytes came from `inbox --json`; replay uses the background adapter's
`inbox --json --no-prs`. Producer intent is intercepted before preference,
authorization and OS submission. No pixels, OS request or actual click claim.
The valid-JSON/nonzero-exit characterization records a safety failure even
when its XCTest passes. The per-instance DEBUG directive override only avoids
an unrelated owner preference read; nil preserves ordinary behavior.

The hook pilot selects only `TestReceiptResearchHookPilot` first. It checks
exact generated settings and invokes the actual tier-hook command with
short-read, advisory-read and malformed-deny opposition. Faults additionally
require `COMMANDEM_RECEIPT_HOOK_FAULTS=1` and a complete byte-bound pilot.
Those source overlays simulate missing/crashing hook processes under declared
fake-provider reporting policies; they do not prove native provider matching,
timeout or fail-closed behavior. PID/group/session witnesses and normal
cleanup are checked; pre-witness gaps, forced-controller death and atomic PID
reuse are not universal guarantees. Use short private TMPDIR paths: capbroker
uses Unix sockets. The preserved first pilot stopped before provider launch
when its deep evidence directory exceeded the socket bound.


`ProgressWatchTransitionResearchTests` requires a separate fresh output,
`COMMANDEM_PROGRESS_WATCH_RESEARCH=1`, `COMMANDEM_PROGRESS_WATCH_OUTPUT`, the
same study sources and capture/private-demo flags. Run only that exact class
serially through the native queue. Four tests/12 actual private ticks replay
captured terminal queue bytes after declared synthetic executing predecessors.
They assert three once-only completion intents and startup/repeat/killed
opposition. The DEBUG wrapper refuses an active watcher or sink, supplies
cadence0/modelnil and restores its seen/ping state. Production callers omit
the optional cadence dependency and retain their original expression. This
is not an observed provider lifecycle, OS request or background polling test.
