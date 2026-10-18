---
mission_id: m-ad137ec2
---

# Owned notification command shutdown: preregistered boundary

## Trigger, evidence and hypothesis

The bounded notification transport qualifies direct Start/Wait ownership while
its caller stays alive. A final source audit found that `cmdNotify` still
starts its owned-reminder watcher with a bare goroutine and returns when the
attention watcher returns. Its deferred signal cancellation does not join the
owned watcher. The daemon's existing errgroup does join its watcher and is not
part of this change. No live orphan, notification or user-visible shutdown
failure has been observed; the command lifecycle gap is source-derived until
the controlled production-seam discriminator below runs.

## Frozen criteria before source/test implementation

* Extract the current `go owned(ctx); return attention(ctx)` command lifecycle
  into a private helper used by the real `cmdNotify` closures. Preserve its
  behavior in the baseline. Tests must call that helper, not a copied model.
* Start one real owned fake child through the qualified notification transport.
  It reports its PID and exact argv through owned pipes and blocks. Only after
  the attention callback receives that receipt may it return a sentinel code.
  Keep the original parent context live. At command-helper return, its owned
  watcher must have completed the exact child's Wait; no fixture release may
  be needed. The unchanged bare-goroutine extraction is expected to FAIL this
  criterion because it returns while the child remains live. Cleanup cancels
  the parent and joins that exact child. A watchdog release is safety cleanup,
  never a passing result.
* Treatment is permitted only after that RED is observed: derive an owned
  child context, cancel it when attention returns, and join the owned watcher
  before returning the unchanged attention result. The production closure
  must use its PASSED derived context for both the watcher and the sender;
  capturing the still-live outer context would deadlock the join.
* Retain healthy counterparts: a fake child already completed before attention
  returns, parent cancellation after actual child readiness, and an idle
  zero-interval watcher. Preserve attention return codes and directive watcher
  behavior. Interrupted child outcomes remain unknown; success remains
  adapter acceptance, never desktop-display evidence.
* Treat readiness or cleanup watchdog expiration as invalid instrument evidence,
  not a timing-performance result. Observe PID/argv delivery, one Start and one
  Wait, controller join and no automatic replay. No actual OS notifier, shell,
  provider, API, native UI or desktop activation is authorized.

## Exact partition and stopping rules

Narrow `cmd/commandem/notify.go` routing, a private lifecycle helper in
`cmd/commandem/reminders_notify.go`, new
`cmd/commandem/owned_notification_shutdown_test.go`, and this causal document.
No daemon, attention policy, directive policy, store schema, roadmap, generated
CLI output or platform notification argv changes. Root owns the roadmap.

Freeze the behavior-preserving extraction and test/source pins before baseline
Go execution. Report the actual RED, then apply only the minimal join fix and
run the unchanged discriminator, focused notify/reminder tests and race tests.
No repeated passed gates absent changed source or a new concern. A later full
suite and actual OS notification display are outside this unit.

## Status

The frozen behavior-preserving extraction produced exactly one expected RED
and three healthy passes (18.758 seconds, natural exit 1). The actual helper
used by `cmdNotify` returned attention code 37 while its original parent was
live and child PID 73758 had not completed Wait. Cleanup cancelled the parent,
then joined that same child's Start 1 / Wait 1 receipt; no safety release or
watchdog was required. The actual watcher retained one unknown durable claim
and one untouched pending remainder. No user-visible orphan was observed.

The only treatment was in the private lifecycle helper: derive a child context,
start the owned watcher with it, and defer cancellation plus joining that
watcher before returning the unchanged attention result. The production closure
uses the passed child context for BOTH the watcher and notification sender;
attention/directive callers retain the original context. The unchanged four
tests then passed (29.761 seconds, natural exit 0). Actual child PID 83099
reported exact argv, Start 1 / Wait 1, and `watcher_joined_at_return=true` while
the original parent stayed live. Its interrupted outcome remained unknown,
with the second due reminder still pending.

Focused notification/reminder/focus coverage passed 55 normal nodes and 110
race nodes (`-count=2`), with zero failures or skips. Both processes exited 0
naturally; controller-reaped and group-absence receipts are retained. Store
package and public listing/creation journey tests were not repeated: their
production sources did not change in this unit. No full CLI or Go suite ran.

Evidence is under the private orchestration directory
`evidence/codex-owned-notification-shutdown-20261017/`: production pre-extraction
snapshots, frozen baseline source/pins, baseline/treatment JSONL and result
files, and focused results. These runs used the cached Go 1.27.2 SDK with its
executable hash recorded, private HOME/support/TMP/build cache, a shared offline
module cache, nice 15, two Go workers and explicit child umask 022.

Confidence is limited to the extracted production lifecycle, actual reminder
watcher and controlled owned child. The sender's finite 10-second child budget
is distinct from whole-watcher completion: file locking, filesystem operations,
ownership callbacks and arbitrary legacy attention/directive senders are not
proven hard-bounded. The join is cooperative with the existing watcher/context
contract. Actual OS notification display, Linux/Windows runtime, live daemon
shutdown and unrelated watcher ownership remain unqualified. This unit does
not complete broad D6 or retrospectively strengthen the earlier transport
record.
