---
mission_id: m-ad137ec2
---

# Agent-owned reminders: bounded notify runtime

## Trigger, evidence, mechanism

Owner decision D6 in `design-agent-builder.md` permits reminders owned by a
project agent definition, optionally linked to a Mission, delivered only through
existing notify/inbox channels. At b4c792ab, `reminders.go` lists and cancels only
snoozes and focus; neither an owned store nor a due-delivery path exists. This is
a new capability, not a historically reproduced reminder-delivery defect.

This unit implements the existing notify channel only. Inbox integration,
native reminder-panel parity, automatic retries, recurring schedules, calendar,
email and executable actions are outside this unit. D6 as a whole stays open.

## Frozen interface and routine defaults (before implementation)

```
commandem reminders Project --add TEXT --owner SLUG [--mission m-id] --at RFC3339
commandem reminders --include-owned [--json]
commandem reminders --disable owned:ID
```

`--owner` is a project definition slug, not the globally provider-valued
`--agent` flag. The project must be registered, its definition must load through
the existing agentdef store, and any supplied Mission must exist in that
project's current manifest. These references are checked again before delivery.
A missing owner/project/Mission prevents sending and records a fixed reason.

The default reminder rows and JSON envelope are unchanged. New owned rows are
opt-in with `--include-owned`: the old native panel interprets all non-focus
rows as snoozes, so it must not receive the new rows. Creation prints the opt-in
discovery command. All owned states remain listable and cancellable. Cancellation
cannot retract an attempt that has already begun.

One bounded local `owned_reminders.json` file is schema-versioned, written
atomically with mode 0600, and mutated under a required cross-process lock.
Reads tolerate a future schema, writes refuse it. Corruption is quarantined;
nonregular files are refused. No credential or command field exists. Text is
bounded at 1024 runes, record count at 1024, and reads at 2 MiB. No compaction
silently removes failures or unknown deliveries; an exhausted store refuses new
records.

Only the existing user-started `notify` watcher and `daemon --notify` schedule
delivery. Nothing installs or starts itself. A persisted pre-send claim admits
one attempt; it is never automatically reclaimed. Success records delivered;
explicit sender failure records failed. A process interrupted after claiming
leaves `delivery_unknown`, not a fabricated delivery or automatic retry. The
sender may have delivered before the interruption: exactly-once external
delivery is not claimable. Store locks are not held while invoking a sender.

## Criteria and discriminators, written before source/tests

1. With an injected clock and receiver, a due owned record sends its exact
   project/text once; future and cancelled records send nothing.
2. Competing claimers and a reopened store never send the same record twice.
   A deliberately weakened claim that admits a non-pending record must make
   the repeat/restart discriminator fail. This is a NEW-FEATURE INSTRUMENT RED,
   not a missing-symbol/flag historical defect.
3. A persisted interrupted claim remains visibly `delivery_unknown` after a
   reopen and sends nothing; sender error remains visibly failed with a fixed
   reason. Failed claim persistence sends nothing.
4. Missing project/owner/Mission refuses at ingress and prevents an already
   created reminder from delivering. No raw sender/profile data enters errors.
5. Every state can be cancelled; future schema, symlink/nonregular and oversized
   state never get overwritten; corrupt original bytes survive quarantine.
6. Legacy default rows/JSON are unchanged; opted-in rows and creation/disable
   commands are covered with fake registry/project files. Existing focus/snooze
   controls remain passing.
7. Notify wiring uses an injected receiver in tests. No real OS notification,
   provider, native app, calendar, email, API or paid call is made.
8. Independent pre-execution review identified an introduced shutdown gap:
   cancellation by the first of two due receiving calls must leave the second
   pending/unclaimed. A separate defensive extension requires an opaque future
   document with an incompatible `reminders` field to remain byte-identical and
   visibly unknown, never quarantined or presented as empty. Changing the type
   of an existing field is outside the additive producer contract; this is not
   a historically supported-input failure. Compatible additive future data must
   remain inspectable.
