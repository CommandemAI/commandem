---
mission_id: m-9a41596e
---
# Archived provider-neutral chat waiting recovery

Mission: m-9a41596e (archive recovery), task t-6b40e1da.

## Trigger and archive verdict

The owner asked that unfinished archived work be preserved and reviewed against
current main. The `claude-waitany` archive contains a provider-neutral waiting
signal that is absent from the reviewed main baseline, 81d4eb30. KEEP the useful
signal and its consumers, adapted to current runtime ownership. Original archive
bytes remain in the support directory's `orchestration/workbench-archive/`.
The lane ledger is not a substitute: it records historical addresses and does
not certify a live process or whether a turn has completed.

The recovered files span `internal/agents/{agents,chat,agentproxy}.go`, the
project wire model, registry projection, rules, and the native App/Model,
Window, ProjectSwitcher and PolarBear consumers. The stream snapshot schema
and generated TypeScript, Kotlin and C# clients acquire two optional fields.
No old archive roadmap blocks or obsolete versions of these files are restored.

## Evidence and mechanism

Before treatment a finite fake agent delivered its result through the real
`ChatViaAgent` loop, yet the persisted neutral flag remained false. The opposite
control observed false before completion. The proxy and decoder were joined.
The first archive port then exposed three independent state defects: clearing
one provider erased a sibling wait; a task update erased the observation; and
a chat update refreshed an unrelated executing task's timestamp. Separate rule
coverage showed the human waiting annotation was still Claude-only.

The repaired state keeps at most 128 owner entries per project. Each live proxy
uses its conversation identity; completion adds only that observation, and the
next turn or normal exit clears only that owner. The displayed provider is one
stable member, not a roster. Task writes preserve this independently owned
metadata, and chat writes do not refresh task freshness. Identity values are
bounded. Incognito chats do not persist these observations.

Claude's existing `WaitingInput` remains a separate transcript/stall input.
A non-Claude completion never writes it. The native `hasWaitingChat` predicate
and the Go rule predicate combine legacy Claude and neutral metadata only for
ambient waiting: activity sort, summary, sidebar/window/switcher status, dock
mood and quiet-to-active grouping. Attention retains precedence; this adds no
permission grant or notification.

## Validation and confidence

Raw source freezes, receiving witnesses, baseline failures and matching runs
are retained under `orchestration/evidence/codex-archive-recovery-20261020/`.
`waitany-baseline-r1` fails the delivered neutral result; first-port controls
retain the sibling/task failures; `waitany-tag-red-r1` retains the missing
annotation. `waitany-matching-r1` passes the same six tests. Additional controls
exercise two panes of the same provider, map-copy isolation, persistence and
owner-count admission. Native tests decode older and new payloads and exercise
summary, sorting and dock mood through the actual model.

The first four-package race run passed 990 test nodes and skipped five opt-in
live probes, then reached the 240-second package deadline in a resume fixture.
Rules, registry projection and contract packages passed. This is retained as a
deadline failure, not a certified hang or inherited product defect. A focused
43-node affected race rerun, including that resume class, passed. The
coordinator independently observed a 259-second full agents race pass under
similar load and will run the package again at integration with its normal
bound; that observation suggests insufficient time, not source attribution.
All 31 indexed TypeScript/Kotlin artifacts match the canonical pinned offline
generator bytes (r2, 196.876 seconds). The first 180-second attempt was incomplete.
Selected real stream/schema CLI race checks pass all 15 nodes; scoped vet and
CLI build pass. Native acceptance remains pending: the first native attempt
ran zero tests because SwiftTerm Metal compilation failed.
Clearing xcrun's cache under the same private environment did not repair lookup,
and explicitly selecting the installed Metal toolchain also failed. The cryptex
mount is readable, so a denied-mount explanation is unsupported. The exact
private-environment discovery mechanism remains unknown. These negatives are
retained separately from product behavior. The coordinator requested source-only
patch delivery and owns focused/full native and ordinary commit acceptance on
the host before integration. No commit gate has been bypassed.

These are persisted observations, not certified current liveness. A crash may
leave an owner entry; old writers may drop additive fields; the owner bound
may refuse further observations. Those cases are not solved by this unit.
Mixed-version crash reconciliation and stronger liveness claims need separate
mechanism evidence. No live provider call validates this recovery, and no
provider or app restart is required or performed by the preparation lane.
