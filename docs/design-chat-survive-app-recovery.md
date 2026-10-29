---
mission_id: m-60289f3a
---

# Keeping a chat alive across a forced app recovery

Status, up front, so a reader never has to infer it from prose below:

| Layer | State |
|---|---|
| Go reconnect kernel (`internal/chattransport`) | **Landed, tested.** |
| CLI opt-in bridge (`commandem chat --transport unix-v1`) | **Landed, tested.** Off by default; ordinary `commandem chat` is unchanged. |
| Real-process proof that a live turn survives a forced owner kill | **Landed** (`TestChatTransportActualCLIOriginalSDKTurnSurvivesForcedOwnerLoss`). |
| Real-process proof that a second, *simultaneously live* owner is refused | **Landed in this lane** (`TestChatTransportSecondOwnerRefusedWhileFirstIsLive`, added below). |
| Real-process proof that a pending tool approval survives an owner swap | **Landed.** `TestChatTransportPendingApprovalSurvivesOwnerSwap` and its no-reconnect deny control close the earlier Go proof gap. |
| Swift app adoption (`CommandemChat`, `ChatProcessLedger`, `RenderWatch`) | **Wired behind a default-off preference.** Host/attach spawning, launch reservation, transport-aware reap exclusion and update-relaunch detach exist. This does not qualify forced-recovery survival: current zero-offset adoption conflicts with the attach bridge's ACK/pruning behavior. |
| Swift checkpoint actor/store (`ChatReconnectCheckpoint*.swift`) | Built in isolation, explicitly inactive; no transport or reducer wired to it. |

Current source/qualification correction, 2026-10-29: the historical sections
below describe the earlier Go/design lane and retain its original claims and
limits. Later lanes built the approval proof and default-off Swift wiring; the
Mission comments record those increments. A new real-process, fake-provider
sample now convicts the remaining ACK/cursor mismatch. See
[the recovery ACK boundary](design-chat-recovery-ack-boundary.md) for exact
opposed receipts and the dependency plan. Neither the two open parent tasks nor
the broad Mission is complete, and `commandem.chatTransportEnabled` stays off
by default. The old "not built" statements below are historical, not a claim
about the current source tree.

This document supersedes `docs/design-chat-proxy-adoption.md` and
`docs/design-chat-reconnect-checkpoint.md` as the entry point for Mission
`m-60289f3a`. Those two files are kept as the detailed, commit-by-commit
delivery record (they are long and were written incrementally across many
sessions); this one is the map. Read this first.

## Trigger

