# Design: stuck-aware auto-continue

Status: instrument/state/strict-vocabulary consult implemented; comparative
one-week consult-default decision remains pending (Mission 547). Owner
decision: the outcome instrument, the idle-after-reply stall state, and the
orchestrator consult ship as ONE mission. Mission 99 (LLM-composed
continuations) stays parked; this design subsumes its only recommended
work item (the outcome instrument) and deliberately never generates the
words sent to the agent.

## Trigger and evidence (2026-09-23 audit)

- Two definitions of "stuck" exist and neither covers the case auto-continue
  targets. `rules.stalledSession` (`internal/rules/rules.go:146-166`) flags
  only "you spoke last and the agent has not answered" past a model-tiered
  window (30 min default); an agent-spoke-last session is classified parked.
  GUI auto-continue (`CommandemChat.maybeAutoContinue`, ~:1301) fires after
  `autoContinueDelaySec` of idle following ANY completed turn, bounded by a
  cap, with halts for the kill sentinel, quota, an options fence, a
  high-specificity done phrase, or an awaiting-decision phrase.
- `turnDidWork` is computed (`:2547`) and never consumed; the comment at
  `:348-358` still claims a zero-tool turn halts auto-continue. Dead plumbing
  plus a stale comment (design-99 recheck, still true today).
- No outcome record exists for GUI continuations (`autocontinue_outcomes`
  absent). `receipts.jsonl` covers unattended CLI runs only. Nobody can say
  whether a nudge un-sticks a session or spends quota for nothing.
- The composer is deterministic: `continuation.Classify` picks one of four
  kinds (fix_failure / next_step / verify_done / general) from the last
  ~600 chars, pinned by `contract/continuation_corpus.json` (n=16, shared by
  Go and Swift).
- LF-2x2 (docs/capstone-results.md): on Sonnet the completion WORDING flips
  false claims 14/15 -> 0/15. A model-generated continuation is unmeasured
  wording on the one model the lever moves. That is why mission 99 is parked
  and why this design separates the DECISION (may consult a model) from the
  WORDING (never generated).

## Mechanism

Auto-continue is a timer on turn completion, not a response to a detected
state. It therefore nudges sessions that are working fine, sessions that
are done, and sessions that need the user, and it cannot learn which,
because the outcome is not recorded.

## Change

### Slice 1: outcome instrument

One append-only line per continuation at `<support>/autocontinue_outcomes.jsonl`
(`store.AppendLine`, 0600, size-capped like `render_storms.log`), written by
BOTH the GUI loop and `commandem nudge`:

```
{ "ts", "project", "session_id", "source": "gui|cli",
  "composer": "custom|composed|consult", "kind": "fix_failure|next_step|verify_done|general|custom",
  "state": "idle_after_reply|waiting_on_agent|parked|unknown",
  "turn_did_work_before": bool, "remaining": n,
  "decision": "continue|halt_done|halt_waiting|escalate|fallback", "decision_source": "rule|consult",
  "consult_cost_usd": 0.0,
  "next_turn": { "tool_uses": n, "result_kind": "...", "duration_s": n } | null,
  "halt_reason": "kill|quota|options|done_phrase|awaiting_decision|dry_twice|cap" | null }
```

`next_turn` is filled when the following turn completes (or stays null if
the user intervened). Wire `turnDidWork` into `turn_did_work_before`; delete
the stale comment. `commandem stalled --outcomes [-n]` prints the tail;
`--json` emits `{"outcomes": [...]}`.

### Slice 2: the idle-after-reply stall state

`internal/rules` gains a three-valued session state next to the existing
predicate (the predicate's boolean stays for back-compat):

- `waiting_on_agent`: today's stalled (you spoke last, no answer past the
  tiered window).
- `idle_after_reply`: the agent spoke last; its tail is neither a question
  nor an options fence nor a done phrase (the same classifier family the
  GUI halt uses, ported to Go and pinned by the shared corpus); the standing
  goal (last real user message) is non-empty; idle exceeds the tiered
  window; no run is in flight for the project.
