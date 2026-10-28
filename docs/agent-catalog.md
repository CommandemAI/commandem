# Passive agent declarations

Adding an agent currently requires edits across several independent picker,
setup and chat lists. Mission `m-b4e341f6` moves these surfaces toward one Go
declaration, one consumer at a time. This first unit exposes model metadata;
it does not migrate the desktop picker or approval notices yet.

`commandem clis --catalog --json` emits an object with `schema_version: 1`
and a named `catalog` array. Entries have `id`, `label`, and `models` with
`static`, `discover_cmd`, and `effort_levels` arrays. Empty arrays are emitted
as `[]`. The schema follows the existing contract generator's array/null
conventions; the CLI projection always constructs non-null arrays.

`internal/agentspec` owns the six built-in declarations. The catalog is static
metadata: discovery argv identifies an existing Commandem command, without
executing it. Claude's static aliases are existing fallback choices. Effort
names describe the existing selection vocabulary, not availability for every
vendor model. A missing discovery route is an empty array. The caller's
`default` sentinel is not a vendor model and is not added to these lists.
Custom API and ACP profiles remain in their existing registries.

The catalog dispatches before normal startup. It does not load dotenv or
preferences, recover abandoned sessions, inspect accounts, probe versions,
invoke providers, contact the network, or install/update anything. It requires
`--json` and refuses mixed health, update, installation and capability-inspection
flags before producing stdout. Ordinary `clis` health behavior is unchanged.

Declarations do not establish sign-in, model entitlement, guardrail enforcement
or authorization. Existing exact-version capability evidence remains a separate
contract. The approval-channel vocabulary (`hook`, `acp`, `app-server`, `none`)
does not assign any new approval support to an agent. Transport and notice work
remain provider-owned until separately migrated and qualified.

The causal controls include a missing-selector baseline, a real executable
tripwire test, and an intentionally inserted provider version probe that must
make that same test fail. Startup controls use synthetic dotenv/preferences
with ordinary startup as the healthy opposite. Contract generation and drift
checks verify the payload shape; provider availability and a live picker are
outside this unit's acceptance.
