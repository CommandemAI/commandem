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
   inherit versus explicit override and explain limits on effective concurrency.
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

Writes must prove the resulting root value, and clearing must prove root-key
absence. If the existing surgical editor cannot safely change an alternate
key spelling/layout, refuse before writing with an actionable edit instruction
rather than claiming success or adding a second TOML parser. Only remove a
capacity line when the original decoded document actually defines that root
key; key-looking text in an unrelated multiline value is not an assignment.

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

### Review convictions during unit 1

Compiling original controls proved the missing wire/startup connection: a
saved 16 still delivered six concurrent local callbacks, a saved 1 exceeded
one, and the real CLI rejected the key. After wiring, only an over-specific
test-template expectation failed; the contract required an integer example,
not literal zero. The valid default-ceiling example of 6 was retained and the
single test expectation corrected, with its original failure preserved.

Further controls reproduced three clearing failures across subsequent drafts:
literal zero survived the helper's same-value short circuit; quoted/escaped
root keys survived a reported successful clear; and clearing an absent root
key removed key-looking text from an unrelated multiline value. The last is a
separate observed data-loss regression, not inferred from the quoted-key case.
The bounded correction uses decoded original root presence before removal and
decoded candidate value/key absence before writing. Unsupported spellings
refuse read-only; shared TOML helpers and other preference semantics are not
broadened. Final focused/full acceptance remains separately recorded.

## Capacity and safety boundaries

The hard orchestration ceiling is 16 Commandem workers, not 16 guaranteed
active agents. Available tasks, global admission limits, worktree isolation,
provider quotas and machine resources can reduce useful concurrency. The
separate COMMANDEM_MAX_AGENTS control and explicit per-project limits are not
disabled. Do not set a global per-project cap as a shortcut: it would also
affect watched multi-pane chats. Provider-native subagents and this coding
session's four collaboration slots are separate systems.

Mission 668 originally recorded non-Claude unattended task classification next
to the watched-chat admission exception as an unconfirmed runtime hazard. It
required an independent provider-free reproducer, not a guessed lock change or
universal isolation claim. Mission 670 subsequently reproduced the default
overlap through actual fake-adapter headless turns and changed only the shared
turn-slot classification. [The admission record](design-swarm-admission.md)
retains the negative controls, corrections and bounded account/planning proof.
It does not certify live providers, Claude's separate legacy turn path, older
running holders, mixed-version deployment or installed tools. Account failover
stays explicit and receipts keep existing identities.

Native units require the peer's fresh native-slot release and exact file
partition before edits/gates. Apart from the explicitly handed-off early pane
guard described below, no chat/window/tab-transfer paths belong to this design.
Creation, persisted ceiling, active pool requests and actual
execution evidence are reported separately. No install/restart, deployment,
push, provider run or research/scoring is implied by source acceptance.

## Native units 2 through 4 contract, before implementation

Add optional `workerCount` and a Codable application policy with `full` and
`routingOnly` cases to WorkMode. Legacy records default to full with no count.
Explicit counts must be integers 1 through 16; malformed/out-of-range imported
counts refuse decoding, and mutable invalid counts refuse application before
any CLI command. Unknown policy values refuse rather than becoming full.

Full application preserves existing behavior. Routing-only application is a
global operation: its plan may set declared roles/task bindings and a saved
worker ceiling, but never calls persona or writes autonomy/default_mode.
Its app commit may change the explicitly selected agent/model/effort/account
routing and active Loadout ID; it must not write permissions, privacy, elevated
arms, behavior, presentation, audio, shortcuts or integrations. Refuse project
application before any command. A nil count inherits without changing a saved
ceiling. These existing multi-command operations are not atomic transactions;
do not imply rollback of earlier successful role commands if a later one fails.

The pane picker has its own direct application function in CommandemChatPane.
It currently bypasses WorkModeApplier and changes permissions/privacy. Before
exposing routing-only creation, a separately coordinated early guard must refuse
that policy in the pane before any routing/default change, with a notice to use
Global defaults. This exact function is peer-owned while tab transfer is active;
root must not edit it until that small seam is explicitly released. A manager
guard alone is not accepted as a complete safety boundary.

