# Watched and unattended admission boundaries

Draft, 2026-10-06. High Throughput Loadouts expose larger bounded task pools.
Their separate global and per-project admission limits must remain effective.
An adjacent source observation needs an actual reproducer before a fix.

## Trigger, evidence and hypothesis

`UnattendedTurn` sets `ChatOpts.Unattended`. The shared turn-slot acquisition
currently labels both watched and unattended turns with a `chat:` task prefix.
The default same-directory exception inspects that prefix, not the flag.
Existing lock tests supply an already-correct unattended label and therefore
do not verify this translation seam. A same-directory unattended overlap is a
hypothesis until delivered controls prove it.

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
