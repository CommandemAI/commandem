---
mission_id: m-29151c24
---
# Mission 777: proposed bounded probe-cache boundary

**Research proposal only, 2026-10-18 UTC. No cache, runtime writer, new flag or
behavior change is implemented by this document.** Broad G2 (`t-369156af`) and
G3 (`t-a085603c`) remain open. This records the next causal boundary after the
bounded agent inventory, health projections and manual-remediation units.

## Trigger, evidence and confidence

The approved accounts-wizard design specifies free bounded probes, a
`setup_state.json` cache with mode 0600 and a five-minute TTL, and an explicit
`setup --refresh` bypass (`design-accounts-wizard.md` sections 4.1–4.2). Its
section 4.6 also requires fresh real-use, registry, environment and attestation
information. The current implementation intentionally performs no cache read or
write: `cmd/commandem/setup.go:cmdSetup` accepts the implemented JSON/check/only
surface, and `setup_projection.go:collectSetupAgentInventory` rereads profile
registries and receipts and runs `ProbeRunner` for every collection. The current
read-only scope is a tested guarantee, not an accidentally missing write.

The source audit found a **planned feature gap**, not a measured cache incident.
No owner settings, native status command, account, credential, API or live process
was inspected. No timing or speedup measurement was made. Adding a cache without
an invalidation contract could create stale success; it would not fix a
currently observed cache bug because no such cache exists here.

The audit baseline is accepted main `2d234f68334e25a97c13023405dd59ff494e3e6f`
and the same bytes in the author's durable bench. These eleven source pins make
this proposal reconstructable; they are historical research inputs, not a claim
that future main remains unchanged.

| Source | SHA-256 |
| --- | --- |
| `docs/design-accounts-wizard.md` | `0572fd755b68203a9432fd272c5b6fb8fdd9752a070d46b8261c95d7f70cb0bc` |
| `cmd/commandem/setup.go` | `5fbbbfa936352819a1cb58b36aacc968a936b535cf36519b00f16602c71f81de` |
| `cmd/commandem/setup_projection.go` | `85393f67bf4bc468bd65513a5ad62b81d8ae0711f3e1b33bb1a5d379e6cd3165` |
| `cmd/commandem/authalert.go` | `5a79772346e4a323bf0a3b4fd14945a0d1ec9aac3ae5a6790a850d98a7a6e068` |
| `internal/setupstate/inventory.go` | `bf1f8d446e4d8857ee3b649bcae034896df68baf15b988e13848c82dd984bb04` |
| `internal/setupstate/probe.go` | `34df038e3b0e50eddaa54d69636c7645c13cd8794596a57c1ba1ed1acd608416` |
| `internal/setupstate/evidence.go` | `9d17340fd9061e9e5d4190640e73cb825d6cd53d803c6469b6de187050add52c` |
| `internal/agentaccount/accounts.go` | `5462229060d5ceeef2fddf35286a9d5cb8f16e64086a179d5f898d6a9a42a679` |
| `internal/claudebin/claudebin.go` | `2f8660eaa03b2a52ab61083cdda4523a43f6ab235687ba7a31a4036ba01360b3` |
| `internal/codexbin/codexbin.go` | `eba24dc8202b3ffa072c9d12f30fbde723184192c8e0f9aef52c3e297135eb79` |
| `CLAUDE.md` | `052e7013f7d889b212a1d7948a004e8a2921bd023885ad7be80ebeed48752dd3` |

Relevant current boundaries:

- `setupstate/probe.go:NativeStatusCommand` runs only fixed free status argv;
  `ProbeRunner.Probe` bounds time to at most three seconds and captures at most
  32 KiB before typed parsing. Gemini instead reads its selected settings.
- `setupstate/inventory.go:Inventory` runs at most two probes and derives the
  final item using current profile metadata, `EffectiveDataUse(..., now)`,
  `LastUse`, and finally `suggestedAgentSignIn`. It presently sets
  `ItemEvidence.CheckedAt` to the current request time because every request
  probes. A cache hit cannot retain that assignment unchanged.
- `agentaccount/accounts.go:Profile.RuntimeHome` deliberately distinguishes an
  unset default namespace from an explicitly exported profile root, even when
  both paths name the same physical directory. `List` also resolves inherited
  provider roots on each call. Profile identity is not just its display slug.
- `claudebin.StatusEnvAt` and `codexbin.StatusEnvAt` avoid writing stashguard
  shims; normal spawn paths retain their guards. They still inherit much of the
  parent environment. A cache must not mistake profile selection for proof that
  every authentication override is isolated or known.
- `CLAUDE.md`'s Contract resilience section requires additive evolution,
  corruption preservation/quarantine, future-schema write ceilings and atomic
  persistence. A new cache does not automatically get an exemption.

