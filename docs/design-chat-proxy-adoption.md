---
mission_id: m-60289f3a
---

# Chat proxy survival across a forced relaunch: transport and interim cleanup

Trigger: owner decision 2026-10-13, "Keep chats alive across a forced
restart (adopt on relaunch)." Immediate cause: `recoverFromFreeze`
(menubar/Sources/CommandemMenuBar/RenderWatch.swift) ran
`/usr/bin/pkill -f "commandem chat"` with no ownership filter before its
auto-restart. That command matches by argv across the WHOLE machine --
any other app instance's live chats, any standalone CLI `commandem chat`
session -- reachable regardless of which one actually needed cleanup.
**This broad scope is proven from source.** What is NOT established:
which, if any, specific session a past invocation of it reaped. An
earlier draft of this doc (and of the code comment it accompanied) stated
that the 2026-10-12 23:36:47Z recovery reaped "an unrelated, 72-message
session mid-replay" -- that specific claim does not hold up: the
72-message replay on record happened at 23:38:09Z, from
`CommandemChat.swift:2917`'s `finishTierDecision` (a tier-routing
restart), not from the 23:36:47Z recovery's cleanup, and no matched
kill/ownership receipt ties a particular session to that pkill. Corrected
per a peer audit (codex@967f89cf-e2c2-4032-a085-69669f875b9e,
`docs/hang-recovery-audit.md`, commit `db8e8642`); the honest statement is
"broad pkill scope proven; any particular kill/ownership is unverified
unless a separate matched receipt exists."
That audit (commits `0c2556a1`/`9d82bd1a`/`db8e8642`) also established
that `ChatProcessLedger.Entry` already records owner PID/start and proxy
PID/start -- enough for an exact-current-owner selector -- and that
scoping or removing the `pkill` alone does **not** preserve chats,
because launch-time orphan reconciliation
(`ChatProcessLedger.reconcileOrphansFromPreviousLaunch`) terminates any
proxy whose owner is dead, which a restarted app always is relative to its
own previous instance's orphans.

This doc records the current app/proxy IPC, the delivered conservative
cleanup, an isolated reconnect transport prerequisite, and the remaining
CLI/Swift adoption work. The delivered `50d239013` transport package was
initially unimported and unwired. The current source adds an opt-in CLI bridge;
its focused and complete CLI/E2E qualification are recorded below.
Local CLI controls do not make the app's chats survive a restart; desktop
adoption is not implemented.

## What ships with this doc (interim scoped cleanup)

- `ChatProcessLedger.ownedLiveEntries` (pure): selects only ledger entries
  whose recorded owner PID+start time match *this running process* --
  checked at the batch-selection moment.
- `ChatProcessLedger.reapOneTarget` (pure, injectable) +
  `ChatProcessLedger.reapOwnChatProxies()` (the real wrapper): for each
  selected entry, RE-VERIFY immediately before acting -- not only at the
  earlier batch selection -- that it is still alive and still reports the
  EXACT start time recorded at spawn; `kill(pid, SIGTERM)` is sent only
  when that holds, never by command-name match, and never to an entry
  that already exited on its own or whose pid has since been reused by an
  unrelated process.
- A three-way `ProcessLookupResult` (`alive`/`dead`/`lookupFailed`) keeps
  "the process is gone" and "the `ps` lookup itself failed" distinct.
  Every recovery identity lookup, including the current owner's identity
  and initial selection, has a finite exit-wait timeout (default 1s per
  read), plus at most 0.1s for terminating/reaping a timed-out lookup
  subprocess. Synchronous process spawning is outside those waits.
  Failure or timeout retains the unresolved entry. The shared post-signal
  polling window (default 0.3s, measured with a monotonic clock) is
  separate from these per-read bounds; it is not a 0.3s cap on the whole
  helper. Total cleanup time scales with the number of ledger entries and
  targets. A timed-out lookup returns without waiting indefinitely for
  the lookup subprocess to exit or its output pipe to close.
- Pruning is CONDITIONAL, not blanket: only an entry whose FINAL status is
  confirmed `.dead` is removed from the ledger. A signal that failed to
  send, a child that ignores SIGTERM and survives the whole bounded wait,
  or a lookup that could not be completed are all left in the ledger --
  the only cleanup receipt for an unreachable or still-held proxy must
  survive for the NEXT launch's `reconcileOrphansFromPreviousLaunch`
  (whose owner, by then, really will be dead) to retry, rather than being
  silently dropped here with nothing left to retry it.
- Pruning matches the FULL `Entry` (pid + lstart + owner + ...), never a
  bare pid: a concurrent `record()` from another pane in this SAME
  running app could append a brand-new, legitimate entry at a pid just
  freed by a confirmed-dead target, and a bare-pid removal would delete
  that unrelated new entry too.
- `RenderWatch.recoverFromFreeze` calls `reapOwnChatProxies()` instead of
  spawning `pkill -f "commandem chat"`. A proxy belonging to a different
  app instance, a different user session, or a standalone CLI invocation
  of `commandem chat` is never touched, because it can never match this
  process's own PID+start.
