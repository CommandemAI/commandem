---
mission_id: m-ad137ec2
---

# Owned reminder notification transport: bounded qualification

## Trigger and source evidence

The first bounded D6 notify runtime is on main d020dcd1. Its sender seam is
qualified with injected receiving controls, not live desktop notifications.
Read-only follow-up identified two narrower boundaries:

* `notify_linux.go` explicitly returns nil when `notify-send` is missing. The
  owned reminder store interprets a nil Sender result as delivered, so the
  inherited Linux skip convention cannot be used as delivery evidence. This
  is source-derived; no Linux runtime failure has been observed in this lane.
* Darwin/Linux use synchronous `exec.Command(...).Run()` without a context.
  The new watcher checks context before admission, but cannot interrupt an
  already-blocked sender through that interface. A live hang or orphan has
  not been observed. A controlled owned-child discriminator is required before
  treating this as a runtime conviction.

No behavior change is justified by those source observations alone. This
document freezes the next discrimination plan before test/helper authoring.
It does not authorize a real notification or any provider invocation.

## Exact proposed source partition

* NEW `cmd/commandem/owned_notification_transport.go` and its test file:
  one private platform argv factory, resolver/child invocation, and bounded
  owned sender bridge. No public command or replacement channel.
* NARROW `notify_darwin.go`, `notify_linux.go`, `notify_windows.go`: extract
  their command specifications into that same private factory. Preserve the
  existing `sendNotification` signature and legacy behavior, including the
  attention watcher's logged Linux skip. Do not duplicate platform argv rules.
* NARROW `notify.go` / `daemon.go` / `reminders_notify.go`: owned sender
  closure uses the context-bound bridge; attention sender stays unchanged.
* NARROW `internal/agentreminders/delivery.go` and its existing tests: typed
  pre-start-unavailable and started-but-unknown outcomes. Preserve stored
  states and the no-replay rule.
* This causal document; root owns the roadmap. No Inbox, Swift, vocabulary,
  schema generator, provider, VM, install, restart, push or native scope.

The plan below was frozen before source/test authoring and received root/peer
clearance. The final results are recorded separately below; the original
source-derived Linux observation remains distinct from the new-feature
instrument qualification.

## Routine defaults and exact outcome meanings

`notifySender` stays unchanged. The owned production closures capture the
watcher context and call a private bridge that uses the shared platform argv
factory. Legacy attention notifications keep their existing entry point and
behavior. Missing Linux tools must not be reclassified for unrelated callers.

The owned bridge derives a finite child deadline from the parent context.
Proposed default policy: 10 seconds, overridden by any earlier parent deadline.
This is a resource bound, not an empirically validated OS-notification latency
promise. Tests use readiness/cancellation events and verify the configured
deadline; no production timeout is widened to make a test pass.

Transport outcomes are distinct:

* Unsupported platform or resolver refusal before Start: unavailable, zero
  external child starts, fixed `notification_unavailable` failure reason.
* Start error before a child exists: fixed invocation failure, zero starts.
* Started child is cancelled or reaches its derived deadline: wait/reap that
  exact owned child, retain `delivery_unknown`, and never auto-replay. An
  interrupted process might already have submitted a notification.
* Started child exits nonzero: retain a fixed failure reason without raw
  stderr; never auto-replay.
* Started child exits zero: adapter invocation accepted. Actual desktop
  display is UNKNOWN, even if the existing bookkeeping state is `delivered`.
  Do not rename an existing persisted state or claim that exit zero proves
  the owner saw a notification.

The existing `DeliveryResult.Attempted` counter counts calls to the injected
Sender, not OS process starts. It must be documented as such. New common-helper
receipts distinguish resolver calls, successful Start and completed Wait.
An unavailable outcome can therefore have one Sender call and zero external
starts; no claim may equate those quantities.

## Controls frozen before implementation

1. **Unavailable versus healthy resolver.** A fixed resolver returns not-found
   for the requested command name. The bridge returns a typed unavailable
   outcome, no child factory Start occurs, and the reminder cannot become
   delivered. Its healthy counterpart resolves only to an owned fake binary.
   Darwin exercises the common helper; actual Linux adapter execution remains
   unqualified until a real Linux run exists.
2. **Real child, exact treatment.** The resolved fake is the current test
   executable in an explicit fixture-only mode. It reports its PID and exact
   received argv through owned pipes, then exits zero. Assert shared platform
   command specification, one Start, one Wait, and adapter acceptance. It does
   not call osascript, notify-send, System Events, a shell, a provider or an API.
