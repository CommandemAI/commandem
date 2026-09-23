# Design: profile-aware dispatch

Status: implementing (fable + Codex, 2026-09-23). Sits
ahead of the Privacy suite's slice 2 (`docs/design-545-privacy-suite.md`),
which binds data-use posture to Profiles and therefore cannot gate a launch
that does not know its account.

## Trigger and evidence

On 2026-09-22 three unattended Codex chains died on turn 1 with "You've hit
your usage limit" because `commandem autopilot` has no `--account`: every
unattended run uses the provider's default profile. The isolated
`reg-at-scarcrux-com` profile had headroom, but reaching it meant exporting
`CODEX_HOME` by hand before dispatch. Account selection exists today only
for `chat`, `sessions`, and `model` (`ChatOpts.Account`;
`internal/agentaccount`). Neither `agents.AgentRun` nor `agents.Receipt`
records which account ran, so a receipt cannot say whose quota was spent
or which data-use posture applied.

## Mechanism

`UnattendedTurn` (`internal/agents/agentautopilot.go`) builds the per-turn
adapter without an account; the codex/gemini/claude adapters already honor
`opts.Account` for chat by pointing the child at the profile's home
(`CODEX_HOME` / `CLAUDE_CONFIG_DIR` / `GEMINI_CLI_HOME`). The plumbing is
one field wide; the gap is that no unattended verb sets it and no durable
record carries it.

## Change

1. **Flag.** `--account <name>` on `autopilot`, `orchestrate`, `conduct`,
   `runner`, `nudge`, and `enqueue` (stored on the queued run so the runner
   uses it). Resolution order: explicit flag > the run's stored account >
   the Loadout/role binding (below) > the provider's global default
   (`AgentAccountPrefs.global`). An unknown profile name is refused at
   dispatch, not at turn 1.
2. **Record.** `AgentRun.Account` and `Receipt.Account` (additive,
   omitempty); `queue --json`, `queue --receipts`, `evidence`, and the
   Runs pane show it. `commandem usage` / the Home usage widget attribute
   unattended spend to the account.
3. **Binding.** `roles set <role> <agent/model@effort>` gains `--account`
   and `--fallback-account`; its persisted binding uses named attributes
   (`;account=...;fallback=...`) so the existing effort syntax stays
   unambiguous. A Loadout carries primary and declared fallback choices for
   each provider, and dispatch reads the binding for the selected role.
4. **Exhaustion is explicit.** When a provider reports a usage limit at
   turn 1, the run fails with reason `quota_exhausted`, the receipt names
   the account and the reset time, and Monitor raises a signal. Failover
   to another profile happens only when the Loadout names a fallback
   account, and the receipt records the switch. No silent retry on a
   different identity.
5. **Env stays the escape hatch.** `CODEX_HOME` et al. still work for a
   one-off; the flag path is what gets recorded.

## Not chosen

- Auto-picking "whichever profile has quota": an identity switch changes
  billing and data-use posture, so it must be declared (Loadout fallback),
  never inferred.
- A second account registry: `internal/agentaccount` is the one store.

## Acceptance (gates that fail without the work)

- `autopilot --agent codex --account reg-at-scarcrux-com ...` spawns codex
  with that profile's `CODEX_HOME` (assert the child env in a test via a
  fake codex), and `--account nope` exits 2 before any spawn.
- The e2e fake-claude run's receipt carries `account`, and
  `queue --json` shows it on the run.
- A fake provider that answers "usage limit" yields
  `reason: quota_exhausted` with the account and reset time in the receipt;
  with a Loadout fallback, a second run on the fallback account is recorded
  with `failover_from`.
- `roles`/Loadout binding round-trips the account through `roles --json`.

## Implementation record

The first three slices are implemented. Every unattended entry point now accepts
`--account`; a queued run retains its explicit selection; runner dispatch
prefers that stored selection; and an unknown Profile is refused before a
provider process starts. The resolved non-secret Profile name is carried by
`AgentRun`, `Receipt`, CLI/web/fleet queue JSON, evidence bundles, the Runs and
Receipts panes, and Claude's per-account usage cache. Existing callers keep
their default behavior through compatibility wrappers.

The evidence for the first two slices is the fake-Codex child-environment test,
the pre-spawn refusal test, run/receipt persistence tests, queue and evidence
JSON tests, and the full Go suite.

Role bindings now round-trip primary and fallback Profiles through the role
registry and `roles --json`. Dispatch resolves explicit flag > role Profile >
provider default and refuses missing, unsupported, or self-referential fallback
Profiles before provider execution. Loadouts expose those bindings per provider
while retaining the legacy interactive Profile as a compatibility default. The
focused Go and Swift suites cover persistence, precedence, validation, account
reference replacement, and generated `roles set` commands; the full scrollable
Loadout editor also has a visual snapshot contract.

Explicit quota exhaustion and execution on the declared fallback remain
pending. Merely naming a fallback does not switch identity yet.