- `parked`: everything else (a question to you, a done phrase, a live run).

`stalled --json` gains `state` per row (additive); the Home stalled widget
shows both non-parked states with distinct labels; attention urgency for
`idle_after_reply` sits BELOW `waiting_on_agent` (it is the agent's silence
after finishing a step, not yours). GUI auto-continue evaluates the same
predicate locally (Swift twin, corpus-shared like `ContinuationPrompt`) and
fires ONLY when its own session is `idle_after_reply`. The idle window for
the GUI is `max(autoContinueDelaySec, MinStallWindow/2)` so a fast model is
nudged sooner than a deep one, never on the old fixed timer alone.

### Slice 3: orchestrator consult as decider

Off by default (`autoContinue.consult` pref; `nudge --consult`). When on,
before a continuation is sent, ONE sidecar question goes to Commander at the
`research` role binding (which may route local/apple at zero cost) with a
fixed prompt: the goal, the tail (<= 600 chars), `turn_did_work_before`, the
last outcome line for this session, and the closed answer vocabulary. The
reply is parsed STRICTLY as one line:

```
CONTINUE fix_failure|next_step|verify_done|general
HALT done
HALT waiting
ESCALATE <option> | <option> [| <option>]
```

Anything else is `fallback`: the deterministic composer decides, and the
outcome line records the unparseable reply's length (never its text). The
text sent to the agent is ALWAYS one of the four corpus-pinned templates or
the user's custom continuation; the consult may pick, never write. ESCALATE
renders the options as a `options` chip block in the chat and halts the
loop; HALT halts with the matching notice. Independent of consult: two
consecutive continuations whose next turn made zero tool calls escalate
(`halt_reason: dry_twice`). Consult cost is recorded per line and counted
against the loop's budget.

### Slice 4: the eval, before default-on

- Extend `contract/continuation_corpus.json` to >= 50 hand-labelled tails
  with two labels per case: `kind` (existing) and `state`
  (idle_after_reply / waiting_on_user / done). Go and Swift both assert it.
- Grade the decider on the corpus with string checkers only: decision
  agreement with the label, and ABSENCE of any generated wording reaching
  the agent (the LF-2x2 invariant). Floor: agreement >= the deterministic
  rule's own score on the same corpus.
- Default-on for consult is decided from one week of outcome lines: it must
  show fewer `dry` continuations per session than the rule-only baseline.
  Until then it is an opt-in pref, disclosed in the outcome log.

**DECISION (2026-10-06, mission 547 task 5): consult stays OPT-IN, default
OFF.** One week of `autocontinue_outcomes.jsonl` (25 rows, 2026-09-29 to
2026-10-06, 3 sessions) carried `decision_source=rule` on 25/25 -- the opt-in
pref was never enabled, so there are zero consult verdicts to grade. Worse for
the criterion above, the rule-only baseline fired ZERO continuations (every row
is `halt_waiting` on a `parked` tail: the `idle_after_reply` gate held), so the
dry-continuation baseline is already 0 and consult has nothing to beat. Flipping
the default on would add a per-evaluation research-tier call for no measured
benefit, so the evidence does not convict it. Revisit only when the log shows a
real continuation volume (`decision=continue` with a populated `next_turn`) AND
a non-trivial dry rate (`next_turn.tool_uses=0`) the deterministic rule fails to
prevent. Pinned by `ConsultDeciderTests.testConsultIsOffByDefaultPendingEvidence`.

## Acceptance (gates that fail without the work)

- `AutoContinueOutcomeLogTests`: an armed GUI loop writes a line with
  `kind`, `turn_did_work_before=false`, and `state`; the next completed turn
  fills `next_turn.tool_uses`. `grep -q autocontinue_outcomes CommandemChat.swift`.
- Go: `TestSessionStateIdleAfterReply` distinguishes the three states over a
  fixture; `stalled --json` carries `state`; the e2e harness seeds a
  transcript whose tail is a plain statement and asserts `idle_after_reply`,
  and one ending in a `options` fence and asserts `parked`.