Owner decision, 2026-10-13: "Keep chats alive across a forced restart --
adopt on relaunch is the goal." The immediate cause was `RenderWatch.
recoverFromFreeze` running `pkill -f "commandem chat"` with no ownership
filter before its auto-restart -- a scope problem (fixed separately, see
`docs/design-chat-proxy-adoption.md`'s landed half: `ChatProcessLedger.
reapOwnChatProxies`, an exact owner-PID+start selector). Fixing *scope*
does not fix *survival*: even a perfectly scoped cleanup still ends every
one of this app's own live chats on a forced restart, because nothing
makes the proxy reachable by anything other than the pipes the dead app
held. That is this document's actual subject.

## What breaks today, precisely

Three real app-death paths end a live chat the same way, with the same
loss, because they all close the same file descriptors:

1. `RenderWatch.recoverFromFreeze` -- the app force-exits itself after a
   detected main-thread wedge, then relaunches.
2. `AppUpdateWatch`'s user-chosen "Relaunch to update."
3. An ordinary crash or `kill -9` of the app.

`CommandemChat.start()` (menubar/Sources/CommandemMenuBar/CommandemChat.
swift:2072-2181) spawns `commandem chat` with two anonymous `Pipe()`
objects as `standardInput`/`standardOutput`. These are OS pipes
(`pipe(2)`), reachable only through the file descriptors each process was
handed at `exec` time -- there is no path, name, or handle a *second*
process could use to reach them. When the app process exits, every FD it
held closes, including its end of both pipes. The Go proxy does not die
from that alone, but:

- Its next `read()` on stdin returns EOF (the write end the app held is
  now closed and nothing else holds a copy).
- Its next `write()` to stdout fails EPIPE/SIGPIPE (the read end the app
  held is closed).

And the proxy does not merely notice this -- it **acts** on it.
`classifyInput`'s EOF branch (internal/agents/chat.go) closes the
`claude` subprocess's own stdin on purpose ("closing turns on EOF lets
the sender drain then close claude's stdin for a clean exit" --
chat.go:2249's own doc comment). `ChatViaAgent`'s interactive EOF branch
(internal/agents/agentproxy.go:551-556) cancels an in-flight Codex/Gemini
turn via `cancelTurn()`. So an app crash does not leave an orphaned proxy
idly holding a live turn open for later -- today, both provider adapters
treat "my input closed" as "shut down," and reach past themselves into
the provider process too.

What is lost, concretely, on every one of the three paths above:

- **The live turn.** If `claude` (or codex/gemini) was mid-response, that
  response is abandoned; a relaunch replays from the on-disk transcript,
  which is a different thing from the turn finishing.
- **Any pending tool approval.** A chat gated with interactive approval
  (`commandem chat --approve`, the default for `default`/`acceptEdits`
  mode) can be sitting with a tool call blocked on a human decision at
  the exact moment the app dies. That decision state lives only in the
  dying proxy's in-memory `permGate` (internal/agents/chatperm.go) and in
  the hook subprocess currently blocked on it; nothing persists it.
- **Buffered events.** Any `ChatEvent`s already produced by `claude` but
  not yet rendered by the (now-dead) app are simply gone; they were never
  written anywhere but the closed pipe.

Nor does "just don't kill the orphan" fix this. `ChatProcessLedger.
reconcileOrphansFromPreviousLaunch` runs once at every launch, before any
chat exists, and SIGTERMs every ledger entry whose owner (the previous
app instance) is dead -- which, after a forced restart, it always is. So
even a proxy that survived `recoverFromFreeze` unkilled is killed one
line later, by a different mechanism built for the genuinely-unreachable
crash case. Today "orphan" and "unreachable" are the same thing, because
the pipes are the only path to the proxy and they die with the app.
Fixing this requires making the proxy reachable by *something other than
the pipes the dead app used to hold* -- which is exactly what shipped.

## Mechanism: a detachable reconnect kernel, additive to stdio

**Rejected alternative: resume-after-restart.** The new app instance
could, instead, just start a fresh `commandem chat --resume <session-id>`
after the old proxy is confirmed dead. This was rejected for three
reasons, the first of which is structural, not a matter of taste:

1. Claude's own `--resume` refuses to resume a session that a live
   process is still holding (`reference_claude_resume_live_session`).
   So this path only works *after* the old proxy (and the `claude` child
   it held) is confirmed dead -- which means the live turn and any
   buffered-but-undelivered events are already gone by construction.
   This is "replay quickly," not "survive."
2. A pending tool approval cannot survive this path at all: the
   `permGate` that was waiting for a decision dies with the old proxy,
   and the hook subprocess blocked on it is orphaned.
3. It is paid for out of the on-disk transcript, which the render-perf
   doctrine already treats as an expensive path worth avoiding for large
   sessions (the transcript-clamp work exists for exactly this reason).

**What was built instead, and has landed:** the proxy's own process
becomes a durable host that `recoverFromFreeze`/relaunch do not have to
kill, and it exposes a bounded local transport -- in addition to, never
instead of, the existing stdio default -- so a *new* app instance can
become its client without disturbing the provider connection at all.

### The kernel (`internal/chattransport`)

A session has exactly one attached *lease* at a time, identified by a
monotonically increasing `generation`. `Dial` performs mutual
authentication before any bearer credential is exchanged (device/inode
identity of the socket and credential files, UID, a kernel-level peer PID
check against the descriptor's recorded proxy PID+birth), then sends an
`attach` frame carrying the caller's `ExpectedGeneration` and resume
`Offset`. The server's `attach()` (session.go):

- Refuses outright if the session is already terminal.
- Refuses `ErrGeneration` if the caller's expected generation is stale.
- Refuses `ErrGap` if the requested offset has already been pruned past.
- **Refuses `ErrOwnerLive`/`ErrOwnerUnknown` if the current lease's owner
  process is still alive (or its liveness cannot be determined)** -- this
  is re-checked with a real, bounded OS process lookup against the
  recorded PID+birth, not inferred from in-memory bookkeeping alone, and
  re-verified a second time after that lookup returns (a lock is never
  held across the slow syscall, so the state cannot have changed
  underneath the decision).
- Only then increments the generation, grants the new lease, and -- on
  the session's first ever attach -- starts the single provider callback
  goroutine that owns the actual `claude`/`codex`/`gemini` adapter.

Events the provider adapter writes are appended to a bounded,
size-and-count-capped journal (`Limits.JournalBytes`/`JournalEvents`);
a client pulls by offset (`Events`), acknowledges durable receipt
(`Ack`, which prunes), and must `Synced` up to the attach barrier before
it is allowed to `Submit` a new command. Commands are admitted by a
strict ordinal (gap/duplicate/conflict detection via a SHA-256 digest),
queued, and forwarded to the provider's stdin through an `io.Pipe` the
provider's own reader never sees close just because a client detaches.
Detaching (client `Close`, or socket loss) starts a bounded
`DetachedTTL` (default 2 minutes); if nobody reattaches before it fires,
the session is finished with `ErrStopped` -- the dead-end fallback this
document's companion doc calls "a visible, honest could-not-keep-this
path." `Stop` commits its terminal decision inside the lock before any
reply is sent, so a slow reply can never let a race let a stale owner's
Stop lose to a newer attach.

### The CLI bridge (`cmd/commandem/chat_transport.go`)

`commandem chat --transport unix-v1 --transport-dir <private-dir>
--transport-tab <id>` is the opt-in host mode. Ordinary `commandem chat`
(the default, what the app uses today) is byte-for-byte unchanged.
In this mode, `cmdChat` does not read `os.Stdin`/write `os.Stdout` at
all; instead it starts a `chattransport.Server`, publishes a
private, exclusive, atomically-written `descriptor.json` (socket path,
credential path, device/inode identities, the proxy's own PID+birth,
an epoch) into the given directory, and hands the kernel's retained
`io.Reader`/`io.Writer` straight into the existing `agents.Chat`/
`ChatViaAgent` entry points -- the same ones ordinary stdio uses. This
is why the provider-adapter code did not need to change: the transport
swap happens entirely below the `io.Reader`/`io.Writer` boundary those
adapters already took.

### Proven, with real processes, not just fakes

`cmd/commandem/chat_transport_process_test.go` spawns the actual built
test binary under distinct roles (`host` runs the real `commandem chat
--transport unix-v1 ...` Cobra leaf against a fake Claude SDK pinned via
`COMMANDEM_CLAUDE_BIN`; `owner-a`/`owner-b` dial the kernel as real,
separate OS processes). Re-run in this lane and confirmed green:

```
go test ./internal/chattransport/...                         ok
go test ./cmd/commandem/... -run TestChatTransport            ok (23 top-level tests)
```

The load-bearing one:
**`TestChatTransportActualCLIOriginalSDKTurnSurvivesForcedOwnerLoss`.**
Owner A attaches, submits one turn, the fake provider goes active; the
test SIGKILLs owner A (verified by inspecting the `exec.ExitError`'s
`WaitStatus`, not merely "the process object says it exited"); the proxy
and provider processes are asserted still alive by PID+birth; a new
owner B attaches and is handed `generation = A's generation + 1`; the
original provider PID+birth+instance+turn-instance are asserted
unchanged all the way through completion (five explicit cheater checks --
PID replacement, instance replacement, a different in-flight turn, a
resend, a `--resume` -- each deliberately scored and asserted to FAIL the
continuity check, so the check itself is proven to discriminate, not just
to pass on the honest case).

