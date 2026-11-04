# Usage window shape: account-bound evidence provenance

Status: Go side implemented (2026-11-03, lane claude-windowshape). Swift side open (section 9).

## 1. Trigger and evidence

The owner's Claude plan reports no 5-hour window; it is weekly only. The audit
`QUEUED_PLAN_WINDOW_DETECTION.md` (29 sites) found that Commandem cannot tell
three different facts apart, because a missing `five_hour` is a nil field:

- the plan has no such window (nothing to show, nothing to block on);
- the window exists but we have not seen it (a partial signal, a failed harvest);
- we do not know (no trustworthy evidence at all).

Collapsing them is unsafe in both directions. Treating absence as "unreported"
paints a phantom row. Treating absence as "fine" lets a failover destination that
may sit at 99% on its 5-hour window pass the safety check (the regression that
c9dcc8bca introduced in `destinationHasHeadroom`, closed here).

The plan name cannot decide shape: `claude auth status` reports `max` for the
owner's account and no label for the new plan. Shape is learned from the windows
Claude actually reports, and the plan string is kept verbatim for display only.

Measured while designing this (`ratelimit.jsonl`, 1000 rows, 2026-10-22 to
2026-11-03, read-only): the last `five_hour` headline event was 2026-10-29T17:28Z;
256 events over 5.2 days followed with none, max gap 14h. But during the period the
account certainly had a 5-hour window, there were runs of up to 197 consecutive
events whose headline `rate_type` was not `five_hour`, and a 141-hour gap between
`five_hour` headlines. That log records only the headline type, not the
`unifiedWindows` key set, so it proves two things: the headline can never be the
evidence (absence from it is normal on a plan that has the window), and the plan
change happened between 10-29 and 10-30.

## 2. What counts as a complete observation

One `rate_limit_event.rate_limit_info.unifiedWindows` object from a live headless
or chat turn, recorded by `agents.ObserveClaudeWindows`. It counts only if all hold:

1. The account is bound: a registered Profile, or the inherited default with an
   empty `CLAUDE_CONFIG_DIR` (`ResolveClaudeUsageAccount`, the same rule the usage
   cache uses). The `history-replay` pseudo-account never records.
2. No entry is malformed. An entry with a missing, negative or non-finite
   `utilization` is malformed (it used to be stored as a measured 0%; it is now
   dropped from the usage cache as well).
3. `seven_day` is present. Every plan seen so far reports it, so it is the anchor
   that makes the object a full snapshot instead of a sparse fragment. A payload
   without it is ignored entirely, which also means a hypothetical plan with no
   weekly window stays `unknown` rather than being guessed.
4. Every `five_hour`/`seven_day` entry present carries a reset time.
5. It is not a near-duplicate: at least 1 minute after the previously counted
   observation, and an identical payload counts again only after 10 minutes.
6. Its clock hour (UTC) has counted fewer than 2 observations. At most 2
   observations per clock hour count toward N, so N=10 needs at least five
   distinct hours. An over-cap payload is not counted, but a window it reports
   still registers as seen (presence is always positive evidence).

Not evidence, never counted: empty/null/missing maps; the statusLine `{}`
overwrite; replayed history; the headline `rate_type`; the plan string; another
account's file; Codex data. Other keys (`seven_day_opus`, ...) are ignored for
shape. Not yet wired as an input: the interactive statusLine `rate_limits`
(section 9).

## 3. Per-window verdicts

Each of `five_hour` and `seven_day` gets a verdict (`agents.LoadWindowShape`):

| state | meaning | rule |
|---|---|---|
| `applicable` | the account has the window | reported in the latest complete observation; or seen earlier in this epoch and absent fewer than N times since |
| `not_applicable` | the plan has no such window | absent from N consecutive complete observations spanning at least T |
| `not_seen_yet` | complete evidence exists, below the bar | never seen in this epoch, absent but fewer than N observations or under T |
| `unknown` | no trustworthy evidence | no record, corrupt/foreign/future-schema record, no complete observation, CLI fingerprint changed, or evidence older than 14 days |

`unknown` and `not_seen_yet` must be treated identically by every safety consumer:
the window is NOT excused. Only `not_applicable` excuses an absent window, and a
window that is actually reported always wins over the verdict.

## 4. The N-events-or-time rule

