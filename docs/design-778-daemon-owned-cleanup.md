---
mission_id: m-ad137ec2
---
# Mission 778: defensive daemon startup cleanup

## Trigger and source audit

Bounded child `t-bba82fa2` follows the qualified notify-command join and a
separate daemon lifecycle audit.
Normal daemon cancellation already waits its errgroup. Its owned watcher and
sender receive the same group context, the watcher calls the sender
synchronously, and every started owned notification child is waited before
the sender returns. That source chain does not need an ordinary-shutdown fix.

Two optional-web setup returns occur after workers start and before the
daemon's final `g.Wait`. The outer deferred cancellation does not itself join
workers. The existing `buildWebServer` always returns a nil error, so its
error branch is currently dormant; no actual `os.Executable` failure was
observed. This is a defensive fault-injection unit, not a claim of an observed
leaked daemon or notification on the owner's machine.

## Criteria before extraction, baseline or treatment

1. First extract the existing group startup/Wait lifecycle without changing
   behavior. The actual `cmdDaemon` must route its existing worker launches,
   optional-web initializer and logging through the helper; a copied surrogate
   does not count. Preserve launch order, contexts, flags, diagnostics and
   return codes. No new cancellation or join belongs in this baseline.
2. Inject a late-initializer sentinel only after the real
   `runOwnedReminderWatcher` has admitted the first of two due reminders and
   the real transport has started the controlled test executable. Require its
   exact PID and argv readiness receipt before releasing the initializer.
   The test process never starts a real daemon, listener or OS notifier.
3. At the extracted production helper's return boundary, while the supplied
   parent is still live, the contract requires the owned watcher to have
   joined. Current behavior is expected to return the sentinel before that
   join. An unfinished invocation plus a started-child receipt discriminates
   this case; no missing readiness, elapsed sleep or quiet PID scan qualifies
   a RED. This helper boundary precedes `cmdDaemon`'s existing deferred parent
   cancellation; the test must not falsely label it an observed real command
   return or assert that cancellation never happens.
4. Cleanup explicitly cancels and joins the exact owned child and watcher.
   Require Start 1 / Wait 1 for the delivered PID, interrupted/unknown rather
   than fabricated display success, and one claimed/unknown reminder plus one
   untouched pending tail. A setup watchdog, forced safety release or failure
   to join is INVALID, not the intended semantic failure.
5. Opposite controls: successful startup followed by parent cancellation must
   already join; a parent canceled before startup admits no resolver or child
   and leaves both reminders pending; a healthy zero-exit fake child retains
   adapter acceptance only, with display unobserved. All waits are driven by
   channels/pipes; wall-clock bounds are setup/cleanup watchdogs only.
6. Freeze the behavior-preserving production extraction, test and document
   before the bounded baseline. No cancellation/join treatment until actual
   evidence is reviewed by root. If the expected contract does not fail, stop
   and report it instead of authoring a speculative fix.
7. Exact eventual scope: `cmd/commandem/daemon.go`, new
   `cmd/commandem/daemon_owned_cleanup_test.go`, and this document. No web
   implementation, legacy attention transport, store, OS notification,
   provider, native build, settings, roadmap or installation edits. Root owns
   roadmap/integration and any later treatment authorization.

## Limits

Even a successful owned-child join is not a global hard shutdown deadline:
filesystem/store work, ownership callbacks and the legacy attention sender
remain cooperative or separately bounded. Broad reminder daemon acceptance
and real notification display are outside this unit.

## Actual results

The behavior-preserving extraction routed the actual `cmdDaemon` initializer
through `runDaemonSubsystems`. Removing its one extra indentation level
restored the complete original startup/logging block byte-for-byte; the normal
Wait/error block also remained byte-identical. The wiring control parsed the
actual command and confirmed that its initializer still contains the owned
watcher/sender, attention watcher and optional-web setup calls.

On that frozen extraction, the bounded baseline ended exit 1 in 16.752 seconds:
exactly one intended helper-boundary early-return failure and four healthy
controls passed, with no INVALID/setup/watchdog result. The initializer saw
the exact fake child PID/argv receipt before returning its sentinel 37.
The helper returned while the original parent remained live and the watcher
had not joined. Explicit cleanup then canceled and joined that same child
(Start 1 / Wait 1, no adapter acceptance), leaving one claimed/unknown reminder
and one pending tail. Normal cancellation already joined, pre-cancellation
started no sender, the healthy fake child preserved adapter acceptance, and
the real-command wiring control passed. This is defensive injected evidence
at the shared production helper boundary, not a real daemon invocation or
an observed failure of `os.Executable` or `buildWebServer`.

After root reviewed that result, the helper alone gained a derived child
context and deferred cancel plus group join on every return. The original
parent remains live on the injected startup-error path, initializer codes
are unchanged, and the normal Wait/error grading remains verbatim. The
identical five controls then passed, exit 0 in 22.085 seconds: the exact
interrupted child was joined before helper return. Test bytes were unchanged
between baseline and matching.

Expanded focused checks covered the existing owned notification transport,
notify-command join, reminder watcher/CLI fixtures, attention diff/notify
fixtures and web construction without a listener. All 53 test nodes passed
normally (3.204 seconds) and all 53 passed under `-race` (25.536 seconds),
zero failures or skips. All fake children retained their exact Start/Wait
accounting; display remains unobserved. No actual daemon, HTTP listener,
OS notifier, provider, real permission probe or native application was run.

The bounded launchers used the pinned cached Go 1.27.2 SDK, private
HOME/support/TMP roots and build cache, shared module cache with network
fetching disabled, jobs 2, nice 15 and explicit child umask 022. All Go
controllers were waited, process groups were absent at closure, and frozen
source pins stayed identical within each run. Private evidence lives under
`cm-daemon-owned-cleanup-20261017`, including the original-source extraction
proof, baseline, matching and focused-result receipts. No full Go/CLI/e2e
chain was run; broad D6 acceptance and the cooperative bounds above remain
open.
