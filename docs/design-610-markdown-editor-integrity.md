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