N = 10 distinct complete observations AND T = 24 hours between the first of the
consecutive absent observations and the last. Both are required, not either.

Justification, and its limits:

- N guards against a transient sparse payload. A single missing key is the most
  likely failure of a payload we do not control; ten spaced, distinct, anchor-bearing
  snapshots all lacking it is not.
- T guards against bursts. One agent session can emit many events in minutes, all
  reflecting one server-side moment. Requiring 24h forces observations from
  separate turns, sessions and, usually, separate usage states. T alone was
  defeated by nine payloads in nine minutes plus one 24 hours later (confirmed by
  review and by a failing test), which is why the per-hour cap in section 2 exists:
  it makes N a count of distinct hours, not of payloads.
- For the owner's account the bar is met within about a day of ordinary use: the
  post-change log averages ~49 events/day and the longest quiet gap was 14h, so N
  and T are both reached by the second day. A rarely used account takes longer,
  which is the safe direction (it stays `not_seen_yet`, which blocks nothing that
  `unknown` did not already block).
- 14 days (`WindowShapeMaxEvidenceAge`) caps how long a verdict is trusted without a
  fresh observation, because plans change (this one just did).

What this evidence does NOT establish: no capture of a real `unifiedWindows` key
set from a 5-hour plan exists locally, so N=10/T=24h is a conservative engineering
choice, not a measured false-positive rate. The headline log above cannot measure
it. Re-tune only with captured key sets; the constants live in one place
(`agents.WindowShapeMinObservations`, `WindowShapeMinSpan`).

## 5. Invalidation (new epoch)

Evidence belongs to an epoch identified by the account plus
`{plan, auth stamp, CLI build}`. Any change discards the record's observations:

- Plan change: `agents.NoteClaudeAccountIdentity` receives `subscriptionType`
  verbatim, but ONLY from the observation path (`ObserveClaudeWindows` starts a
  throttled background `claude auth status --json` for the observed profile, at
  most once an hour per account per process). The public status/check handlers
  (`model --check-account`, `account status`) are read-only by contract and write
  nothing; an earlier revision fed identity from `--check-account` and broke that
  contract (`TestClaudeStatusDuplicatePublicHandlersNeverClaimHealthy`). A plan
  change is therefore noticed at the first observation after the hour-long probe
  interval, not at the next check-account. A change
  from a previously noted non-empty value starts a new epoch (the observation that
  triggered the probe is attributed to the old epoch and dropped). First noting adopts
  the identity without discarding (evidence earlier than first noting is bound only
  by the CLI and age rules, a stated gap).
- Re-authentication: the auth stamp is a hash of method, plan, billing kind and
  shareable org name from the same call. A change starts a new epoch. A re-login to
  a different login with identical stamp fields is not detectable from these;
  `InvalidateClaudeWindowShape(account)` is called (test-pinned) by `account login`
  (legacy and `--agent claude`, before the hand-off), `account logout` (after the
  CLI succeeds; a failed logout keeps evidence), `account --agent claude remove`,
  and `model --agent claude --sign-in`. Paths it cannot reach: a login or logout
  performed outside Commandem (`claude auth login` in a plain terminal, `/login`
  inside a claude session), an expired or revoked token, and credentials swapped on
  disk. Those are caught by the next hourly identity probe (plan and auth stamp) and
  by the 6-hour freshness bound in section 7; within that gap a plan upgrade on
  a destination is covered only by the freshness bound. The
  `account login` legacy non-console path and `model --sign-in` are invalidated
  but not covered by a test, because they open Terminal.app.
- CLI version change: the fingerprint is the resolved binary's path, size and mtime
  (no subprocess in the hot path). A reinstall or upgrade changes it. Readers answer
  `unknown` immediately on mismatch; the next write starts the new epoch.
- Corrupt record: quarantined to `.corrupt` and replaced. A record written by a
  newer schema is never rewritten and reads as `unknown`. A record whose `account`
  does not match its path reads as `unknown` (foreign).

## 6. Storage

`<support>/claude_window_shape.json` for the default profile and
`<support>/agent-accounts/claude/<name>/window_shape.json` for a named one, mode
0600, written atomically under the file lock. One record per account, so accounts
cannot influence each other. Schema 1:

```json
{"schema_version":1,"account":"default",
 "identity":{"plan":"max","auth":"…","cli":"…"},
 "epoch_started_at":"…","observations":12,"last_observed_at":"…","last_fingerprint":"…",
 "windows":{"five_hour":{"absent_count":12,"absent_since":"…"},
            "seven_day":{"last_seen_at":"…","absent_count":0}}}
```

The file stores counts and timestamps, never the payload percentages. State files
are additive-only; a reader ignores unknown keys.

## 7. JSON and consumers (additive only)

- `usage --fleet --json`: no new field. The existing `evidence` vocabulary already
  had `not_applicable`; the Claude 5h row now uses it (null `used_pct`, source text
  carries the reason) only when the verdict is `not_applicable` and no 5h window is
  reported. All other states keep today's `unreported`.
- `limitpolicy.UsageSignal` gains optional `not_applicable: ["five_hour"]`. The
  failover destination check (`destinationHasHeadroom`) tolerates an absent window
  only if it is listed there; otherwise the destination is unknown and refused.
  The producer (`nearlimit.go`) lists a window only when the shape verdict is
  `not_applicable` and the window is absent from the signal, and stamps
  `not_applicable_as_of` with the shape's last complete observation (counted or
  not). The check honors the claim only if that time is within 6 hours of the
  signal's `observed_at` (`NotApplicableMaxSkew`); undated or older evidence is
  unknown and the destination is refused. Reason: weekly-only evidence, then a
  plan upgrade, then a usage cache written by a path that never records shape
  (and lacks five_hour) must not look weekly-only. Refusal is the safe failure;
  an idle destination regains fresh evidence on its next use. The signal revision
  hash includes the claim list (not its as-of time) and is byte-identical to
  earlier builds for any signal without a claim. Codex destinations
  never carry the list, so a Codex signal missing a window is refused.
- `quotaFromStall` considers `five_hour` and `seven_day`, ignores a cached window
  whose verdict is `not_applicable`, and waits on the later reset if both are
  exhausted. The result is a typed quota error that keeps the stall text, handed
  to the existing wait policy: with the default 6-hour `wait_max` a multi-day
  weekly reset is NOT parked (the run fails typed as a seven_day exhaustion, which
  failover can act on); only a reset inside the ceiling parks, once
  (`TestStallAtWeeklyLimitHonorsTheWaitCeiling`). An owner who sets `wait_max`
  above the reset parks a weekly hang for that long, exactly as for a real
  weekly refusal; the stall inference cannot tell them apart at 99%.
- `op plan`: `RunsPerWindow` is fed by `--runs-per-week`; the estimate now says
  weeks, not "5-hour windows".

## 8. Safety properties (each test-pinned)

Weekly-only account: five_hour `not_applicable` after N and T, not before. Both
windows: `applicable` from first sighting. No evidence: `unknown`, never weekly-only.
Sparse, malformed, empty, replayed, unanchored and duplicate payloads change
nothing. Account isolation, including a foreign record and an unregistered name.
Plan, auth and CLI changes reset. Evidence expires. A normal-plan destination with
a partial signal, and a destination with no evidence, are refused (the first was
accepted on main before this change).

## 9. Open items (not done)

Swift (deliberately untouched in this lane):

- `ChatComposerViews.swift:810-815`: exact refresh success still requires both
  `fiveHour` and `sevenDay`, so a weekly-only success shows the "no exact
  percentage / possibly logged out" message.
- The handback transition: an original five-hour window disappearing becomes
  `reset_window_unknown` (`internal/limitpolicy/handback.go`, Go) and the app copy
  around it; needs an explicit applicability transition, using this contract.
- Swift consumers cannot see the verdicts yet. Exposing them (for example a
  `window_shape` key in `usage --json`) is a follow-up so the Session row and the
  staleness warning can use evidence instead of a one-hour age rule.

Go / elsewhere:

- Record the interactive statusLine `rate_limits` as a second input (needs its own
  empty-object handling).
- Codex window shape is not modeled; Codex destinations stay strict.
- Research scripts under `scripts/capstone/` (false zeros on a missing five_hour).
- Wording that assumes 5 hours: `quotaerror.go` maps a bare "session limit" to
  `five_hour`; the six-hour wait ceiling rationale; Settings copy.
- Capture real `unifiedWindows` key sets to validate N and T.