## Blocker: latest final-auth evidence is not a universal ledger

The existing last-use projection is useful **best-effort evidence**, not a
complete record of every final provider outcome. This limitation already exists
without caching; the audit does not claim an observed missed alert or stale
owner account.

`internal/agents/receipt.go:Receipt` carries agent, account, account source,
reason, blocked note and finished time, but no dedicated typed final-auth
outcome. `setupstate/evidence.go:ReadReceiptEvidence` classifies
`Reason + " " + BlockedNote` with `agents.IsAuthFailure`, discarding the native
text. `LastUse` requires admitted exact-profile provenance and ignores legacy
or unbound records. These are conservative attribution rules, not evidence that
all producers populate those fields.

The producer audit identifies concrete completeness limits:

- `cmd/commandem/autopilot.go`'s receipt near line 994 preserves `out.Reason`
  (which can be `error`), not the diagnostic in `out.Err`.
- `cmd/commandem/runner.go`'s receipt paths near lines 1118 and 1211 do not
  populate `AccountSource`; a generic error reason is not a typed auth failure.
- Interactive final-auth notice paths in `internal/agents/chat.go` near lines
  2424, 2491 and 2527 do not append a normal run receipt. The final-owner
  callback in `authfailure_context.go:emitFinalAuthFailure` is a separate path.
- `cmd/commandem/authalert.go:alertAuthFailureNoticeAt`'s hashed marker is a
  **30-minute notification cooldown**, not an outcome revision. A repeated
  failure inside that window returns before writing a new timestamp. Its
  best-effort write/deduplication is neither an atomic final-outcome store nor
  a latest-failure invalidation token.

Consequently, neither receipt-file mtime nor notification-marker mtime can
justify the design's universal promise that a later real auth failure overrides
cached success. A proposed cache must leave this gap visible. Before claiming
that promise, a separate reviewed product unit must specify and qualify a
content-free, exact-profile final-outcome producer, including all intended
runner/chat paths and ordering/concurrency behavior. This document does not
create that writer or silently widen the notification contract.

## Proposed minimal storage and projection boundary

Cache only the normalized **typed probe observation**, never the final
`AgentItem` or `InventoryReport`. Proposed entry contents are the supported
schema/producer revision, an opaque nonsecret context identity, original
`checked_at`, and allowlisted `ProbeResult` fields. Persist no raw stdout,
stderr, error, credential, environment value, email, private path, organization
or arbitrary provider field. The eventual exact wire format remains a reviewed
implementation decision; this proposal does not introduce another contract.

Every read still reloads the current registry and validates selectors. Removed
or malformed profiles must not reappear from old cache rows. Recompute privacy
posture/attestation expiry with the current clock and provider policy; reread
available exact-profile last-use evidence; then derive state/reason and the
manual remedy. A hit suppresses only the free probe. It must not freeze billing
policy, privacy posture, receipt overlays, selectors or remediation eligibility.

A cache hit retains the **original probe `checked_at`**. If collection time is
useful, add a separate optional field; never make an old probe appear freshly
executed. Expose hit/miss/bypass and a fixed reason as additive evidence only
when that public contract has been reviewed. Do not invent observed final-auth
freshness from an otherwise fresh free status response.

Five minutes is an upper bound on eligibility, not a guarantee of present
credentials. Reject future timestamps and malformed/unsupported entries as
usable evidence; use a supplied clock and a defined inclusive/exclusive TTL
edge. A new failed, cancelled, oversized or ill-formed probe returns truthful
unknown; it must not fall back to an older cached healthy observation. The
minimal proposal stores only completed, validated observations; caching
transient unknowns would need its own explicit negative-cache policy.

## Identity, invalidation and bypass

The proposed context must distinguish at least vendor and registered profile,
resolved runtime-home identity, whether the default namespace was implicit or
explicitly exported, selected native binary identity, and the probe/parser
producer revision. The private lookup must not publish raw home paths or
secret-derived hashes. Binary replacement at the same path must not reuse an
observation from the old executable. A policy for filesystem identity races
must be stated; a path string alone is not binary identity.

Read current environment metadata without saving values. If a credential or
provider override makes safe attribution uncertain, **bypass caching** rather
than deriving a key from a secret. Presence-only flags do not establish that two
different override values name the same account. Do not promise exhaustive
isolation for undocumented vendor environment variables. Conservative bypass
is preferable to broad environment serialization or secret fingerprinting.

Gemini's current probe is a local selected-file configuration read, not proof of
authenticated access. Keep it uncached initially unless a separately qualified
selected-settings revision covers content replacement, missing/malformed files,
symlink/nonregular refusal and opposite-profile roots. Never upgrade
`configured` to `logged_in` or infer a provider call.