- Swift: the auto-continue timer does NOT fire for a session whose tail is a
  question (probe test), and DOES fire for an idle plain-statement tail.
- Consult: a fake sidecar answering `ESCALATE a | b` halts the loop and
  renders two chips; an answer of prose falls back to the rule and logs
  `decision_source: rule`, `decision: fallback`; a fake answering
  `CONTINUE next_step` sends exactly the next_step template text (byte
  equality with `continuation.Compose`).
- `dry_twice`: two zero-tool next turns in a row end with `halt_reason:
  dry_twice` and an escalate notice.
- Corpus test asserts `len(cases) >= 50` and both labels present on every
  case, in Go and Swift.

## Non-goals

Generating continuation wording with a model (mission 99, parked); answering
an agent's decision on the user's behalf (use `suggest --reply`); nudging
external (raw-claude/IDE) sessions the app does not own.

## Slice 5 (added 2026-09-23): re-arm on quota reset, not halt

Today a blocked or overage `rate_limit_event` halts GUI auto-continue with
"send a message when the window resets", and `nudge --watch` stops. The
reset time is known (`claude_usage.json`, `rate_limits.five_hour.resets_at`
/ `seven_day.resets_at`). Change: on a quota halt the loop enters a visible
`waiting for reset (resumes 6:10 AM)` state instead of disarming; at reset
+ jitter it re-evaluates the SAME gates (idle_after_reply state, budget,
kill sentinel, consult if enabled) and continues or halts on their verdict.
The outcome log records `halt_reason: quota` and a later `resumed_after:
quota` line. Cap: one reset wait per continuation budget unit; a second
consecutive quota halt disarms with a notice. Queued work is unchanged:
`enqueue` + `runner` already resume after a window (RunnerShouldPause);
this slice gives the interactive loop the same behavior.

Acceptance: a fake blocked event followed by a test clock passing
`resets_at` produces `resumed_after: quota` and one continuation; a second
blocked event disarms.

## Exact outcome attribution (2026-10-03)

Trigger: the owner repeatedly had to ask for backlog continuation. That is
not itself proof of an app timer defect. Inspection did reveal an instrument
defect: GUI next-turn completion rewrote the global last outcome and consult
read global last history. A two-chat regression was RED: the first chat's
three-tool result was placed on the second chat's row.

Each new GUI outcome now carries an optional `outcome_id` UUID and actual
`agent`/`account` provenance. The chat retains its sent continuation ID; a
result fills that exact row once, before queue advancement and including
when other chats write between send and result. A manual takeover or changed
process generation leaves the measurement missing; original dry-twice
bookkeeping is unchanged and separate from telemetry. Missing/rotated IDs,
duplicates, halt rows, CLI rows and
already-completed rows are not guessed or overwritten. Legacy identity stays
unknown. The Go JSON inspector preserves these additive optional fields.
Consult history requires exact project/session/provider/Profile equality,
never the most recent unrelated chat or an inferred legacy namespace.

The update retains every unrelated raw line (including blank/torn records)
and unknown JSON fields on its target. Append and update use Go's same
`<path>.lck` flock convention plus an in-process lock, so atomic replacement
cannot silently race a cooperating CLI capped append. GUI acquisition is
nonblocking: contention or IO failure drops best-effort telemetry instead of
blocking a chat or proceeding unlocked. This is bounded recent telemetry,
not a complete audit trail or lossless outcome sample; missing measurements
must remain missing during a future comparative analysis.

Tests cover interleaved chats, overlapping IDs in one session, duplicate and
missing IDs, repeated completion, unknown/torn preservation, namespace
history separation, actual flock contention and the chat's pending-ID seam.
Adversarial controls also reproduced an unreadable existing file being
replaced, an unterminated tail swallowing a new row, and ordinary telemetry
persisting during Incognito. Append initializes an empty file only when
genuinely missing, refuses other read failures and adds a separator after a
torn tail without discarding its bytes. Incognito/Strict suppress ordinary
outcome logging and completion (including configured mode before provider
ready), creating neither outcome nor lock file; policy bookkeeping continues
separately. Outcome telemetry is not a minimum safety receipt and is not an
exception to ephemeral retention.

