# Passive agent declarations

Adding an agent currently requires edits across several independent picker,
setup and chat lists. Mission `m-b4e341f6` moves these surfaces toward one Go
declaration, one consumer at a time. The passive catalog exposes model metadata;
the first desktop consumer uses it only for Antigravity picker discovery.
Approval notices and other consumer migrations remain separate.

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

## First desktop consumer

The generated `AgentCatalogContract` wire client is consumed by the Antigravity
picker's existing refresh owner. An accepted refresh first reads
`clis --catalog --json`, then uses the selected entry's declared discovery argv.
The consumer accepts only the exact read-only `model --agent ID --json` shape,
a supported schema, unique bounded IDs and bounded declaration contents.
Missing or invalid metadata, an older CLI refusal, cancellation or a newer
observation prevents discovery; it does not fall back to a Swift command list.
The metadata byte bound applies after capture, not to transport buffering.

The existing provider-result parser, selected/custom/default models, labels,
alias/order/hidden overlays, single-flight owner and cooldown are retained.
Each await checks the observation ticket before continuing or publishing.
Setup and Account & sign-in keep their independent explicit check commands;
this migration does not unify those paths or certify sign-in or entitlement.

The picker baseline admitted an existing healthy parser and produced one named
passive-first failure before implementation. Injected two-stage tests cover
accepted discovery, valid oversized versus small metadata, missing/foreign/
duplicated/null declarations, forbidden routes, old-CLI refusal, cancellation
and stale observations. These are component routing tests, not live-provider
or window-level approval evidence.