## Safety invariants

1. **Exactly one controller of stdin at any moment.** Enforced by the
   generation CAS plus the owner-live refusal above. This held, before
   this lane, only against *injected fakes*
   (`TestDisconnectedLiveOrUnknownOwnerIsNotReplaced`, package-internal).
   This lane adds the first proof against **two real, simultaneously
   running OS processes** (`TestChatTransportSecondOwnerRefusedWhileFirstIsLive`,
   described below) -- closing exactly the gap this Mission's task names:
   "prove a second simultaneous client is refused."
2. **Approvals are never auto-answered.** The tool-approval gate
   (`internal/agents/chatperm.go`'s `permGate`) is architecturally
   untouched by this transport: it is the SAME `emit`/decision-read
   mechanism ordinary stdio chat already uses, now additionally carried
   over the kernel's journal/command channel instead of a raw pipe. An
   owner swap does not answer or discard a pending approval by itself --
   see "Open gap" below for what is NOT yet proven about this.
3. **Kill/Stop still works.** `Stop` commits its terminal state inside
   the session lock before any network reply, so no race lets a newer
   attacher's state outlive an explicit Stop. `commandem kill`'s existing
   stop-sentinel polling (`agents.StopRequested`) is untouched; this
   transport is additive to it, not a replacement.
4. **No orphan leaks.** `DetachedTTL` (default 2 min) ends a session
   nobody reattaches to. `InitialAttachTimeout` (default 2 min) ends a
   host that is never attached at all. The event journal is capped
   (`JournalBytes`/`JournalEvents`) with backpressure -- a slow/absent
   reader blocks the provider's writer rather than growing the buffer
   without bound, the same fold/cap discipline the render-perf doctrine
   applies everywhere else in this codebase.

## This lane's addition: proving simultaneous refusal with real processes

The existing real-process suite proved SEQUENTIAL replacement (owner A
dies, THEN owner B attaches). It did not prove the other half of
invariant 1: that a second, genuinely live attacher is refused *while
the first owner is still running, untouched*. The kernel's own
`TestDisconnectedLiveOrUnknownOwnerIsNotReplaced` proves this against an
injected fake process-lookup; nothing exercised it between two real OS
processes talking to a real CLI host over the real socket.

`TestChatTransportSecondOwnerRefusedWhileFirstIsLive`
(cmd/commandem/chat_transport_process_test.go) closes it: owner A attaches
and submits a turn exactly as in the existing test, but is **never
killed**. While A is still running (asserted via `f.wait(a, 50ms)` not
having joined), a second real process is started under the `owner-b`
role, which dials with A's own current generation as its
`ExpectedGeneration` -- the server's generation check passes (nothing is
stale), so the request reaches the owner-live branch specifically, not a
generation mismatch. The attempt is required to fail with exactly
`chattransport.ErrOwnerLive` and to exit non-zero; A's lease, the
provider's identity, and the original turn's eventual completion are all
asserted unaffected by the attempt.

