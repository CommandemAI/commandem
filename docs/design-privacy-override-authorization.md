---
mission_id: m-cbf4e861
---

# Project privacy preferences and frozen authorization

Status: design proposal only, based on main `51386e43`. No preference reader,
writer, authorization capture or provider-send change is implemented here.
Implementation requires a separate coordinator approval. The owner already
chose per-project scope and a distinct explicit Confidential/Restricted
selection; this proposal does not reopen that policy decision.

## Trigger, evidence and boundary

The owner asked for graceful privacy refusals and explicit preferences. The
refusal/audit preservation shipped as `17802bb5`. Graceful error/draft recovery
landed as `ada83063`, with host snapshot cases `4c0bbcf8`/`b3ed684a` and accepted
Markdown bookkeeping `ea0bc603`. The coordinator reported 83/83 focused Swift
checks and 364 snapshots. Pure causes, eligibility and copied context selection
landed as `51386e43`, with focused host race/vet/contract acceptance. These are
source/host acceptance facts, not a claim about the installed app or a new live
provider run. See the adjacent refusal-recovery and override-eligibility designs.

Source review establishes three constraints for this design, not new runtime
incidents. `support.LoadPreferences` may migrate legacy JSON by writing settings;
`support.SettingsPath` uses the migrating support resolver. Neither is an inert
authorization reader. `privacyreceipt.Append` calls `store.AppendLineCapped`,
whose ordinary append writes without `fsync` and ignores close errors. Successful
append is therefore not the stronger durable-before-send proof required for an
override. Finally, a new proxy process is not proof of fresh owner authorization:
automatic reconnect must not recapture an agent-edited preference.

This work does not change the first-request envelope, add a recovery queue or
start latch, or auto-send a refused draft. Task `t-ab45a914` remains HOLD. The
banner wording "When sending this message." is a separate copy-polish follow-up.

## Blocking prerequisites for any override permission

These are gates, not optional follow-ups:

- **Read-only settings admission:** implement and qualify the dedicated
  inspection-path reader before capture can enable any selection. Calling
  `LoadPreferences`/`SettingsPath` at this boundary is not an acceptable shortcut:
  their migration side effects violate the proposed reader contract.
- **Durable override audit:** implement and qualify an override-specific checked
  persistence API before any refusal can be lifted. Existing receipt `Append`
  success does not prove file sync/close durability and cannot authorize sends.

Until both are satisfied, any reader/capture development remains inert and the
existing gate keeps deciding launches. Implementation itself still requires
separate approval; this document provides none.

## Proposed owner settings contract

The only enabling source is the owner's application-support `settings.toml`:

```toml
[privacy]
project_override_schema = 1

[[privacy.project_overrides]]
project_name = "Fixture"
canonical_root = "/workspace/fixture"
allow_sensitive_review = true
allow_classified_posture = false
```

These key names are proposed for review, not currently supported preferences.
Missing table, record or Boolean means off. There is no enable-all/global
inheritance, wildcard, descendant-root match, provider environment override or
repository-manifest enabling field. `allow_classified_posture` is a separate
explicit Boolean; enabling ordinary review never implies it. At use, the pill
and audit name the actual Confidential or Restricted classification lifted.
Neither Boolean lifts credentials, unsatisfied Strict, explicit minimum posture
or restricted-path/context requirements. A qualifying Profile or deliberate
change to the relevant project declaration is the recovery path for those cases.

Authority comes from an exact retained registry project name and its canonical
root, not a manifest-provided alias, current directory, display label or client
JSON. Resolve the registry root and actual launch root, require agreement, and
fail on unresolved/missing identity. A renamed manifest that disagrees with the
retained registry identity cannot mint a binding. Case, Unicode spelling and
name/root tuple remain exact; no fuzzy or case-folded authorization lookup.
Profile names may be resolved by the existing account resolver, but capture the
resolved Profile home and compare that actual home, not the typed alias.

Choose the unique exact tuple. Duplicate tuples, non-Boolean values, unsupported
authorization schema, unknown authorization keys or malformed TOML produce a
closed reader failure and disabled selection, never last-entry-wins. Unknown
unrelated settings remain untouched. A future general settings schema may be
readable by old UI, but must not enable an override through this old reader.
Invalid/unreadable settings cannot manufacture authorization; an attempted
override fails with an inline settings-check cause. Baseline gate decisions
remain authoritative and are not rewritten into allow by a reader fallback.

When no exact tuple exists but a configured record shares the name or canonical
root, disclose a stale binding and keep both selections off. After both name
and root change across a cold start there is no stable project ID in this
binding: do not guess which old record was meant. Say "No saved override matches
this exact name and root. Renamed or moved projects require authorization again"
and offer the saved project-binding list. A live snapshot can identify either
change exactly and uses its existing explicit stale-binding guidance. Old records
are not deleted or retargeted automatically.

## Reader and later writer

