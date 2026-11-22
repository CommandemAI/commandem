# Switching accounts when one hits its usage limit

Trigger (owner, 2026-11-21): an Antigravity account hit its usage limit until
Nov 28 and the notice offered only "Open Usage", although another account of
the same provider was free. The per-model fallback (`modelLimitFallbackKey`)
covers one limited model, not a whole account. Mission `m-a69a1f23`.

This is app-only. Chat tabs in the macOS app read the setting; no Go runner,
autopilot or orchestrate path does, so unattended runs are untouched. A test
greps `cmd/` and `internal/` for the preference keys and fails if one appears.

## What the owner sees

- **The notice.** When a tab's account-wide usage hold (kind `limit`, not
  credits, not a per-model hold) has another eligible account of the same
  provider, the notice's primary action becomes `Switch to <account> (has
  quota)`, or `Try <account>` for a provider that reports no usage. Open Usage
  stays reachable in the details. With nothing eligible the notice is exactly
  what it was: the reset time and Open Usage.
- **The switch.** Tapping it moves the tab to that account through the same
  path as the model-limit "Switch account" (`accountFallbackApplied`, the pane
  commits the per-tab account), releases the held message the way "Fail over to
  agent" does, resends the interrupted turn once, and writes a system line.
- **The system line.** `Switched to <account> because <old> reached its limit
  until <time>`. The time is formatted like the notice's reset hint and the
  clause is omitted when no reset is known. For a provider with no reported
  usage: `Switched to <account> (its usage is not reported) because ...`.

## Headroom rule (`AccountHeadroom.swift`, pure)

Rows are `FleetUsageRow` subscription rows the app already holds
(`AccountUsageStore`); no probe, no subprocess.

- **Reporting provider** (claude, codex, gemini): `has` iff at least one row is
  fresh (`cache_state`) and every row is `ok` or `near`; `none` iff any row is
  `at`; otherwise `unknown`. The app says "has quota" and switches only for
  `has`.
- **Provider with no reported usage** (antigravity, hard-coded once in
  `AccountHeadroom.providersWithoutReportedUsage`, pinned by a test): an account
  with no percentage rows is a candidate unless it has an active limit record,
  meaning a row with `limit_state` `at` whose `resets_at` is still in the future
  (or missing). An expired record does not count. The app never claims such an
  account has quota. An account that does carry percentage rows follows the
  reporting rule.
- **Ranking:** reported headroom first (lowest max `used_pct`, then name), then
  unreported candidates by name.
- **Never a candidate:** the current account, any account already left in this
  episode, an excluded account, an account with unknown or no usage read when
  the provider reports usage, or any account when no usage read has happened.

## Automatic switch

Setting: `Switch accounts automatically when one hits its limit`
(`commandem.chatAutoSwitchAccountOnLimit`, default on, classified for Reset in
`SettingsWindowView.resettableKeys`, next to the model-limit fallback toggle).

It acts when a new account-wide usage hold begins in an app chat tab, a message
was interrupted or held, the composer holds no draft, and a candidate exists.
After 300 ms it re-checks that the hold is the same, the interrupted message is
still in the transcript with the same text, and the composer is still empty;
otherwise nothing happens and the notice is the fallback. It then runs the same
switch as the tap.

Guard rails, per episode (an episode ends when a turn completes normally):

- the chat keeps the set of accounts it has left and never returns to one;
- at most 3 automatic switches;
- the new account is kept; there is no switch back when the old one resets;
- two accounts both limited: no switch, notice only;
- a second limit on the new account moves on to another eligible account or
  stops, never back.

## Model reconciliation

Every switch (tap or automatic) refreshes the new account's model list and
reconciles the selected model with it (`reconcileModelAfterAccountSwitch`), after
the restart so the fix-it banner is not wiped. The pane's own account-change
handler skips its duplicate run for the account the chat already reconciled.

## Excluding an account

`Do not switch to this account automatically` is a toggle in the Account and
sign-in dialog for the selected profile. It is stored per provider and account
(`commandem.accountSwitchExcluded`, a provider to account-names map, written
only when the toggle flips, classified for Reset) and read through the single
seam `AccountSwitchExclusion.isExcluded(provider:account:)`, which both the
notice offer and the automatic switch use.

## Known limits

- Per-model offers ("Switch to <model>" inside a limited account) are not built:
  the app holds no per-model usage data, and the per-model limit already has its
  own banner and fallback.
- The system line is a plain system row; system rows carry no
  automatic-origin field, so the line states its own cause.
- A draft in the composer blocks the automatic switch (the notice still offers
  it); the chat cannot tell a draft that is a follow-up from one that edits the
  interrupted message.