9. A separate-descriptor lock probe at the quarantine seam must be excluded.
   This is a new-feature coordination control, not evidence of an observed live
   lost update. A missing-file list still creates no state or lock.
10. A future schema with more than this binary's record limit but within its
    byte-read limit is bounded unknown, without quarantine or changes. This is
    additive count growth, so an old binary's local cap must not relabel it as
    current-schema corruption. The current-schema record cap remains enforced.

## Grading

Local author qualification on the b4c792ab workbench base, 2026-10-17:

| Criterion | Verdict | Observed evidence |
| --- | --- | --- |
| 1: due / future / cancelled receiving | PASS | Injected receiver gets the exact due project/text; future/cancelled counterparts remain unsent. |
| 2: claim exclusion and restart | PASS | Two owned processes and twelve concurrent claimers admit one claim. The deliberately weakened pending-state guard failed the repeat-claim discriminator; exact source was restored. This is instrument qualification, not an inherited product-defect RED. |
| 3: interruption and failure visibility | PASS | Claimed-but-interrupted, cancelled context after claim, and failed final persistence remain unknown; raw sender/ownership canaries do not enter persisted reasons. Failed claim persistence invokes no sender. |
| 4: current ownership | PASS | Removing the registered project, project definition or linked Mission after creation produces a fixed failure reason and zero receiving calls. |
| 5: cancellation and storage | PASS | All five states cancel; current size/count/identity/regular-file controls pass. Corrupt bytes survive quarantine; compatible future schemas read while writes refuse. |
| 6: public surface and legacy compatibility | PASS | Root-Cobra controls preserve default human/JSON rows and focus/snooze cancellation. One compiled-public-CLI journey creates, retains byte-identical default JSON, explicitly lists and cancels an owned record, retaining private settings/manifest/definition bytes and never invoking fail-if-called providers. |
| 7: existing notify wiring | PASS, injected only | Production companion watcher delivers through its receiving seam. No real OS notification or native panel was exercised. |
| 8: shutdown / defensive opaque future data | PASS | Actual candidate shutdown RED was one receiving call with states delivered=1, failed=1; restored code leaves delivered=1, pending=1. The defensive incompatible-future fixture first moved the file into quarantine; restored header-aware handling reports unknown and preserves exact bytes. Existing-field type changes remain outside additive producer compatibility. |
| 9: quarantine exclusion | PASS, coordination control | Separate-descriptor TryLock initially acquired at quarantine (RED); serialized existing-file List excludes it (GREEN). No live lost-update incident is claimed. Missing reads create neither a store nor its parent. |
| 10: bounded future count growth | PASS | Future MaxRecords+1 within the byte bound initially quarantined (RED); narrow future-bound handling returns unknown without modifying bytes. Current-schema cap and compatible-future controls still pass. |

Final changed-package normal run: 14 parent tests / 37 pass events, zero failures,
4.272s. Final package `-race -count=3`: 111 pass events, zero failures, 13.760s.
Focused CLI/notify/focus controls: 22 parent tests / 37 pass events, zero failures;
`-race -count=2` repeated those 74 events without failure. The added public CLI
journey passed once through the real built binary in 10.688s. These are focused
author gates, not an unfiltered full-Go claim.

Receipts and frozen preimages are under the local orchestration evidence folder
`codex-owned-reminders-20261017`. Explicit process mask was 022, builds were
nice15/p2/GOMAX2 with an offline cached toolchain and private HOME/support/TMP/build cache.
Existing module and pre-commit environment caches were shared.
No deadline fired or process signal was used. Direct controllers were waited;
a later named PID/PGID census recorded all their groups absent. The census time
is distinct from the original test terminal and says nothing about foreign work.

External notification display, delivery across an OS-service failure, and native
panel rendering remain UNQUALIFIED. There is no exactly-once external-delivery
claim, no automatic retry, no Inbox kind addition and no D6 broad-completion
claim. The legacy panel continues to receive only its existing default rows.
