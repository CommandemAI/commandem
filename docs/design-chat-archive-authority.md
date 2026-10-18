---
mission_id: m-73663058
---

# Trusted local Claude archive authority

The owner wants to scroll into complete saved sessions. The accepted bounded
archive Reader required a caller-supplied authorizer; it did not resolve real
project/Profile authority or require identity fields to exist. This unit adds
that missing library capability. No archive CLI, HTTP route or client is enabled.

The original supplied-authority baseline compiled against the existing Reader.
A genuine pair of distinct existing directories with the same Claude EncodePath
produced a foreign identity header, followed by metadata-free conversation rows.
Requesting the latest row returned it because the header was only hashed, not
semantically proven. Missing metadata and a synchronized separate-open proof
replacement also returned rows. The matching healthy source passed. This is a
missing strict capability under a deliberately transparent test authorizer,
not evidence of an exposed production endpoint or a defect in the old trust
contract. A private wrong-new-capability overlay, which hashed the header but
omitted ownership proof while retaining the strict API, reached the same three
semantic refusals and kept the healthy opposite passing.

## Authority and source identity

The new internal/chatarchiveauthority wrapper resolves an exact registered
project, explicit selected Claude Profile and session on every call. A private
Reader authorizer freshly resolves those identities again before source access.
Only a host-owned policy callback can supply trusted Standard privacy; request
fields cannot supply a working directory, Profile home, key, state directory or
authorization callback. Unsupported providers, unknown/stronger privacy and
missing identities refuse before source/key access. No public authoritative
Scope is exported by this wrapper.

ResolveInspection reuses agentaccount's existing provider/default selection and
shared registry validation. It reads a regular account registry through a
confined root, with nonblocking/no-follow leaf open, stable identity checks and a
1 MiB capture ceiling; incomplete prefixes are never decoded. It refuses
ambiguous JSON keys, including Unicode fold aliases. InspectionPath avoids
legacy support migration. Ordinary Resolve/List, writers and process spawn
behavior are unchanged. Safe regular-file inspection is available on Darwin
and Linux; this is not Windows archive support.

Strict archive readers require exact cwd and sessionId together in one complete
recognized user/assistant envelope on the SAME confined descriptor that pages
rows. They compare recorded cwd text directly with the canonical trusted path;
they never probe arbitrary record-supplied paths. The probe examines at most
64 KiB / 64 complete frames. Split, ambiguous, missing, conflicting, late or
unrecognized identity cannot grant authority. Known metadata may precede the
proof, but explicit ownership fields encountered there must agree. Other records
can omit identity; this is bounded source observation, not a whole-file audit
or vendor-signed authenticity. The local owner can forge their own transcript.

All probe I/O is charged to the existing physical budget. The complete proof
prefix replaces the header witness so the existing four-witness ceiling stays
intact; the reader rechecks witnesses before returning rows. First strict-page
proof precedes cursor-key creation. Continuations may authenticate an existing
key first but never return rows, continuation or oldest-success on failure.
Strict failures clear rows and source ID; generic readers intentionally preserve
their existing partial-page behavior. A fixed authority policy version and
purpose-specific key directory keep permissive legacy cursor namespaces separate.

## Independent-review corrections and availability tradeoff

Review caught a new adapter error: LoadFromCollect intentionally skips invalid
manifests, so a valid exact-name record could hide an invalid second record
claiming that identity. A real invalid same-name TOML control returned rows.
The adapter now refuses ANY unresolved manifest with the categorical
registry_identity_unresolved reason. An unrelated bad manifest can therefore
block otherwise healthy archive reads. This conservative availability tradeoff
is confined to the new authority adapter; shared discovery policies are unchanged.
No raw paths or parser errors are returned. A finer selected-identity recovery
policy would require a separate reviewed capability.

A second control found that strict readers inherited generic partial rows after
a later source mismatch. The narrow strict-only clearing now returns zero rows,
while a dedicated generic compatibility control retains the old behavior.
Both failed runs remain recorded; neither is hidden by the corrected sample.

## Verification scope and limits

The source-bound small sample covers actual registered named-Profile paging,
project/Profile removal and repointing plus policy revocation on continuation, privacy denial,
real encoded-path collisions, missing identity, synchronized replacement,
exact/+1 byte/frame probe boundaries, ambiguous/split/unknown envelopes, enlarged
witness continuation, cursor-purpose separation, profile policy parity,
nonregular/oversized/malformed account registries and actual macOS legacy
nonmigration. The earlier frozen sample had 53 passing named nodes, zero failures
and skips. Its deliberately wrong-capability control has one healthy pass and
three intended leaf failures; the parent fails too. Earlier frozen affected normal and race runs each passed the same 203 named identities
with zero failures/skips; affected vet/build passed. Normal commit evidence and
root integration remain separate prerequisites. A distinct profile-repointing continuation control also passes. The new synchronized replacement arm occurs before source
acquisition; post-acquisition strict replacement and denied-source FD observation
are not separately delivered new arms. Inherited mutation/cancellation controls
pass, but they are not relabelled as those missing observations.

The wrapper re-resolves authority per page; it does not promise instantaneous
concurrent revocation or permanent deletion/recreation identity without durable
Profile IDs. It adds no provider calls, context replay, source writes, hidden
reasoning disclosure, endpoint enablement or installed-app validation. Cursor
state is the only intended writer and remains under an explicit trusted purpose
parent. Existing read bounds are not whole-machine CPU, network-filesystem
latency or hostile-local-owner guarantees. HTTP still needs a real server-owned
archive policy; bearer possession and privacy=standard are not pane attestation.

A root review added a supported-schema compatibility counter: matching sessionId
on a queue-operation metadata prelude incorrectly aborted a later complete user
identity proof. This was a synthetic supported-schema case, not a newly observed
vendor transcript. The narrow correction lets recognized ignored metadata carry
matching partial fields without establishing proof; both exact fields still must
occur together in one user/assistant envelope. Split metadata alone and any
explicit conflicting field still refuse. Its initial semantic failure is retained;
expanded final affected acceptance is recorded separately from the earlier 203.

Final selector review found one actual adapter fallback: an explicit whitespace
Profile selector inherited the ordinary account API's blank-means-default rule.
A real available default namespace returned a row in the private control. The
wrapper now rejects whitespace-only selectors before resolution; shared passive
and ordinary account defaults are unchanged, including intentional case-insensitive
explicit names. The semantic RED and matching affected gates are retained.
