# Mission 571: a tier-routing restart drops the un-flushed live buffer

Status: mechanism PROVEN from source + a live incident's logs. Fix not yet
applied (quota-constrained handoff, 2026-09-29). Owner: chat lane (Claude);
implementable by anyone following this doc.

## Trigger

2026-09-29, ~06:37 local: the owner sent a one-word reply ("Both") to a long
assistant analysis in the Commandem app's own chat pane (session
`a7ecfd87-eb58-433c-b42b-ac4275874978` -- the live Commandem project chat).
The analysis message vanished from the visible transcript; the owner's reply
was still shown. `commandem roadmap` mission 571 was already open for this
exact symptom class ("Chat pane double-restart after relaunch shrinks the
visible transcript"), root-caused twice before (2b63e56a: REPLACE-vs-MERGE;
e7086411/4f7dc0aa: send-during-routing races) but still marked "why the pane
restarted in-process at 23:46Z -- the next occurrence will name its call
site" as open.

## Evidence

**1. No data loss on disk.** The raw session transcript
(`~/.claude/projects/-Users-scarcrux-Code-Commandem/a7ecfd87-....jsonl`)
contains the full 4,844-character analysis message intact, immediately
preceding the owner's "Both" turn (`parentUuid` chain confirms adjacency).
So the claude session itself was never missing the turn -- this is a
Commandem-side DISPLAY/reconcile bug, matching the mission's own note
("Underlying claude session history is intact server-side; this is the
app's displayed/cached transcript").

**2. The exact restart, named by its own instrumentation.**
`~/Library/Application Support/commandem/chat_events.log`:

```
2026-09-29T06:37:41Z  KEPT-ACROSS-RESTART Commandem resume=a7ecfd87-... msgs=92  via=CommandemMenuBar/CommandemChat.swift:2298
2026-09-29T06:37:42Z  KEPT-ON-CONTINUE   Commandem shown=165 replay=3            via=CommandemMenuBar/CommandemChat.swift:2298
```

`via=CommandemChat.swift:2298` is inside `routeTierTurn`'s restart branch --
the tier router (mission 552/roles) demoting a one-word reply to a cheaper
"worker" model mid-session, which requires a real process restart because
the target model differs from the session's current one. This is a
DIFFERENT call site than the two previously-fixed restarts (2b63e56a's
plain continue path; the `ChatComposerViews.swift:1150` mode/account-switch
path, which is a separate restart flow entirely).

**3. The arithmetic doesn't close, which is the tell.** `msgs=92` was the
preload snapshot at restart; `replay=3` is what the freshly `--resume`d CLI
streamed back; `shown=165` is where the pane settled. 92 + 3 does not
approach 165 -- something added ~70 more rows AFTER the KEPT-ON-CONTINUE
line already logged its verdict. That is consistent with the session
actually having more like ~160+ live rows at restart time, of which the
preload snapshot only captured 92: roughly 70 rows -- almost certainly
including the tail of the just-streamed analysis message -- were not yet in
`messages` when the preload was taken, and were only recovered afterward
because a later replay/flush independently pushed the count back up. The
DISPLAYED transcript at the moment right after the restart is what the
owner's screenshot showed: the final analysis missing, "Both" present.

## Mechanism (proven from source, not inferred)

`routeTierTurn`'s restart branch (`CommandemChat.swift`, the code following
the `guard resume != nil || self.messages.isEmpty else` block) does:

```swift
self.pendingResend = draft
...
self.evidenceStopReason = "restart"
self.stop()
let restartGeneration = self.generation
try? await Task.sleep(nanoseconds: 300_000_000)
guard self.generation == restartGeneration else { return }
self.start(commandemPath: path, project: args.project, mode: args.mode,
           resume: resume, model: target.model, ...)
```

`self.stop()` is called directly. Compare `send()`, which begins every turn
with:

```swift
commitLive()  // ordering: buffered live rows land before this path reads/mutates messages
```

`commitLive()` is the ONLY thing that folds `liveBuf` (the buffer holding
rows from an in-flight/just-finished stream that haven't yet been appended
to `messages`) into `messages`:

```swift
private func commitLive() {
    guard !liveBuf.isEmpty else { return }
    messages.append(contentsOf: liveBuf)
    liveBuf.removeAll()
    boundMessages()
}
```

`start()` calls `prepareTranscriptForStart`, which takes the
`keepAcrossRestart` preload snapshot from `messages` (never from `liveBuf`)
and then unconditionally clears the replay buffers, by design, to prevent a
STALE replay from leaking into the new session:

```swift
// Reset the replay buffers on EVERY (re)start, kept or cleared (torn
// replay protection): a stop() mid-replay leaves rows in historyBuffer/
// liveBuf that a later flush would materialize into the NEW session.
historyBuffer.removeAll()
liveBuf.removeAll()
```

**The gap: `routeTierTurn`'s restart path never calls `commitLive()` before
`stop()`.** If a message is still sitting in `liveBuf` at the instant
`routeTierTurn` decides to restart (the exact race a one-word demoted reply
creates: the previous turn's stream can still be settling into `liveBuf`
when the demotion decision and its 300ms-later `stop()`/`start()` fire),
that content is silently discarded by `liveBuf.removeAll()` -- it was never
in `messages`, so it was never in the `keepAcrossRestart` preload, and it is
gone from the visible transcript for good (until/unless a later historical
replay happens to reintroduce it, which is the likely source of the
92->165 jump: a delayed flush from the OLD, now-dead process's read loop
landing after the restart already completed, itself a second, adjacent bug
-- see "Open questions" below).

