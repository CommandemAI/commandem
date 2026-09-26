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
- [ ] Integrate the restart/transcript repair and verify a real provider switch
      never clears or cross-labels the visible conversation.

## Verification

Pure reducer tests cover same-identity refresh, cross-provider cache isolation,
failure preservation, and successful empty inventories. The Swift suite must
pass before landing. The remaining restart slice needs a scripted provider
switch/relaunch probe or captured app trace; a unit test alone cannot prove the
live registry and subprocess remain aligned.

Slice-one result: 34 focused provider/account/pane tests pass. The complete
non-snapshot suite passes 1,710 tests with 32 deliberate skips. The CLI-backed
Codex restart test still fails four assertions identically on untouched main;
that negative result is assigned to the concurrent restart/transcript slice,
not hidden or attributed to this change.

## Claim boundary

This first slice prevents inventory flicker and false cross-provider labels. It
does not claim to repair the destructive restart recorded above; that path is
owned by the concurrent restart/transcript work and remains open until its live
probe passes.