**Validated per the project's own discrimination directive, not trusted
on a single green run:** I temporarily disabled BOTH of the kernel's
owner-live refusal branches (the fast in-memory check at
`session.go`'s first lock, and the real-process-lookup check that
follows it) and re-ran only this new test -- it failed, because owner B's
illegitimate attach actually succeeded (no `owner-b-error.json` was ever
written). I then restored the file (`git diff` confirmed byte-identical)
and re-ran the full `TestChatTransport*` suite -- all 23 top-level tests
pass, including the new one. The test is proven to discriminate a real
regression in this exact invariant, not merely to pass on the intended
path.

## Open gap: pending-approval continuity is unverified

`emit` -- the closure `permGate` uses to surface an approval request as a
`ChatEvent` -- is the identical closure ordinary message/error events use
(internal/agents/chat.go:2012-2013 vs. the `newPermGate(emit, ...)` call
sites at 2078/2120). So, architecturally, an approval REQUEST becomes an
ordinary journal event like any other, replayable to whichever owner
attaches, and a human's DECISION arrives as an ordinary inbound command
on the same channel the proxy already reads turns from. This strongly
suggests approval continuity should "just work" by construction -- but
**it is not proven**, and this document does not claim it. The existing
real-process fixtures use a text-only fake SDK that never emits a
`tool_use` message, so no test has ever exercised a pending approval
surviving an owner swap.