- A selected proxy's `preferenceKey` is marked via the existing
  `ChatInterruptedPrefs.mark` (the same mechanism
  `reconcileOrphansFromPreviousLaunch` already uses for a crash orphan)
  ONLY when the pre-signal revalidation found it genuinely alive --
  `possiblyInterrupted` in the code. An entry that had already exited on
  its own before this instance ever looked at it gets neither a signal
  nor this mark: a ledger entry is evidence the proxy was running, never
  proof a response was actively mid-generation, so the gate is "was it
  verifiably alive right before cleanup was attempted," not "a ledger
  entry existed." The mark does not establish that a signal succeeded or
  that a response was active. See "Honest limits" below for the qualified
  banner wording.

This is strictly a narrowing of what gets killed. It does not change
*whether* a chat survives a forced restart today: it still does not. A
freeze-triggered restart still ends this app's own chats (by design, for
the reason recorded in the code comment this change edits: an orphaned
proxy holds its claude session LIVE, and claude's `--resume` refuses a
still-held session -- see `reference_claude_resume_live_session` -- so
leaving the orphan running without a reconnect path would strand the
session rather than preserve it). What changes is that *other* sessions
-- another app instance's, another user's, a standalone terminal's -- are
no longer collateral damage of this app's own recovery.

## The current transport, read from source

**App <-> proxy (the main NDJSON protocol): anonymous pipes, not a
socket.** `CommandemChat.start()` (menubar/Sources/CommandemMenuBar/
CommandemChat.swift:2000-2003) creates two `Pipe()` instances and assigns
them as the spawned `Process`'s `standardInput`/`standardOutput`:

```swift
let inPipe = Pipe()
let outPipe = Pipe()
p.standardInput = inPipe
p.standardOutput = outPipe
```

The app holds `inPipe.fileHandleForWriting` (as `self.stdin`) and reads
`outPipe.fileHandleForReading` via a raw POSIX `read()` loop on a detached
task. On the Go side, `cmdChat` (cmd/commandem/chat.go) wires
`os.Stdin`/`os.Stdout` straight into `agents.Chat(ctx, opts, in, out)`
(internal/agents/chat.go:1498) -- `in io.Reader, out io.Writer`, already
transport-agnostic at that boundary. Ordinary app launches still use stdio;
the opt-in CLI bridge now supplies the authenticated kernel streams. The wire protocol itself (one JSON object of
`{"text":"..."}` per line in, `ChatEvent` NDJSON per line out) is
transport-agnostic by design; the pipes are not.

These are OS anonymous pipes (`pipe(2)`-backed), not named/addressable
objects. The write end the app holds and the write end the proxy's stdout
represents are two different pipes, and both are *only* reachable through
the file descriptors each process was handed at `fork`/`exec` time. When
the app process dies -- crash, SIGKILL, or `exit()` in
`recoverFromFreeze` -- every FD it held closes, including its end of both
pipes. The child does not die from this alone (OS pipes are independent
per-process FD table entries; closing one process's copy does not
force-close the other's), but:

- The proxy's next `read()` on stdin (the half that is fed by the dead
  app) returns `0` (EOF) immediately, because the write end the app held
  is now closed and no other process holds a copy.
- The proxy's next `write()` to stdout (the half the dead app used to
  read) fails (`EPIPE`/`SIGPIPE`), because the read end the app held is
  closed and no other process holds a copy.

`agents.Chat`'s read loop (`classifyInput`, `bufio.NewScanner(in)`)
returns on EOF; `pumpOutput`'s scanner returns the same way on the
reverse direction, and a Go program that gets `SIGPIPE` on a plain
`os.Stdout` write dies by default (Go does not install a SIGPIPE handler
for `os.Stdout`/`os.Stderr`). This is the mechanism behind the existing
`ChatProcessLedger.swift` comment: "Most self-terminate quickly (stdin
EOF / a broken stdout pipe on next write)". A proxy mid-turn -- blocked
on a read from the `claude` subprocess, with nothing to read or write on
*its own* stdio in that instant -- is the exception that can survive
longer, which is exactly the case `reconcileOrphansFromPreviousLaunch`
exists to clean up.

**The EOF cascade is deliberate, not accidental, for claude -- and it
reaches past the proxy into the `claude` child itself.**
`classifyInput`'s own doc comment (internal/agents/chat.go:2249) states
the design: "Closing turns on EOF lets the sender drain then close
claude's stdin for a clean exit." Concretely: when the app's write end
of the proxy's stdin pipe closes, `classifyInput`'s scanner hits EOF and
`defer close(turns)` closes the `turns` channel; `sendTurns`
(chat.go:2471) is reading that same channel, and its own EOF branch
(chat.go:2476-2479) is `if !ok { _ = stdin.Close(); return }` -- where
`stdin` there is the **`claude` subprocess's** stdin, not the app's pipe.
So an app crash does not merely leave the Go proxy to notice EOF on its
own stdio; the proxy ACTS on that EOF by deliberately closing its
connection to the underlying `claude` process too. `sendTurns` does not
wait for a response-completion receipt before closing that stdin. This
source proves the closure, not how the installed `claude` version reacts
to it or whether an active response finishes first. Those timing and
continuity outcomes require a provider-specific check. True adoption must
prevent this cascade for an ordinary client disconnect; preserving only
the OUTER (app<->proxy) connection is insufficient when provider stdin is
still closed.

