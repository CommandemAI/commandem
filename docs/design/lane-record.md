# Lane record: one record per open tab

Mission `m-ec173beb`. Gate: Mission `m-aa3bf3ff`. Status: design, 2026-12-10 (drafted by the Lane Record Designer, Fable, read-only; saved by the Admiral). Build starts after the beta.

## 0. Why

- **Trigger:** owner, 2026-12-10, "we keep having these issues" (relaunch).
- **Evidence (proven by reading):** lane state is keyed five ways.

| Key shape | Used by | Cite |
|---|---|---|
| pane key + local tab id | tab strip | `ChatTabs.swift:319` |
| namespace (`<pane>\u{1}tab:<N>`) | journal, ledger `preferenceKey`, open-tab presence | `LiveChatRelaunchPlan.swift:28`, `ChatProcessLedger.swift:53` |
| namespace + `\u{1}agent:<agent>` | crash marks, turn guards | `CommandemChat.swift:10080`, `ChatPrefs.swift:814`, `ChatUnplannedResume.swift:13` |
| three pref-key forms, plus `#<agent>-account:` | saved session, Claude special-cased | `ChatPrefs.swift:855-861`, `AgentAccountProfiles.swift:368` |
| sha256(agent, account, session) | continuation claim, no tab in the key, never removed | `LiveChatRelaunchFile.swift:68-84` |

- **Mechanism:** no store can answer "what is this tab's state"; each starter re-infers it. The only arbitration is an 8-second timer (`AdmiralPaneStartupGate.swift:19`) and a generation compare.
- **Confidence:** the key shapes are proven. That one record removes the bug class is a hypothesis until the matrix in section 5 goes red on main and green on the work.

### Corrections to the brief (found while designing)

- The relaunch claim and account fix was not yet committed when this was drafted (dirty work in `commandem-claude-14`); the Claude guard at `LiveChatRelaunchRecovery.swift:547` was still on main.
- The LANE-INVARIANT instrument did not exist yet (roadmap task `t-03b7fbf0` only).
- The second VM (`commandem-tahoe27-qa-2`) existed but no script named it yet; `scripts/vm-load-gate.sh:27` refuses a third VM, so a two-VM matrix blocks other VM jobs while it runs.
- `make your-day` has no VM target; `scripts/your-day.sh` never calls `vm-run.sh`.
- "42 agent-string checks" is not reproducible: 69 literal comparisons in `menubar/Sources` (12 in relaunch and session files), 196 in non-test Go.
- "Five starters" undercounts: five automatic starters plus at least 13 owner-initiated `chat.start` sites (`ChatActions.swift:242-690`, `CLIChatOpenRoute.swift:69`, `CommandemChatPane.swift:2346,2381`).
- The four invariants in section 4 are reconstructed from the bug record and need confirming.

## 1. LaneRecord

**Key:** `lane_id` is the tab namespace, the one key the journal, the ledger and the Go readers already share. Agent and account are fields, so an account change cannot orphan a lane (cause of the vanished Coordinator tab: journaled account differed from the preference, `LiveChatRelaunchRecovery.swift:288-303`).

**Fields (JSON, snake_case, all additive after v1):**

| Field | Notes |
|---|---|
| `schema_version` | 1. A writer refuses a file stamped newer. |
| `lane_id`, `project`, `open` | `open` mirrors the tab strip. |
| `agent`, `account` | current binding |
| `session` | `{id, confirmed, source}`; never `@latest` |
| `state`, `state_since` | see below |
| `episode` | `{id, started_at, continued_at}`; id = session id + turn start time, written when the turn starts |
| `awaiting`, `quota`, `stopped_by` | detail for those states |
| `process` | `{pid, lstart, owner_pid, owner_lstart, generation}`; observational |
| `last_start` | `{starter, at, outcome, reason}`; the named skip reason lives here |
| `last_turn_end`, `updated_at` | |

**States:** `never_started`, `idle`, `mid_turn` (with episode), `awaiting_decision`, `quota_held`, `stopped`, `private`. A `private` record holds no session, account or preview.

