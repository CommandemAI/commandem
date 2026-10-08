---
mission_id: m-2fc6d03d
---

# Mission 610: managed WebDAV files

Status: bounded source accepted as `882104204a2a111587a2f4bf20f2360f0e81c998`;
local focused/full gates and normal dry-run source hooks passed. This advances the original
WebDAV adapter task; it does not complete provider setup, live certification,
native routing, or the whole Mission.

## Trigger, evidence, and mechanism

The owner requested continued adapter work after transferring the native UI
slices. At parent `50342a417f54bc1a8583d4d4fead18e4855ec184`, the adapter spike
describes WebDAV but no WebDAV implementation exists. The actual production
seam is `Describe` plus `PushCapability`/`PullCapability`, as implemented by
Local Markdown and Git. The shared review payload has no expected remote ETag.
Consequently, fetching a new ETag immediately before writing cannot protect
an edit that already existed before that fetch.

This adapter uses a single explicitly selected, existing HTTPS collection.
Only deterministic managed Markdown filenames are read or written. A local
private sidecar retains acknowledged strong ETags and semantic revisions, not
content, queued operations, or a second outbox. Pull does not advance write
baselines. Existing objects with no acknowledged baseline cannot be replaced.
Creates use `If-None-Match: *`; replacements use the acknowledged `If-Match`.
These HTTP preconditions follow [RFC 9110 section 13.1](https://www.rfc-editor.org/rfc/rfc9110.html#section-13.1).
Polling uses [RFC 4918 PROPFIND Depth: 1](https://www.rfc-editor.org/rfc/rfc4918.html#section-9.1),
without a server sync-token or recursive discovery claim.

Each PUT atomically includes artifact metadata, Markdown, and a bounded
delivery ledger. Ledger keys and reviewed envelopes are hashed; results are
content-free. Exact accepted-write replay returns the original semantic
revision without another PUT. Actual server ETags remain separate because
embedding the response ETag in its own representation would be circular.
Ledger exhaustion refuses mutation rather than forgetting replay evidence.
After GET establishes conditional-write eligibility and before PUT, that same
private sidecar reserves each binding-scoped delivery key against the exact
request digest. Historical replay in a fresh state directory returns its
result without granting write authority; recovery can acknowledge a matching
representation only from a reservation present before invocation. This hash-only record prevents a lost
response from making the key reusable against another source. Confirmation
replaces the reservation with accepted evidence. Failed attempts can consume
bounded key capacity; no payload, scheduling state, or independent retry is
stored here.
Deletion writes a scrubbed managed tombstone; physical file removal does not
synthesize an inbound deletion.

## Written-first acceptance criteria

These criteria precede implementation and every local transport sample.

1. A real local HTTPS DAV fixture receives exact Basic authentication resolved
   from the configured non-secret credential reference. Scope, Profile,
   account, contract, mapping, authority, directions, and preview identity are
   checked before credential lookup or HTTP. Invalid identity, revoked auth,
   redirects and foreign hrefs make no unauthorized mutation. Errors never
   include URLs, credentials, response content, or artifact bodies.
2. Real conditional create/read/edit/reply/react/resolve/tombstone round trips
   preserve portable Markdown, identities, provenance, and metadata. Unknown,
   ambiguous, future-schema, malformed, oversized or foreign managed data
   fails closed. The collection is pre-existing; no MKCOL, MOVE, DELETE,
   arbitrary file import, binary attachment upload or OCS Comments call occurs.
3. An external edit present before delivery, or racing between GET and PUT,
   survives a refused stale write. Two separate adapter state directories do
   not adopt one another's baselines. Pulling an edit cannot authorize its
   replacement. Weak/missing ETags refuse unsafe mutation.
4. The race instrument must discriminate: a deliberate test-only omission of
   the conditional header overwrites the canary on the permissive fixture;
   the real adapter preserves the winner. If both paths produce the same
   apparent safe result, the instrument is invalid and acceptance stops.
5. Lost response after accepted PUT, reopen, exact replay, and failure after
   remote acceptance recover with one actual remote mutation. Reused keys
   with changed reviewed bytes fail. Replaying historical acceptance never
   adopts the ETag of a newer external representation.
6. Polling has bounded XML/file counts and bytes. Cursor scope and page offset
   are checked; a changed snapshot restarts from zero so a durable old cursor
   cannot wedge future polling. Stable event IDs deduplicate that rescan. A
   GET/listing mismatch or malformed page fails without durable cursor
   advance. Invalid pages preserve native and operation state.
7. The existing unmodified `RunConformance` delivers all 13 named checks with
   a real HTTP push adapter. Its synthetic hostile pull controls remain
   explicitly queue-driven; separate tests exercise real DAV pull. Mutation
   counts come from accepted HTTP PUTs, not an in-memory seen-key assertion.
8. Focused normal/race tests, independent source review, serialized full Go
   test/vet/build, and mandatory normal dry-run hooks must pass before source
   acceptance and immediate workbench land. Preserve all failed runs. Only a
   separately serialized bounded roadmap record may describe accepted work.

## Claim limits

Preconditions are partial: acknowledged-baseline and in-flight external
changes are protected, but a reviewed expected-ETag field is absent, so this
does not certify arbitrary stale reviews or concurrent local writers. ETags
and semantic digests do not provide Note ancestry or immutable revision
history. Outbound HTTP 412 is a permanent delivery failure, not itself a
native NoteConflict. Shared local-primary conflict behavior remains owned by
the existing engine.

Basic over HTTPS is the configured scheme; no negotiated Digest/OAuth,
Nextcloud OCS/native comments, server ACL/private-access certification,
notifications, webhooks, native watchers, sync-collection, offline provider
delivery, deep links, or live provider behavior is claimed. Offline queuing
remains the shared outbox's responsibility. Direct listing is bounded to 256
managed resources, documents to 2 MiB, and delivery history to 128 entries
per document, and local accepted-delivery evidence to 4096 records. ETags must
also be valid UTF-8 to survive exact JSON sidecar persistence; other HTTP
opaque byte tags are refused. A completed scan resets to an empty rescan cursor; physical
deletion and transient intermediate remote revisions are not reconstructed.

No existing shared runtime/store/CLI/catalog/schema, dependency, native source,
frozen watcher WIP, installer or provider configuration is modified by this
partition. A same-user process maliciously replacing private state paths or
an injected HTTP transport is outside the local trust boundary; observed
symlinks and invalid sidecars are refused.

## Verification evidence

The prior candidate's focused uncached normal and race samples each delivered
159 passing cases (24 top-level tests), zero failures and zero skips. Both include all 13
unmodified reusable conformance checks. The actual TLS fixture counts PUT
mutations, and the deliberate omitted-precondition race overwrites its
canary while the real adapter returns 412 and preserves the winner.

Raw private evidence is retained in the owner lane under
`commandem-610-webdav-evidence.vkkepS`: final normal log SHA256
`8faf619ff7e5dbf7c9bfafe02b5639b79ac842ac38b125c3f03aa9f3547cf728`,
final race log SHA256
`c0a7b51602faef9c2068494c8ea2cdb6e6cfacd2c90decd9dbb2b3262462ba0e`.
Both child exits were natural zero with unchanged source pins. The race sample
ran after a safe fast-forward to `551c976e`; no collabsync input changed.

Retained initial negatives: compilation refused one unused import; the first
runtime fixture used a 0755 state directory and correctly hit the private-state
guard. The import and fixture permissions were corrected without weakening
the guard. Independent review then convicted a public temporary-sidecar mode
gap, a lost-response cross-source key reuse gap, and omitted-member defaulting
in existing state. Private temporary-file refusal, durable key reservations,
and zero-value existing-state decoding now have direct regression controls.

Focused evidence alone does not imply live provider certification or installation.
Full local acceptance evidence is recorded below.

## Replay authority and nested-metadata review counterexamples

A subsequent independent source review found two gaps in the focused sample:
remote-ledger replay could acknowledge an ETag in a fresh state directory,
and nested metadata stored as JSON strings could lose ambiguous members in
shared permissive decoding before strict document validation.

Before the new controls run, their criteria are:

- Directory A accepts an envelope. Directory B may return that envelope's
  historical ledger result, but replay must not grant B a write baseline.
  A later new-key edit from B must refuse and preserve the one accepted PUT.
  Recovery from a reservation already present before invocation in A must
  still acknowledge its accepted representation and allow a subsequent edit.
- Duplicate, escaped duplicate, unknown, and differently cased keys in
  mentions, attachments, and reactions must refuse before local state,
  credentials, or HTTP. Canonical complete portable metadata must continue
  to round-trip. The old implementation must fail at least one corresponding
  counterexample before a correction is accepted.

The mechanism correction is limited to provenance of recovery reservations
and validation of adapter-owned nested input. No shared decoder or schema is
changed. These controls do not add cross-directory authority, live provider,
private-access, or universal stale-review claims.

Actual review counterexamples delivered 161 passing and 24 failing cases
against the unchanged production candidate. All 20 malformed nested-value
controls failed, as did both separate-state replay treatments; their parent
test failures account for the remaining two counted failures. Complete
portable metadata and genuine prior-reservation recovery were healthy. Raw
negative log SHA256:
`f6161ea7677d663737d8a2a5767cb8ab37d34f1711ac760f18f25089ae086d03`.

The correction persists recovery reservations only after GET proves PUT
eligibility, and validates nested metadata with duplicate-member, exact-tag,
typed and portable-reference checks before state or HTTP. Corrected uncached
normal and race samples each delivered 185 passing cases (28 top-level
tests), zero failures and zero skips with natural child zero and unchanged
source pins. Normal raw SHA256
`bfdefc0bb94c62c9043f1f54431fcf854dcd28c66a91a3fbf127ae24c8752212`;
race raw SHA256
`09a74282a81efd54eaf483e3fa013ee81097992b23fc7a940b297d8fa40817d3`.
Source acceptance and its bounded limits are recorded below.

## Bounded source acceptance

Source `882104204a2a111587a2f4bf20f2360f0e81c998` passed the corrected full Go
run: 7,503 passing cases, 20 explicit skips, zero failures. Vet, build and normal
format/vet/module/secrets/workbench hooks passed; immediate workbench land
left primary and owner workbench clean and equal. The post-commit hook
reported dry-run Go installation only; installed CLI bytes stayed unchanged.
No native test, application install, live provider or publication ran here.

The initial full run retained 7,502 passes, 20 skips and one failure: this new
numbered design lacked its stable Mission ID front matter. Adding the exact
`m-2fc6d03d` YAML prefix passed the existing focused document gate and the
corrected full run. Full green raw SHA256:
`7a0f3835f47af03aec00d1777e7499a75bfdc4008e32e98abddacda93bf2fdb2`.

Recovery qualification applies to sidecars created by the corrected code.
Rejected prototype sidecars with pre-GET reservations are not certified for
reuse. Mission 610's original WebDAV/Nextcloud delivery and comprehensive live
certification tasks remain open; the source constructor has no CLI/catalog
registration. Only the new bounded implementation task is complete.
