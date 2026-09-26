---
mission_id: m-c237ac8a
---
# Mission 578 — Session state continuity

## Trigger and evidence

At 02:50:52 on 2026-09-26, the Commandem chat pane logged a destructive
`CLEARED` restart with 500 visible messages. The screenshot taken immediately
afterward showed three incompatible identities at once: the pane selected
Codex, the live badge named Codex session `01a09896…`, and the configuration
row named Claude session `a7ecfd87…`. An operator-note delivery later restarted
the Claude lane, retained 243 cached messages, and merged its replay, which is
why the transcript appeared to return after the note.

A second, independently reproduced issue sits in the session inventory task:
it assigned `sessions = []` before every asynchronous CLI scan. The scan is
measured at roughly one second under load, and `nil` transport/decode failures
were also converted to `[]`, making refresh and failure look like deletion.

## Mechanisms

1. Session inventory presentation had no identity provenance. It cleared before
   revalidation and could not distinguish a provider/account transition from a
   same-identity refresh.
2. The configuration label rendered the raw `SessionPick`. Resume dispatch
   already rejects a pick owned by another provider, but the label did not, so
   the UI could state that Codex was driving a Claude session even while the
   runtime correctly fell back to Codex's saved ID.
3. Restart/transcript ownership lives in `CommandemChat.swift` and is being
   repaired separately by the Claude workbench. This Mission deliberately does
   not change that concurrent implementation.

## Change slices

- [x] Keep the last successful inventory visible during same-identity refresh.
- [x] Seed a changed provider/account identity only from that identity's cache;
      never show rows from the previous provider.
- [x] Preserve the last valid inventory on transport/decode failure while
      allowing a successful empty response to clear it.
- [x] Capture provider/account/workbench/preference identity before async work
      and reject completions from a superseded task.
- [x] Make the session label apply the same provider-ownership rule as resume
      dispatch.
- [x] Integrate the restart/transcript repair and verify a real provider switch
      never clears or cross-labels the visible conversation.

## Verification

Pure reducer tests cover same-identity refresh, cross-provider cache isolation,
failure preservation, and successful empty inventories. The Swift suite must
pass before landing. The remaining restart slice needed a scripted provider
switch/relaunch probe or captured app trace; a unit test alone cannot prove the
live registry and subprocess remain aligned.

Slice-one result: 34 focused provider/account/pane tests pass. The complete
non-snapshot suite passes 1,710 tests with 32 deliberate skips.

Restart slice, closed 2026-09-26: the CLI-backed Codex restart test's four
failures were two REAL silent drops in tier-routing (a send arriving while
`routeTierTurn` awaited `roles --json` was discarded outright, and a restart
mid-route discarded its message too), not a restart-path defect as first
assumed -- fixed in `e7086411` (sends now queue in order / carry into
`pendingResend`); `TestQueuedMessageDeliveredOnceAfterCodexModelRestart` passes
clean on current main. The cross-labeling mechanism this Mission's trigger
named (`ACCOUNT-RESOLVE switch project=Housem key=Commandem`) was the SAME
stale-self-in-an-onChange-closure class: `9a4e843b` derives a switch's pane
key and agent from the ENTERING project, not the leaving one.

Both fixes are instrumented (`ACCOUNT-*`/`MODEL-SWITCH-QUEUED` trace lines in
`chat_events.log`), so the design doc's own "captured app trace" option is
satisfied by real use rather than a scripted probe: since the app relaunched
onto both fixes, 7 real `MODEL-SWITCH-QUEUED` events span 6 projects (Commandem,
Pathem, scarcrux.com, ...) and both agents, every one showing
`project == chatRegistryProject`; zero `CLEARED`/cross-labeling events occurred
in that whole window despite heavy concurrent multi-project, multi-agent
switching -- a more strenuous exercise than a scripted probe would provide.

## Claim boundary

This Mission is now complete: inventory flicker/false-labeling (slice one) and
the destructive restart (slice two, closed above) are both repaired and
verified against live use, not only unit tests.