Add a dedicated read-only helper using an explicit owner settings path resolved
through `support.InspectionPath("settings.toml")`. It must not call the general
migration loader, create a missing directory, import legacy JSON, migrate support
state, repair a file, chmod a shared target or write a lock/cache. Start with a
1 MiB serialized-file cap and at most 256 binding entries: this is a small
identity/Boolean store, not a content corpus. Those are proposed deterministic
resource limits, not measured owner usage. A full/bounded opposite validates
the limits before adoption. No silent truncation or partial grant is permitted.

Admit a regular file through a bounded no-follow/nonblocking descriptor path,
check captured identity/extent and observed changes, decode strict scalar types,
and close with errors retained. Missing file is a normal all-off result; FIFO,
symlink, unsupported safe-open platform, size/change/read/decode failure yields
no enabled snapshot and fixed actionable diagnostics. These are bounded observed
checks, not authentication or protection from every concurrent same-UID rewrite.
Do not broaden this into a generic rewrite of all settings I/O.

A later owner Settings/CLI writer must validate the complete binding, use the
existing locked read-modify-write `MutatePreferences` path, preserve unrelated
keys/comments and refuse future schema downgrades. It may not advertise saved
values as effective before runtime/disclosure wiring ships. Writer/UI code is
outside the first implementation request and requires its own review. Enabling
applies only to a fresh owner-authorized run; saving a preference never resends
or drains a draft.

## Capture once, invalidate without widening

Proposed runtime object: a process-local run authorization holding the existing
`FrozenOverrideSelection`, authorization occurrence ID, security-input revision,
and a sticky invalidated bit. It is not a reusable grant file. Only a narrowly
reviewed interactive owner entry point may construct it; lower-level adapters,
LLM helpers and server/runner calls default to nil (unchanged baseline gate).

Capture from one admitted settings read and resolved registry/Profile inputs
before the first startup check. Bind the resolved owner settings path once; do
not recompute authority from changed environment or client-supplied paths. Pass
the immutable snapshot through the
actual chat options to startup, turn and steer checks. For the initial scope,
web/mobile/node/device-token requests do not capture enabling authority: dispatch
permission alone is not approval to lift project privacy. Unattended, agent and
plugin invocations are refused at capture and use, independently of requested
client mode. Check the existing `COMMANDEM_AGENT_RUN`/`COMMANDEM_PLUGIN` markers
in addition to typed runtime provenance. This is the existing cooperating-run
floor, not protection from hostile software that can unset markers or rewrite
files under the owner's UID.

For explicit CLI capture, propose an owner-only request flag
`chat --authorize-project-privacy` that cannot enable anything absent a valid
owner-settings binding. There is no environment-variable enabling shortcut;
existing `--privacy-ack` is not a classified override. A supported native owner
start action may request capture using the same versioned capability. An old
client cannot accidentally request it. This entry-point proposal needs approval
before implementation, including the precise mapping from a native owner action.

An automatic reconnect, replay, queued dispatch, process replacement or attached
transport client cannot request fresh capture. A still-live proxy keeps its
original snapshot; a new proxy without that process-local authorization uses
baseline policy until an explicit owner start authorizes a new run. Do not rebuild
a lost snapshot from the latest settings on automatic restart. This restriction
must be tested through the actual startup paths, not just a pure helper.

The bound security revision covers the validated full `[privacy]` policy,
selected binding/Booleans and schema, selected provider's policy-registry revision,
and resolved Profile data-use binding/effective posture. Use canonical structured
encoding, not `Reason` text or a display label. Name/root, provider, resolved
Profile home, mode and revision are checked against actual routing inputs at
every use. Incognito's ephemeral runtime home does not replace its source Profile
identity; retain both when applicable. Unknown resolution, expiry, changed policy
or Profile means no override. Unrelated settings changes need not revoke it.

Never re-read a preference to widen the captured selection. A later enabling
write cannot reach this run. Revalidation may tighten/revoke only; an observed
mismatch permanently invalidates that authorization occurrence, even if inputs
later return to their old values. Existing pure `SelectionAt` is only an exact
comparison, not this sticky runtime lifecycle. Tests must distinguish those
contracts and require explicit fresh owner authorization for recovery.

## Future per-use admission and disclosure

A valid snapshot plus `AssessOverride.Selected` is necessary but insufficient.
The baseline evaluator must still inspect actual context and independently deny
masked credentials/Strict and explicit declarations. Preserve original typed
decision/cause in output and audit; describe effective override separately,
never replace the original block with a fabricated ordinary allow.

Before each provider launch/write/steer that actually needs an override:

1. Validate exact binding, invocation class and original inputs; select only the
   matching ordinary or classified route. No eligible route means baseline refusal.
2. Write a content-free override authorization receipt with a unique occurrence,
   original decision/cause, effective override route, actual classification,
   provider/Profile attribution and bound revision. This records authorization,
   not proof that content was sent. Do not record prompt/matches/raw paths; hash
   binding identity with installation-local separation where needed.