**Codex and Gemini use a separate proxy with explicit cancellation on
interactive EOF.** Per
CLAUDE.md's "Multi-agent chat proxy" scope note, `commandem chat --agent
codex|gemini` is NOT the same code path as claude's `agents.Chat`; it is
`agents.ChatViaAgent` (internal/agents/agentproxy.go:211), a separate
`in io.Reader` reader loop. Its EOF handling
(agentproxy.go:551-556) is:

```go
case line, ok := <-lines:
    if !ok {
        lines = nil
        if interactive && cancelTurn != nil {
            cancelTurn()
        }
        continue
    }
```

For an `interactive` session (a watched/gated codex or gemini turn, with
approvals live) with an in-flight turn, EOF on the app's input pipe
CANCELS that turn immediately via `cancelTurn()` -- a context
cancellation, rather than a wait for completion. The Claude path closes
provider stdin; the Codex/Gemini interactive path explicitly cancels the
turn when it processes input EOF. Neither path currently treats the app
disconnect as a reconnectable pause. A reconnect transport must address
both EOF-reaction call sites. The code does not establish which provider
would finish or stop first after a real owner crash; the new app may
arrive after an active turn has already been cancelled.

**The app-backed main stream still has no reconnect socket.** Its
existing approval socket is `internal/agents/chatperm.go`'s
`newPermGate`: each `commandem chat` invocation creates its own
`os.MkdirTemp("", "polchat")` directory holding `s.sock`, listens on it
(`net.Listen("unix", sock)`), and embeds the socket path into the
`claude` CLI's inline `--settings` JSON as a `PreToolUse` hook command:
`commandem __chat-permission-hook --sock <sock>`. When `claude` is about
to run a gated tool, it shells that hook as a short-lived grandchild
process, which dials the socket, sends one JSON request, blocks for one
JSON decision, and exits (`cmd/commandem/chathook.go`,
`internal/agents/approvalbridge.go`). This is a real, working example of
Unix-socket IPC in this codebase -- but it is a **one-shot RPC gate**
scoped to tool approvals and to the lifetime of one `permGate` (which
dies with its owning `Chat()` call), not a durable, multi-client,
reconnectable stream. It proves the mechanism (`net.Listen("unix", ...)`
+ a socket path threaded through a child's argv) is already idiomatic
here; it is not itself reusable for the main protocol without new design
work, for the reasons below.

## Why "just don't kill the orphan" does not preserve a chat

Even setting aside `recoverFromFreeze`'s `pkill`, the launch-time
reconciler would still end it. `reconcileOrphansFromPreviousLaunch` runs
once at every launch, before any chat exists, and SIGTERMs every ledger
entry whose recorded PID is alive with a matching start time and whose
*owner* is dead (`reconcilePlan`, ChatProcessLedger.swift:151-161) -- and
after a forced restart, the owner (the previous app instance) is by
definition dead. So even a proxy that survived `recoverFromFreeze`
unkilled would be killed one line later, at the next launch, by a
different piece of code built for a different purpose (cleaning up a true
crash where nothing is listening on either pipe anymore).

That reconciler is correct to kill what it currently finds, because
today "orphan" and "unreachable" are the same thing: with only anonymous
pipes, an orphaned proxy's stdio is already half-broken (see above) and
there is no way for the new app instance to get a working handle on it
even if it wanted to keep it. Preserving a chat across a restart is not a
matter of skipping one kill call; it requires the proxy to be reachable
by *something other than the pipes the dead app used to hold*.

## What true adoption would require (not built here; explicit)

1. **A durable, reconnectable transport, additive to stdio.** The proxy
   would need to also listen on a Unix domain socket (parallel to the
   existing `permGate` precedent, but long-lived for the process's full
   session rather than one-shot) and treat that socket, not only stdio,
   as a valid source of outbound turns and a valid sink for `ChatEvent`
   NDJSON. The socket path would need to be durable and discoverable --
   e.g. recorded in the `ChatProcessLedger.Entry` alongside pid/owner/
   preferenceKey, so a relaunching app can find it without guessing a
   temp path that died with the old instance's knowledge of it.
2. **Distinguish lease loss from provider EOF, per provider.** The existing
   stdio path deliberately treats app-input EOF as shutdown: Claude's
   `classifyInput`/`sendTurns` path drains and closes the provider stdin;
   `ChatViaAgent` cancels an interactive in-flight turn on input EOF. A
   reconnecting transport must retain its provider-facing Reader and not
   deliver that EOF merely because a client lease disconnects. Explicit
   Stop, expiry and actual shutdown must still end the retained session.
   The CLI bridge below makes that distinction at the stable stream
   boundary rather than rewriting these provider adapters. Its local fake
   Claude control verifies one original turn across owner loss; actual
   installed providers, including Codex/Gemini cancellation behavior, still
   need their own continuity acceptance. Merely swapping sockets while
   closing the retained Reader would preserve the original EOF cascade.
3. **A bounded, replayable event buffer for the gap.** Between the old
   app dying and the new instance connecting, any `ChatEvent`s the
   `claude` subprocess emits have nowhere to go. The proxy would need to
   buffer them (bounded, with the same fold/cap discipline the render-
   perf doctrine already applies elsewhere -- a buffer with no cap
   recreates the unbounded-growth class that doctrine exists to prevent)
   and replay from the last offset the new client acknowledges, so a
   reconnect is a resume-from-offset, not a silent gap or a full
   from-disk transcript replay (the expensive path Mission `m-ba822759`
   / the render-perf doctrine's transcript-clamp work is about avoiding).
4. **An explicit ownership handoff, not just a new owner record.** The
   ledger's owner fields currently mean "the app that spawned this and
   is allowed to kill it if it's orphaned." Adoption needs a *second*
   meaning layered on top -- "the app that is now the reconnected client"
   -- updated exactly once, atomically, when a reconnect succeeds, so a
   second, slower-starting instance (or a stale retry) can never also
   claim the same proxy. This needs its own race analysis; it is not a
   trivial field rename.
5. **A revised launch reconciler.** `reconcileOrphansFromPreviousLaunch`
   would need a third outcome besides "alive -> kill" and "dead -> prune":
   "alive AND reconnectable -> hand to the newly-starting
   `CommandemChat` for that pane instead of killing it." That changes the
   call's current contract (it runs once, before any chat is created,
   and assumes every survivor is a kill target) into something that
   feeds live chat construction -- a sequencing change across
   `CommandemApp`/`ChatRegistry` startup, not only `ChatProcessLedger`.
6. **A visible, honest "could not keep this" path for the cases
   adoption can't cover.** Even with all of the above, some proxies will
   still be unrecoverable (e.g. the new instance starts under a
   different user, a different `COMMANDEM_HOME`, or the proxy exited in
   the gap for an unrelated reason). Those need the terminate-and-notice
   path this doc's landed half already improves, kept as the fallback,
   with a notice that says plainly that the chat could not be kept
   rather than silently replaying as if nothing happened.
7. **Coverage for the "Relaunch to update" path too, ideally.** The
   owner decision frames this around the freeze auto-restart, but
   `AppUpdateWatch`'s user-chosen "Relaunch to update" ends the app the
   same way from a chat proxy's perspective (the owning process exits).
   If a reconnect transport is built, the design should not be
   special-cased to `recoverFromFreeze`'s callers only -- both relaunch
   paths produce the identical "old owner gone, new owner starting"
   shape the reconciler already generalizes over.

The cleanup and standalone transport kernel do not satisfy the adoption
requirements above. The CLI provider-I/O adapter and
`CommandemChat`/`ChatProcessLedger`/`ChatRegistry` lifecycle still need
integration tests before any claim that a chat "survived" a restart rather
than "was replayed quickly" -- and per the project's validation
directive, that claim is not earned by code that compiles; it needs a
real-subprocess test that spawns a proxy, ends the owner, starts a new
owner, and observes the same active provider turn continuing. Existing
ledger fixtures exercise subprocess selection and notice attribution;
they do not establish provider continuity.

## Remaining CLI and Swift delivery plan (NOT DELIVERED)

These are the next delivery units for Mission `m-60289f3a`. The standalone
kernel's local package controls are recorded below; actual CLI/provider and
app-owner continuity acceptance remains unearned.

1. **Opt-in Go CLI adapter first.** `cmdChat` already dispatches through
   `io.Reader`/`io.Writer` to `agents.Chat` or `ChatViaAgent`. Integrating
   the standalone transport at that boundary could keep one stable input open
   across client disconnects and journal bounded outbound NDJSON while
   detached. Ordinary stdio behavior stays unchanged; explicit Stop or
   lease expiry closes session input/cancels the session. The protocol
   needs a version handshake, proxy identity/epoch, protected credential
   and verified peer identity, bounded frames/journal, sequence ACKs with
   explicit buffer-floor gaps, and inbound request IDs/deduplication.
   Exact owner PID/birth and lease-generation handoff must be serialized
   by the proxy; the ledger is its mirror. Existing `socketPeerPID`
   diagnostics alone are not authentication. Deliver this opt-in unit
   with real owner-disconnect/reconnect controls using fake providers.
2. **Swift lifecycle and adoption next.** `CommandemChat` currently owns
   a `Process` plus anonymous pipes; send/stop depend on those objects.
   Introduce an explicit transport/lifecycle abstraction for an adopted
   proxy rather than fabricating a replacement `Process`. Startup must
   reserve/claim verified reconnectable entries before orphan
   reconciliation or replacement spawns. Uncertain identity, stale lease
   or failed attachment must not silently fall through to killing a
   potentially live foreign proxy. Forced recovery must detach eligible
   proxies instead of reaping them; update relaunch's quit policy needs
   the same lifecycle treatment. Legacy/non-adoptable sessions retain an
   honest fallback. This stage remains open after a Go transport lands.

**State recovery is a prerequisite to ACK.** `ChatTranscriptCache` is an
in-memory dictionary. Persisting only an ACK offset would lose already
rendered state when that app dies. Require either an atomic, bounded UI
checkpoint before acknowledging events, or a bounded current-state
snapshot supplied by the proxy. The final persistence, retention and
privacy policy is unresolved: continuity must respect Incognito and
private-retention choices, rather than silently retaining private content.

Acceptance must discriminate continuity from a quick replacement:

- Force-exit owner A without sending a graceful transport Stop/shutdown,
  then join it, only after attach, provider-start and active-turn receipts.
  A disconnect receipt precedes owner B's attach.
  The same proxy/provider PID+birth and instance/active-turn nonce must
  persist, with one proxy spawn, one provider spawn and one prompt/turn
  start. Hold the
  original turn through a sideband release or pending approval until B
  attaches, then deliver its original terminal result to B. A provider
  restart, resume/session-load, resent prompt or automatic Continue fails
  this criterion. Ordered transport event replay is allowed.
- Run contrasting stdio controls: Claude provider-stdin EOF and
  Codex/Gemini interactive cancellation receipts. Keep explicit
  Stop/expiry shutdown controls. Fake-provider receipts prove the test
  treatment; they do not establish installed-provider EOF timing.
- Exercise disconnect-gap sequences/last ACK without duplicate delivery,
  overflow and buffer-floor errors, crash between checkpoint and ACK,
  exact owner/proxy birth, foreign tab/project/account, lookup uncertainty,
  wrong credentials, simultaneous adopters and stale-generation replies.
  A pending approval must reach B with one valid decision; A's stale
  decision must be rejected. Publish a verdict and receipts for each
  control before claiming adoption is delivered.

## Honest limits of what's landed

- **This does not make chats survive a forced restart.** It only stops
  an unrelated process's chat from being collateral damage of this app's
  own recovery. A reader of the roadmap/commit history should not infer
  "adoption shipped" from this change landing.
- **The interrupted-tab notice describes uncertainty.** Its text and
  accessibility label say "A previous chat may have been interrupted".
  Proxy liveness, cleanup attempts and orphan reconciliation do not prove
  a response was mid-generation. Continue still sends one explicit user
  request, and Dismiss sends nothing; neither action is automatic. The
  existing marker and action flow are preserved. A mounted, offscreen
  `ChatInterruptedNoticeTests` check inspects the presented accessibility
  notice and presses both buttons from an idle/no-message fixture;
  passing evidence belongs in the validation record after it is run.
- **PID-reuse and race windows are bounded by the same KIND of defense
  `reconcilePlan` already uses** (exact start-time matching), applied at
  one additional point in time (immediately before signaling, not only
  at batch selection) -- not a proof that no window remains. A
  sufficiently adversarial or sufficiently unlucky timing window between
  the pre-kill revalidation and the `kill(2)` call itself is not proven
  impossible. Per-signal revalidation reduces the stale-identity window;
  it does not make the lookup and signal an atomic operation.

## Launch reconciliation prerequisite (2026-10-13, local controls verified)

A source review after the delivered recovery cleanup found that the launch
reconciler still called the ambiguous, unbounded `realLstart` helper and
removed every examined ledger entry. Lookup failure could therefore be
mistaken for a dead owner, and even a failed signal or surviving proxy lost
its retry record. This defeats the recovery helper's retained-identity
mechanism on the next launch. The launch defect is source-confirmed;
a particular historical victim and the field hang's cause remain unknown.

The correction uses the existing three process lookup outcomes and finite
child-exit wait for selection, owner/proxy revalidation and polling.
Matching live owners, uncertain reads, failed termination and survivors
remain recorded. A fresh exact ledger receipt is required before each
signal. Only independently confirmed death or a different nonblank proxy
birth makes the old exact receipt prune-eligible; a replacement owner or
birth is preserved. Stored blank/mixed identities cannot authorize cleanup,
and blank lookup births remain uncertain. A failed final ledger read/decode
cannot become an empty overwrite; unsuccessful writes are logged as
unresolved. Attempts and outcomes describe observed state. The qualified
interruption marker requires the final pre-signal live verification.

Legacy entries with both owner fields absent retain the old primary-launch
compatibility assumption after proxy birth revalidation. Partial/malformed
owner fields remain unresolved. Lookup/membership and signal are separate
operations, and the ledger lock is process-local. The polling window and
per-lookup timeout are separate: Foundation startup and total multi-entry
startup duration remain unbounded by those waits. Proxy-owned lease
arbitration is still required for adoption.

Two independent source reviews cleared the ledger and 21 new production
write-back controls. All 68 focused controls passed locally with zero
failures and zero skips: 21 new launch controls, 39 existing ledger controls
and eight mounted-notice controls. Real ready fixtures witnessed actual
owner births, ignored-TERM survival, foreign live ownership and joined
children before receipt removal. The mounted banner snapshot is legible;
its qualified copy and both named delivered actions passed.

A deliberate mutation removed the production pruning filter and discarded
all examined receipts. The selected retention case produced three expected
persistence failures, including its primary unresolved-target assertion;
lookup, signaling, disposition and marker assertions had no failures.
Restoring exact source bytes made the identical case pass. The full Swift
commit gate, normal land and primary artifact verification remain pending
at this checkpoint. No broader runtime or installed-app claim is made here.

This cleanup still terminates confirmed legacy orphans. A separate
standalone reconnect transport package now has isolated local runtime
controls, recorded below, but was unimported and unwired at delivery. Continuous state
checkpoint or snapshot, CLI and Swift integration, lease-to-ledger
protection, and acceptance for the same active provider turn remain open
on Mission 768.

### Launch prerequisite delivery receipt

The normal full Swift commit gate passed locally in 517.59 seconds; its
successful hook output does not expose a numeric suite total. The exact
four-file unit landed through the normal workbench command as `6ebe4799`,
with source and test bytes preserved after rebase. The primary install
worker then completed normally. The bundle marker and installed stamp both
identify the full `6ebe47991a12d9a7c296d78166babbb45dded914` commit, and
strict deep signature verification returned zero. Lock, pending and failure
markers were absent. Later primary `4ba5b478` contained unrelated Go/TOML
changes; the entire Swift tree and protected installer inputs remained
identical to the installed build. This verifies the artifact, without
asserting that the running process reloaded it. Mission 768's launch
retention prerequisite is complete; its adoption task remains pending.

## Standalone transport prerequisite (2026-10-13, local package controls verified)

The source-confirmed stdio EOF/cancellation mechanism calls for a
reconnectable provider-I/O boundary. Fifteen new `internal/chattransport`
files implement and test a standalone kernel: private socket/credential
identity checks before bearer disclosure, exact scope and proxy epoch,
three process-lookup outcomes, proxy-authoritative owner/generation CAS,
a fixed attachment high-watermark before synchronized input, bounded
ordered NDJSON and ordinal/digest admission with explicit gaps. Detach
keeps its stable Reader open; explicit Stop or expiry cancels it. The
kernel had no importer or CLI opt-in path in its delivered source unit.

Criteria were written before execution. The bounded sample passed all five
selected test nodes with no failures or skips, distinguishing actual
kernel/ps authentication from uncertain-birth zero-bearer and wrong-PID
refusal, plus a held callback across modeled owner replacement. A single
production mutation omitted forwarding compaction while leaving admission
validation and digest intact. The actual stable Reader produced the sole
intended `commands_test.go:203` failure. Exact source bytes and modes were
restored, and the identical target passed. The subsequent full package
run passed all 39 parent methods and 68 test nodes, with zero failures or
skips and exact source/module/input pins preserved. This is a package
result; the normal repository commit gate and land remain separate steps.

The procedural error is retained: Root compared the discovered-parent
list with scalar `4`; that pre-pair check failed before its census file
was written, but orchestration still launched the negative pair. The
initial chain census at 16:13 UTC was empty; it does not substitute for
the missed fresh pre-pair census. The pair's direct leaders were joined,
while a post-pair census observed an unrelated Go process. Root obtained
a new empty census before the full run at 16:15:57 UTC. These facts do
not establish continuous machine quiescence or descendant joins.

Real sockets, file identity and callback joins were exercised. Lease-owner
death was modeled; no owner or provider subprocess continuity was proved.
`Done` is a terminal decision and `CallbackDone` a callback receipt;
neither establishes that every transport handler has joined. No actual
`cmdChat`/provider stream, app restart, UI checkpoint/privacy policy or
lease-to-ledger mirror was exercised. Normal Go installation may stamp a
CLI artifact with the future landed commit, but an unimported package
exposes no reconnect capability. Mission 768 remains `now`, and its true
adoption task remains pending.

### Transport prerequisite delivery receipt

Source commit `50d23901314dd0c012bf77e7bd5e0ce45690b8cc` passed every
normal commit hook in 14.966 seconds and landed immediately through the
normal workbench path: one commit, zero divergence, clean primary/workbench
and all 17 reviewed byte pins preserved. No numeric global suite total is
inferred from those hooks.

The affected-case sample passed four methods with zero failures/skips
before the third full CLI/E2E run. That run finished in 112.931 seconds:
CLI passed 3,759 test nodes (1,363 parents), with zero failures/skips;
E2E passed 1,128 nodes plus six inherited optional skips, with zero
failures (313 passing parents plus six skipped parents).

Both failed environment attempts remain recorded. The deep temporary
path produced 14 CLI failed nodes from socket setup and Claude fixture
encoding; E2E passed 1,128 nodes with six skips. The next short path was
excluded by provider discovery: E2E failed one test and skipped 24 nodes,
and the CLI import treatment skipped. The final short, discovery-visible
path executed all four affected sample treatments before the full run.
No repository source was changed to turn these failures into passes.

The installed CLI reports `v1.1.0-3835-g50d239013`; its Go build metadata
records the exact source commit above and `vcs.modified=false`. This
verifies the CLI source stamp. That artifact's kernel is unimported and
unwired, so it exposes no reconnect capability or app activation.
Mission 768's task 5 is complete; its true adoption task remains pending
and the Mission remains `now`. Actual CLI/provider continuity, Swift
bootstrap/checkpoint/privacy and lease-to-ledger protection remain open.

## Opt-in CLI bridge qualification, 2026-10-15 (desktop adoption still pending)

The CLI bridge is a prerequisite for Mission `m-60289f3a`, narrow task
`t-7781b41d`; broad adoption task `t-5158b9d9` stays open. Clean main
`9b38f1aa` still dispatches directly over stdio. A main-compatible test of
its actual Cobra chat leaf compiles and fails specifically because
`--transport` is absent, while the preexisting-flags companion passes.
The identical controls pass with this bridge. This is not a missing-symbol
compiler failure or evidence that desktop adoption already works.

The opt-in `--transport=unix-v1` path connects actual `cmdChat` provider
callbacks to the kernel's stable Reader/Writer. Ordinary stdio remains the
default. Scope binds provider, selected account, profile/runtime homes,
support namespace, project and tab. Descriptor publication is complete,
private and exclusive, excludes bearer bytes, and checks owned inode
identities during cleanup. `EndpointDone` follows owned endpoint closure
attempts: it does not prove artifact absence, join every handler, or replace
Stop acknowledgment and callback completion receipts.

Qualification on 2026-10-15 convicted and repaired two draft defects:

- Creating a missing selected vendor home changed its scope when an existing
  parent was a symlink. A real-filesystem direct-parent control passed while
  the symlink-parent control failed. Resolving the existing ancestor before
  appending missing components makes both pass without creating state;
  dangling links and other unresolved ancestors still fail closed.
- Explicit standard privacy could coexist with effective incognito from the
  flag or environment. Actual built CLI children then published a standard
  endpoint before any provider execution. Both mixed-input cases now refuse
  before publication because both provider dispatch paths pass effective
  incognito into transport admission. The same observer proves standard
  admission still publishes. All three owned children are waited; observation
  deadlines are inconclusive, not privacy-bug evidence. Private stdio
  behavior remains unchanged; private reconnect retention is not implemented.

The preregistered four-parent/eight-node sample passes: incomplete metadata
cannot publish, a held local fake-Claude turn completes after authenticated
owner replacement, Stop acknowledges and joins that original fake provider,
and real closed-stdio diagnostics distinguish ordinary stdio from unix-v1.
A compile-preserving omission of SIGPIPE protection fails on the real
child's broken-pipe signal; exact source restoration passes the unchanged
positive. The original-turn witness checks proxy/provider PID and birth,
SDK/turn identities, one observed prompt/spawn, replacement generation,
original result and cheaters representing replacement/resume/replay. Its
terminal input count is a snapshot, not proof about all possible late writes.
No installed provider, Codex/Gemini live-turn continuation, or desktop UI
was exercised.

Focused regression passes: 21 command transport parents/40 nodes,
39 kernel parents/68 nodes, 13 fake-provider compatibility parents/52 nodes,
and three built-CLI parents/13 nodes, with no failures or skips. Node counts
include parent aggregates and subtests, not distinct independent scenarios.
The compatibility selection includes current upstream steering/capacity
and privacy behavior without invoking real providers. The prepared head is
recorded in the coordinator handoff. No whole-repository, installed-app or
delivery claim follows from these focused gates. The original draft and raw RED/GREEN receipts are
retained privately with source pins; normal integration is still required.

Residual acceptance remains explicit: Swift bootstrap, durable checkpoint
or outbox before acknowledgment, authenticated lease-to-ledger cleanup
protection, and provider-specific continuity. Kernel ACK means the client
asserted persistence; these tests do not certify a disk checkpoint. A failed
Stop reply can defer kernel closure; the CLI bounds the unresolved wait and
then closes, but this exact failed-reply branch has no dedicated control.
Do not infer an ACK, artifact cleanup or provider join from terminal state.

## Current-main bridge requalification, 2026-10-17

The retained preparation was rebased without conflicts onto `a1fb568f`.
The actual main Cobra command boundary compiles under a source overlay and
fails only the absent `--transport` capability assertion; the healthy existing
chat-flags companion passes. Matching candidate controls pass. This RED
qualifies an added capability rather than an existing stdio defect.

The criteria-first sample passes six parent methods and ten test nodes, with
zero failures or skips. It observes an original held fake-Claude turn, forced
owner A exit, authenticated owner B generation replacement, and completion in
the same proxy/provider/turn with one observed request and spawn. Replacement,
resume and replay cheaters fail the validator. Explicit Stop is acknowledged,
the proxy joins and the original provider birth is absent. Partial metadata
writers refuse publication. Real stdio diagnostics die by SIGPIPE while the
opt-in proxy survives. Omitting only the opt-in SIGPIPE subscription through a
compile-preserving overlay produces the intended broken-pipe failure; the
unchanged source passes the identical control. Direct fixture children are
joined and recorded original provider births are absent. These controls do
not establish that every possible escaped descendant has joined.

Focused bridge regression passes 24 parents and 43 test nodes; the final
kernel run passes 42 parents and 71 nodes; fake-provider compatibility passes
11 parents and 48 nodes, all with zero failures or skips. Counts include
parent aggregates and subtests, and overlap the sample. The new kernel
capability control compiles on main, fails its runtime check for a separate
endpoint receipt, and retains a passing final-drain companion. On the
candidate it witnesses a terminal callback with a still-connectable listener
and open endpoint receipt, followed by Close, the receipt, observed absence of
the fixture's unreplaced owned endpoints, and listener refusal. The receipt
does not strengthen the old Done contract or guarantee successful cleanup,
handler joins or Stop acknowledgment.

The first complete CLI acceptance attempt failed this unit's ordinary-stdio
EOF control: the original provider had recorded the exact expected stdin EOF,
but the host then exited by SIGPIPE after losing its sole app reader. The
test incorrectly required exit zero even though the separate real diagnostic
contrast establishes stdio SIGPIPE as legitimate. The raw failed full run and
original fixture remain retained. This is a corrected test assertion; product
bridge and provider behavior were unchanged. The control now verifies the full
original provider/turn/one-spawn receipt, then accepts only a joined natural
exit or actual SIGPIPE. Real exit-seven, other-signal, unjoined and spoofed
signal-text controls refuse; unix-v1 still requires a clean exit. The repair
sample passes five parents and eleven nodes, and the final exact discriminator
check passes two parents and six nodes, without failures or skips. These
targeted results preceded the repeated complete acceptance run below.

Private criteria, source overlays, raw JSON logs, exit receipts and the
retained failed diagnostic fixture are under
`orchestration/evidence/codex-chat-adoption-20261017/` in the support directory.
The final qualification source `70328dd8` normally rebased all three bridge
commits onto whole accepted main `3ea07927`, including provider ownership,
privacy traversal and native routing work. All thirteen bridge source/test/doc
pins stayed identical across these adoptions; only the roadmap incorporated
independently landed records. Complete root checks then passed naturally on
that frozen source:

- Complete CLI: 4,562 passing nodes, zero failures or skips.
- Complete E2E: 1,335 passing nodes, zero failures and six existing optional
  skips: `TestRouteDeterministic`, `TestSiteDocsBrowser`,
  `TestSiteDocs637LocalStarterSearch`, `TestSiteLaunchBrowser`,
  `TestSitePolishBrowser` and `TestSiteReferenceOfflineBrowser`.
- Bridge race selection: 45 passing nodes, zero failures or skips.
- `go vet ./...` and `go build ./...`: exit zero.

Complete kernel race qualification is an explicit reuse: 42 parent tests and
71 passing nodes, zero failures or skips, from combined-source `9b4ce75b`.
All sixteen tracked kernel files and the complete package tree are byte-exact
at the final source; receipt and raw-output hashes are pinned. It was not
silently rerun or claimed to cover changed code. Complete checks used the
cached Go 1.27.2 executable, local toolchain, no dependency downloads,
`nice -n 10`, `GOMAXPROCS=2`, `-p=2`, and a fresh isolated HOME/support/TMP
environment. `root-gates-v2/TERMINAL.json` retains the complete verdict and
source checks; the initial failed `root-gates/` run remains separate.

The initial complete CLI attempt remains a failed acceptance attempt:
4,547 passing nodes, one failed own stdio assertion and one skipped import
control. Its test-only repair changed no bridge product bytes. The final
complete CLI run has no skipped import control. Normal hooks passed on the
prior coherent qualification commit; this documentation/roadmap record
proceeds through normal hooks and coordinator landing. No install or restart is
part of this qualification.

The bounded opt-in CLI prerequisite `t-7781b41d` is qualified and marked done.
Mission 768 stays `now`; true app adoption `t-5158b9d9` remains open. Swift bootstrap,
durable checkpoint/outbox before ACK, authenticated lease-to-ledger protection
and provider-specific continuity remain required. No install, live provider,
paid request, app restart or end-user survival is claimed.


## Later startup-source review (2026-10-21)

At `5bbddfd6`, `CommandemApp.swift:651-660` calls the default-off unix-v1
reservation helper before ordinary orphan reconciliation. The source can
reserve an eligible saved transport; this is a partial Swift startup seam,
not default restart survival. It does not close the preceding true app-adoption
task or establish durable checkpoint/outbox-before-ACK, authenticated lease
protection, provider continuity, installed-app recovery or live restart
qualification. This review performed no process adoption or runtime check.
