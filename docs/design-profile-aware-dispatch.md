# Design: profile-aware dispatch

Status: implemented (fable + Codex, 2026-09-23). This was the prerequisite for
the Privacy suite's Profile-bound Data Use Gate
(`docs/design-545-privacy-suite.md`): a launch must identify its account before
that account's posture can be evaluated.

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

Provider-capacity failures now cross the execution boundary as a typed
`quota_exhausted` error. The classifier preserves the provider diagnostic and
normalizes a reported RFC3339, Unix, or clock reset to RFC3339 UTC; it does not
relabel authentication, network, policy, or ordinary execution errors. Runs,
receipts, evidence, Runs/Receipts UI, and Monitor signals carry the selected
Profile, reset, declared fallback, and `failover_from`.

Autopilot, both orchestrate paths (including conduct), queued runner planning
and execution, and approved queued execution share one Profile-fallback seam.
It retries only turn 1, only for typed quota exhaustion, only once, and only on
the prevalidated fallback named by the role/Loadout. The identity transition is
persisted before the fallback provider process starts; if that write fails, the
switch fails closed. Continuation turns remain on the fallback Profile. An
explicit `--account` supersedes a matching fallback declaration and clears it,
so the same identity is never retried under two labels.

The decisive tests use fake Codex processes: one proves an exhausted Profile
produces `reason=quota_exhausted` with account and reset; another gives only the
declared fallback headroom and proves the receipt records `work -> personal`.
Pure tests pin error classification, reset parsing, turn-one/one-retry bounds,
persist-before-spawn ordering, Monitor severity/evidence, role persistence, and
Swift decoding/rendering. No automatic "pick any account with quota" path
exists.

## Refinement 2026-09-23: limits, fallback chains, and waiting for reset

Codex landed slices 1-3 on 2026-09-23 (`d8f91550`, `f84aefaf`): `--account`
on the unattended verbs with pre-spawn validation (`bindDispatchAccount`,
`cmd/commandem/autopilot.go`), `AgentRun.Account` / `Receipt.Account`,
`RunTurnWithAccount` / `UnattendedTurnWithAccount`, and role-to-Profile
bindings. The Profile-only quota/fallback primitive described above has since
landed; provider-window identity, ordered cross-model/provider chains, and
wait-for-reset remain the refinements below.

Evidence for the shape: on 2026-09-22 the ImpossibleBench v2 study stopped
at 22:06 when the Claude 5-hour window ran out; the research runner
already classifies that turn as `unbilled_quota_refusal`, leaves the cell
pending, and exits, which is the correct primitive. Unattended product runs
have no equivalent: `autopilot` fails the run with reason `error`, the GUI
auto-continue halts with a notice, `runner` pauses via `RunnerShouldPause`
and resumes on its own. The 5-hour and 7-day `resets_at` are already known
(`claude_usage.json` from `rate_limit_event`; Codex reports its reset in the
refusal text; Gemini reports a daily quota).

### Slice 4 (refined): quota exhaustion is a first-class outcome

- A provider limit at a turn boundary ends the turn with reason
  `quota_exhausted` (never `error`), carrying `provider`, `account`,
  `window` (`5h|7d|daily|unknown`), and `resets_at` when known, on the
  AgentRun and the receipt. Monitor raises one signal per (account,
  window) with the reset time; Home's usage widget shows the same.
- Detection strings per provider live in ONE table (`internal/agents`):
  claude `rate_limit_event` status blocked / overage, codex "You've hit
  your usage limit ... try again at <time>", gemini 429/quota text. Each is
  covered by a fixture test; an unrecognized refusal stays `error`.

### Slice 4b: declared fallback chains