High Throughput creation is an explicit clone of the selected Loadout. Change
only identity/name/summary/symbol, built-in status, count to 16 and policy to
routingOnly. Copy all selected routing, effort and non-secret account/fallback
references exactly. Saving it writes only custom Loadout data and does not apply
it, set active IDs, start work or reset safety settings. Existing high effort
may remain if the operator selected it; the feature never forces maximum effort
or assumes a currently available provider/model/account.

Home and Runner resolve pool counts from the exact global active Loadout, not
the pane/project precedence helper. An explicit invocation override wins;
otherwise a valid global count wins, then the existing request of 3. Home's
existing remembered request is preserved when no count exists, but its default
3 must not mask an explicitly selected count. Editing a stepper establishes an
override; Use Loadout restores inheritance. Show that these are requested
Commandem workers and that the CLI ceiling/account limits may reduce them.
Do not fabricate an effective ceiling from configured JSON alone, because
explicit environment and trusted dotenv can override it.

Production launch functions must call testable actual argument builders.
Home's conduct builder emits one bounded --fanout while retaining scope,
Auto-continue flags, reviewed assignments and detach/execute behavior. Runner
emits one --workers for both Start and Install; keep its current budget,
auto-execute, confirmation and detach semantics. Saving a count is not evidence
that these launch paths use it.

Acceptance before any completion claim:

- The original Codable roundtrip loses a supplied workerCount of 16; a
  compiling original-code control must observe that failure before replacement.
- Legacy JSON, new count/policy roundtrips and malformed/unknown imports are
  covered. Existing built-in/role/account behavior remains unchanged.
- Global-only routing plans contain no safety/presentation commands, and the
  actual local-write guard is separately exercised. A private omitted guard
  must fail a controlled write witness; merely inspecting a desired recipe
  is not application certification.
- High Throughput clone/save uses isolated defaults and preserves every field
  except the declared clone fields. Active IDs, routing/safety preferences and
  unrelated Loadouts are byte/semantically unchanged.
- Exact global selection, inherit/override/reset, old remembered request,
  nil/invalid values and bounds are covered. Real Home and Runner builders
  demonstrate 16 or the override, default 3, exactly one count flag, and unchanged
  execute/install/approval behavior without starting a runner or provider.
- The pane refusal is tested before any mutation; no broad privacy guarantee
  is accepted while that alternative application path remains unguarded.
- Actual focused native tests, independent frozen reviews, scoped layouts and
  mandatory full native/snapshot hooks pass under a fresh serialized slot.
  No owner preferences, provider, research, installed tools or app restart are
  used as a substitute for isolated evidence.

### Native evidence and confidence

The original Codable control was run before implementation. A mismatched
bare-PATH Swift/SDK first failed compilation; that instrument failure is
retained, not counted as a feature result. The matching Xcode compiler then
compiled the exact original declarations: legacy/account roundtrips passed,
while a supplied workerCount of 16 disappeared on roundtrip. The actual control
exited 1.

The assembled implementation passed 28 actual native tests covering model
compatibility/refusal, global-only selection, invocation overrides, actual
Home/Runner builders, isolated clone persistence and injected application.
Complete-file independent source reviews found no blocker. Creation preserves
prior raw JSON records; that guarantee is specific to the new creation path,
not the preexisting Save/New/Delete editor operations.

A preregistered mutation removed only the later local safety/presentation
write guard from the actual compiled application. With identical tests, full
application remained green while routing-only application failed three
assertions for protected writes/effects. Restoring exact source restored both
tests to green. The earlier permission setter guard was not removed in this
calibration, and the claim does not extend to its independent omission.

Pane refusal has compiled-model and exact early source-connectivity evidence.
No physical pane selection, lifecycle/restart or live provider action is
claimed. Layout fixtures render a never-saved, never-applied Loadout in the
real editor with provider refresh suppressed. Home/Runner captures show their
actual controls, not fabricated sixteen-agent activity. The first new Home
fixture omitted its required selection callback and failed compilation; adding
only that no-op callback restored the focused 28-test pass. The failed build
is retained as a fixture-authoring correction.

The first compact render placed creation status below the normal window fold.
A visible header caption now describes the creation event without claiming
current cross-window activation state. The full editor render keeps routing,
retained-but-disabled safety settings and Global-only application legible.
Final focused tests passed 28/0 after this caption-only refinement.

Full native/snapshot acceptance and source landing are separately recorded
on Mission 668. Source acceptance does not imply installation, owner Loadout
activation, a resized running service or measured provider throughput.