3. Complete an explicitly durable receipt write and verify every required error
   boundary. A separate override-specific receipt API must check write length,
   file sync/close and creation/replacement directory persistence under its lock;
   do not claim the existing telemetry append already does this. Failure remains
   nonnil and preserves the baseline refusal, including partial-write uncertainty.
4. Successfully write fixed stderr disclosure and the closed typed app disclosure
   before any provider write. The visible pill names the actual lifted category;
   configured-but-unused flags are not reported as override use.

There is an unresolved display-contract boundary to settle before enabling send
wiring: an encoded NDJSON event is not proof that a compatible app displayed the
pill. The native client must advertise the supported disclosure contract; old or
headless clients cannot silently consume a desktop-only enabling flow. If the
requirement is a rendered per-use acknowledgement, design that protocol explicitly
before enabling it. Do not smuggle in a new startup latch, reuse tool approvals,
or equate successful event write with pixels. CLI-only disclosure policy also
needs explicit disposition because a raw CLI has no app pill. Until this is
resolved, reader/capture helpers can be qualified inertly; no refusal is lifted.
Audit durability must likewise be qualified on each enabled platform; an
unsupported platform stays on baseline policy with an explanation.

## Proposed implementation seams (not source claims)

The reader belongs in new `internal/support/privacy_overrides.go` plus private
fixtures, using plain settings types without importing the higher-level agent
runtime. The binding/capture adapter belongs in new
`internal/privacygate/override_authorization.go`, consuming the existing privacy
helpers and resolved `agentaccount` metadata. Any settings projection must respect
package layering; do not create a support-to-agents/privacygate dependency cycle.
The first approved capture path would be the narrowly gated branch in
`cmd/commandem/chat.go`. `ChatOpts` and the existing `internal/agents/privacy.go`
seam can carry an optional run object through actual startup/turn/steer calls,
but the first unit must leave `privacygate.Check` permission behavior unchanged.
No lower-level generic caller may synthesize an enabled snapshot by default.

The eventual writer must first prove that the current TOML editor can preserve
array-of-table records, unrelated comments/keys and concurrent mutations. Reusing
`MutatePreferences` is necessary but not evidence that the proposed new table
shape already round-trips. Native Settings, capability/disclosure events,
contract regeneration and override-specific audit persistence are later explicit
source scopes; no existing Swift, receipt or wire field is repurposed here.

Durability means checked operating-system persistence operations, not tamperproof
storage or a guarantee against every hardware/power-loss mode. Canonical Profile
home binds the selected local Profile, not an independently verified remote login
or tenant. Content scanning retains its current bounded-detection limitations.
None of these designs authenticate a hostile process sharing the owner's UID.

## Red/green and failure matrix before implementation approval

All tests use private HOME/state/settings/Profile fixtures and fake providers;
no owner scan, paid request, app install or global preference change.

| Boundary | Expected refusal/control | Healthy opposite |
| --- | --- | --- |
| Settings origin | repo/manifest/env true cannot enable; migration sentinel remains untouched | exact owner record read with zero writes |
| Reader admission | malformed, duplicate, unknown schema/key, FIFO/symlink, cap+1/change/close failure | missing file all-off and exact-cap regular file |
| Project identity | rename/move, alias/missing registry or changed launch root disables with explanation | exact retained tuple; another project's record never joins |
| Separate categories | ordinary flag cannot lift Confidential/Restricted | separate classified flag matches classification-only cause |
| Independent constraints | credentials, masked Strict, explicit minimum and restricted/unknown context stay blocked under both | eligible sensitive review; qualifying no-override baseline |
| Frozen authority | agent-written enable mid-run cannot widen; observed Profile switch then switch-back stays invalid | immutable original selection in unchanged live proxy |
| Invocation/restart | unattended, agent, plugin, remote/device and automatic new proxy cannot recapture | explicit approved owner entry captures once |
| Audit/disclosure | required audit/sync/close failure, incompatible client or failed disclosure causes zero provider input | actual receipt/disclosure witnesses precede fake send |
| Scope/recovery | no retry, queue drain, draft send or first-request admission change | refused plain text remains editable through existing recovery |

The original 20 pure controls and prior metadata omission proofs are retained;
they are not evidence that the new settings reader or runtime wiring exists.
Reader, runtime and disclosure omission controls must go red in their actual
pipeline before their matching changes are accepted. Keep baseline failures,
invalid instruments and partial writes separate from product verdicts.

## Approval sequence

First request: approve the proposed keys, strict inert reader and process-local
frozen/revocation lifecycle, including owner-entry and automatic-reconnect rules.
Implement these with fake controls as a separate source-ready unit, with no Check
permission change or provider bypass. Later review resolves durable override
receipt semantics and the app/CLI disclosure contract, then authorizes the narrow
per-use admission wiring and Settings controls. Full task `t-49a4362a` stays open;
this document does not approve itself or enable an override.