**Storage:** `<support>/lanes/<sha256(lane_id)>.json`, directory 0700, files 0600, one file per lane. Swift writes through one `LaneRecordStore` (temp, fsync, rename; the equivalent of `store.WriteAtomic`). A corrupt file moves to `<name>.corrupt`, reads as absent, and the tab shows a named reason. This closes an existing gap: a corrupt `previous-live.json` is refused and never replaced (`LiveChatRelaunchFile.swift:38,106-113`; `LiveChatRelaunchJournal.swift:136-138`).

**Migration, no renames:**

1. **Import** on first launch, read-only: tab strip gives `open`; `ChatLiveSessionPrefs` gives `session` (unconfirmed); `previous-live.json` gives `mid_turn` with episode from `quitAt`; `ChatTurnGuardPrefs` gives `awaiting_decision` or `stopped`; `ChatInterruptedPrefs` gives a `mid_turn` candidate that the transcript probe must confirm.
2. **Shadow:** records are written, old stores decide, and LANE-INVARIANT logs every disagreement.
3. **Authoritative:** the record decides; old stores are still written for one release so a downgrade works.
4. **Retire readers.** Old keys and files are never renamed or deleted. `chat_processes.json` stays as the pid ledger for orphan cleanup; its lane fields become projections. Go `--json` shapes do not change.

## 2. LaneStarter

**Enforcement point:** `CommandemChat.start` (`CommandemChat.swift:3019`) takes a token only `LaneStarter` can mint. This covers every site, automatic and owner-initiated.