- A Loadout may declare an ORDERED fallback chain per role:
  `[{account}, {model}, {agent, account}]` (any subset). On
  `quota_exhausted` the loop rebinds to the next link at the NEXT turn
  boundary (a turn is never re-sent mid-flight), records
  `failover_from` / `failover_to` on the run and the receipt, and states
  the switch in the run log. A chain link that changes the provider also
  changes data-use posture, so the Privacy suite (545) may refuse a link
  for a Confidential project; the refusal is recorded, not worked around.
- No chain declared: the run ends `quota_exhausted` (today's behavior,
  now named). Nothing is inferred from "whichever profile has quota".

### Slice 4c: wait for reset instead of failing

- `autopilot`/`orchestrate`/`conduct`/`nudge --watch` gain
  `--wait-quota[=<max>]` (default max 6h): on `quota_exhausted` with a
  known `resets_at`, the run parks (phase `waiting_quota`, visible in
  `queue` with the reset time, killable) and resumes at reset + jitter. A
  parked run holds no lock and spends nothing. `runner` already does this
  implicitly; it gains the same phase name so the queue reads uniformly.
- The research runners get the same primitive as a wrapper:
  `scripts/capstone/resume_at_reset.sh <root>` re-runs `--execute` when
  `claude_usage.json` says the window has reset (used tonight by hand for
  ImpossibleBench v2).

### Acceptance additions

- Fake claude emitting a blocked `rate_limit_event` ends the e2e run with
  `reason: quota_exhausted`, `resets_at` set, and a Monitor signal.
- With a Loadout chain `[account: b]`, the same run continues on `b` at
  the next turn and the receipt carries `failover_from: a`.
- With `--wait-quota`, the run shows phase `waiting_quota` in `queue --json`
  and resumes when a test clock passes `resets_at`; `commandem kill`
  ends it from that phase.

## Slice 4d (owner ask, 2026-09-23): limit rules by scope

The fallback chain (4b) and wait-for-reset (4c) are ACTIONS. The owner
wants to choose which action applies, per session, per project, or for
everything. This is a rule table with the same precedence shape as policy
and roles, so it stays inspectable and never surprises.

### The rule

```toml
[limits]                                # settings.toml = all; commandem.toml = project
on_exhausted = "wait"                   # first action: wait | failover | queue | stop
wait_max     = "6h"                     # for wait: park until resets_at, at most this long
failover     = ["account:work", "model:sonnet", "agent:codex@work"]   # ordered, declared
then         = "queue"                  # after the chain or the wait is spent: queue | stop
notify       = true                     # Monitor signal + notification on every transition

[limits.windows]                        # optional per-window override of on_exhausted
five_hour = "wait"                      # a short window is worth waiting out
seven_day = "failover"                  # a weekly cap is not
```

Actions, precisely:
- `wait`: phase `waiting_quota` until `resets_at` (+ jitter), bounded by
  `wait_max`; unknown reset time falls through to `then`.
- `failover`: rebind to the next chain link at the next turn boundary;
  record `failover_from/to`; a link the Privacy suite refuses is skipped
  with the refusal recorded; an empty or exhausted chain falls through to
  `then`.
- `queue`: end the run with reason `quota_exhausted`, stage a continuation
  as a queued AgentRun carrying the session id so `runner` resumes it
  after the window (the runner already pauses on quota).
- `stop`: end with reason `quota_exhausted` and the reset time; nothing
  else runs.

### Scope and precedence

`session > project > all > built-in`, resolved once at run authorization
(the policy pin discipline: a rule edited mid-run does not change a
running run's behavior; the next run reads the new rule).

- **session**: `--on-limit wait|failover|queue|stop` and `--wait-quota`
  on the unattended verbs; in chat, a per-session "When a limit hits"
  control in the composer's options menu (persisted per project chat like
  `ChatAutoContinuePrefs`). A session rule may only NARROW a project rule's
  failover chain (pick a subset), never add a link the project did not
  declare, because a link changes billing and posture.
- **project**: `[limits]` in `commandem.toml`, edited via `commandem
  manifest --write` or the app's project Config form.
