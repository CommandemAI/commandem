# Usage-limit auto-resume fix (2026-11-28)

Mission: Usage-limit auto-continue did not resume the coordinator chat at reset (`m-e0113534`).
Design: Fable, 2026-11-28. Owner chose the recommended scope, built ASAP, for a live test at the
5-hour reset tonight, 23:10 EST (usage.json `resets_at` 1795925400).

## Trigger and mechanism

The coordinator chat hit its 5-hour limit mid-turn (no owner send pending), stayed idle past the
reset, and only resumed on a manual note. The limit error arrived while a provider turn was open
but the chat was not classified as busy, so no resume was staged; the reset was never observed
after `ResetAt` because nothing refreshed usage; background sub-agents died with 429 and the
resumed turn waited on them.

## Scope

### Mid-turn classification (Swift, `CommandemChat.swift`)

- Add `@ObservationIgnored providerTurnOpen`. Set it on non-historical thinking, delta, tool,
  tool_result and assistant message events (around :7615-:7783). Clear it on result, on error
  after capture, `stop()`, detach and hello.
- Add `ownerInterruptedTurn`, set in `interrupt()` (:5237).
- At :8018 stage a resume if:
  - **Tier A:** `busy || providerTurnOpen`.
  - **Tier B:** a live limit error on a connected process after ready, with no hold. Log
    `selfStarted=zero_output`.
- Never stage when the owner interrupted, for historical or replayed errors, or for an idle
  ratelimit rejected event (:8109).

### Silent pause notice

`stageLimitResumeIfEligible` sets `limitResumeControlsAutomaticReset=true` at :5865 before its
guards. When `fireHoldRelease` (:6869) finds the hold controlled but no spec staged, clear the hold
and show: "The limit has reset. Send Continue to pick up." (no em-dash).

### Bounded post-reset usage probe (Go, `cmd/commandem/announce_auto_resume.go`, check action)

- After `ResetAt` with no post-reset observation, spawn a detached
  `commandem usage --account <bound> --refresh` (pattern: `usage_refresh_unix.go:42-45`).
- At most 1 per 2 minutes and 5 per episode; state in a sidecar via `store.WriteAtomic`.
- Bound account only. Allowed for auto-resume even though the `usage_auto_refresh` opt-in is off
  (owner's choice of the recommended scope).

### Deadline (Swift, `ChatLimitResumeController.swift:275`)

15 minutes after the first check in this process, `retireAndCancel(source: .deadline)` with a
visible notice.

### Resume prompt text (`internal/announce/auto_resume.go:307`, `StageAutoResume`)

Append:

> This conversation was paused by a usage limit, and the limit has now reset. Any background
> agents, sub-agents or background commands you started before the pause were terminated at the
> limit and will not report back. Do not wait for them. First list what was in flight and check
> what each one left behind (commits, files, workbench state, task output). Then re-launch only
> the unfinished work from that saved progress and continue the task. If you were waiting on a
> decision from me, say what you need instead of guessing.

Also pass `ContinuationPrompt.lastAssistantText(messages)` at `CommandemChat.swift:5899`.

### Instrument

- Swift `ChatTrace.note` lines: `QUOTA-HOLD enter` (kind, midTurn, busy, turnOpen, selfStarted,
  ownerInterrupt, heldSends, resetsAt, mayResume); `LIMIT-RESUME stage-skip` (reason);
  `LIMIT-RESUME staged`; `QUOTA-HOLD fire` (path); tick; restart; release; delivered; cancel.
- Go `auto_resume.log` via `store.AppendLine`: action, id, outcome, ready, reason, observed_at,
  age_s, probe, attempts. No message text.

## Tests (red first: each must be seen failing on the unchanged base)

Swift `ChatLimitResumeIntegrationTests`:
1. Limit after tool events with no send stages exactly once.
2. Zero-output limit after ready stages exactly once.
3. Owner interrupt does not stage.
4. Idle rejected does not stage.
5. A failed guard shows the notice.
6. Deadline cancels at 15 minutes.

Go `announce_auto_resume_test`:
1. One probe after reset via an injected spawner.
2. No probe inside the cooldown.
3. The sixth attempt reports exhausted.
4. The staged message contains the sub-agent sentence.

## Live protocol (23:10 EST reset)

Preconditions: build landed on main, installed from main HEAD, owner relaunched the app before
the limit episode; the coordinator chat is in a limit hold with `QUOTA-HOLD enter` in the trace.

Pass (all):
- `QUOTA-HOLD enter` shows midTurn or selfStarted and `mayResume=true`.
- `auto_resume.log` shows at most one probe per 2 minutes after reset and a post-reset
  observation.
- The chat receives the resume message (with the sub-agent sentence) within 5 minutes of reset,
  with no owner action.
- The resumed turn does not wait on dead background agents.

Fail signatures:
- No `QUOTA-HOLD enter`: classification miss (tier A/B).
- `stage-skip` with a reason: guard rejected; check the reason.
- Probes but no observation: usage refresh failing for the bound account.
- Staged but not delivered past 15 minutes: deadline cancel fired; notice must be visible.
- Silent idle with no notice: silent-pause path regressed.

## Cut order if time runs short

Drop the storm cap first, then tier B. Never drop the instrument or the probe.

## Constraints

- No reserved files edited (`agentq.go`, `runner.go`, `autopilot.go`, `orchestrate.go`,
  `internal/agents/*`).
- Deadline: landed, installed from main HEAD, owner relaunched by about 21:30 EST.
- Machine load about 21: one build lane only.