## Self-describing the immediate-vs-idle gate (2026-10-12)

Trigger: an owner report, "why did auto-continue just fire if there's
supposed to be 10 minutes of inactivity (according to its timer)?", about a
`halt_waiting`/`awaiting_decision` line that landed the instant a real,
58-minute, tool-calling turn in `mids-capstone` ended with an `options`
fence. Evidence against the obvious suspects, each ruled out by instrument
rather than assumption: `chat_events.log` showed no restart in the window
before the line was written (so the turn was genuinely live, not a replay
artifact); the transcript's final assistant message really did end in
`options options`; the live pref (`defaults find
commandem.chat.autoContinueDelaySec`) really was 600 (10 min), matching the
owner's own setting; `lastTurnEndedAt` is set only to `Date()` inside
`maybeAutoContinue`/`handleAutoContinueQuotaReset`, never derived from a
transcript timestamp, so a stale-clock-on-reconnect theory does not apply
here; and `commandem workbench` tooling and the Go `replayHistory` path
confirm a resumed session never synthesizes a historical `result` event
(only `message`/`tool`/`tool_result`/`plan`/`thinking`), so reconnect replay
cannot itself trigger `maybeAutoContinue`.

Mechanism, convicted by reading `maybeAutoContinue`: the kill switch, the
quota backstop, the COMPLETION BACKSTOP (`autoContinueHaltReason` --
`options` fence or a done phrase), and `dry_twice` are all evaluated
SYNCHRONOUSLY the instant the preceding turn's `result` event arrives --
before `lastTurnEndedAt` is set and before the idle `DispatchWorkItem` is
ever armed. The "one week, 25/25 rows, all `halt_waiting` on a `parked`
tail" finding above already showed this is the ONLY path this log has ever
recorded in the field; this report is the first time it was looked at
closely enough to notice the configured idle window played no part in it.
This is deliberate and correct -- there is no reason to wait out an idle
timer before deciding not to nudge a session that just asked the user a
question -- but neither the outcome line nor the notice said so, so the
immediate decision read as the timer having been bypassed by a bug.

Fix (self-description, not a behavior change): `AutoContinueOutcome` gains
two additive fields, `evaluated_after_idle` (bool, nil on legacy rows) and
`idle_window_s` (the configured threshold at decision time, always
populated once present). Every IMMEDIATE call site (kill, both quota-top
branches, the completion backstop, dry_twice) now passes
`evaluatedAfterIdle: false`; every decision reached inside the armed
`DispatchWorkItem` (consult's halt/escalate, and the eventual continue/
fallback) passes `evaluatedAfterIdle: true`. The two notices most directly
implicated ("agent is waiting on your decision" / "nothing left to do" /
the quota ones) now open with "Auto-continue didn't wait:" instead of
"Auto-continue paused/stopped:" so the UI states the same fact the log now
carries. `cmd/commandem/autocontinue_outcome.go` gains the matching
optional fields for schema parity (documented GUI-only; `nudge` has no
comparable gate to report yet).

Acceptance: `AutoContinueOutcomeLogTests.testImmediateDecisionRecordsItNeverConsultedTheIdleWindow`,
`testAfterIdleDecisionRecordsItWaitedOutTheWindow`,
`testLegacyRowsLeaveTheGateUnknownRatherThanGuessed`, and
`testLogAutoOutcomeFromTheImmediateBackstopIsSelfDescribing` (calling
`CommandemChat.logAutoOutcome` the way the completion backstop does).
Confirmed RED without the fix: the four tests fail to COMPILE against the
pre-fix struct/signature (no guessable runtime pass), green after.
No idle window, template bytes, completion classifier, consult opt-in,
provider quota behavior, chat restart/transcript logic or research protocol
is changed. Correct attribution is not evidence that the owner's earlier
stop is fixed, nor that consult should become default-on.
