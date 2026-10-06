# Swarm Loadouts: high throughput without maximum effort

Draft, 2026-10-06. The owner requested another Loadout for maximum useful
parallelism without necessarily using maximum reasoning effort. This design
connects existing bounded worker pools to saved Loadouts. It does not treat a
name, role recipe or notification posture as an implemented worker limit.

## Evidence and mechanism

At `cb929cae`, WorkMode stores roles, models, efforts, account references and
guardrail/presentation preferences, but no worker count. Home offers fanout
values 1 through 12; its CLI can cap those requests at the default ceiling of
6. Runner defaults to 3 workers, but RunnerDialog does not expose or pass a
worker count. The existing orchestration and runner implementation reads
COMMANDEM_MAX_FANOUT, defaults its ceiling to 6 and always caps it at 16.
These are source observations, not a measured throughput guarantee.

The missing connection is persisted capacity and explicit launch routing.
An existing Loadout's Apply also changes persona, autonomy and guardrails.
Cloning its data alone therefore cannot promise to preserve current safety
settings when subsequently applied. A routing-only application policy is
required for that promise; legacy full application must remain unchanged.

## Delivery units

1. Persist a validated global `max_fanout` ceiling through the existing
   preferences contract and seed the existing environment resolver.
2. Add an optional Loadout worker count and explicit routing-only application
   policy. Preserve legacy decoding/application and copied account references.
3. Route global Loadout counts to Home's real `--fanout` and Runner's real
   `--workers` arguments, including installation and immediate start. Expose
   inherit versus explicit override and the effective ceiling.
4. Offer an explicit saved High Throughput Loadout with capacity up to 16.
   Creation must not activate it or alter current safety/account settings.
   Preserve selected routing and valid efforts rather than forcing a current
   provider/model name or silently selecting another account.
5. Certify the complete native workflow with actual argument builders,
   isolated preferences, discriminating refusal/control cases and captures.
   Document limits and pass the normal coordinated gates.

Only global worker-pool routing is proposed first. Project/pane Loadouts remain
chat/routing presets until a separate scope contract exists. Show that limit
rather than claiming a project preset controls a fleet-wide runner.

## Unit 1 contract and criteria written before implementation

Optional `max_fanout` is an integer in settings.toml and `prefs --json`.
Unset or internal zero means inherit the existing ceiling of 6. Explicit CLI
values must be integers 1 through 16; `--clear` removes the key. Invalid values
must fail before a settings write. This additive key does not change schema 1.
Future settings schema write refusal and surgical preservation of unrelated
keys, comments, roles, permissions and account metadata remain mandatory.

ApplyEnv seeds COMMANDEM_MAX_FANOUT only from a valid saved value and only when
the existing environment is unset/blank, following current preference
precedence. Explicit nonblank environment values retain the existing resolver
behavior, even if invalid: this unit does not change that authority contract.
Hand-edited invalid saved values must not seed a larger/unbounded pool.
The preference is a ceiling, not a worker-count default or a process-global
admission cap. Existing default requests remain 3. No runtime pool code is
changed unless a test convicts a missing connection.

Acceptance criteria:

- Original-source controls reject the missing preference and show that a
  manually saved value is not reaching the actual dry-run CLI ceiling.
- Valid 1 and 16 round-trip through CLI, TOML and JSON; negative, zero as an
  explicit CLI value, 17, fractional, malformed and overflowing inputs refuse
  with unchanged settings. Internal zero clears/inherits.
- Save/clear preserves unrelated settings and future-schema writes refuse.
- Empty preference keeps ceiling 6 and default request 3. Saved 16 permits an
  explicitly requested 16 in an actual compiled, provider-free dry-run plan.
- Explicit environment 4 overrides saved 16; requested 99 never exceeds 16;
  clear restores the original ceiling. Tests use new child processes so
  environment seeding cannot masquerade as a reload of a changed preference.
- Support and Cobra controls exercise read/save/clear/environment semantics;
  real-binary tests exercise main startup and ApplyEnv rather than relying on
  execVerb, which bypasses that startup path.
- Existing runner pool controls exercise bounded execution with injected local
  callbacks, not provider calls. Inspect/default argument controls verify that
  this key alone does not turn a 3-worker request into 16.
- A private omission of preference environment seeding must turn the same
  real-binary ceiling control RED; unchanged production restores GREEN. Record
  exact scope if only a lower-level mutation can be safely exercised.
- Focused normal/race tests, independent complete-file review, uncached full
  Go/e2e suite, vet, platform builds and normal commit/land hooks must pass.

All checks use TempDir-owned registries/settings/provider tripwires. Never
change owner preferences, start a runner/service, activate a Loadout, invoke a
provider, spend experiment quota or alter the installed CLI for this unit.
Failed controls and instrument corrections are retained with their mechanism.

## Capacity and safety boundaries

The hard orchestration ceiling is 16 Commandem workers, not 16 guaranteed
active agents. Available tasks, global admission limits, worktree isolation,
provider quotas and machine resources can reduce useful concurrency. The
separate COMMANDEM_MAX_AGENTS control and explicit per-project limits are not
disabled. Do not set a global per-project cap as a shortcut: it would also
affect watched multi-pane chats. Provider-native subagents and this coding
session's four collaboration slots are separate systems.

Existing non-Claude unattended task classification appears adjacent to the
watched-chat admission exception in source. That is an unconfirmed runtime
hazard, not grounds for a guessed lock/agentproxy change in this unit. It needs
an independent provider-free reproducer before any fix or universal isolation
claim. Account failover stays explicit and receipts keep existing identities.

Native units require the peer's fresh native-slot release and exact file
partition before edits/gates. No existing chat/window/tab-transfer paths belong
to this design. Creation, persisted ceiling, active pool requests and actual
execution evidence are reported separately. No install/restart, deployment,
push, provider run or research/scoring is implied by source acceptance.