**Precedence, highest first:** owner action (click, Reopen, send); Admiral bootstrap; planned recovery; crash recovery (today's sweep); named-note cold start; pane mount.

**Arbitration:** one start in flight per lane. A later request never starts a second process; it merges its payload (continuation, note) into the pending start, or promotes it (today's `promote(namespace:)`, `LiveChatRelaunchRecovery.swift:42`). Pane mount waits on "this lane's launch decision is made", not a clock; the 8-second timeout stays as a logged fallback. One global cap of three concurrent starts replaces the separate named-note cap of two (`MountedNamedAnnounceStart.swift:103`).

**Action by state at launch:**

| State | Automatic action |
|---|---|
| `never_started` | none; starts on owner action or pane mount |
| `idle` | reattach, lazily outside the 6 h window; no continuation |
| `mid_turn` | reattach, continue once per episode |
| `awaiting_decision` | reattach, show the card, no continuation |
| `quota_held` | timer only |
| `stopped`, `private` | never |

## 3. Provider capabilities

Extend `internal/agentcapabilities` (it already grades claims by evidence) and export a generated contract file for Swift. Do not create a second table.

| Capability | Claude | Codex | Grok, Gemini, Antigravity |
|---|---|---|---|
| Session confirmed before input | no (`LiveChatRelaunchRecovery.swift:741-744`) | app-server: yes (`matrix.go:286`) | unknown |
| Stable session id | yes | yes (thread id) | unknown (the `grok-fresh-peer` control exists because it can fail) |
| Resume semantics | exact flag | per-turn resume, or thread resume | conversation flag (Antigravity); rest unknown |
| Note ready | after hello | suspect: after first observed turn (`t-3f405a22`) | unknown |
| Turn-state probe | yes | yes | Grok, Gemini yes (`ChatUnplannedResume.swift:46-133`) |

Unknown cells stay unknown until a fake-agent fixture and one real sample fill them. Scope of the replacement: lane-lifecycle checks only, not icons or model lists. The first task pins the real count with an allowlist lint.

## 4. Invariants (reconstructed; confirm against the audit)

| # | Invariant | Enforced at | Unit test | Matrix control |
|---|---|---|---|---|
| I1 | Every tab open at quit has exactly one record and one disposition at launch; none vanish | `LaneRecordStore` reconcile against the tab strip at launch | record dropped for a changed account must fail | planted: discard record on account mismatch |
| I2 | A session attaches to at most one lane; never `@latest` | `LaneStarter` token mint | two lanes, one session: second refused | planted: allow `@latest` |
| I3 | A cut-off turn is continued at most once per episode, and never from any other state | `episode.continued_at` written before the send | same episode twice: one send; new episode: one more | planted: skip the `continued_at` write |
| I4 | At most one start in flight and one process per lane | the `CommandemChat.start` token | two starters race: one process | planted: bypass the token |

Evidence: I4 was violated by the two-launch VM test seeing four reattachments against two (Mission comment, 2026-12-10T01:14Z). I1: tasks `t-c957c384` and `t-72e443e8`. I3: the claim was once per session lifetime.

## 5. Relaunch matrix (Mission `m-aa3bf3ff`)

- **Cells:** Claude, Codex, Grok; five quit states (`never_started`, `idle`, `mid_turn`, `awaiting_decision`, `quota_held`); planned quit and hard kill; two consecutive relaunches. Thirty cells; `stopped` and `private` ride along as must-not-start rows.
- **Harness gaps** in `menubar/Tests/YourDay/F3RestartTests.swift` and `YourDayApp.swift`: Grok is not covered (`:124-151` are Claude and Codex only); tests use one tab, but I1, I2 and I4 need at least three (two same-agent tabs and one never opened); the approval state is poked into prefs (`:179`), testing the reader not the writer, so drive it from a fake-agent script; assertions read files only (lane records, the fake agent log, `chat_events.log`).
- **Controls:** four `scripts/your-day-controls/*.conf`, one per invariant, each must fail.
- **Validation before gating:** the matrix must be red on today's main for the known bugs. If it is green there, the instrument is broken.
- **VM:** add a `your-day-vm` target; shard by agent across `commandem-tahoe27-qa` and `-qa-2`. Runtime is unknown; two to four minutes per cell is an estimate to measure.

## 6. Build plan

| Wave | Piece | Builder | Files | Red-first test |
|---|---|---|---|---|
| 1 | Record contract and reader | Go | new `internal/lanerecord`, `contract/vocab.json` states | newer-schema file refuses a write; corrupt file quarantines |
| 1 | Lane capabilities and literal lint | Go | `internal/agentcapabilities`, generated contract file, new script | a provider with no lane row fails; a planted literal fails the lint |
| 1 | Record, store, state machine, import | Swift | new files only | transition table; import from a captured journal and prefs fixture |
| 1 | Starter decision (pure) | Swift | new `LaneStarter.swift` | precedence and merge table |
| 1 | Matrix, controls, VM target | Harness | `Tests/YourDay`, `test/fakeagents`, scripts | red on main; four controls red |
| 2 | Shadow write and invariant diff | one serial lane | `CommandemChat.swift` | shadow record matches the old stores on the matrix |
| 3 | Route starters, one per commit | same lane | sweep, recovery, named note, pane, Admiral last | matrix green per flip |
| 4 | Stop reading old stores | same lane | readers only | matrix green; downgrade fixture still reads |

Waves 2 to 4 touch `CommandemChat.swift` (11,327 lines) and cannot run in parallel; that serial tail is the schedule risk.

## 7. Risks and out of scope

- **Base not landed at drafting time.** Rebase once the claim and account fix and the LANE-INVARIANT instrument land. The episode key (`quitAt ?? lastTurnAt`) covers only the planned path; the crash path relies on a consume-on-read mark (`ChatPrefs.swift:823`), which can lose a continuation if the app dies between read and send (suggestive, from reading).
- **Doctrine gap, inherited.** Start arbitration is business logic in the Swift shell. Moving it to Go is out of scope; state names and capabilities live in Go contracts so a move stays possible.
- **VM contention.** A two-VM matrix takes both VM slots.
- **Out of scope:** SQLite, sockets or an event stream; changing any `--json` shape; renaming verbs or stored keys; Crew runtime; replacing the process ledger; the 6 h restore window policy.
