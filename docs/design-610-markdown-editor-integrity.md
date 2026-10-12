---
mission_id: m-2fc6d03d
---

# Local Markdown editor integrity

## Cause and scope

Trigger: continue product Missions without interfering with the research lane.
Source inspection found that JSON frontmatter and the private index decode into
typed structs while ignoring unknown fields. Subsequent writes can discard those
fields. The Markdown parser also recognizes only LF framing; a present file
whose header is no longer recognized is omitted during reconciliation, which
can manufacture a deletion tombstone. These mechanisms need regression proofs
before implementation, not assumptions about a particular external editor.

Mission 610 Task 2 remains partial. This slice uses the existing Local Markdown
adapter, review/outbox, index and pull cursor; Obsidian file compatibility shares
that adapter. There is no new store or provider transport.

## Acceptance written before implementation

- A current-schema artifact with an unknown top-level or nested metadata field
  refuses pull and reviewed writes without changing that artifact or the index.
  Refusal excludes the unknown key/value from its diagnostic.
- An index with an unknown field refuses mutation without rewriting its bytes.
- LF and CRLF frontmatter framing both decode. Body bytes are not globally
  newline-normalized. A CRLF header alone cannot become a deletion.
- A tracked artifact that still occupies its indexed path but loses its managed
  header or changes binding refuses reconciliation. No tombstone or cursor
  advance occurs. Replacing its file with a directory also refuses. Restoring
  supported metadata allows ordinary recovery.
- Actual removal still emits the established tombstone; valid metadata, Unicode
  bodies, rename, replay and unrelated ordinary Markdown remain supported.
- Focused regression tests first demonstrate failure on the previous code;
  focused/race/full Go/e2e and mandatory commit checks then pass.

## Intended change and limits

Decode owned JSON strictly and fail closed on unsupported metadata rather than
silently dropping it. Parse line-ending-aware delimiter lines while preserving
the body. Bind already indexed paths to their prior artifact identity before
accepting absence as deletion. Errors should name the repair action, not echo
unknown metadata. A known unsupported file is never repaired or deleted for the
user. This is protection, not support for arbitrary Obsidian Properties/YAML
rewrites. It does not certify Obsidian Sync, attachments copying, all editor
formats, malicious same-user races, live SaaS providers or mobile hardware.

## Evidence and confidence

Before the fix, the new real-runtime tests failed for unknown top-level and
nested artifact metadata, unknown index metadata, CRLF framing, and four
present-file identity/header rewrites. A further review test reproduced a
directory at the indexed file path becoming a tombstone. These are measured
negative controls, not claims that a particular Obsidian version caused them.

Fixed behavior: strict decoding refuses unsupported artifact/index fields
without echoing their keys or values. Delimiter scanning handles LF/CRLF only
in framing, retaining exact mixed-ending Unicode bodies. Reconciliation binds
the indexed path to the existing remote identity and refuses a present
unsupported file or directory, rather than manufacturing deletion evidence.
Tests prove unchanged artifact/index/operations bytes after refused pull,
unchanged artifact/index after refused reviewed push, restoration recovery,
and genuine deletion. A CRLF-header-only change emits no event; a body edit
emits the ordinary event rather than a tombstone.

Three actual CLI cases use isolated HOME and the existing stdin review/apply
contract. Unknown metadata and missing headers return failure, retain the
reviewed outbox operation and leave edited file/index bytes unchanged. The
known-good CRLF case completes a reviewed edit. The first focused CLI run
passed, but the first full suite caught a test error: the assertion assumed
the second outbox row was the new operation, while rows sort by durable ID.
The assertion now resolves the exact preview digest and checks attempts and
failure evidence; no production workaround was added for this test mistake.

Focused core tests, the final race suite and full final Go/e2e pass (e2e
38.250 seconds); native and Linux/amd64 cross-builds and full vet pass.
The mandatory commit gate remains required before landing. Linux compilation is
not a Linux runtime certificate; no native UI changed.

Confidence: high for the tested owned-file loss-prevention and shared-runtime
behavior. Unsupported same-schema metadata remains a visible refusal, not
lossless arbitrary-extension support. The index still contains only its
established content-free metadata. There is no new schema migration, provider
adapter, background retry loop or automatic edit of user files. Mission 610
remains open for the other adapters and live/editor certification.

No model generation, Docker activity, shared CLI/app installation,
user-folder migration or publication is involved. The installed CLI hash
remains `5d011b6ffebde7ef4096bbca41570b3872ded3fd6273d16ed596ac2ea2732d12`.

## Duplicate JSON member integrity continuation

Trigger: continue Task 2's owned-file loss prevention. Inspection shows that
`DisallowUnknownFields` still permits duplicate object member names: Go keeps
the later value and typed reserialization erases the earlier value. This can
hide ambiguous editor metadata even though every key is recognized.

Acceptance before regression runs: duplicate object member names, including
escaped spellings of the same key and nested objects, refuse both shared pull
and reviewed push without changing artifact/index bytes or advancing the pull
cursor. Duplicate index members likewise refuse mutation without rewriting its
bytes. Errors must not reveal member names or either value. Distinct members in
different objects and repeated array values remain supported. Restoring the
original unambiguous metadata must recover normally. This adds no support for
arbitrary editor YAML and does not certify a live Obsidian application.