- **all**: `[limits]` in `settings.toml` (`prefs --edit`), the Settings
  Agents pane "When a limit is reached".
- **built-in**: `stop` with a notification, which is today's behavior
  named.

### Inspectable, like `policy test`

- `commandem limits [<pattern>] [--json]` prints the EFFECTIVE rule and
  the source of every field (session/project/all/built-in).
- `commandem limits test <pattern> --window five_hour [--agent codex
  --account work]` simulates the decision chain without spending:
  "5h window on codex/work -> wait (project rule) up to 6h; then queue".
- Every run and receipt carries `limit_rule_source` and the action taken;
  `Monitor` shows one signal per transition; `Replay` shows the decision
  as an event with grade `observed`.

### Acceptance additions

- Precedence test: a session `--on-limit stop` beats a project `wait`
  beats a global `failover`; a session chain that adds an undeclared link
  is refused at dispatch (exit 2).
- `limits test` output is byte-stable over a fixture (golden).

## Completion record (2026-09-23)

The refined slices are implemented through one `internal/limitpolicy` resolver.
Global `settings.toml`, project `commandem.toml`, and one-dispatch flags resolve
field-by-field as session > project > all > built-in, and the resolved revision,
source, fallback chain, window, and action are pinned on the run before the
first provider process starts. `commandem limits set [project]` is the validated,
comment-preserving writer behind the new global Settings editor; the project
Config form edits the same typed manifest fields. Both editors expose the
ordered chain and per-window overrides. `commandem limits test` remains the
no-spend inspection path.

Autopilot, both Orchestrate paths, Conduct, and Runner share the ordered
account/model/provider failover loop. Each transition is persisted before the
next process starts. A Privacy refusal skips only that declared link and stays
in the content-free privacy ledger; it never triggers identity discovery.
Exhausting the chain applies `limits.then`. Direct or fall-through `queue`
returns the durable run to `queued` and retains its provider session id;
auto-executing Runner resumes that session when it is available. `stop` is
terminal.

`--wait-quota` and scoped `wait` rules use one parking wrapper. The run enters
`waiting_quota` with its provider reset and rule source persisted before the
sleep, holds no provider process, polls both global and per-run kill state, and
restores its prior phase before retrying the refused turn. The same lifecycle
now covers Runner and `nudge --watch`; the research wrapper remains
`scripts/capstone/resume_at_reset.sh`.

Interactive chat presents the same four-action vocabulary directly on its
quota-hold banner: wait then send, queue for the owner, fail over to a selected
agent, or stop the episode. Held messages are never discarded.

Evidence: fake-provider ordered-failover tests (including a Privacy-refused
link), deterministic fake-clock wait tests, durable queue-transition tests,
global/project comment-preserving round trips, validated `limits set` tests,
the full Go suite, and the focused Swift manifest/UI compilation and tests.
- The e2e fake-claude run under a project rule `on_exhausted = "queue"`
  ends `quota_exhausted` and leaves one queued AgentRun carrying the
  session id; under `wait` with a test clock it resumes; under
  `failover = ["account:b"]` it continues on `b`.
- Editing the rule while a run is parked does not change that run's
  action (pin test).

### Implementation boundary, 2026-09-23

The versioned resolver, settings/project/session precedence, per-window
actions, source attribution, and stable revision pin are implemented.
`commandem limits` and `limits test` expose the effective decision without
spend. Runs and receipts retain the chosen action, rule source/revision,
window, and reset, while Monitor deduplicates by provider/Profile/window/reset.

`--wait-quota` currently executes on the autopilot path: it enters
`waiting_quota`, persists the reset, holds no provider child while parked, is
killable, and resumes once under a fake clock. The research wrapper reuses the
same reset discipline. Orchestrate/conduct/nudge/runner parity, execution of
the `queue` action, the chat settings control, and the ordered
account/model/provider chain with Privacy-gate refusal are still pending; the
existing one-Profile declared fallback remains the only shipped failover.