Known registry/home/selector/bin/parser changes invalidate the relevant entry.
Fresh receipt evidence still overlays every hit, but cannot close the universal
final-auth producer gap above. A future `--refresh` bypasses reads and performs
the same bounded free probe; it must not enable a live canary or spend. A failed
refresh yields unknown, not an older success. `--live` remains a distinct,
currently unimplemented paid-path design and is outside this proposal.

## Persistence and ownership limits

A later implementation must define maximum entry count/file size and bounded
reads before enabling persistence. Use an exact Commandem-owned support path,
mode 0600, required interprocess coordination and atomic write/rename. Do not
follow cache symlinks or reinterpret an arbitrary file as owned state. Preserve
unknown additive fields during any supported read-modify-write, or refuse that
write; never silently strip forward data.

A future schema can be read tolerantly for diagnostic purposes but cannot be
used as an unvalidated typed observation or overwritten by an older writer.
Malformed state must retain recoverable bytes through the shared quarantine
contract before any replacement. If quarantine, locking, size/type validation
or atomic persistence fails, report a bounded nonsecret unknown/cache finding;
never silently seed an empty file over recoverable state. The exact fallback
between an uncached free probe and a command refusal must be specified in
criteria before implementation. No write failure may turn a probe into success.

Start with an explicit setup-owned write boundary and clear help text. Existing
`doctor`/`clis` projections call the same collection helper and are currently
read-only: they must not acquire cache writes, quarantine mutations or marker
updates as a hidden side effect of wrapping `collectSetupAgentInventory`.
Either keep them uncached/read-only or give them a separately reviewed opt-in
boundary. An explicit cache-capable setup operation may mutate only its own
reviewed cache/lock/quarantine paths; registries, receipts, profiles, credentials
and owner files remain untouched. No new daemon, timer or render-path work is
part of the minimal cache.

## Proposed qualification, before any implementation

These are future criteria and tests, **not executed results**:

1. A private fake's first eligible call is delivered once; a matching second
   collection reuses only its typed probe. Original probe time is unchanged.
   Independent registry/privacy/receipt/fix changes still alter the projection.
2. Inject a clock to exercise exact TTL boundary, future time, parser revision,
   refresh and binary replacement. Each required miss invokes the exact owned
   fake again. Cancellation and malformed/overflow/nonzero opposites stay
   unknown without stale-success fallback; no wall-clock sleeps are needed.
3. The same physical default directory with unset versus explicit home env
   must not collide. Two profiles, vendors, bins and uncertain auth overrides
   must not reuse each other's evidence. Synthetic canaries never enter cache,
   output, errors or logs; a full private fixture tree proves write ownership.
4. A receipt override on a cache hit must remain effective, and an attestation
   expires on the injected clock even while the probe entry is eligible.
   Separately demonstrate that a repeated notification cooldown marker is not
   latest-outcome evidence. No test may claim all final failures are recorded
   until the separate typed producer contract is implemented and qualified.
5. Future-schema, unknown-field, corrupt, oversized, symlink and nonregular
   fixtures discriminate valid read-only evidence from refused write-back.
   A current binary must not erase future or corrupt preimages. Test concurrent
   exact owned writers and failed persistence with original bytes retained.
6. Refresh and cache-capable setup perform only their declared owned writes.
   The existing default doctor/clis/read-only collection witnesses remain
   byte-exact with stashguard enabled. No status probe becomes an agent turn.
7. Public CLI/help/golden/e2e controls prove new flags are actually wired, old
   JSON fields remain compatible and unimplemented kinds remain disclosed.
   Scope cache changes to an explicit owned cache module, narrow probe adapter,
   setup flag/help registration and their tests. Revisit the shared collection
   API deliberately; do not bury a writer inside current read-only callers.
8. Every test intended to convict a behavior must first fail semantically on
   the current implementation or a preserved minimal baseline. Missing-symbol
   compile failures and zero-test launches are invalid instruments. Record
   per-criterion verdicts and bounded normal/race/private CLI gates before any
   completion claim. No real account, native login, provider or paid canary is
   needed for this fake-backed unit.

## Measured effect and remaining decisions

The only effect of this research unit is a source-pinned proposal. No probe was
cached, no cache speedup measured, and no new runtime state was written. The
five-minute/mode plan is inherited from the approved design; the typed-entry
format, precise cache write API, environment-bypass list, binary fingerprint,
retention limits and universal final-outcome producer remain explicit future
implementation decisions. G2/G3, the interactive wizard, infra/permission
producers, live probes and UI remain open.