Closing this is scoped out of this lane deliberately (it needs new
fixture mechanism, not just a new test): the fake SDK role would need a
trigger to emit a `tool_use`-shaped turn, and the test would need a way
to dial the PreToolUse hook's own socket directly (today that socket
path is embedded only in `claude`'s own `--settings` argv, which the
fixture's stand-in SDK never receives, since it bypasses `claude`
entirely). A follow-up Go-side lane should: (1) add an env-gated
diagnostic that exposes `permGate`'s socket path for exactly this test
seam, (2) extend `bridgeRoleHost`'s fake SDK to optionally emit a
`tool_use` turn on a trigger file, (3) have the test dial that socket as
a hook subprocess would, submit a decision, and assert it reaches the
SAME pending approval regardless of which owner (A or B) is attached
when the decision is sent. This is the next-highest-value Go-side test,
named here so it is not lost.

## Overlap with m-b3ae7f89 (transient network/DNS reconnect): no conflict

`m-b3ae7f89` fixes a different axis entirely: a DNS/network blip that
kills `claude`'s *own* connection to Anthropic's API while the proxy
process (and the app that owns it) is still alive and well. Its fix
(`internal/agents/transient.go`/`reconnect.go`) respawns `claude --resume
<session>` INSIDE the same long-lived proxy and injects a continuation
turn -- it never involves a second process attaching to anything.