3. **Event-driven cancellation.** The fake child reports readiness and blocks
   on an owned release pipe. Cancel the parent only after that receipt. The
   context-aware transport must return and reap the exact child without a
   fixture release. A deliberately unbounded transport must fail this control;
   release its fixture and wait/reap during cleanup rather than leave it alive.
   A controller watchdog bounds a broken test; it is not a successful outcome.
4. **Derived deadline.** The fake-child launch seam observes a bounded context
   deadline no later than the configured policy and any earlier parent bound.
   A controlled deadline-exceeded context after readiness must produce unknown,
   not delivered or a fabricated confirmed failure. External display stays
   unknown in both successful and interrupted cases.
5. **Admission and restart.** With two due records, interrupt the first started
   child. The first stays unknown, the second stays pending/unclaimed, and a
   reopened store never replays the first. Healthy, future, cancelled and
   ownership-refused counterparts retain their existing assertions.
6. **Legacy preservation.** Shared argv extraction keeps the existing Darwin
   escaping, Linux command arguments and Windows unsupported behavior. No
   actual OS notifier is launched by a test. Default reminder rows/JSON and
   existing attention sender behavior remain unchanged.

## Grading and execution boundary

New helper/mutant controls must be labelled new-feature instrument results;
missing symbols, unknown flags and compile errors are not mechanism REDs.
If the existing adapter can be exercised safely through a fake executable,
identify that exact source and distinguish its actual candidate RED from a
copied/common-helper instrument result. Preserve baseline source and receipts
before treatments. Run only root-authorized focused normal/race controls with
private HOME/support/TMP/build cache and shared offline module/pre-commit caches.

## Observed results and final source

The preserved baseline is a deliberately weak implementation of the NEW
transport seam: resolver errors returned nil and the fake child ignored its
context. This is a new-feature instrument RED, not a claim that the old
platform adapter was executed on Linux or observed hanging on the owner's
desktop. Six expected failing leaves were delivered: unavailable transport,
cancelled child, deadline-interrupted child, real-child/store cancellation,
typed store unavailability, and typed store interruption. There were no
unexpected failing leaves. The baseline controller exited 1 naturally;
watchdog fixture releases and exact-child Wait receipts were retained.

The treatment uses `exec.CommandContext` with a 10-second child budget (or
earlier parent deadline), calls Start once and Wait once after a successful
Start, and returns the typed unknown outcome after interruption. The store
retains that durable claim as unknown and stops the sweep before claiming
later due records. Unavailable-before-Start becomes the fixed
`notification_unavailable` failure, never delivered. Successful exit means
adapter acceptance only. The common command factory preserves Darwin argv
and escaping, Linux argv and its legacy logged missing-tool nil result, and
the exact Windows unsupported error. Only owned-reminder watcher closures
use the bounded transport; attention/directive callers remain on the legacy
entry point.

The unchanged matching discriminator suite passed all 16 named nodes. Further
focused gates passed: store package 39 normal / 78 race nodes (`-count=2`),
CLI notification/reminder/focus coverage 51 normal / 102 race nodes
(`-count=2`), and the compiled public reminder lifecycle journey 1 node.
All five focused processes exited 0 naturally, with no timeouts. Receipts
record each controller reaped and its process group absent. The interrupted
session's completed receipts were inspected on resume; passed gates were not
rerun merely because the turn was interrupted.

Evidence is retained in the private orchestration directory
`evidence/codex-owned-notification-transport-20261017/`: baseline and treatment
source snapshots/pins, JSONL logs, `baseline-results.json`,
`treatment-results.json`, and `focused-results.json`. The runs used private
HOME/support/TMP and a private Go build cache, shared offline module cache,
two Go workers, and explicit child umask 022. Named process checks on resume
found all seven recorded baseline/treatment/focused controllers absent.

Additional offline compilation-only checks produced Linux amd64 and Windows
amd64 cmd-package test binaries with `CGO_ENABLED=0`; both exited 0 and neither
binary was executed. These used the cached Go 1.27.2 SDK pinned by executable
SHA-256, with results in `crosscompile-results.json`. They qualify shared
factory/wrapper compilation, not either platform's runtime behavior.

No real OS notifier, provider, API, shell or desktop activation was invoked.
Linux runtime, notification display, descendants spawned by an actual OS
adapter, full-Go acceptance and broad D6 completion remain unqualified.
The helper/store tests join their exact started child while the caller remains
alive. The daemon uses its existing errgroup to join the owned watcher, but
`cmdNotify` starts that watcher as a bare goroutine and does not join it before
returning. Consequently whole-command shutdown child closure is NOT qualified
by this unit; the context-aware helper does not by itself prove that the
process stays alive long enough for the goroutine to finish.