This is the same CLASS of bug `send()`'s `commitLive()` call already guards
against for the ordinary turn path, and the same class the 2026-09-26
`continuingLiveSession` fix (2b63e56a) guards against for REPLAY handling --
but `routeTierTurn`'s restart is a THIRD path that reaches `stop()`/`start()`
without going through either guard.

## Proposed fix

One call, at the start of `routeTierTurn`'s restart branch, before
`self.stop()`:

```swift
self.pendingResend = draft
self.pendingResendRoadmapRef = roadmapRef
self.pendingTierResend = true
self.pendingTierWire = wire
self.pendingImages = images
self.commitLive()  // <-- NEW: fold any not-yet-committed stream into
                    //     `messages` before stop()/start() wipes liveBuf,
                    //     mirroring send()'s existing ordering guarantee.
self.noteTurnQueued(self.turnEvidenceCarry, outcome: "tier_route", transition: true)
self.evidenceStopReason = "restart"
self.stop()
```

`commitLive()` is already `private` and already safe to call re-entrantly
(it no-ops when `liveBuf` is empty), so this is a minimal, low-risk change
confined to the one call site named by the instrumentation.

**Second candidate, needs its own investigation, NOT bundled into this
fix:** the 92->165 late arrival suggests a stale read-loop flush from the
just-`stop()`ped process landing after the new session's `KEPT-ON-CONTINUE`
already settled -- structurally the same class `discardLateHistoricalReplay`
guards against for the plain-continue path, but `routeTierTurn`'s restart
may not arm `continuingLiveSession`/`discardLateHistoricalReplay` the same
way (it goes through the general `keepAcrossRestart` branch of
`prepareTranscriptForStart`, which DOES set `continuingLiveSession` when
`resume == priorSID`, so it likely already inherits the existing guard --
this needs to be CONFIRMED by the reproduction test below, not assumed).

## Reproduction test (spec, mirrors existing patterns in
`ChatContinueRestartTests` / `ChatLateHistoricalReplayTests`)

Add to `ChatContinueRestartTests.swift` (or a new
`ChatTierRouteRestartTests.swift`):

```swift
func testALiveBufferedMessageSurvivesATierRoutingRestart() {
    let c = CommandemChat()
    c.testSetMessages(rows(50, "live"))
    c.setSessionIDForTesting("sess-live")
    c.testPrepareForStart(resume: "sess-live", fork: false)
    // Simulate: the final assistant reply has streamed into liveBuf but the
    // turn has not yet naturally committed it (the exact race a demoted
    // reply's restart creates).
    c.testAppendToLiveBuffer(ChatMessage(role: "assistant", text: "the analysis"))
    // Drive the SAME restart routeTierTurn performs: stop() then start()
    // resuming the same session, without an intervening commitLive() call
    // from the caller (this is what the fix must supply internally).
    c.testSimulateTierRouteRestart(resumeSessionID: "sess-live")
    XCTAssertTrue(c.messages.contains { $0.text == "the analysis" },
                  "a message mid-flush when a tier-routing restart fires must not be silently dropped")
}
```

This needs two small test-only seams added to `CommandemChat` (both trivial,
`#if DEBUG` or a testing extension, matching `testAppendHistorical` /
`testSetMessages` already present):

- `testAppendToLiveBuffer(_:)` -- appends directly to `liveBuf` without
  going through `commitLive()`, to construct the exact pre-restart state.
- `testSimulateTierRouteRestart(resumeSessionID:)` -- calls the SAME
  `stop()` -> sleep -> `start()` sequence `routeTierTurn`'s restart branch
  uses (factor that sequence into a small private helper both call, so the
  test exercises the real path rather than a parallel reimplementation).

Expected: RED on current code (the message is in `liveBuf`, gets wiped by
`prepareTranscriptForStart`'s `liveBuf.removeAll()`, never reaches
`messages`). GREEN once `commitLive()` is added before `stop()` in
`routeTierTurn`.

## Verification plan for whoever implements this

1. Add the two test seams + the reproduction test; confirm RED on
   unmodified `main`.
2. Add the one-line `commitLive()` call; confirm GREEN.
3. Re-run the existing `ChatContinueRestartTests` and
   `ChatLateHistoricalReplayTests` suites unmodified -- this fix must not
   change their behavior (it only affects the tier-routing restart path,
   which those tests don't exercise).
4. Full `swift test` for the menubar package (regression floor).
5. If the 92->165 late-arrival gap reproduces independently in the new
   test (i.e., GREEN on the fix above still shows a LATE duplicate/second
   copy arriving), open a second, narrower finding rather than folding it
   into this fix -- see "Second candidate" above.

## Coordination note

Filed by Claude (chat lane) at 98% weekly quota with the reset at
2026-09-29T19:00Z (Tue 15:00 America/New_York); handed off via the board
for Codex or a later session to implement. `CommandemChat.swift` is the
only file this touches; no other in-flight work in this repo overlaps it
as of this writing (checked `commandem workbench ls Commandem`).