This Mission's transport fixes the orthogonal axis: the OWNER (app) dies
while the provider connection is fine. The forced-owner-loss test above
confirms these two mechanisms do not collide: the provider process is
never replaced/resumed/resent across an owner swap (that is exactly what
`bridgeVerifyContinuation`'s five cheater checks rule out), so an owner
swap can never accidentally trigger m-b3ae7f89's respawn path, and vice
versa -- m-b3ae7f89's respawn is scoped to a transient-error classification
that an owner-swap's clean generation handoff never produces.

## Swift follow-up (not done in this lane; the exact list)

This lane is Go/design-only by assignment. The app today:

- Spawns via anonymous `Pipe()` stdio only (`CommandemChat.swift:2072,
  2166-2167, 2181`) -- it never passes `--transport unix-v1` and has no
  code path that would.
- Kills every reachable chat proxy on a forced-recovery restart
  (`ChatProcessLedger.reapOwnChatProxies`, scoped correctly to this
  app's own proxies, but still a kill, not a detach).
- Kills every surviving proxy from the previous launch at startup
  (`reconcileOrphansFromPreviousLaunch`), unconditionally.
- Has an inactive checkpoint actor/store
  (`ChatReconnectCheckpoint.swift`/`ChatReconnectCheckpointStore.swift`)
  with no application transport, reducer, or lease wired to it -- its
  own header comment says so explicitly.

What a follow-up Swift lane must build, in landing order (each item is
additive; none requires revisiting the Go kernel's contract):

1. **Opt in to `--transport unix-v1` at spawn**, recording the socket
   descriptor path (not guessing a temp path) somewhere durable enough
   for a relaunching instance to find -- the natural place is
   `ChatProcessLedger.Entry`, alongside the pid/owner/preferenceKey it
   already carries.
2. **An explicit transport/lifecycle type for an adopted proxy**,
   distinct from the `Process`-plus-pipes object `CommandemChat` uses
   today. Send/Stop need to work identically whether the chat was just
   spawned or just adopted.
3. **A reservation step at startup, before orphan reconciliation runs**:
   for each ledger entry that carries a transport descriptor, attempt
   `chattransport.Dial` (claim it) BEFORE `reconcileOrphansFromPreviousLaunch`
   gets a chance to SIGTERM it. A failed/uncertain dial (stale lease,
   unverifiable identity) must fall through to the existing kill path --
   never silently leave a foreign proxy untouched or a locally claimed
   one half-adopted.
4. **`recoverFromFreeze` must attempt detach-and-reattach instead of
   reaping**, for any proxy with a live transport descriptor. The
   existing owner-scoped kill stays as the honest fallback for anything
   that is not (yet) transport-capable, or whose reattach fails.
5. **Replay from the client's own last-seen offset using
   `ChatTranscriptCache`'s in-memory state, with a real on-disk
   checkpoint underneath it.** An ACK with nothing durable behind it
   would lose already-rendered state if the NEW app also dies before a
   checkpoint lands. This is exactly what
   `ChatReconnectCheckpoint`/`ChatReconnectCheckpointStore` were built
   for (and heavily qualified in isolation, per
   `docs/design-chat-reconnect-checkpoint.md`) -- wiring them into the
   actual reducer/outbox is the remaining step, not new file-format
   design.
6. **A visible, honest "could not keep this" notice** for the cases
   adoption genuinely cannot cover (different user, different
   `COMMANDEM_HOME`, the session already expired its `DetachedTTL`) --
   reusing the existing interrupted-tab notice pattern, worded
   accurately rather than implying every case recovers.
7. **Cover both relaunch paths, not just `recoverFromFreeze`'s callers.**
   `AppUpdateWatch`'s "Relaunch to update" ends the app the same way from
   the proxy's point of view; the adoption path should not be
   special-cased to the freeze-recovery caller.
   **DONE (lane claude-relaunchchat, 2026-10-21, task 768.9):**
   `AppUpdateWatch.relaunch()` now threads `forRelaunch: true` through
   `ChatRegistry.stopAllForQuit` -> `CommandemChat.pauseForQuit` to a new
   `detachForRelaunchIfTransportCapable()`, which closes only this
   instance's own stdin (a plain EOF -- `chat_transport_attach.go`'s
   documented "detach, don't stop" path) and deliberately never calls
   `process.terminate()`, the SIGTERM that bridge's `ctx.Done()` branch
   turns into a full `client.Stop()`. The ledger binding is left untouched
   so the `transportDir`/`transportGeneration` row survives for the
   relaunched instance's `ChatTransportAdoption.reserveAdoptableEntries`.
   Scoped deliberately to this one caller: the plain Cmd-Q quit path
   (`Snapshot.swift`'s `applicationShouldTerminate`) still calls
   `stopAllForQuit` with the default `forRelaunch: false` and keeps fully
   stopping every chat, since an ordinary quit has no relaunching instance
   waiting to adopt anything (this document's own "three real app-death
   paths" list never named it). Proven with real, unsignalled `Process`
   children (`ChatTransportRelaunchDetachTests.swift`): an eligible chat's
   child survives the call untouched; a feature-disabled, no-transport-dir,
   or forRelaunch:false case still ends it, including threaded through the
   bounded-wait/second-press (`forceFinishPauseForQuit`) paths. Does NOT
   change: `recoverFromFreeze`'s own, already-landed exclusion in
   `ChatProcessLedger.reapOwnChatProxies`, or anything about actual
   adoption/reattachment, which remains covered by items 1-6/8 above and
   the still-open "real forced-recovery stress test before default-on"
   requirement on task t-cd0c1c50.
8. **Respect Incognito/private retention.** `resolveChatTransportScope`
   already refuses non-`standard` privacy on the Go side (private-mode
   reconnect retention is explicitly not implemented); Swift must not
   attempt to opt a private/incognito session into this transport until
   that Go-side restriction is lifted deliberately, with its own
   retention-policy decision.

## Test plan summary (for a reviewer)

| Level | What it proves | Where |
|---|---|---|
| Package fakes | Protocol correctness: generation CAS, journal gap/dup handling, Stop-before-reply ordering, bounded lookup under broken callbacks | `internal/chattransport/*_test.go` |
| Package fakes | A second attacher is refused while the model says the owner is alive/unknown | `TestDisconnectedLiveOrUnknownOwnerIsNotReplaced` |
| Real 2-process | A live turn survives a SIGKILLed owner; five cheater checks fail closed | `TestChatTransportActualCLIOriginalSDKTurnSurvivesForcedOwnerLoss` |
| Real 2-process (new) | A live turn is unaffected by, and a second owner is refused during, a genuinely concurrent attach attempt; refusal code verified RED when disabled | `TestChatTransportSecondOwnerRefusedWhileFirstIsLive` |
| Real 2-process | Stdio EOF reaches the real SDK; CLI Stop cancels and joins it; exact exit-code discrimination (natural/SIGPIPE/nonzero/other-signal) | `TestChatTransportActualStdioOwnerEOFReachesOriginalSDK`, `TestChatTransportStdioEOFHostExitRequiresExactOutcome`, `TestChatTransportActualCLIStopCancelsAndJoinsOriginalSDK` |
| Not yet built | A pending tool approval survives an owner swap | See "Open gap" above |
| Not yet built | Swift: adoption at startup, detach-not-reap on freeze recovery, checkpoint wiring | See "Swift follow-up" above |
