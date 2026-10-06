# Watched and unattended admission boundaries

2026-10-06. High Throughput Loadouts expose larger bounded task pools.
Their separate global and per-project admission limits must remain effective.
This record preserves the pre-run criteria, observed failure and narrow fix.

## Trigger, evidence and hypothesis

`UnattendedTurn` sets `ChatOpts.Unattended`. The shared turn-slot acquisition
originally labeled both watched and unattended turns with a `chat:` task prefix.
The default same-directory exception inspects that prefix, not the flag.
Existing lock tests supply an already-correct unattended label and therefore
do not verify this translation seam. The initial hypothesis required delivered
controls before intervention; the result below establishes that mechanism.

## Instrument before intervention

Use the real watched turn and `UnattendedTurn` paths with fake Codex/Gemini
adapters. Their only child is a pipe-held shell running builtins. Provider/tool
binaries are tripwires, no dotenv is loaded, state/receipts/provider homes are
fixture-owned, and system HOME remains unchanged. Record actual child starts,
the held admission ledger, delivered unattended markers and terminal drain.

Written pre-run acceptance:

- The deliberate tripwire must exit 97 and write its synthetic sentinel.
- A real watched child stays pending until pipe release, then drains cleanly.
- Two watched turns may coexist under the default same-directory exception.
- Unattended turns in distinct directories may coexist under default limits.
- An explicit per-project limit of one blocks a second same-directory child
  with the typed non-global busy cause before it starts.
- An explicit global limit of one blocks a second distinct-directory child
  with the typed global busy cause before it starts.
- Every started child proves its watched/unattended marker; unattended native
  mode remains the existing value. No application path invokes a tripwire.
- Only after these healthy controls pass, probe same-directory unattended pairs
  and both mixed orderings. A second start, two held ledger entries, correct
  delivery and clean drain convict overlap. A timeout, privacy refusal, compile
  error or cleanup failure invalidates the instrument, not the product boundary.

Keep both turns held through each verdict: the existing same-PID/directory
release removes matching holders together. Final empty ledger proves collective
fixture drain, not independent holder retirement.

## Conditional delivery

If the instrument convicts the classification seam, change only the shared
turn-slot task classification. Preserve watched coexistence, explicit per-
project/global limits, account identity and existing retry/release semantics.
Do not rewrite the lock policy, enlarge limits or touch chat lifecycle,
continuity, provider mapping, experiments or installed tools.

Retain the original failure, promote the unchanged controls to regression
coverage, run focused/race and full Go/e2e/vet/platform checks, and independently
review exact files before normal commit/land. Any source edit requires its
own published non-overlapping partition. If controls refute the hypothesis,
record that result and do not invent a production change.

This is local product-boundary testing, not a provider benchmark or experiment.
It establishes only the exercised fake-adapter paths. A source acceptance is
not an installed CLI, measured Swarm throughput or provider authorization.

## Observed verdict and narrow correction

The original-source instrument passed all six positive controls. Each of the
three default same-directory probes then started its second child while the
first was held: unattended/unattended and both watched/unattended orderings.
The real child-start callback, two-entry ledger, delivered markers and terminal
drain agreed. All three contract assertions failed, rather than timing out.

The first diagnostic also exposed a fixture defect: the explicitly pinned
privacy receipt directory had not been created, so its lock emitted warnings.
Those results were retained. Creating that directory before the same tests
was the only instrumentation correction. The warning-free original-source
repeat passed six positives in 2.115 seconds and reproduced the three failures
in the nine-case run (2.241 seconds). No provider tripwire, timeout, privacy
refusal or cleanup failure occurred in that repeat.

Changing only the turn-slot prefix to `unattended:` when `ChatOpts.Unattended`
is true made the unchanged nine-case instrument pass in 7.840 seconds. Watched
turns still use `chat:`; account suffixes, lock limits, retry timing and release
semantics are unchanged. The longer run reflects the existing bounded retry
before project-busy refusals, not measured throughput.

This proves the shared fake Codex/Gemini turn boundary, not real-provider
authentication, model quality, sandbox behavior or system-wide performance.
Existing running holders written as `chat:` by an older binary cannot be
retroactively classified. No mixed-version migration is claimed: let those
turns drain before a coordinated CLI refresh. Claude's separate legacy turn
path is outside this change. The existing retry notice still calls a blocked
project holder a previous "chat turn"; this wording is not repaired here.

Repository account/planning regressions, race/full Go/platform checks and
normal source acceptance are required separately. A passing private diagnostic
alone does not close certification or deploy the fix.

The promoted repository fixture additionally creates its support directory
before the first acquisition. Review found that the old fixture's first,
uncontested acquisition could use the existing silent lock-open fallback.
That does not explain the three contested failures: the first write and
held-child/ledger witness had already created the parent before each second
acquisition. No first-acquisition serialization was claimed for those runs.
The final promoted fixture against the exact original source again passed six
positive controls and failed exactly the three overlap assertions in 2.626
seconds, without warnings or invalid-instrument results.

Additional repository coverage uses the actual admission seam for named
account labels, watched coexistence and explicit project/global limits, with
typed local-busy versus synthetic-quota discrimination. Actual planning and
account-bound headless APIs prove the child marker, selected fixture provider
home and `plan` versus `acceptEdits` mode. These account arguments are already-
resolved synthetic metadata; account lookup and credentials are not tested.

## Final source verification

The frozen regression files and existing admission/turn controls passed race
testing: 22 top-level tests, including all eight new Swarm test families, in
44.441 seconds. The uncached full Go suite passed 133 packages; the agents
package took 55.563 seconds and real CLI/e2e coverage took 48.740 seconds.
`go vet` and Darwin arm64/Linux amd64 CLI builds also passed. The Linux build
is compilation evidence, not a Linux runtime test. Independent full-file
source/test reviews found no blocker.

Normal hooks passed and the source landed as `f27b0b83` after rebasing over an
independent native-only gesture commit. All four frozen Go/test file hashes
were unchanged. Mission 670 records the exact accepted SHA and closes only
this bounded classification repair. No installer ran; the installed CLI
remains unchanged.