Evidence: the initial Comment-title fixture was invalid under the existing
Comment contract, so it did not establish the intended top-level mechanism.
The corrected source-revision fixtures reproduced silent acceptance for
top-level, nested and escaped duplicate keys through both actual shared pull
and reviewed push. The push erased the duplicate metadata; the nested pull
changed index and operations bytes. A duplicated index schema member was also
silently erased. The original distinct-object/repeated-array control passed.

The decoder now checks object-local decoded member names before strict typed
decoding. The same key in a different object stays valid; escaped duplicate
spellings refuse. Existing callers retain content-free diagnostics. Focused
regressions pass, including unchanged file/index/operations after refused pull,
unchanged file/index after refused push and restoration recovery. The full
collaboration race suite passed (25.304 seconds). Six actual isolated CLI
metadata cases passed (6.294 seconds), with duplicate modes retaining their
reviewed failed outbox operation and exact file/index bytes. Final full Go tests
passed, including actual e2e (46.377 seconds), as did full vet, native build,
Linux/amd64 cross-build and diff checks. Mandatory commit hooks remain enforced
before landing. A previous full-test/build launch lost its output handles; its
result was not inferred. The final run above was repeated at low priority with
captured output. Linux compilation is not a Linux runtime certificate.

This protects exact duplicate object member names, not every semantically
ambiguous JSON spelling: case variants of recognized struct fields retained
Go's established case-insensitive matching at the time this was written --
closed by the "Typed field alias continuation" section below. No live editor,
generic Git sync, arbitrary Properties/YAML support or installation is
claimed. Task 2 stays partial and Mission 610 stays open.

## Typed field alias continuation

Trigger: the prior slice explicitly recorded that Go matches struct field
names without case sensitivity. Two different JSON member spellings can
therefore bind the same typed field and erase an earlier value on write.
Acceptance before fixtures: reproduce that mechanism through shared pull and
reviewed push for top-level, nested and array-contained schema objects,
including escaped and Unicode aliases. Refuse collisions without changing
artifact/index bytes or pull state; retain durable reviewed failures and recover
when original metadata is restored. A single alias remains compatible.

The discriminator must follow the actual destination schema: exact tag matches
take precedence over folded aliases. Distinct keys in map objects, and exact
matches for distinct schema fields, remain distinct. Map values and array
elements still carry their own nested schemas. No broad key lowercasing is
acceptable; it would collapse legitimate map identities. These owned schemas
use direct exported struct fields, with no embedded or custom decoder fields.
If safe schema discrimination cannot be established, leave the limitation
visible rather than applying a broad string heuristic.

### Resolution

Mechanism: `decodeOwnedMarkdownJSON`'s member pre-pass now walks the raw JSON
alongside the destination `reflect.Type` (`ownedMarkdownContainer` +
`ownedMarkdownResolveField` in `internal/collabsync/local_markdown.go`). At
each object level it resolves every raw member name to a field exactly the
way Go's own decoder would -- an exact tag match first, else a single
unambiguous Unicode-fold-aware match (`strings.EqualFold`, which is why the
long-s alias folds the same way Go's own matcher does) -- and refuses a
second raw spelling that resolves to a field already claimed by an earlier
one at that level. A struct destination gets this alias-aware check; a map
(or a dynamic `any`, which decodes to a map at runtime) does not, because
map keys are never folded and two differently-cased keys are genuinely
distinct entries, not a collision -- exercised by
`TestOwnedMarkdownJSONCaseDistinctMapKeysAndSingleAliases`. A single
occurrence of any spelling, including one that differs from the canonical
tag, still decodes: only a SECOND spelling that collides is refused.

The earlier claim that these owned schemas use "no embedded ... fields" was
inexact: `gitBindingContract` and `gitDeliveryPayload` (internal/collabsync/
git_delivery.go) embed `Binding` and `Preview` anonymously and both flow
through `decodeOwnedMarkdownJSON`. Rather than carve out an exception,
`ownedMarkdownStructFields` promotes a no-tag anonymous struct field's own
fields up a level, matching Go's own encoding/json promotion rule (an
anonymous field WITH an explicit tag name is a normal field, not promoted).
It bails to the safe, pre-existing exact-duplicate-only check on any
resulting ambiguity rather than guess. A type with its own JSON decoding
(`time.Time`, `json.RawMessage`, or anything implementing
`json.Unmarshaler`) is treated as an opaque leaf for this purpose: its Go
struct fields are not the JSON shape, so reflecting over them would
misinterpret pathological input instead of safely deferring to the real
typed decode that runs immediately after this pre-pass.

Confidence: every new RED case (`case_alias`, `escaped_case_alias`,
`unicode_case_alias`, `nested_case_alias`, `array_case_alias` across both
duplicate-metadata tests, plus the three e2e CLI modes) was confirmed failing
identically on current main before the fix, then GREEN after it, alongside
the full existing collabsync and e2e suites and `-race` on the touched
tests. The embedded-field path (`gitBindingContract`/`gitDeliveryPayload`)
is exercised by the package's existing Git delivery/adapter tests, not by a
dedicated case-alias fixture for the embedded types specifically -- a gap
worth a follow-up fixture if a future owned schema adds deeper embedding.
